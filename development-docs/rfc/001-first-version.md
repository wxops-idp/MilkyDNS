# RFC-001: Call a service in another cluster by name

## Status

Draft — 2026-12-24 · no issue yet

## Summary

The first version: `XFleet`, `XCluster` and `XServiceExport`, enough for a pod in one cluster to call an exported service in another over mTLS, by name,
with only the allowed clusters let in. The why is in [concept.md](../concept.md); the fields and dependencies are in [components.md](../components.md).

## Design

**Three kinds, one Go function each**

| Kind | Scope | Reads | Creates |
|---|---|---|---|
| `XFleet` | Cluster | its own spec | the fleet file, a small static file server, its mTLS route |
| `XCluster` | Cluster | its own spec; the fleet file, from the hub | the cert-manager `Certificate`; the `Gateway`; CoreDNS; per peer, a route, its backend and TLS policy |
| `XServiceExport` | Namespaced | its own spec; the cluster's name and zone, from `XCluster` | in its namespace: the `HTTPRoute`, the caller check, the NetworkPolicy |

**How `XCluster` reconciles**

1. Without a client certificate: report `Joined=False` with the reason, and create nothing that needs the fleet.
2. With one: fetch the fleet file over mTLS, with a short timeout. Crossplane passes the certificate to the function from a Secret.
3. Refuse a file that does not list this cluster, or that gives this cluster's name to another gateway.
4. Render the peers. Crossplane runs the function again about every minute.

**When something is wrong**

| Situation | Behaviour |
|---|---|
| the hub is unreachable, or its file is invalid | the function fails the run; every existing route stays |
| this cluster is no longer listed | peer routes are removed, `Joined=False` |
| a peer is down | its health check fails; only names in that cluster fail |
| `allowedClusters` is empty | nobody is let in |
| the certificate has expired | `Joined=False`; the administrator joins the cluster again |

**Security invariants**, each one a test name:

- the hub never writes to a cluster
- fleet data never opens a service to a caller
- the outbound listener is not reachable from outside the cluster
- a valid fleet certificate that is not allowed is refused
- a certificate header sent by the caller is ignored
- a cluster cannot obtain a certificate for another cluster's name

**Out of scope:** location-free names (`clusterset.local`) and failover between clusters, latency ranking, raw TCP, clusters behind NAT that must export,
identity per workload, configuring OpenBao from Crossplane.

## Rollout

The riskiest questions come first in each phase. A phase that misses its proof stops the work and changes the design, not the proof.

**Phase 0 — decisions**

- [ ] ADRs: L7 and glue only; names; pull-only sync; joining and certificates.
- [ ] ADR: the caller check, chosen by a working example — a caller that is not allowed is refused by Traefik with the chosen policy service.

**Phase 1 — `XFleet` and `XCluster`, certificates by hand**

- [ ] `XFleet` serves its file — a client without a fleet certificate is refused.
- [ ] `XCluster` joins — a pod's plain HTTP call reaches the peer's gateway over mTLS, the service's name still in Host.
- [ ] Hub off — existing routes work, and keep working after the gateway and Crossplane restart.

**Phase 2 — `XServiceExport`**

- [ ] The end-to-end path — a pod in `a` calls a service in `b` by name; cluster `c`, not allowed, is refused.
- [ ] Isolation — inside the owning cluster, the pod is reachable only through the gateway and from local callers explicitly allowed.

**Phase 3 — renewal**

- [ ] cert-manager renews through OpenBao, logging in with the current certificate — several renewals in a row with a certificate that lasts minutes.
- [ ] Leaving — a removed cluster is refused by its peers before its certificate expires.

**Phase 4 — v0.1.0**

- [ ] The same end-to-end test on k3s and on one managed distribution.
- [ ] The same example written with Skupper and with Linkerd, compared in the docs: when to choose which.
- [ ] A getting-started guide: two clusters connected by following it, nothing else.

Each kind ships with its example, end-to-end test and reference page, as [AGENTS.md](../../AGENTS.md) asks.

## Open questions

1. The caller check: OPA, Authorino, or another gateway? Blocks phase 2.
2. The end-to-end tests need three clusters; `make e2e` has one today. Several local clusters on one runner, or one cluster playing several roles?
3. What serves the fleet file: a stock static server, or something the hub already runs?
4. DNS on Talos and kubeadm, where the only hook is the `coredns` ConfigMap: document a manual step for v0.1.0?
