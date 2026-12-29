# RFC-002: Log in once, reach every cluster: MilkyDNS with PerAuth

## Status

Draft — 2026-12-26 · starts after RFC-001 is implemented · no issue yet

## Summary

PerAuth logs people in through one hub and lets them reach any cluster. It needs names that resolve, and a way to its login endpoints. This RFC decides what
MilkyDNS gives it. The other side is PerAuth's RFC-004, *One SCM organisation, many clusters*.

## What PerAuth expects today

| Endpoint | Where | Needs |
|---|---|---|
| `supervisor.<hub zone>`, `dex.<hub zone>` | the hub | reachable by people's browsers, and by every cluster |
| `hub-cp.<cluster>.<zone>` | each cluster | reachable by people's `kubectl`; TLS must end at Pinniped, never at a gateway |

## Why v0.1.0 does not cover it

- **People are not fleet members.** MilkyDNS lets in clusters that hold a fleet certificate; a laptop has none, and does not use a cluster's DNS.
- **TLS ends at the gateway** in MilkyDNS ([ADR-002](../adr/002-l7-only.md)). PerAuth needs it passed through, so the caller check cannot run there.

## Design

To write once RFC-001 is proven. Fixed already:

- Neither project depends on the other: PerAuth works on ordinary DNS, MilkyDNS without PerAuth.
- Both use the same cluster name ([ADR-005](../adr/005-names.md)).

## Rollout

- [ ] PerAuth's fleet end-to-end test passes on ordinary DNS.
- [ ] The same test passes with MilkyDNS installed beside it, sharing Traefik.
- [ ] The open questions are answered, and this design is written.

## Open questions

1. Is passing TLS through to PerAuth's endpoints MilkyDNS's job, or only a documented Traefik route beside it?
2. Who answers these names for people outside the clusters: public DNS, or k8gb?
3. Do the clusters' own calls to the Supervisor go through MilkyDNS, or the same public way as people's?
4. PerAuth's RFC-004 says that MilkyDNS owns this passthrough: change it there once question 1 is answered.
