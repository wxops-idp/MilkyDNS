# MilkyDNS — concept notes

Notes from a design discussion on 2026-12-07, to come back to after PerAuth's first release. Nothing here is built or decided; the next step is a
one-week spike of existing tools ([below](#spike-before-design-added-2026-12-09)), then a one-page problem statement for whatever it leaves open. A new
session starts at [Kick-off](#kick-off-for-a-new-session).

## The idea

Every cluster is a **planet**. A light agent on each planet watches its own inside — its services, their health, its load — and pushes that signal to
a **supervisor**. The supervisor keeps the map of all planets, finds the nearest healthy path to each service, and pushes each planet its own map.
Workloads find services with ordinary DNS, answered locally from that map, and connect directly over TLS to the chosen planet's gateway: one lookup, one
connection, few layers, little cost.

What makes it more than routing: **discovery is pushed and secured, not polled**, and **what a workload may discover and reach depends on its
identity**, declared in Git — the same model as PerAuth's personas.

## How it fits together

```
           Git: who may reach what (personas, like PerAuth)
                              │
                     ┌────────▼────────┐
                     │   Supervisor    │  graph of planets, weights = latency, load, health
                     │ (Dijkstra per   │  computes each planet's ordered, identity-filtered map
                     │   planet)       │
                     └──▲──────────┬───┘
     signed reports     │          │  pushed maps, one per planet
     over mTLS          │          │
             ┌──────────┴──────────▼──────────┐
 planet A    │  light agent: watches local    │
             │  services, health, RTT to the  │◄── CoreDNS (stock) forwards the zone
             │  other planets; answers DNS    │    milky.internal over gRPC + TLS
             │  from its last pushed map      │
             └────────────────────────────────┘
```

- **Agent (per planet)**: watches local Services and their readiness, measures round-trip time to the other planets' gateways, pushes signed reports;
  receives its map and answers DNS from memory.
- **Supervisor**: the graph and the routing. Weighted shortest path (Dijkstra — BFS counts hops, the weights are latency, load and health), filtered by
  what each identity may reach. It issues no workload identity and is never asked per query: if it is down, planets keep answering from their last map.
- **CoreDNS, unchanged**: the `grpc` plugin forwards `milky.internal` to the local agent; the `rewrite` plugin adds the asking pod's IP as an EDNS0
  option, so the agent can map pod IP → ServiceAccount → persona. Fallback for a first test: the supervisor writes records into a backend CoreDNS
  already reads (`etcd` or `file`).

```
milky.internal {
    rewrite edns0 local set 0xffee {client_ip}
    grpc . 127.0.0.1:9053 { tls ... }
}
```

- **Identity stays isolated per cluster**: each planet keeps its own trust domain (SPIFFE-style); planets trust each other by exchanging trust bundles,
  never by sharing a CA. **DNS decides where, the gateway decides whether**: hiding a name is not security, so the destination gateway checks the
  caller's mTLS identity against the same rules from Git.

## What W'xOps Core already decided

W'xOps Core (archived) designed the fleet's naming and connectivity and never built it:
[multi-cluster direction](https://github.com/wxops-idp/wxops-core/blob/main/development-docs/core-ideas/multi-cluster.md). MilkyDNS starts from its
decisions. It does not rediscover them.

| Core decided | What it means |
|---|---|
| **Manage clusters, never provision them**; Kubernetes only | k3s, Talos, RKE2, EKS, AKS, GKE join by registration. ECS, Nomad and VMs are external services reached by name, never managed |
| **The spoke dials out** | The hub holds no spoke kubeconfig and `:6443` is never public. The one inbound path on a spoke is its gateway |
| **The hub is never on the runtime path** | Spokes watch the hub and Git and keep the last-known peer list. A hub outage freezes changes, not traffic |
| **Names, not IPs, at L7** | `<svc>.<ns>.<cluster>.wxops.internal`. Each cluster is authoritative for its own zone and answers with its own gateway's address. No flat pod network, no CNI dependency, overlapping CIDRs are fine |
| **Its own resolver** | A small CoreDNS in `wxops-system`, the same on every cluster. The distribution's DNS gets exactly one stub-domain forward (per-distribution table in Core's page). A mistake can't break `cluster.local` |
| **Peers over DoT, list generated** | Resolvers forward to each other over DNS over TLS with client certificates. The peer list is rendered from the fleet's membership, never written by hand |
| **One mTLS gateway per cluster** | Accepts only the fleet CA's client certificates and routes by name or SNI. **Exporting a service is creating a route**, checked by policy against the owner label |
| **What crosses** | HTTP, gRPC and TLS-wrapped TCP. Anything that needs peer pod IPs (multicast, gossip, pod-IP replication) stays in one cluster |
| **Failure** | A peer down fails only its own zone; a hub down stops new logins and changes, not traffic. Failover is as fast as DNS caching allows: short TTLs |
| **North-south** | Users to the nearest healthy cluster is k8gb's job, not the mesh's |

**What MilkyDNS adds to that design:**
- **Location-transparent names:** the nearest healthy cluster answers, which was Core's open decision 3. Core started with explicit per-cluster names.
- **Pushed, health- and latency-weighted maps** instead of static zones.
- **Discovery filtered by the caller's identity.**

## The hard parts

1. **Flapping** — a planet on the edge of healthy drags traffic back and forth; damp changes before trusting them.
2. **Latency from where** — measure between planets, as each sees the others, not only to the supervisor.
3. **DNS caches** — a pushed change helps only if clients do not hold old answers: short TTLs, or push down to the resolver.
4. **A planet that lies** — signed reports over mTLS, and checks from outside, so one planet cannot pull all traffic to itself.
5. **The gateway hop** — never exposing Pod IPs across clusters is cleaner and safer but always adds one hop; reaching the exact node directly would mean
   routable Pod IPs. Decide which to give up, and measure the hop.

## Prior art to read first

It is link-state routing (OSPF, IS-IS) moved up to the naming layer. Check each reference's current state before relying on it.

- DNS Push Notifications (RFC 8765); SVCB and HTTPS records (RFC 9460); DNS over TLS and QUIC (RFC 7858, RFC 9250); DANE (RFC 6698).
- DNS-SD and mDNS (RFC 6763, RFC 6762), Discovery Proxy (RFC 8766), Service Registration Protocol (RFC 9665).
- Envoy's xDS (endpoint discovery, load reporting) and gRPC's ORCA — the closest existing protocol to this idea.
- k8gb (health-aware DNS on CoreDNS); Kubernetes Multi-Cluster Services API; Skupper and Linkerd multicluster.
- Identity and location split: HIP (RFC 7401), LISP (RFC 9300/9301), ILNP (RFC 6740). Names as the network: Named Data Networking (Jacobson et al.,
  *Networking Named Content*, CoNEXT 2009). Path-aware networking: SCION (IEEE S&P 2011). Identity over network location: BeyondCorp (2014),
  BeyondProd (2019), SPIFFE/SPIRE.

## Spike before design (added 2026-12-09)

Most of this already exists, mature:
- cross-cluster DNS discovery: the Multi-Cluster Services API (`clusterset.local`) through Submariner Lighthouse or Cilium ClusterMesh;
- health-aware answers: k8gb;
- direct mTLS between clusters: Istio east-west gateways, Linkerd multicluster, Skupper.

So before any design, spend **one week** on two k3s clusters with k8gb and the Multi-Cluster Services API, and write down exactly what is missing.

- **If only identity-filtered discovery is missing**, MilkyDNS becomes a thin policy layer on top of those tools, declared in Git like PerAuth, not a
  DNS, agent and gateway stack of its own.
- **Only a gap the spike proves** justifies the proof of concept below.

## Proof of concept, in order (only for what the spike leaves open)

1. Three kind clusters, the fallback backend, the supervisor running Dijkstra on measured round-trip times. Break one planet; measure how fast answers
   move.
2. Swap in the `grpc` plugin, with the agent answering from pushed maps.
3. Identity: pod IP → ServiceAccount, answers filtered per persona.
4. mTLS at the gateways, with federated trust domains.

To check first: the exact shape of CoreDNS's gRPC DNS service, and whether `rewrite edns0` offers `{client_ip}` in the CoreDNS version used.

## Open questions

### Left open by Core

1. **The fleet CA:** OpenBao PKI or cert-manager with a shared CA? Certificates per cluster or per ServiceAccount? Per ServiceAccount points at
   SPIFFE/SPIRE: one identity format for workloads, agents and export rules.
2. **The gateway:** Traefik (already common, can require client certificates) or Envoy Gateway (authorisation per calling identity)?
3. **Location-transparent names:** CoreDNS ≥ 1.12.2 serves Multi-Cluster Services `clusterset.local` names, but something must create the
   `ServiceImport`s. Could MilkyDNS be that something, instead of a resolver of its own?
4. **The membership record:** what a cluster joining the fleet declares (gateway address, DNS endpoint), and what the join kit contains.
5. **The cluster's identity:** its environment, name and role, read by everything else. A ConfigMap or a Crossplane `EnvironmentConfig`?
   DARPlane needs the same answer.
6. **The underlay:** public addresses with allow-lists, or a private interconnect. The design should work over either.
7. **The egress path:** most workloads speak plain HTTP. Which local hop originates the mTLS, and how does a pod reach it without code changes? Does
   the callee see the calling cluster or the calling workload?

### MilkyDNS's own

8. **Supervisor or none:** does a central supervisor compute the maps, or does each planet compute its own from shared link state, as OSPF does? A
   supervisor is simpler; no supervisor has no single brain.
9. **Identity per query:** mapping pod IP to ServiceAccount fails for hostNetwork pods and behind NAT. Is per-workload filtering in DNS worth it, or
   is per-cluster enough, with the gateway checking the workload?
10. **Names only, or the gateway too?** Owning the gateway makes MilkyDNS a mesh. Owning only names and export policy keeps it small.
11. **Independence:** like DARPlane, no dependency on PerAuth. Who may discover what is declared in MilkyDNS's own resources, sharing only the
    `wxops.cloud` group and the owner label. Confirm.
12. **The line with DARPlane:** a sandbox placed on another cluster (DARPlane's question 10) needs names and reachability across clusters. MilkyDNS
    provides them; DARPlane never routes.

## Kick-off, for a new session

1. Read this page and Core's multi-cluster page linked above.
2. Run the spike above, and write down exactly what is missing.
3. Write a one-page problem statement for that gap only, answering the open questions it touches.
4. Write the first ADRs: the scope (names only, or the gateway too), and the identity model. Then RFC-001 for the proof of concept.

## Guardrails for the project

Do not build a new DNS server or a new wire protocol: compose CoreDNS plugins and existing standards, and add only what nobody packages — identity-aware
discovery, declared in Git. Start after PerAuth has its first release and a first user.
