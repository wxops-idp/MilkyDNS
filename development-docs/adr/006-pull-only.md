# ADR-006: Every cluster pulls the member list from the hub; the hub never writes to a cluster

## Status

Accepted — 2026-12-25

## Context

Clusters must learn who is in the fleet and at which address. A hub that pushes needs a credential for every cluster, so one break-in reaches them all. One
that is asked for each request, or each DNS lookup, takes the fleet down with it.

## Decision

- The hub publishes one read-only file over mTLS: the zone, the trust domain, and each member's name and gateway address.
- The `XCluster` function in each cluster fetches it whenever Crossplane reconciles, about every minute, and renders the routes locally.
- The hub holds no credential for any cluster, and its Kubernetes API is not exposed for this.
- **No answer is not an empty list.** If the hub is unreachable or the file is invalid, the function fails and the existing routes stay.
- The file only adds ways out. Who may come in is written in the owning cluster, in `XServiceExport`.

Not chosen: Argo CD or Flux in every cluster (one more platform to require), `provider-kubernetes` (needs the hub's Kubernetes API), clusters telling each
other (a cluster would have to believe one about another), and a controller of our own.

## Consequences

- With the hub down, calls between clusters go on. Joins, address changes and certificate renewals wait.
- A change takes about a minute to reach every cluster, a removal included.
- Whoever controls the hub can redirect a name to another address, but not impersonate its gateway without a certificate from the fleet CA. The hub also holds
  that CA, so it must be guarded as the most sensitive cluster.
- The function makes a network call: short timeout, and a fake hub in its tests.

To prove in RFC-001 phase 1: routes survive a hub outage, and a restart of the gateway and of Crossplane during it.
