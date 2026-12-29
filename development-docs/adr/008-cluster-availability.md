# ADR-008: Every cluster checks that it can reach its peers securely, and shows the result

## Status

Accepted — 2026-12-26

## Context

When a call fails, its owner must know whether the peer is off, a certificate is wrong, or the service itself is broken. Traefik cannot check a peer's health
on standard routes ([ADR-003](003-traefik-gateway.md)).

## Decision

**The `XCluster` function calls every peer's gateway** each time it runs, about every minute: all at once, over the same mTLS and trust as real calls, with
the timeout set in the `XFleet` (2 seconds by default). It asks for the gateway's own name, `gw.<cluster>.<zone>`, which serves nothing.

**Any HTTP answer means available, a 404 included.** To answer at all, the peer had to be reachable, prove its name, and accept this cluster's certificate.
Nothing has to be installed in the peer for this.

| State | Means |
|---|---|
| `Available` | the secure connection works |
| `Unavailable` | it does not; the reason says why: no connection, the peer's certificate, or ours refused |
| `NoGateway` | it only calls others: nothing to check |

- One failure is not enough: a peer becomes `Unavailable` after two in a row, and is back after one success. After a failure it looks every 15 seconds.
- **It is shown, and does not change routes.** Each name lives in one cluster, so there is nowhere else to send the call.
- The hub sees the whole fleet the same way, with an `XCluster` of its own.

Not chosen: a status page in every cluster that also counts ready exports (one more server to run in each), a probe such as Blackbox exporter (one more
component), and a check by the hub alone (it does not tell whether *this* cluster can reach that peer).

## Consequences

- `kubectl get xcluster` answers "who can I reach, from here", also while the hub is down.
- It says nothing about the services behind the gateway: a peer can be `Available` and its export broken. `XServiceExport` shows that, in its own cluster.
- It is up to about two minutes late. A call to a dead peer fails with a 502 from the local gateway until the peer is back.
- The function makes one short call per peer. For tens of clusters that is small; hundreds would need another design.

To prove in RFC-001 phase 1: a peer switched off, one with a wrong certificate, one that refuses ours, and one that is back.
