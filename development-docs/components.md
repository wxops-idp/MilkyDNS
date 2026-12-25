# Components and APIs

What MilkyDNS depends on, the kinds it introduces, and what is still open. A draft for the first ADRs: nothing here is built. The idea and its trade-offs
are in [concept.md](concept.md); the plan is [RFC-001](rfc/001-first-version.md).

**The rule:** a component earns its place by removing code MilkyDNS would otherwise write. The API, its fields and its docs use Kubernetes words; the
galaxy is only a way to remember them.

## Vocabulary

| Kind | In the story | Closest Kubernetes concept | Lives on | Written by |
|---|---|---|---|---|
| `XFleet` | the Milky Way | ClusterSet; each entry is like a `ClusterProfile` | the hub, one | platform team |
| `XCluster` | a planet | the cluster's own `ClusterProperty` (`cluster.clusterset.k8s.io`) | every member, one | platform team |
| `XServiceExport` | radiation: the signal a planet sends | MCS `ServiceExport` | the owning cluster, one per service | service team |

- **Hub**: the cluster that holds the `XFleet`. It is a role, not a kind: a hub that exports services has an `XCluster` too.
- **Spoke**: any cluster with an `XCluster`.
- **"Flat"** means flat by *name*: every exported service is reached the same way from everywhere. It is not a flat pod network; no pod IP crosses.

## How the kinds connect

```mermaid
flowchart LR
    subgraph HUB["Hub"]
        XF["XFleet"] --> FILE["Fleet file<br/>served by the hub gateway"]
    end
    subgraph A["Cluster a"]
        XCA["XCluster"] --> GWA{{"Gateway"}}
        XCA --> DNSA["CoreDNS"]
    end
    subgraph B["Cluster gpu"]
        XCB["XCluster"] --> GWB{{"Gateway"}}
        XE["XServiceExport"] --> GWB
    end
    XCA -.->|"pull"| FILE
    XCB -.->|"pull"| FILE
    GWA ==>|"requests, mTLS"| GWB
```

**The hub never writes to a cluster and holds no credential for one.** Every cluster pulls and applies to itself.

## XFleet

The member list: who is in the fleet, where its gateway is, and how to tell that it is healthy. A cluster must be listed before it can get a certificate.

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XFleet
metadata:
  name: wxops
spec:
  zone: wxops.internal
  trustDomain: wxops.internal        # certificates carry spiffe://wxops.internal/cluster/<name>
  healthCheck:                       # how a member's gateway is checked
    path: /healthz
    interval: 10s
  clusters:
    - name: a                        # no gateway: it calls others and exports nothing
    - name: gpu
      gateway:
        address: 203.0.113.20
```

- **Creates, on the hub:** the fleet file (zone, trust domain, members, health check) and the route that serves it over mTLS, read-only.
- **Status:** the number of members and the revision of the file.
- **Does not** decide who may call a service, and does not relay requests.

## XCluster

This cluster's membership: who it is and where its hub is. It pulls the fleet file and keeps the local gateway and DNS in step with it.

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XCluster
metadata:
  name: gpu                          # the same name as in the XFleet
spec:
  hub:
    host: fleet.hub.wxops.internal
    address: 198.51.100.10           # needed before any fleet name resolves
  issuerRef:                         # any cert-manager issuer
    kind: ClusterIssuer
    name: fleet
  gatewayClassName: traefik
```

- **Creates, in this cluster:** its certificate, renewed by cert-manager; the `Gateway`, with an internal way out and, if it exports, an mTLS way in; one route per
  peer; the CoreDNS that answers the fleet zone with the local gateway.
- **Publishes** at its gateway, to fleet members only: its health, and the list of what it exports.
- **Status:** joined or not, certificate expiry, fleet revision applied, peers, exports.

| When this changes in the fleet | This cluster |
|---|---|
| a peer joins, leaves or changes address | adds, removes or updates that peer's route |
| the trust domain or the fleet CA | requests a new certificate, and trusts old and new during the overlap |
| the hub cannot be reached | keeps every route it has; never reads "no answer" as "no peers" |

**The loop is Crossplane's.** It runs the `XCluster` function about every minute by default; the function makes the one outbound call to the hub. A
controller of our own is an [open question](#open-questions), not a dependency.

## XServiceExport

One service, offered to named clusters.

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: vllm
  namespace: ai-suite
spec:
  serviceRef:
    name: vllm
    port: 8000
  allowedClusters:                   # empty: nobody
    - a
  extensionRefs:                     # optional: the gateway's own objects in this namespace, applied after the caller check
    - group: traefik.io
      kind: Middleware
      name: rate-limit
```

- **Creates, in its own namespace:** the `HTTPRoute` for `vllm.ai-suite.gpu.wxops.internal`, the caller check, and the NetworkPolicy that lets the gateway in.
- **Status:** the name to call, and whether the Service has ready endpoints.
- **Why not `ServiceExport` alone:** it has no field for who may call. This kind can also create a `ServiceExport` once location-free names arrive.

A pod in `a` calls `http://vllm.ai-suite.gpu.wxops.internal`: the name resolves to `a`'s own gateway, which crosses to `gpu` over mTLS, which checks that `a`
is allowed and delivers.

## Dependencies

| Component | Hub | Spoke | What it gives us | What it costs |
|---|---|---|---|---|
| [Crossplane](https://www.crossplane.io) v2.5 | ✓ | ✓ | the kinds, their lifecycle, the reconcile loop; creates plain Kubernetes objects with no provider | an install on every cluster, and a ClusterRole to review |
| [Gateway API](https://gateway-api.sigs.k8s.io) with [Traefik](https://traefik.io) | ✓ | ✓ | the only door between clusters; mTLS in and out | cannot authorise by certificate name on its own |
| [CoreDNS](https://coredns.io), our own small one | – | ✓ | fleet names, apart from the cluster's DNS | one forward in the cluster's DNS, different per distribution |
| [cert-manager](https://cert-manager.io) | ✓ | ✓ | keys made in the cluster, renewal before expiry | an issuer that something must sign for |
| [OpenBao](https://openbao.org) PKI, the fleet CA | ✓ | – | signs members' certificates, first and renewed | one role per cluster to set up; its root must be guarded ([joining](#joining-a-cluster)) |
| The caller check, our Traefik plugin | – | ✓ | enforces `allowedClusters` on every request ([ADR-004](adr/004-caller-check.md)) | a change to Traefik's own configuration; plugins are experimental in Traefik |

**Not required:** Argo CD or Flux, `provider-kubernetes`, a service mesh, a CNI feature beyond NetworkPolicy, PerAuth. GitOps works with MilkyDNS, since every
kind is a plain manifest.

## Joining a cluster

**Decided in [ADR-007](adr/007-joining-and-certificates.md): the first certificate by hand, everything after over mTLS.** A cluster needs the fleet CA for only two things: its first certificate
and each renewal. It never calls it for a request between services.

```mermaid
sequenceDiagram
    actor Admin
    participant S as New cluster
    participant H as Hub (XFleet, OpenBao)
    Note over Admin,H: Bootstrap, once
    Admin->>S: create a key and a signing request
    Admin->>H: add the cluster to the XFleet, sign the request
    Admin->>S: store the certificate and the fleet CA, create the XCluster
    Note over S,H: In the fleet, automatic
    S->>H: pull the fleet file, over mTLS
    S->>H: cert-manager renews, logging in with the current certificate
    H-->>S: new certificate, for this cluster's name only
```

- **The private key never leaves the cluster.** Only the signing request and the certificate are carried, and neither is secret.
- **Every hub route requires a client certificate.** The gateway passes TLS through to OpenBao, which must see the certificate itself.
- **One OpenBao role per cluster**, which signs only `spiffe://<trust domain>/cluster/<name>`. Any valid fleet certificate must not be enough to get another
  cluster's name.
- **A cluster offline past its certificate's expiry joins again by hand.** So certificates last weeks, not hours. Proposed: 30 days, renewed after 20, which
  survives a 10-day outage.
- **Leaving** is removing the entry: peers drop their routes to the cluster when they next pull the fleet file, and its OpenBao role goes. Its own calls stop
  where it leaves `allowedClusters`, or when its certificate expires.

Not chosen: a login with a ServiceAccount token (no manual step, but a hub route without mTLS), and an intermediate CA per cluster (no OpenBao, but a stolen
spoke CA can sign other clusters' names).

**To prove in RFC-001, phase 3:** cert-manager logs in with the hand-made certificate and then replaces it in the same Secret, so that each renewal pays for the next.

## Open questions

### 1. Who sets up the OpenBao roles?

By hand (enough for the first version), or [`provider-vault`](https://github.com/upbound/provider-vault) on the hub only: it removes a cluster's role when the
cluster leaves the `XFleet`, at the price of one more provider. Not our function, which has no reliable cleanup.

### 2. A controller of our own?

The Crossplane loop covers joins, addresses and certificates within about a minute. A controller would earn its place only for reacting in seconds, or for
ranking clusters by measured latency. It would amend [ADR-001](adr/001-project-shape.md).

### 3. Who may read a cluster's export list?

Every member, or only the clusters each export allows? The list helps to find services, and also shows an intruder what exists.

### 4. Who runs the health check?

The `XFleet` says how a gateway is checked; nothing runs it yet. Traefik cannot do it on standard routes ([ADR-003](adr/003-traefik-gateway.md)). Either
Traefik's own CRDs with one `ExternalName` Service per peer, or a small probe such as Blackbox exporter. In v0.1.0 the result would only be reported; it
matters for routing once a name can span clusters. A hub that checks every gateway helps operators, but clusters that only call others have none.
