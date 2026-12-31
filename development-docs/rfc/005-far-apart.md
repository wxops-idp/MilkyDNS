# RFC-005: Clusters far apart, and services that know who calls

## Status

Draft — 2026-12-30 · no issue yet

## Summary

Phase 4 ran MilkyDNS between two real clusters, one behind NAT, about 170 ms apart. Names and calls held up well. Five things can be better: calls recover slowly after the link was
cut, and hang while it is; a service is not told which cluster calls; inside a cluster calls are plain HTTP; and one call asks DNS too often. No new kind, no new program.

## What we measured

| Question | Result |
|---|---|
| DNS, at 0 to 700 ms of lag, and with the link or the hub away | about 1 ms, always answered |
| A call | one round trip and 2 to 6 ms |
| The first call after 90 quiet seconds | three round trips |
| The link is cut without a sign | calls wait for more than 40 s; after it is back, 10 to 67 s until the first good one |
| DNS questions for one call | 8, of which 2 are useful |

## Design

In the order of what they bring.

### 1. Fail fast in a cut, and recover at once

Traefik keeps using an HTTP/2 connection that is dead, because with `BackendTLSPolicy` it never pings the other side, and the policy has no field for it. A `ServersTransport` has the
fields: `dialTimeout`, `readIdleTimeout`, `pingTimeout`. A standard `HTTPRoute` can use one, through a `TraefikService`:

`HTTPRoute peer-gpu → TraefikService peer-gpu → Service peer-gpu, with ServersTransport peer-gpu`

Tried on kind with 5 s for each, beside the route as it is now, with the link cut for 70 s:

| | Route as it is now | With the `ServersTransport` |
|---|---|---|
| a call during the cut | no answer within 30 s | 500 after 9 s, then 504 after 5 s |
| the first good call after the cut | 36 s | at once |

- It takes the place of the peer's `BackendTLSPolicy`: the `ServersTransport` checks the same name and CA, and shows the same certificate. `routes: IngressRoute` has one already, and only
  needs the times.
- Times must fit the distance: at 700 ms, connecting takes over 2 s. 5 s is the proposal for everybody, without a field, until somebody needs another value.
- Traefik must allow the reference, `crossProviderNamespaces`. The chart's default does. If it is refused, the route says so, and we fall back to what we have today.
- The way of an `XServiceExport` to its pods stays inside one cluster and does not need this.
- It is not the limit of 60 seconds on **sending** a call. That one is gone since v0.1.0, by `timeouts.request: 0s` on the routes; a call in a cut still hangs.

**Better for everybody:** Traefik could take these times for `BackendTLSPolicy` too. We propose it there, and drop our detour if it comes.

### 2. Tell the service which cluster called

The caller check knows the name, from the certificate. It sets one header on every call it lets in, and **always overwrites** what the caller sent:

`X-Milkydns-Cluster: a`

Central monitoring and Argo CD Agent both needed it. With a `Middleware` of one's own it works for one cluster only, and if it is forgotten, a forged header is believed: we tried it.

- It names the cluster, not the workload. A service that must know more asks for a login, as OpenBao does.
- **It can be trusted only if the gateway is the only way in.** A pod in the service's own cluster, or a public `Ingress`, can send the same header. So the docs say: use it with
  `isolation`, and on a Service without a public route.
- No field to switch it on: a header that is always overwritten is safer than one that sometimes is.

### 3. Encryption up to the service

Both Traefiks read every call, and inside each cluster it is plain HTTP. For secrets, some teams cannot accept that. The options, from small to large:

| Option | Closes | Costs |
|---|---|---|
| A. The owner's Traefik calls the pods with TLS, by a `BackendTLSPolicy` of the team | the way from the gateway to the service | a certificate for the service. May work today, not tried |
| B. The pod calls its own Traefik with TLS | the way from the pod to the gateway | a certificate for fleet names in every cluster, and every caller must trust its CA |
| C. Traefik passes TLS through, unread | everything | no caller check, no rate limit, and the gateway cannot see who calls: against [ADR-002](../adr/002-l7-only.md) and [ADR-004](../adr/004-caller-check.md) |

Proposal: try A, and document it if it works. B only when somebody asks. Not C.

### 4. Fewer DNS questions

Kubernetes first tries every name with fewer than five dots with its own endings. Ours have four, so a call costs 6 extra questions of
about a millisecond each: more noise than time.

- **Now:** the docs name `ndots: 2` for pods that call often.
- **To try:** a second, longer name, `vllm.ai-suite.svc.gpu.wxops.internal`. It has five dots, so it is asked for as it is. Our DNS and the peer routes answer it already; only the
  export's route would need the second name. Two names for one service is a price of its own.

### Not here

- A cluster that nothing can connect to. It can call others today; to share, it would need a tunnel, which [Skupper](https://skupper.io) does well.
- Sending a call to another cluster when one is away: [RFC-003](003-one-name-many-clusters.md).

## Rollout

- [x] The experiment for 1, on kind: the table above.
- [ ] 1 in `fn-cluster`, for both values of `routes`. Proof: an e2e test cuts the link; a call fails within 10 s, and works within 5 s after the link is back; a stream that is silent for
  10 minutes stays open.
- [ ] Ask Traefik about these times for `BackendTLSPolicy`.
- [ ] 2 in the caller check. Proof: the name arrives, and a forged one never does. Then the monitoring demo labels metrics with it, and an ADR records the header.
- [ ] 3 A by hand, in `poc/`. Then decide.
- [ ] 4 by hand: count the questions with the longer name. Then decide.

## Open questions

1. Are 5 s right for everybody, or does a fleet across continents need a field in the `XFleet`, beside `healthCheck.timeout`?
2. The header's name: our own, as above, or `X-Forwarded-Client-Cert`, which some programs know already but which carries much more?
3. Can a longer `idleConnTimeout` spare the first call after a pause its two extra round trips? The other Traefik closes quiet connections too.
4. ~~Does all of this wait until after v0.1.0?~~ Yes.
