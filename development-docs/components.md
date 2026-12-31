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
  healthCheck:                       # members check each other's gateway
    timeout: 2s
  clusters:
    - name: a                        # no gateway: it calls others and exports nothing
    - name: gpu
      gateway:
        address: 203.0.113.20        # an IP; other clusters call its port 443
  routes: GatewayAPI                 # or IngressRoute
  className: traefik                 # the GatewayClass; not used by IngressRoute
  gatewayServiceRef:                 # Traefik's Service, with 80 and 443
    namespace: traefik
    name: traefik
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
    host: fleet.wxops.internal
    address: 198.51.100.10           # needed before any fleet name resolves
  routes: GatewayAPI                 # or IngressRoute
  className: traefik                 # the GatewayClass; not used by IngressRoute
  gatewayServiceRef:                 # Traefik's Service, with 80 and 443
    namespace: traefik
    name: traefik
```

- **Creates, in this cluster:** the `Gateway`, with an internal way out and, if it exports, an mTLS way in; one route per
  peer; the CoreDNS that answers the fleet zone with the local gateway.
- **Checks** that it can reach every peer securely, and shows it as `Available`, `Unavailable` or `NoGateway` ([ADR-008](adr/008-cluster-availability.md)).
- **Guards** the fleet's gateway with one admission policy: only Crossplane may attach a route to it, or use the fleet's names ([ADR-004](adr/004-caller-check.md)).
- **Reads** its certificate from the Secret `milkydns-cluster-tls`, whoever wrote it, and the fleet CA from the
  ConfigMap `milkydns-fleet-ca` ([ADR-007](adr/007-joining-and-certificates.md)).
- **Status:** joined or not, certificate expiry with a warning before it, fleet revision applied, whether the hub answers, each peer's
  availability, exports. For example:

```yaml
status:
  peers:
    - name: gpu
      state: Unavailable
      reason: connection timed out
      since: "2026-12-26T09:14:00Z"
    - name: a
      state: NoGateway
```

| When this changes in the fleet | This cluster |
|---|---|
| a peer joins, leaves or changes address | adds, removes or updates that peer's route |
| its certificate | uses the new one without a restart |
| the hub cannot be reached | keeps every route it has; never reads "no answer" as "no peers" |

**The loop is Crossplane's.** It runs the `XCluster` function about every minute, because the function asks for it; the function calls the hub and
each peer's gateway. A controller of our own is an [open question](#open-questions), not a dependency.

## XServiceExport

One service, offered to named clusters.

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: vllm                         # called as vllm.ai-suite.gpu.wxops.internal
  namespace: ai-suite
spec:
  serviceRef:
    name: vllm                       # optional: the export's own name by default
    port: 8000
  allowedClusters:                   # empty: nobody
    - a
  extensionRefs:                     # optional: the gateway's own objects in this namespace, applied after the caller check
    - group: traefik.io
      kind: Middleware
      name: rate-limit
  isolation:                         # optional: close the pods to everybody else in this cluster
    allowFrom:
      - namespaceSelector:
          matchLabels:
            kubernetes.io/metadata.name: monitoring
```

- **Creates, in its own namespace:** the `HTTPRoute`, and the caller check with its list. With `isolation`, a NetworkPolicy too: without it, sharing a service changes nothing
  for its local callers.
- **Lets in** a cluster that is in `allowedClusters` and still in the `XFleet`.
- **Status:** the name to call, the clusters really let in, and whether the check was seen to refuse a call.
- **Needs** a cluster that has joined, with a gateway and `routes: GatewayAPI` ([ADR-003](adr/003-traefik-gateway.md)).
- **Why not `ServiceExport` alone:** it has no field for who may call, and does nothing without a controller of its own. MilkyDNS borrows the word, and needs none.

A pod in `a` calls `http://vllm.ai-suite.gpu.wxops.internal`: the name resolves to `a`'s own gateway, which crosses to `gpu` over mTLS, which checks that `a`
is allowed and delivers.

## Dependencies

| Component | Hub | Spoke | What it gives us | What it costs |
|---|---|---|---|---|
| [Crossplane](https://www.crossplane.io) v2.5 | ✓ | ✓ | the kinds, their lifecycle, the reconcile loop; creates plain Kubernetes objects with no provider | an install on every cluster, and a ClusterRole to review |
| [Gateway API](https://gateway-api.sigs.k8s.io) with [Traefik](https://traefik.io) | ✓ | ✓ | the only door between clusters; mTLS in and out | cannot authorise by certificate name on its own; without Gateway API, its `IngressRoute` does the same |
| [CoreDNS](https://coredns.io), our own small one | – | ✓ | fleet names, apart from the cluster's DNS | one forward in the cluster's DNS, different per distribution |
| The fleet server, our own image | ✓ | – | serves the member list, and can do nothing else ([ADR-009](adr/009-fleet-server.md)) | one more image to keep up to date |
| The caller check, our Traefik plugin | – | ✓ | enforces `allowedClusters` on every request ([ADR-004](adr/004-caller-check.md)) | [one more file](../deploy/traefik/callercheck.yaml) in Traefik's Helm values, and a restart; plugins are experimental in Traefik |

**Recommended, not required:** [cert-manager](https://cert-manager.io) with [OpenBao](https://openbao.org), for short certificates that renew themselves.

**Not required:** Argo CD or Flux, `provider-kubernetes`, a service mesh, a CNI feature beyond NetworkPolicy, PerAuth. GitOps works with MilkyDNS, since every
kind is a plain manifest.

## Joining a cluster

Decided in [ADR-007](adr/007-joining-and-certificates.md): with the static fleet CA, `openssl` and nothing else.

```mermaid
sequenceDiagram
    actor Admin
    participant S as New cluster
    participant CA as Fleet CA (can be offline)
    participant H as Hub (XFleet)
    Admin->>S: create a key and a signing request
    Admin->>CA: check the name, sign the request
    Admin->>H: add the cluster to the XFleet
    Admin->>S: store the certificate and the fleet CA, create the XCluster
    loop about every minute
        S->>H: pull the fleet file, over mTLS
    end
```

- **The private key never leaves the cluster.** Only the signing request and the certificate are carried, and neither is secret.
- **Renewing:** cert-manager with OpenBao is recommended; it writes the same Secret. Without it, sign again and replace the Secret.
- **The fleet CA is the backup.** If the automation breaks, a certificate signed by hand works at once: both have the same root.
- **How long a certificate lasts** is the user's choice.
- **Leaving** is removing the entry: peers drop their routes to the cluster when they next pull the fleet file. Its own calls
  are refused too, even where it is still in `allowedClusters`.

## Open questions

### 1. A controller of our own?

The Crossplane loop covers joins, addresses and certificates within about a minute. A controller would earn its place only for reacting in seconds, or for
ranking clusters by measured latency. It would amend [ADR-001](adr/001-project-shape.md).

### 2. How does a team learn what other clusters export?

Today, by asking the owner. A list would help to find services, and also show an intruder what exists.
