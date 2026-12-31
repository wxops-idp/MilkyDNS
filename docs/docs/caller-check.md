---
title: The caller check
parent: Getting started
nav_order: 5
description: "Why mutual TLS alone is not enough, what MilkyDNS's gateway plugin does, how other projects answer the same question, and what any gateway must do."
---

# The caller check
{: .no_toc }

Mutual TLS proves **which** cluster is calling. A small plugin in the gateway decides whether that cluster **may** call this service.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

> [!NOTE]
>
> v0.1.0 supports one gateway, Traefik. [Envoy Gateway is next](#other-gateways-later). To install the plugin, see
> [Getting started](getting-started.md#add-the-caller-check-to-traefik).

## Why a plugin

Every cluster of the fleet has a certificate signed by the same fleet CA. So mutual TLS alone lets **every** member into **every** shared service:

| Question | Answered by |
|----------|-------------|
| Is this really cluster `gpu`? | mutual TLS, in the caller's gateway |
| Is the caller a member of the fleet, and which one? | mutual TLS, in the owner's gateway |
| May cluster `a` call *this* service? | **the caller check** |

Gateway API has a standard way to ask for a client certificate, but none for a gateway to decide by the name in it. Each gateway needs its own answer. For Traefik it is a plugin.

## Two checks, one on each side

A call is safe only if **both** sides check. Each side has its own object, and MilkyDNS writes both:

| | In the caller's cluster | In the owner's cluster |
|---|---|---|
| The question | is this really cluster `gpu`? | is this a member, and may it call *this* service? |
| You write | [`XCluster`](reference/xcluster.md), once per cluster | [`XServiceExport`](reference/xserviceexport.md), once per service |
| MilkyDNS writes | a `BackendTLSPolicy` for each other cluster | an `HTTPRoute`, with the caller check as its first filter |
| It says | accept only `gw.gpu.wxops.internal`, signed by the fleet CA | let in only the clusters of `allowedClusters` |

```mermaid
flowchart LR
    subgraph A["Cluster a: XCluster"]
        P["Pod"] -->|"HTTP"| TA["Gateway<br/>BackendTLSPolicy:<br/>is this gpu?"]
    end
    subgraph G["Cluster gpu: XServiceExport"]
        TG["Gateway<br/>caller check:<br/>may a call this?"] -->|"HTTP"| S["Service"]
    end
    TA ==>|"mutual TLS"| TG
```

- **`BackendTLSPolicy` is the caller's half only.** It checks the certificate of the other side. The caller's own certificate is set on its `Gateway`, in `tls.backend.clientCertificateRef`.
- **So it cannot replace the caller check.** It protects the caller from a wrong server. It does not protect the service from a wrong caller.
- **Mutual TLS ends at the owner's gateway.** From there to the pods it is plain HTTP inside that cluster. [`isolation`](reference/xserviceexport.md) can close the pods to everybody
  else.

> [!NOTE]
>
> `BackendTLSPolicy` is a standard object, so a team could write one for its own Service, to have TLS up to the pods too. We have not tested that with an `XServiceExport` yet.

## What it does

```mermaid
flowchart LR
    C["Cluster a"] ==>|"mutual TLS"| V["Gateway: signed by<br/>the fleet CA?"]
    V -->|"verified certificate"| N["Caller check:<br/>which name is in it?"]
    N --> L{"on this<br/>service's list?"}
    L -->|"yes"| S["Service"]
    L -->|"no"| R["403"]
```

1. It takes the certificate that the gateway **verified** in the TLS handshake, never a header: anybody can write a header.
2. The certificate must have exactly one URI name, `spiffe://<trust domain>/cluster/<name>`.
3. `<name>` must be on the service's list: its `allowedClusters` that are still in the fleet. An empty list lets nobody in.
4. Otherwise it answers 403, with the header `X-Milkydns-Refused: caller-check`. MilkyDNS looks for that header when it tests a service, so that a 403 of the application is not
   mistaken for it.

For each [`XServiceExport`](reference/xserviceexport.md), MilkyDNS writes the list into a `Middleware`. You never write one:

```yaml
apiVersion: traefik.io/v1alpha1
kind: Middleware
spec:
  plugin:
    callercheck:
      trustDomain: wxops.internal
      allowedClusters:
        - a
```

The whole plugin is [one Go file]({{ site.repo_url }}/blob/main/components/callercheck/callercheck.go) of about 60 lines, with no dependency.

## How others answer the same question

"Which clusters may call this service?" is not a new question, and we are not the only ones who work on it. Each of these is worth reading:

| Project | Its answer | Compared with ours |
|---------|------------|--------------------|
| [Gateway API, GEP-3779](https://gateway-api.sigs.k8s.io/geps/gep-3779/) | a proposed `AuthorizationPolicy`: a list of allowed identities, SPIFFE names among them | the same idea. For now it is made for a service mesh and for whole connections, and leaves traffic through gateways out |
| [Istio](https://istio.io/latest/docs/reference/config/security/authorization-policy/) | its own `AuthorizationPolicy`: `principals`, read from the caller's certificate | finer: it names a workload, we name a cluster. It is a mesh, and it also [connects clusters](https://istio.io/latest/docs/ambient/install/multicluster/) |
| [Envoy Gateway](https://gateway.envoyproxy.io/docs/concepts/gateway_api_extensions/security-policy/) | `SecurityPolicy`, with authorization rules built in | no plugin needed: a rule can decide by a header that Envoy itself writes from the verified certificate |
| [kgateway](https://kgateway.dev/docs/envoy/latest/reference/api/) | authorization rules in its `TrafficPolicy`, written in CEL | also built in, and also on Envoy |
| [Traefik Hub Multi-Cluster](https://doc.traefik.io/traefik-hub/api-gateway/expose/multi-cluster) | a parent gateway sends traffic to its children, which offer services with an [`Uplink`](https://doc.traefik.io/traefik-hub/api-gateway/reference/routing/kubernetes/http/ref-uplink) | another shape: one entrance for many clusters, where we let every cluster call the others. It is part of a commercial product, in early access |

We learn from all of them, and none of them has endorsed MilkyDNS. If one fits you better, use it. If GEP-3779 grows to cover gateways, we would like to use it in place of our plugin.

This is what their documentation and source said in December 2026. Tell us if something has changed.

## What any gateway must do

Between two clusters there is only mutual TLS and the `Host` header. Neither side sees which gateway the other one runs.

**To call** other clusters, a gateway must:

| It must | Because |
|---------|---------|
| connect to the peer's address and ask for `gw.<cluster>.<zone>` | that is the name in the peer's certificate |
| accept only that name, signed by the fleet CA | a wrong address must not get the request |
| present this cluster's certificate | the peer decides by it |
| leave the `Host` header as it is | it names the service |

**To share** services, a gateway must:

| It must | Because |
|---------|---------|
| ask for a client certificate and verify it with the fleet CA | nobody else gets a connection |
| do the caller check above for each service, before any other rule | a refused caller must not use up a rate limit |
| let nobody in when the check is missing or broken | no gateway is better than an open one |
| take a changed list without a restart, on open connections too | taking a cluster off must work at once |

## Other gateways, later

**v0.1.0 comes with Traefik only,** proven from end to end. **[Envoy Gateway](https://gateway.envoyproxy.io) comes next, and others follow,** so that you can keep the gateway you already
have. There is no date yet.

The certificates on both sides are standard Gateway API, and several gateways can do them now:

| Gateway | Asks callers for a certificate ([GEP-91](https://gateway-api.sigs.k8s.io/geps/gep-91/)) | Shows its own ([GEP-3155](https://gateway-api.sigs.k8s.io/geps/gep-3155/)) | With MilkyDNS |
|---------|---|---|---|
| Traefik 3.8 | yes | yes | **supported** |
| Envoy Gateway 1.9 | yes | yes | next |
| kgateway 2.5 | yes | yes | later |
| Istio 1.32 | yes | not with Gateway API; it has its own way | not planned |

From the [conformance reports](https://github.com/kubernetes-sigs/gateway-api/tree/main/conformance/reports) that each project gives to Gateway API. We have tested only Traefik.

| Stays the same with another gateway | Must be made for each gateway |
|---|---|
| `XFleet`, `XCluster` and `XServiceExport` | the caller check |
| the certificates and the names | how MilkyDNS finds the gateway's address and ports |
| the routes and `BackendTLSPolicy` | your own `Middleware`s in `extensionRefs` |

**You will not have to change every cluster at once.** Between two clusters there is only mutual TLS and the `Host` header, so one fleet is meant to work with a different gateway in each
cluster. A gateway counts as supported when it passes the same end-to-end tests as Traefik. The reasons are in
[ADR-003]({{ site.repo_url }}/blob/main/development-docs/adr/003-traefik-gateway.md).

Do you need a certain one? [Tell us which]({{ site.repo_url }}/issues/new/choose).

## Next steps

- [Add it to Traefik](getting-started.md#add-the-caller-check-to-traefik)
- [Certificates](certificates.md): what is in one, and how a call is checked
- [Share a service](guides/share-a-service.md)
