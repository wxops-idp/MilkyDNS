# RFC-001: Call a service in another cluster by name

## Status

Accepted — 2026-12-26 · no issue yet

## Summary

The first version: `XFleet`, `XCluster` and `XServiceExport`, enough for a pod in one cluster to call an exported service in another over mTLS, by name,
with only the allowed clusters let in. The why is in [concept.md](../concept.md); the fields and dependencies are in [components.md](../components.md).

## Design

**Three kinds, one Go function each**

| Kind | Scope | Reads | Creates |
|---|---|---|---|
| `XFleet` | Cluster | its own spec | the fleet file, a small static file server, its mTLS route |
| `XCluster` | Cluster | its own spec; its certificate and the fleet CA, from the cluster; the fleet file, from the hub | the `Gateway`; CoreDNS; per peer, a route, its backend and TLS policy; the admission policy |
| `XServiceExport` | Namespaced | its own spec; the cluster's name, zone and the fleet's members, from `XCluster`'s status | in its namespace: the `HTTPRoute`, the caller check, the NetworkPolicy |

**How `XCluster` reconciles**

1. Without a client certificate: report `Joined=False` with the reason, and create nothing that needs the fleet.
2. With one: fetch the fleet file over mTLS, with a short timeout. Crossplane passes the certificate to the function from a Secret.
3. Refuse a file that is malformed, or that lists a name twice. A valid file without this cluster means that it has left the fleet.
4. Render the peers, and keep the list in its status.
5. Call every peer's gateway, all at once, and write down who is available ([ADR-008](../adr/008-cluster-availability.md)).

Crossplane runs the function again about every minute.

**Fixed for v0.1.0**

- **Gateway API or Traefik's `IngressRoute`,** chosen per cluster ([ADR-003](../adr/003-traefik-gateway.md)). Two clusters of one fleet may differ.
- **Namespace:** everything MilkyDNS creates for itself, its certificate and the fleet CA live in `milkydns-system`. The install manifest creates it, since the
  certificate must be there before the `XCluster`.
- **The hub's address** is `fleet.<zone>`, whichever cluster is the hub. `fleet` is therefore refused as a cluster name.
- **A gateway's address is an IP**, v4 or v6. A load balancer that only has a hostname, as on AWS, is not supported yet: it needs a fixed IP in front.
- **Ports 80 and 443 of Traefik's own Service**, named in `gatewayServiceRef`. There is no port field.
- **A public `Gateway` on the same 443 conflicts.** From Traefik's documentation, all `Gateway`s on one port must ask for client certificates in the same way, or the
  newer ones are refused. A public `Ingress` does not ([tested](../../poc/caller-check/README.md)). Such a cluster gives Traefik a
  second Service, with its own 443, and names that one.

**When something is wrong**

| Situation | Behaviour |
|---|---|
| the hub is unreachable, or its file is invalid | the last accepted list is used, so every route stays; `HubReachable=False` |
| this cluster is no longer listed | peer routes are removed, `Joined=False` |
| a peer is down | its state becomes `Unavailable`, with the reason; calls to it get a gateway error; only names in that cluster fail |
| `allowedClusters` is empty, or the member list was never pulled | nobody is let in |
| a caller is in `allowedClusters` but no longer in the `XFleet` | it is refused, before its certificate expires |
| the certificate has expired | `Joined=False`; the administrator joins the cluster again |

**Security invariants**, each one a test name:

- the hub never writes to a cluster
- fleet data never opens a service to a caller; it can only close one
- a valid fleet certificate that is not allowed is refused
- a certificate header sent by the caller is ignored
- only Crossplane can attach a route to the fleet's gateway, or change what MilkyDNS generated

**Out of scope:** gateways other than Traefik, location-free names (`clusterset.local`) and failover between clusters, latency ranking, raw TCP, clusters behind NAT that must export, identity per workload, installing cert-manager or OpenBao (recommended, ADR-007), PerAuth's login endpoints ([RFC-002](002-perauth.md)).

## Rollout

The riskiest questions come first in each phase. A phase that misses its proof stops the work and changes the design, not the proof.

**Phase 0 — decisions**

- [x] [ADR-002](../adr/002-l7-only.md): L7 only, HTTP and gRPC first, glue only.
- [x] [ADR-003](../adr/003-traefik-gateway.md): Traefik first; other gateways after v0.1.0.
- [x] [ADR-005](../adr/005-names.md): names. [ADR-006](../adr/006-pull-only.md): pull-only sync. [ADR-007](../adr/007-joining-and-certificates.md): joining
  and certificates.
- [x] [ADR-004](../adr/004-caller-check.md): the caller check is a Traefik plugin — a caller that is not allowed is refused ([proof](../../poc/caller-check/README.md)).
- [x] The way out — a pod's plain HTTP and gRPC calls reach a peer over mTLS, on two clusters ([proof](../../poc/way-out/README.md)).

**Phase 1 — `XFleet` and `XCluster`, certificates by hand** ([step by step](#phase-1-step-by-step)), done 2026-12-26

- [x] 1.1 Ground — `make run` gives a control plane with Traefik and a throwaway fleet CA.
- [x] 1.2 `XFleet` serves its file — a client without a fleet certificate is refused.
- [x] 1.3 `XCluster` joins — it shows the members it pulled, and says why when it cannot: no certificate, no hub, not listed.
- [x] 1.4 The way out — a pod's plain HTTP and gRPC calls reach the peer's gateway over mTLS by name, the service's name still in Host; with Gateway API,
  and the same with `IngressRoute`.
- [x] 1.5 Availability — a peer switched off, one with a wrong certificate, one that refuses ours and one that is back each show the right state and reason.
- [x] 1.6 Hub off — existing routes work, peers are still checked, and routes keep working after the gateway and Crossplane restart.
- [x] 1.7 Shared Traefik — a public site beside MilkyDNS keeps working, and the one case that conflicts, a public `Gateway` on the same 443, is reported.
- [x] 1.8 A real spoke — a cluster that is not the hub joins from its own side, both reach each other, and it finds out by itself when it is taken off the
  list.

**Phase 2 — `XServiceExport`**

- [ ] The end-to-end path — a pod in `a` calls a service in `b` by name; cluster `c`, not allowed, is refused; with Gateway API, and the same with `IngressRoute`.
- [ ] Middleware — a rate limit attached by the team applies, and never runs before the caller check.
- [ ] Admission — a team's own `HTTPRoute` on the fleet's gateway is refused, and so is a change to a generated object.
- [ ] Isolation — inside the owning cluster, the pod is reachable only through the gateway and from local callers explicitly allowed.

**Phase 3 — the life of a certificate**

- [ ] Joining — two clusters joined by following the guide, with `openssl` only.
- [ ] Renewing — a certificate signed again and replaced in the Secret is used without a restart; `XCluster` warns before the old one expires.
- [ ] Leaving — a removed cluster is refused by its peers before its certificate expires.
- [ ] Recommended automation — a guide with cert-manager and OpenBao, under the fleet CA: several renewals in a row with a certificate that lasts minutes.
- [ ] Backup — OpenBao switched off, a certificate signed by hand takes over, and the automation takes it back when it returns.

**Phase 4 — v0.1.0**

- [ ] The same end-to-end test on k3s and on one managed distribution.
- [ ] The same example written with Skupper and with Linkerd, compared in the docs: when to choose which.
- [ ] Three demos, each a guide:
  - a web server in one cluster, called from another;
  - central monitoring: a collector in a spoke pushes metrics to the hub;
  - secrets: External Secrets in a spoke reads from OpenBao on the hub, which exports it like any other service.
- [ ] A getting-started guide: two clusters connected by following it, nothing else.

Each kind ships with its example, end-to-end test and reference page, as [AGENTS.md](../../AGENTS.md) asks.

### Phase 1, step by step

One pull request per step, in this order: each needs the one before, except 1.7. A kind arrives complete: definition, function, unit tests, example, end-to-end
test and reference page.

| Step | Builds | Settles |
|---|---|---|
| 1.1 | `deploy/`: the `milkydns-system` namespace, and [the role](../../deploy/crossplane.yaml) the functions need, aggregated into Crossplane's. A make target for Traefik and test certificates, from `poc/` | what the functions need, and no more |
| 1.2 | `XFleet` and `fn-fleet`: checks the members, writes the file, runs the file server, opens its route | which static server |
| 1.3 | `XCluster` and `fn-cluster`, membership only: reads the certificate, pulls the file, writes its status. No route yet | can a function call out with a certificate that Crossplane hands it, and start without one? |
| 1.4 | In `fn-cluster`: the `Gateway`, our CoreDNS, and four objects per peer, as in [`poc/way-out`](../../poc/way-out/README.md) | the stub domain in the cluster's DNS, by hand and documented |
| 1.5 | In `fn-cluster`: the call to every peer | telling "refused our certificate" from "not there" |
| 1.6 | Tests, and what they uncover | does the last accepted list survive in the status? |
| 1.7 | A clear message on conflict, and the guide | Traefik's rule for several `Gateway`s on one port |

**The test set-up.** The control plane of `make run` is the hub and cluster `a` at once. The spoke `gpu` is a second control plane, with MilkyDNS and an `XCluster`
of its own. Only what it exports is made by hand, in `hack/e2e/exports.yaml`: phase 2 replaces that file with `XServiceExport`.

**The biggest risk is 1.3.** If a function cannot make that call reliably, clusters need another way to pull: `provider-kubernetes`, or a controller. Both
change ADR-006, so nothing is built on top of 1.3 before it is proven.

### The secrets demo

`ExternalSecret → External Secrets → local gateway → hub gateway → OpenBao`

- The hub needs an `XCluster`, since it exports. OpenBao is here as a service to share, not as part of MilkyDNS.
- `allowedClusters` only opens the network path. OpenBao still authenticates the caller, with the ServiceAccount's token and the cluster's public keys, so
  the hub never calls the spoke; its policy limits each cluster to its own secrets.
- **Proof:** the Secret appears in the spoke; an unlisted cluster is refused by the gateway; a listed cluster is refused another cluster's secret by OpenBao;
  with the hub off, the Secret already synced stays.

## Open questions

1. The caller check needs a plugin in Traefik's install configuration: which install steps to document, k3s's bundled Traefik first? Blocks phase 2. More
   mature options are in [ADR-004](../adr/004-caller-check.md).
2. Phase 1 tests on two local clusters. Phase 2 needs a third caller that is not allowed: a third cluster, or only its certificate, as in `poc/`?
3. Secrets cross in clear between a pod and its own gateway (ADR-002). Is that acceptable for the secrets demo, or does the local gateway need a TLS
   listener for pods?
4. DNS on Talos and kubeadm, where the only hook is the `coredns` ConfigMap: document a manual step for v0.1.0?
