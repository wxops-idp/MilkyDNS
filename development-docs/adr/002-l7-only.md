# ADR-002: Connect clusters at L7 only, HTTP and gRPC first, by configuring existing projects

## Status

Accepted — 2026-12-25

## Context

Workloads need services that run in other clusters: a web API, central monitoring, a shared secret store. Joining the clusters' networks (VPN, BGP, one
CNI) needs address planning and makes everything reachable at once. These services all speak HTTP or gRPC, where the request itself names the service.

## Decision

- Clusters exchange HTTP/1.1, HTTP/2 and gRPC, over mTLS on `:443`, between their gateways. Nothing else crosses in v0.1.0.
- The `Host` header names the service; SNI names the target gateway.
- MilkyDNS configures existing projects through Crossplane functions. It ships no DNS server, proxy, CA, agent or controller of its own;
  the one piece of code in the request path is the caller check ([ADR-004](004-caller-check.md)).
- What it generates are standard objects, which keep working if MilkyDNS is removed.

One exception, for the fleet itself: the hub's gateway passes TLS through to OpenBao for certificate renewal, because OpenBao must see the client
certificate.

## Consequences

- Any CNI and any distribution, and overlapping CIDRs do not matter. The gateways must still be able to reach each other.
- PostgreSQL, Redis, UDP and anything that needs pod IPs do not cross. Raw TCP has no `Host`, so it would need its own names, certificates and caller check.
- Both gateways see requests in clear, and so does the network between a pod and its own gateway. A service that cannot accept this must encrypt its payload.
- An external project that covers one of our kinds replaces it.

Look again when a real user needs a database across clusters, or when Gateway API's TCP and TLS routes make it cheap.
