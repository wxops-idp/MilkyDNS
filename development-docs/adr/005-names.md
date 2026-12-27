# ADR-005: A service is called `<service>.<namespace>.<cluster>.<zone>`, and every name leads to the local gateway

## Status

Accepted — 2026-12-25

## Context

A caller needs one readable name per service, with no address in it. The Kubernetes multi-cluster standard reserves `clusterset.local` for services that
span clusters, and disallows names there that target one cluster.

## Decision

- The name is `<service>.<namespace>.<cluster>.<zone>`, for example `vllm.ai-suite.gpu.wxops.internal`. It always means that one cluster.
- `<service>` is the name of the `XServiceExport`, usually the same as the Service's. It is unique in its namespace, so two exports never claim one name, and the
  Service behind it can change without the callers noticing.
- The zone is set in the `XFleet`; `wxops.internal` is the default. `.internal` is reserved for private use, so it never meets a public name.
- A cluster has one name everywhere: in DNS, in its certificate, in `XFleet`, `XCluster` and `allowedClusters`. It is a lowercase DNS label and never reused
  for another cluster while old certificates are valid. `fleet` is taken: `fleet.<zone>` is the hub.
- In every cluster, our own CoreDNS answers any name of the zone with the local gateway. The gateway decides what exists, not DNS.
- The cluster's own DNS gets one stub domain, through the distribution's hook where there is one.
- `<service>.<namespace>.svc.clusterset.local` is kept for services that span clusters, later ([RFC-003](../rfc/003-one-name-many-clusters.md)).

## Consequences

- DNS does not change when a service is exported or a cluster joins: nothing to synchronise, no cache to wait for.
- A wrong name resolves, then gets a 404 from the gateway.
- Moving a service to another cluster changes its name.
- Inside its own cluster, a service keeps its usual Kubernetes name; the fleet name is not served there in v0.1.0.
- **One call makes 8 lookups instead of 2** ([measured](../../poc/way-out/README.md)): the names have four dots and pods default to `ndots:5`. They are
  answered inside the cluster, so this is the default we accept. Busy callers can set `ndots: 2` in their pod's `dnsConfig`; the guide says so.
