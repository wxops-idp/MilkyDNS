# RFC-003: One name for a service that runs in several clusters

## Status

Draft — 2026-12-27 · not in v0.1.0; only the experiment may come sooner · no issue yet

## Summary

Today `vllm.ai-suite.gpu-1.wxops.internal` always means the service in `gpu-1`. This RFC adds a name for a service that runs in several clusters, so that callers think of
the application and not of the cluster. Calls are spread round-robin first. The names of today do not change.

## Design

A sketch. Nothing here is decided before the experiment.

### Option A, preferred: pools

The platform team groups clusters of one type. The pool takes the cluster's place in the name: `vllm.ai-suite.gpu-pool.wxops.internal`.

```mermaid
flowchart LR
    P["Pod in a"] -->|"vllm.ai-suite.gpu-pool.wxops.internal"| T["Traefik a"]
    T ==>|"mTLS"| G1["Gateway gpu-1"] --> S1["vllm"]
    T ==>|"mTLS"| G2["Gateway gpu-2"] --> S2["vllm"]
```

A field of the `XFleet` may be enough, with no new kind:

```yaml
clusters:
  - name: gpu-1
    pools:
      - gpu-pool
  - name: gpu-2
    pools:
      - gpu-pool
```

- **The first rule: a pool is a group of clusters that share the same services.** So nothing has to be discovered.
- The name has the same shape and the same zone, so DNS does not change. A pool and a cluster can never have the same name.
- Each caller's Traefik gets one route per pool, with one backend per cluster and equal weights.
- MilkyDNS only leads to applications. Putting one into every cluster of a pool is the job of Argo CD, Flux or Crossplane.

### Option B: the caller lists the clusters

An `XServiceImport` names one service and its clusters. It suits a service that runs in only some of them. It costs more: one resource per service and caller, and a second
DNS zone, `clusterset.local` ([ADR-005](../adr/005-names.md)).

### What a pool needs before it is built

**1. To be secured.** Whoever edits the `XFleet` could put a cluster into a pool, and it would receive calls meant for the others. Today the hub cannot do that: a cluster has
to prove the name that is called. To keep it so, the pool's name could be in the certificate too, as `gw.<pool>.<zone>`, and the caller would ask for that name. Then only
the fleet CA can put a cluster into a pool. The price: a new certificate when a cluster changes pools.

**2. To be probed.** A cluster that does not answer must leave the rotation, and come back. Two levels:

| Level | Today | Missing |
|---|---|---|
| the gateway answers | `XCluster` knows, after up to more than a minute ([ADR-008](../adr/008-cluster-availability.md)) | taking it out of the pool, and faster |
| the service behind it answers | only its own `XServiceExport` knows | telling the callers |

**3. A declared permission, on both sides:**

| Who | Declares |
|---|---|
| the platform team | which clusters are in a pool |
| the team that owns the service | that its export answers for the pool, and who may call it. An export never joins a pool by itself |

Every cluster still decides with its own list. If the lists of a pool differ, a caller is let in or refused by chance: that has to be prevented, or shown.

**What it does not do:** choose the nearest cluster, keep a user on one cluster, or replicate data. It is for services whose copies all give the same answer.

## Rollout

- [ ] The experiment, in `poc/`, by hand and without a new kind. A pool of two clusters, one name, 1000 calls:
  - are they spread evenly, over HTTP and gRPC?
  - one cluster is switched off meanwhile: how many calls fail, and for how long? With Traefik's `Retry`, how many?
  - the service is broken, or missing, in one cluster: the same questions
  - the two clusters allow different callers: what does a caller see?
  - a cluster without the pool's name in its certificate is put into the pool: is it left out?
- [ ] Decide from the results between A and B, and how a pool is secured, probed and permitted: one ADR.
- [ ] Build it, with examples, end-to-end tests and guides.

## Open questions

1. Is round-robin what people want, or "my own cluster first, another only if it fails"? The second needs a better answer on health.
2. Is a pool a field of the `XFleet`, or a kind of its own?
3. May a pool be a *caller* too, as in "everything in `edge-pool` may call this"?
4. If the caller's own cluster is in the pool, does the call go through its gateway and caller check, or straight to the Service?
