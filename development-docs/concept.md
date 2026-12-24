# MilkyDNS — concept

**Status: direction, nothing built.** Claims marked *(source)* were read in upstream docs or code on 2026-12-24; none has been run. The plan is
[RFC-001](rfc/001-first-version.md).

## The idea

**Connect clusters by service name at L7, instead of joining their networks at L3/L4.** A team exports a Service from one cluster; workloads in any other
cluster of the fleet call it by name, over mTLS, through the gateways the clusters already run.

MilkyDNS is glue: Crossplane kinds that configure existing projects, and the policy between them. It ships no agent, controller, DNS server, proxy or
overlay network of its own.

### Why L7

| Joining networks (L3/L4) | Joining services (L7) |
|---|---|
| plan CIDRs so they never overlap, or add NAT | overlapping CIDRs do not matter |
| tunnels or route exchange between clusters: IPsec, WireGuard, BGP | one HTTPS port per cluster that exports |
| often one CNI, or a gateway node with kernel access | any CNI, any distribution, managed or not |
| everything is reachable, then policy takes away | nothing is reachable until it is exported |
| identity is an IP | identity is a certificate |

**What it does not solve.** The gateways must still reach each other over some network, which may use BGP or NAT underneath; MilkyDNS only stops caring how.
Protocols that need UDP or pod IPs stay in one cluster, or use an L3 tool.

**Principles**

1. **L7 only.** Clusters talk HTTPS, gRPC or TLS-wrapped TCP on `:443` (DNS over TLS on `:853` is optional). No VPN, no route exchange, no NAT between
   pod networks: any CNI, any distribution, overlapping CIDRs.
2. **Compose, don't invent.** Every component below is an upstream project with its own maintainers.
3. **Control plane apart from data plane.** The hub holds names and membership. Application traffic goes from spoke to spoke.
4. **Identity on every hop.** Every connection between clusters needs a client certificate from the fleet CA. A source IP is never proof.
5. **Never fight the distribution.** Extend its DNS through its own hook, never by editing what it reconciles.

## Topology

```mermaid
flowchart LR
    subgraph HUB["Hub: control plane"]
        REG["Fleet file<br/>members and gateways"]
        CA["OpenBao PKI<br/>fleet CA"]
    end

    subgraph A["Spoke A: caller"]
        POD["Pod"]
        DNS_A["Cluster DNS<br/>then spoke CoreDNS"]
        GW_A{{"Traefik A"}}
    end

    subgraph B["Spoke B: owner"]
        EXP["XServiceExport"]
        GW_B{{"Traefik B"}}
        SVC["Service and Pods"]
    end

    POD -->|"1. look up the name"| DNS_A
    DNS_A -.->|"answer: Traefik A"| POD
    POD -->|"2. plain HTTP"| GW_A
    GW_A ==>|"3. mTLS :443"| GW_B
    GW_B -->|"4. authorised"| SVC

    EXP -->|"HTTPRoute"| GW_B
    GW_A -.->|"its XCluster pulls"| REG
    GW_B -.->|"its XCluster pulls"| REG
    CA -.->|"certificates"| GW_A
    CA -.->|"certificates"| GW_B
```

Solid lines are requests and local configuration; dotted lines are DNS answers and the hub's control plane.

1. **Discover.** The cluster DNS forwards the fleet zone to the spoke's CoreDNS, which answers every name with the spoke's own gateway.
2. **Leave through the local gateway.** The pod calls it over plain HTTP, with the service's name as Host. No application change.
3. **Cross once.** The local gateway picks the target cluster from the name and connects to its gateway with the spoke's client certificate.
4. **Authorise, then deliver.** The target gateway checks the certificate, then the caller's right to this service, then routes to the local Service.

For per-cluster names, the caller's side needs one route per *peer cluster* (`*.b.wxops.internal` to gateway B), not one per service. It changes when a
cluster joins or leaves, not when a service is exported.

**The egress listener is internal only.** Reachable from outside, it would lend the spoke's certificate to anyone. A gateway also never forwards a request
that came from another cluster to a third one.

## Components

| Where | Component | Role |
|---|---|---|
| Hub | OpenBao PKI | The fleet CA: signs each cluster's certificate |
| Spoke | cert-manager | Keeps the key in the cluster and renews the certificate |
| Hub | Traefik, Gateway API | One address on `:443`; requires client certificates |
| Hub | Fleet file | Which clusters exist, and at which gateway address ([decision 2](#decision-2-how-do-spokes-learn-their-peers)) |
| Spoke | Cluster DNS hook | One stub: the fleet zone goes to the spoke's CoreDNS |
| Spoke | CoreDNS | Answers the fleet zone with the local gateway (`template`) |
| Spoke | Traefik, Gateway API | Out: plain HTTP from pods, mTLS to peers. In: mTLS, authorisation, `HTTPRoute` to local Services |
| Spoke | NetworkPolicy | Exported pods accept only the gateway, plus any local callers explicitly allowed |
| Both | **Crossplane, with MilkyDNS's functions** | Renders all of the above from three kinds ([components.md](components.md)) |

**Cluster DNS hook, per distribution**

| Distribution | Hook |
|---|---|
| k3s, AKS | `coredns-custom` ConfigMap |
| RKE2 | `HelmChartConfig` for `rke2-coredns` |
| EKS | the add-on's configuration |
| GKE (kube-dns) | `stubDomains` in the `kube-dns` ConfigMap: the supported way, and the exception to "never edit it" |
| Talos, kubeadm | no separate hook: the `coredns` ConfigMap itself. Needs a decision |

## Names

| Name | Means | Served by |
|---|---|---|
| `<svc>.<ns>.<cluster>.wxops.internal` | this service in this cluster | CoreDNS `template` |
| `<svc>.<ns>.svc.clusterset.local` | this service, wherever it is healthy | `ServiceImport`, CoreDNS `kubernetes` plugin with `multicluster` |

Per-cluster names do not go under `clusterset.local`: the Multi-Cluster Services (MCS) specification disallows names there that target one cluster's
backends, and CoreDNS's `multicluster` zones answer only `….svc.clusterset.local` *(source)*. The first version ships per-cluster names; the location-free
name follows, with failover.

## Trade-offs

### What the shape gives and costs

| Choice | Gives | Costs |
|---|---|---|
| L7 gateways, no overlay | any CNI, cloud and CIDR; one port; a small blast radius | no UDP, no pod IPs across clusters, nothing for gossip or replication that dials pods; two gateway hops |
| A central hub | one place for membership, exports and the CA | joins, changes and new certificates stop when the hub is down; the hub is a target worth attacking |
| One shared fleet CA | simple: one root to trust | a stolen root is the whole fleet. Rotation needs an overlap period with both roots; issuance must stop spoke A from getting spoke B's name |
| Traefik | already in k3s; Gateway API; client certificates in and out | no authorisation by certificate name in the open-source version ([below](#authorisation)) |
| NetworkPolicy isolation | the gateway cannot be bypassed | only where the CNI enforces it; a default-deny also cuts callers inside the cluster unless they are allowed |

### Decision 1: who presents the client certificate?

**Decided 2026-12-24: the local gateway (B).** Most applications speak plain HTTP and hold no certificate.

| Option | For | Against |
|---|---|---|
| A. The pod (cert-manager `csi-driver-spiffe`) | one hop fewer; the callee sees the workload's identity | every application must load, present and reload a certificate |
| **B. The local gateway**, as egress | no application change; the place for retries and failover | one more hop; pod to gateway is plain HTTP inside the cluster; the callee sees the calling *cluster* |
| C. A mesh sidecar or node proxy | workload identity without application changes | a mesh on every cluster |

Traefik can present a client certificate to a backend (`tls.backend.clientCertificateRef` with a `BackendTLSPolicy`) *(source)*. A workload that needs its
own identity at the callee may use A later.

### Decision 2: how do spokes learn their peers?

**Decided 2026-12-24: every cluster pulls (B).** The hub never writes to a cluster and holds no credential for one.

| Option | For | Against |
|---|---|---|
| A. Ask the hub per lookup, by DNS | an address change shows after one TTL | the hub is on the path of uncached lookups |
| **B. Pull a fleet file, over mTLS** | a hub outage freezes changes, not traffic | a spoke can be about a minute behind |
| C. The hub pushes | immediate | the hub holds a credential for every cluster: one break-in reaches them all |

### Decision 3: what is the glue?

**Decided 2026-12-24: Crossplane kinds (B).**

| Option | For | Against |
|---|---|---|
| A. A controller watching `ServiceExport` | the standard MCS experience | a long-running binary to write and maintain; no field for who may call |
| **B. Crossplane kinds and functions** | the loop, drift repair and packaging come with Crossplane; carries the allowed callers | Crossplane on every cluster |
| C. Argo CD or Flux in every cluster | mature pull | one more platform to require; still something must render the routes |

### Authorisation

A valid fleet certificate proves membership, not permission. Requiring one is standard Gateway API (`tls.frontend`), supported by Traefik *(source)*.
Checking *which* caller it names is not:

- Traefik's `passTLSClientCert` copies the certificate's names into a header; it decides nothing. Its OPA middleware is in the paid Traefik Hub *(source)*.
- So the check needs `ForwardAuth` to a small policy service. Candidates: OPA, or Kuadrant's Authorino. Neither integration is verified.
- Envoy Gateway's authorisation rules match IP, JWT, headers and location, with no certificate field *(source)*, so changing gateway does not remove the gap.
- Istio authorises by workload identity natively, at the price of a mesh.

### Spokes with no inbound address

A hub relay alone does not reach a spoke behind NAT: the hub cannot dial in either, so the spoke must hold an outbound tunnel open. Traefik does not provide
one. **Proposed: such a spoke only consumes in the first version;** if it must also serve, use Skupper for that link rather than build a tunnel.

## The ecosystem

| Project | What it is | For MilkyDNS |
|---|---|---|
| **MCS API** | the standard `ServiceExport` and `ServiceImport`; needs an implementation | **Use** as the contract for the location-free name |
| **CoreDNS** | DNS server | **Use.** `template`, `multicluster` and DNS over HTTPS with client certificates are built in *(source)* |
| **cert-manager** | certificates | **Use**, with `csi-driver-spiffe` for workloads that hold their own |
| **Gateway API, Traefik** | the edge | **Use.** Manifests stay standard, so the gateway can change |
| **k8gb** | DNS-based global balancing: round robin, weighted, failover, GeoIP | **Beside** it: users reaching the nearest cluster |
| **Kuadrant** | DNS, TLS, auth and rate-limit policies on Gateway API; for Istio and Envoy Gateway | **Learn from** its policy model. Not usable with Traefik as is; Authorino may be |
| **Submariner** | L3 tunnels between clusters, with MCS discovery; overlapping CIDRs need Globalnet | **Alternative** when pod-to-pod IP is really needed; against principle 1 |
| **Liqo** | peering that extends one cluster into another: network, workload and storage | **Alternative** for offloading pods, a different problem |
| **Cilium ClusterMesh** | pod network and services across clusters | **Alternative** when every cluster runs Cilium and CIDRs do not overlap |
| **Istio, Linkerd multicluster** | a mesh with workload identity across clusters | **Strongest alternative.** If all clusters accept a mesh, MilkyDNS adds little beyond export policy |
| **Open Cluster Management** | managing clusters from a hub: registration, placement, delivering work | **A different story**: it manages clusters, MilkyDNS connects their services. They can run side by side |
| **Skupper** | an application network at L7 that sites join by dialling out | **Closest neighbour**; the answer for spokes behind NAT |

**BGP, eBGP and OSPF** exchange IP routes, one layer below this design, and MilkyDNS never depends on them. They still matter in two places:

- **Underlay.** On bare metal, MetalLB or Cilium can announce a gateway's address with BGP. Over private interconnects the network team's BGP makes gateways
  reachable. With anycast, one hub address can be served from two sites.
- **Lessons.** Damp flapping before acting on it, and keep forwarding on the last known state when the control plane is gone. Path computation does not
  carry over: gateways connect directly, so there is no multi-hop path to compute.

## What MilkyDNS adds

If a week with the tools above covers these, MilkyDNS should not exist as more than documentation:

1. **One declaration per export**, saying who may call, checked against the owner label and enforced at the target gateway.
2. **Fleet membership**: joining a cluster is one resource that yields its zone, certificates and DNS hook.
3. **The same result on every distribution**, tested on each.

The kinds, `XFleet`, `XCluster` and `XServiceExport`, and every dependency are in [components.md](components.md).

**Boundaries.** PerAuth owns people's login, RBAC and policy; MilkyDNS owns names, the gateway's configuration and TLS passthrough to PerAuth's endpoints
(PerAuth's RFC-004). DARPlane uses the names and never routes. None depends on another.

## How it gets proven

During development: each phase of [RFC-001](rfc/001-first-version.md) ends with the proof of the part it builds, the riskiest first.

## Open questions

1. The caller check: OPA or Authorino behind `ForwardAuth`?
2. Certificate names: per cluster (`spiffe://<fleet>/cluster/<name>`) or down to namespace and ServiceAccount? Who may request which?
3. Rotating the fleet root without an outage.
4. Location-free names: is failover Traefik's (`TraefikService`) or DNS's? What counts as healthy?
5. DNS on Talos and kubeadm, which offer no separate hook.
6. Raw TCP by SNI passthrough: the gateway then cannot check the client certificate, so the service must.
7. The cluster's own identity (name, environment, role): a ConfigMap or an `EnvironmentConfig`? DARPlane needs the same answer.

## Kick-off, for a new session

Read this page, then [components.md](components.md), then [RFC-001](rfc/001-first-version.md): its first unchecked step is the next one.

Background: W'xOps Core's [multi-cluster direction](https://github.com/wxops-idp/wxops-core/blob/main/development-docs/core-ideas/multi-cluster.md), the
source of the per-cluster names, "manage clusters, never provision them" and "the spoke dials out".
