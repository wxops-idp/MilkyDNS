---
title: The caller check
parent: Getting started
nav_order: 5
description: "Why mutual TLS alone is not enough, what MilkyDNS's gateway plugin does, and what any gateway must do."
---

# The caller check
{: .no_toc }

Mutual TLS proves **which** cluster is calling. A small plugin in the gateway decides whether that cluster **may** call this service.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

> [!NOTE]
>
> Traefik is the only supported gateway today; Envoy and others are planned. To install the plugin, see
> [Getting started](getting-started.md#add-the-caller-check-to-traefik).

## Why a plugin

Every cluster of the fleet has a certificate signed by the same fleet CA. So mutual TLS alone lets **every** member into **every** shared service:

| Question | Answered by |
|----------|-------------|
| Is this really cluster `gpu`? | mutual TLS, in the caller's gateway |
| Is the caller a member of the fleet, and which one? | mutual TLS, in the owner's gateway |
| May cluster `a` call *this* service? | **the caller check** |

Gateway API has a standard way to ask for a client certificate, but none to decide by the name in it. Each gateway needs its own answer. For Traefik it is a plugin.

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

We finish and prove everything with Traefik first. **Envoy comes after that, and others follow,** so that you can keep the gateway you already have. There is no date yet.

What stays the same then: your `XFleet`, `XCluster` and `XServiceExport`, the certificates, and the names. Only the check itself is written again for each gateway, and a gateway
counts as supported when it passes the same end-to-end tests as Traefik. The reasons are in
[ADR-003]({{ site.repo_url }}/blob/main/development-docs/adr/003-traefik-gateway.md).

Do you need a certain one? [Tell us which]({{ site.repo_url }}/issues/new/choose).

## Next steps

- [Add it to Traefik](getting-started.md#add-the-caller-check-to-traefik)
- [Certificates](certificates.md): what is in one, and how a call is checked
- [Share a service](guides/share-a-service.md)
