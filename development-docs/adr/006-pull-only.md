# ADR-006: Every cluster pulls the member list from the hub; the hub never writes to a cluster

## Status

Accepted — 2026-12-25

## Context

Clusters must learn who is in the fleet and at which address. A hub that pushes needs a credential for every cluster, so one break-in reaches them all. One
that is asked for each request, or each DNS lookup, takes the fleet down with it.

## Decision

- The hub publishes one read-only file over mTLS: the zone, the trust domain, and each member's name and gateway address.
- The `XCluster` function in each cluster fetches it whenever Crossplane reconciles, about every minute (it asks for
  that itself: Crossplane does not poll by default), and renders the routes locally.
- The hub holds no credential for any cluster, and its Kubernetes API is not exposed for this.
- **No answer is not an empty list.** If the hub is unreachable or the file is invalid, the function goes on with the last list it accepted, kept in
  the `XCluster`'s status, and says so there.
- The file adds ways out, and can close a way in, never open one: who may come in is written in the owning cluster, in `XServiceExport`, and a cluster that is
  no longer a member is refused ([ADR-007](007-joining-and-certificates.md)).

Not chosen: Argo CD or Flux in every cluster (one more platform to require), `provider-kubernetes` (needs the hub's Kubernetes API), clusters telling each
other (a cluster would have to believe one about another), and a controller of our own.

## Consequences

- With the hub down, calls between clusters go on. Joins and address changes wait.
- A change takes about a minute to reach every cluster, a removal included.
- Whoever controls the hub can redirect a name to another address, but not impersonate its gateway without a certificate from the fleet CA. That CA
  can stay offline ([ADR-007](007-joining-and-certificates.md)); if it lives on the hub, the hub is the most sensitive cluster.
- The function makes a network call: short timeout, and a fake hub in its tests.

Proven in `tests/huboff_test.go`: with the hub off, calls, routes and the checks of peers go on, through a restart of the gateway and of Crossplane.
