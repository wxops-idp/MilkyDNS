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
| `XServiceExport` | Namespaced | its own spec; the cluster's name, zone and the fleet's members, from `XCluster`'s status | in its namespace: the `HTTPRoute`, the caller check, and a NetworkPolicy if asked |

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

**Phase 2 — `XServiceExport`** ([step by step](#phase-2-step-by-step)), done 2026-12-27

- [x] 2.1 Ground — the caller check installs with one more Helm values file, on both clusters.
- [x] 2.2 The guard — nobody but Crossplane can attach a route to the fleet's gateway, or change what MilkyDNS generated; it concerns nothing else in the cluster, and
  Kubernetes still cleans up.
- [x] 2.3 `XServiceExport` — an export says why it is not ready, and is ready only once the caller check has refused a call that it must refuse.
- [x] 2.4 The end-to-end path — a pod in `a` calls a service in `gpu` by name, and the other way round; cluster `b`, not allowed, is refused, and so is one that left the
  fleet although an export still lists it.
- [x] 2.5 Middleware — a rate limit attached by the team applies, and is never reached by a refused caller.
- [x] 2.6 Isolation — with it, only the gateway and the callers named reach the pods; without it, nothing changes for local callers.
- [x] 2.7 Guides — sharing a service, by following them.

**Phase 3 — the life of a certificate** ([step by step](#phase-3-step-by-step)), done 2026-12-27

- [x] Leaving — a removed cluster is refused before its certificate expires (phase 2).
- [x] 3.1 The path — cert-manager in `gpu` gets its certificate from OpenBao on the hub, through MilkyDNS; OpenBao refuses every other name and login.
- [x] 3.2 The status — says early when somebody has to act, and never during a healthy renewal.
- [x] 3.3 By hand — joined with `openssl` only; renewed with no failed call; expired and back; a stolen key refused under a new name.
- [x] 3.4 Moving — one cluster at a time, to OpenBao and back, with no failed call; joining and leaving when managed.
- [x] 3.5 Broken automation — OpenBao cut off, or restarted with nothing left: a certificate signed by hand takes over, and the automation takes it back.
- [x] 3.6 The fleet CA — renewed with the same key, and replaced with a new one; each step has a check before the next.
- [x] 3.7 Guides — moving, and going back, by following them.

**Phase 4 — v0.1.0**

- [x] Two real k3s clusters over the internet, one behind NAT: joined by following the guides, then measured. What can be better is [RFC-005](005-far-apart.md). A managed distribution
  waits until after v0.1.0.
- [x] A few lines on Skupper, the Multi-Cluster Services API and Submariner's Lighthouse: what we learned, and when to choose them. No contest.
- [x] Four demos, each a guide:
  - Argo CD Agent: it works, with a header that MilkyDNS does not set yet (RFC-005);
  - a web server in one cluster, called from another;
  - central monitoring: a collector in a spoke pushes metrics to the hub;
  - secrets: External Secrets in a spoke reads from OpenBao on the hub, which exports it like any other service; a `ClusterExternalSecret` brings one secret to several
    namespaces. It uses the OpenBao of phase 3, with a login and a role of its own.
- [x] A getting-started guide: two clusters connected by following it, nothing else.
- [x] The home page shows the architecture as one picture, between what you get and where to start.
- [x] The home page and the README show a recorded demo, made by [`assets/demo`](../../assets/demo/README.md).
- [x] Dependencies: one Dependabot pull request a month. The versions it does not see are [listed](../../CONTRIBUTING.md#versions-that-dependabot-does-not-see).
- [x] The full end-to-end tests, before v0.1.0-rc.2.
- [ ] Both real clusters upgraded to v0.1.0-rc.2 while calls run, and a guide for it. There, calls that take longer than a minute to send; then the full tests once more,
  because the images moved into the API after the last run. Then v0.1.0.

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
of its own. What it exports is in `hack/e2e/exports.yaml`. GitHub runs a smaller
set on one cluster, which shows that each kind does its job; two clusters are for a developer's machine, when a feature or the core changes ([hack/e2e](../../hack/e2e/README.md)).

**The biggest risk is 1.3.** If a function cannot make that call reliably, clusters need another way to pull: `provider-kubernetes`, or a controller. Both
change ADR-006, so nothing is built on top of 1.3 before it is proven.

### Phase 2, step by step

One commit per step, in this order.

| Step | Builds | Settles |
|---|---|---|
| 2.1 | `components/callercheck`, and `deploy/traefik/callercheck.yaml` generated from it | how the plugin reaches a Traefik that runs already |
| 2.2 | In `fn-cluster`: the admission policy; only then does the gateway accept routes of other namespaces | does asking RBAC "may you?" work, and do Kubernetes' own controllers pass? |
| 2.3 | `XServiceExport` and `fn-export`: the route, the caller check, the call that must be refused | can a green status prove the protection? |
| 2.4 | Both clusters share and call, with exports made by the kind instead of by hand | |
| 2.5 | `extensionRefs` | |
| 2.6 | `isolation` | |
| 2.7 | Guides, examples, reference | |

**The third caller** needs no third cluster: a member is whoever has its certificate, so the tests call with the one of `b`.

### Phase 3, step by step

Moving a cluster to OpenBao is what we recommend, and never enforce. So it must be safe, and it must be possible to switch it off.

| Step | Settles |
|---|---|
| 3.1 | can a certificate be renewed over the very connection it protects? Yes. cert-manager 1.22 and OpenBao 2.7: login, trial, three renewals in a row and the way back, with 670 of 670 calls answered |
| 3.2 | when to warn: cert-manager renews when a third of the life is left, so later than that |
| 3.4 | what triggers the move, since cert-manager adopts a valid certificate and leaves it alone |
| 3.5 | what a cluster needs when OpenBao has lost everything: nothing. OpenBao gets another CA under the same fleet CA |
| 3.6 | does a renewal with the same key really need no order? None, and no call fails. A replacement needs all three steps in order |

### The secrets demo

`ExternalSecret → External Secrets → local gateway → hub gateway → OpenBao`

- The hub needs an `XCluster`, since it exports. OpenBao is here as a service to share, not as part of MilkyDNS.
- `allowedClusters` only opens the network path. OpenBao still authenticates the caller, with the ServiceAccount's token and the cluster's public keys, so
  the hub never calls the spoke; its policy limits each cluster to its own secrets.
- **Proof:** the Secret appears in the spoke; an unlisted cluster is refused by the gateway; a listed cluster is refused another cluster's secret by OpenBao;
  with the hub off, the Secret already synced stays.

## Open questions

1. Secrets cross in clear between a pod and its own gateway (ADR-002). For the demo that is acceptable, and its guide says so; the rest is in [RFC-005](005-far-apart.md).
2. DNS on Talos and kubeadm, where the only hook is the `coredns` ConfigMap: a manual step, in [the guide](../../docs/docs/guides/forward-dns.md). Talos takes it out again at every
   upgrade of Kubernetes.
