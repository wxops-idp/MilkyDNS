# ADR-003: Traefik first, for its middleware; Envoy Gateway next, once the concept is proven

## Status

Accepted — 2026-12-25

## Context

Every call between clusters passes through two gateways, so the gateway decides what MilkyDNS can offer. Envoy Gateway has health-based failover built in.
Traefik ships with k3s, and its middleware lets a platform team add behaviour to a service without changing the application.

## Decision

- Traefik is the first gateway, and the only one supported in v0.1.0.
- Other gateways follow once v0.1.0 works, so that users keep the infrastructure they have. **Envoy Gateway is the first of them** (decided 2026-12-30);
  kgateway, also built on Envoy, can follow. After that, demand decides.
- **The contract between clusters is only mTLS and `Host`.** The caller presents a certificate naming its cluster; the owner checks it. Neither side knows
  which gateway the other runs, so two clusters of one fleet may use different ones.
- The kinds stay neutral: no field names Traefik. What is specific to a gateway lives in one place in the functions, chosen by the `GatewayClass`.
- Routes stay standard: `Gateway`, `HTTPRoute`, `BackendTLSPolicy`. A gateway's own objects, such as Traefik's
  `Middleware`, are attached with `ExtensionRef`.
- **Gateway API is the default; Traefik's `IngressRoute` is the other choice,** for a cluster without Gateway API. It does not carry over to another gateway.
  A standard `Ingress` is not an option: its wildcard covers one part of a name, and `<service>.<namespace>` is two ([tested](../../poc/way-out/README.md)).
- **A cluster that shares services needs Gateway API.** Its team routes must use the TLS settings of the fleet's gateway, in another namespace, and Traefik forbids
  an `IngressRoute` that unless `allowCrossNamespace` opens it for every team in the cluster. Calling others works either way.
- **MilkyDNS uses ports 80 and 443 of the Service Traefik already has,** and changes neither: 80 for this cluster's pods, 443 for other clusters. The ports behind
  them are looked up, not configured.
- A team may attach its own middleware to a service it exports. The caller check always runs first, and cannot be removed or reordered.
- Only middleware of open-source Traefik is relied on. OPA, WAF, JWT and OIDC are among those reserved for Traefik Hub.

## Consequences

- Rate limits, retries, header changes, circuit breakers and external authorisation come without new code; a Traefik plugin can cover what is missing.
- **A gateway is supported when it passes the same end-to-end tests**, the security invariants of [RFC-001](../rfc/001-first-version.md) included. Most of
  the work for each one is its own way to do the caller check.
- **Whoever reaches port 80 can call other clusters as this cluster,** by sending a fleet name as `Host`. MilkyDNS does not own how Traefik is exposed: the guide
  warns to keep port 80 closed to people who are not trusted.
- A team's middleware does not move with it: the exports stay the same, the middleware is rewritten for the new gateway.
- **The caller check is ours to assemble.** Traefik requires a client certificate but does not decide by the name in it: a plugin does ([ADR-004](004-caller-check.md)).
- **No failover between clusters by health, for now.** From Traefik's documentation: on Kubernetes, active health checks cover only `ExternalName` Services
  through its own CRDs, and failover by health needs file configuration. v0.1.0 does not need it, since each name means one cluster.

## The way to a second gateway

Checked on 2026-12-30, in the [conformance reports](https://github.com/kubernetes-sigs/gateway-api/tree/main/conformance/reports) and the projects' source. Only Traefik has been tested by us.

| Gateway | Client certificate asked for ([GEP-91](https://gateway-api.sigs.k8s.io/geps/gep-91/)) | Own certificate shown ([GEP-3155](https://gateway-api.sigs.k8s.io/geps/gep-3155/)) | A way to do the caller check |
|---|---|---|---|
| Traefik 3.7.10 | no | no | our plugin |
| Traefik 3.8.0 | yes | yes | our plugin |
| Envoy Gateway 1.9.0 | yes | yes | `SecurityPolicy`: a rule on the `x-forwarded-client-cert` header that Envoy writes itself, or CEL |
| kgateway 2.5.1 | yes | yes | `TrafficPolicy`: `rbac`, in CEL |
| Istio 1.32.1 | yes | no, only with its own `DestinationRule` | `AuthorizationPolicy` |

So v3.8 is the oldest Traefik that can share services, and Traefik is no longer the only choice. Envoy Gateway is first because it belongs to the Envoy project itself and needs no code
of ours in the proxy.

Three things tie MilkyDNS to Traefik, and are the work for each new gateway:

1. **The caller check** ([ADR-004](004-caller-check.md)). With a header, the proof must show that a forged one is thrown away.
2. **Finding the gateway.** `gatewayServiceRef` names one Service that is already there. Envoy Gateway normally makes a proxy and a Service of its own for each `Gateway`.
3. **`routes: IngressRoute`,** which stays Traefik's.

**The first proof is a mixed fleet:** one cluster with Traefik, one with Envoy Gateway, calling each other. It tests the contract above, and nobody has to change a whole fleet at once.
It gets an RFC of its own, and v0.1.0 does not wait for it.

[Traefik Hub Multi-Cluster](https://doc.traefik.io/traefik-hub/api-gateway/expose/multi-cluster) is not a way for us: it needs a licence in every cluster, and a parent stands in the path
of each call.

Look again when the mixed fleet has been tried, or when names that span clusters are designed.
