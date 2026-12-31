# ADR-004: The caller check is a small Traefik plugin that reads the verified certificate

## Status

Accepted — 2026-12-25

## Context

A valid fleet certificate proves which cluster is calling, not that it may call this service. Traefik verifies the certificate but does not decide by the
name in it. The other policies act elsewhere: admission sees YAML, and a NetworkPolicy sees only the gateway's pod.

## Decision

Three layers:

| Layer | When | Tool |
|---|---|---|
| Admission | an object is written | ValidatingAdmissionPolicy, one per cluster |
| Network | a connection opens | NetworkPolicy, only if the export asks for it |
| **Caller check** | every request | **a Traefik plugin** |

The other two layers are generated from each `XServiceExport`. The admission policy guards what they rely on: only Crossplane may change the objects MilkyDNS
generates, or attach a route to the fleet's gateway. Without it, a team could publish a service there with no caller check.

**It also refuses a route that takes a name of the fleet:** a host under a member, `*.<cluster>.<zone>`, or the hub's `fleet.<zone>`, in an `Ingress`, an
`IngressRoute` or a route or gateway of Gateway API. Traefik prefers the more exact name, so without this rule, on two real clusters:

- in the caller's cluster, a plain `Ingress` answered the calls of other namespaces to that name, and saw their `Authorization` header;
- in the owner's cluster, it never reached the service, but the fleet's callers got 421.

This rule holds for administrators too, because tools that deploy for the teams, such as Argo CD, often are one. Only what carries MilkyDNS's own label passes for them.

**It concerns nothing else in the cluster.** Every other name passes, even others of the same zone, and what the policy cannot read passes too: a tool that can block
other teams' routes is not adopted.

The admission policy asks Kubernetes RBAC who may pass: whoever may `manage` `fleetgateways.wxops.cloud`, a permission that `deploy/crossplane.yaml` gives to Crossplane
and that stands for no real resource. So it does not depend on the name of a ServiceAccount, and cluster administrators pass, as everywhere. Kubernetes' garbage
collector and namespace controller pass too. The fleet's gateway takes routes of other namespaces only once the policy is bound.

The plugin reads the certificate Traefik verified in the TLS handshake, never a header. It lets the request through only when the certificate carries exactly
one name, `spiffe://<trust domain>/cluster/<name>`, and that cluster is allowed. An empty list allows nobody. The list holds the `allowedClusters` that are still members of the fleet
([ADR-007](007-joining-and-certificates.md)).

It is the one exception to "MilkyDNS ships no proxy code" ([ADR-002](002-l7-only.md)): about 60 lines, with no dependency.

### Requirement

**Every cluster that exports a service must load the plugin into its Traefik.** Clusters that only call others need nothing.

- The platform team does it once: `deploy/traefik/callercheck.yaml` is added to Traefik's Helm values, and Traefik restarts. The file is generated from
  `components/callercheck`. MilkyDNS documents it and never does it silently.
- No export is ready until the plugin has refused a call that it must refuse: the function calls every export with this cluster's own certificate, which is never on the
  list. The refusal carries a header, `X-Milkydns-Refused`, so it is not mistaken for one of the application.
- After that, a change to `allowedClusters` needs no restart.

### Why it has no framework

This is Traefik's plugin framework: a plain Go package with `CreateConfig`, `New` and `ServeHTTP`, and a `.traefik.yml`, run by the Yaegi interpreter inside
Traefik. Its official example uses the standard library only, as ours does. A WASM plugin cannot do this job: its interface gives no access to the client
certificate.

## Consequences

Proven in [`poc/caller-check`](../../poc/caller-check/README.md):

- Refused: a cluster not on the list, no certificate, a certificate from another CA, a forged certificate header.
- Taking a cluster off the list was effective in under 0.1 s, on a connection already open. The check costs about 0.04 ms per request.
- It fails closed: a missing middleware gives 404, and with `abortOnPluginFailure` Traefik does not start on a broken plugin.

It also works on a standard `Ingress`, and beside other sites:

- An `Ingress` takes the plugin and the client certificate check through Traefik's annotations and a `TLSOption`.
- SNI names the gateway in our design, so one more `Ingress` must claim the gateway's own name with the same `TLSOption`. Without it Traefik answers 421.
- An ordinary public `Ingress` on the same Traefik still needs no certificate, and its name cannot be used to reach an exported service (421).

To live with:

- **Installing it changes Traefik's own configuration and restarts it.** On k3s that is a `HelmChartConfig`; not tested yet.
- Traefik calls plugins experimental, and presents local ones as a way to test, so each Traefik upgrade must pass this proof first.
- With Gateway API, Traefik asks for the client certificate on a listener only once it has a route. `XCluster` always gives it one, which leads nowhere.
- Traefik reports a route as resolved even when its middleware is missing: the call above finds that too.
- Whoever can edit the `Middleware` can change who gets in: the admission policy protects every generated route, `Middleware` and trust setting (`tests/guard_test.go`).
- The policy reads names. A route that matches every host, with a high priority, can still take the fleet's calls, as it can take those of every site on a shared
  Traefik. So can a clever pattern in an `IngressRoute`, and a route that was there before the policy.
- Another gateway needs its own check, held to the same tests ([ADR-003](003-traefik-gateway.md#the-way-to-a-second-gateway)).

## Why `BackendTLSPolicy` is not enough

It is the caller's half. `XCluster` writes one for each peer: accept only `gw.<cluster>.<zone>`, signed by the fleet CA. It says nothing about who may call, so the owner needs a check of its
own, which `XServiceExport` writes. Both are needed: without the first, a wrong address gets the request; without the second, every member gets every service.

From the owner's gateway to the pods it is plain HTTP. A team may be able to add TLS there with a `BackendTLSPolicy` on its own Service: not tested.

## Open: a standard

Gateway API's [GEP-3779](https://gateway-api.sigs.k8s.io/geps/gep-3779/) proposes an `AuthorizationPolicy` that allows a list of SPIFFE identities, which is our rule. It cannot take the
plugin's place today: it is made for meshes, works on connections and not on requests, leaves traffic through gateways out, and is not released yet. Our certificates already
carry SPIFFE names, so nothing would have to be issued again.

Look at it again when it covers a `Gateway` or an `HTTPRoute`.

## Open: a more mature option

The plugin stays while the rule is "is this cluster on the list?". The answer to look at depends on what outgrows it:

| Option | Gives | Costs | Look at it when |
|---|---|---|---|
| Our plugin on Yaegi v2 | Traefik's newer interpreter, opt-in since v3.8 | one line in the manifest | now: the proof passes on it too |
| Our plugin in Traefik's catalog | versions and a hash to check, no source in values | a public repository of its own | users ask for an easier install |
| [`kyverno-authz`](https://github.com/kyverno/kyverno-authz) | the policy language PerAuth's users may know | a pod on every request; early (v0.4) | rules need paths, methods or time, and it is stable |
| [OPA](https://www.openpolicyagent.org) | the most proven engine | a pod on every request; Rego; an adapter may be needed | the same, and it is already in use |
| [Authorino](https://github.com/Kuadrant/authorino) | tokens and API keys as well as certificates | a pod on every request; its own operator and kinds | callers need a second identity, such as a user's token |

The last three sit behind Traefik's `ForwardAuth`. They would learn the caller's name from a header that Traefik writes, so the proof above must pass for
each, forged header included. None has been tested. `XServiceExport` does not change with any of them.
