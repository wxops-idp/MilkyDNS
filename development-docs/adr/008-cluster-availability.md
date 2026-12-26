# ADR-008: Every cluster checks its peers' gateways and shows which are available

## Status

Accepted — 2026-12-26

## Context

When a call fails, its owner must know whether the peer is off, its certificate is wrong, or the service itself is broken. Routing between several clusters
will later need the same answer. Traefik cannot check a peer's health on standard routes ([ADR-003](003-traefik-gateway.md)).

## Decision

**Each cluster with a gateway answers one address**, `https://gw.<cluster>.<zone>/status`, to fleet members only: its name, the fleet revision it applied, and
how many of its exports are ready and not ready. It names no service.

**The `XCluster` function asks every peer** each time it runs, about every minute: all at once, over the same mTLS and trust as real calls, with the timeout
set in the `XFleet` (2 seconds by default). It writes the answer in its status:

| State | Means |
|---|---|
| `Available` | it answered, and its exports are ready |
| `Degraded` | it answered, and some exports are not ready |
| `Unavailable` | no answer, or its certificate was refused: the reason says which |
| `NoGateway` | it only calls others: nothing to check |

- One failure is not enough: a peer becomes `Unavailable` after two in a row, and is back after one success.
- **It is shown, and does not change routes in v0.1.0.** Each name lives in one cluster, so there is nowhere else to send the call. Removing the route would
  only make the outage last until the next run.
- The hub sees the whole fleet the same way, with an `XCluster` of its own. It is not a special observer.

Not chosen: a probe such as Blackbox exporter (one more component, and its result would not be in the kind), and a check run by the hub alone (it does not
tell whether *this* cluster can reach that peer).

## Consequences

- `kubectl get xcluster` answers "who is up, seen from here", also while the hub is down.
- It is up to about two minutes late. A call to a dead peer still fails, with a 502 from the local gateway, until the peer is back.
- It is what choosing between clusters will need later; that also needs an answer within seconds, which this loop does not give.
- The function makes one short call per peer. For tens of clusters that is small; hundreds would need another design.
- Every member learns how many services a cluster exports, but not which.

To prove in RFC-001 phase 1: a peer switched off, one with a wrong certificate, and one that is back.
