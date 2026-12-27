---
title: Architecture
description: "What runs in the hub and in every cluster, what each kind creates, who connects to whom, and what happens when a part stops."
parent: Getting started
nav_order: 3
---

# Architecture
{: .no_toc }

For whoever installs and runs MilkyDNS: what runs where, who connects to whom, and what happens when a part stops.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## The whole picture

```mermaid
flowchart TB
    subgraph HUB["Hub: one of your clusters"]
        XF["XFleet"] --> FS["Fleet server: the member list"]
    end
    subgraph A["Cluster a, calls"]
        CA["Crossplane, XCluster"]
        POD["Pod"] -->|"names"| DA["MilkyDNS's CoreDNS"]
        POD -->|"port 80"| TA["Traefik"]
    end
    subgraph G["Cluster gpu, shares"]
        CG["Crossplane, XCluster, XServiceExport"]
        TG["Traefik, caller check"] --> S["Service"]
    end
    CA -.->|"pulls the list"| FS
    CG -.->|"pulls the list"| FS
    TA ==>|"port 443, mutual TLS"| TG
```

There are two paths, and they are independent:

- **Requests** (thick) go from Traefik to Traefik. Neither the hub nor Crossplane is on the way.
- **Configuration** (dotted) is pulled by every cluster from the hub, about once a minute. The hub never writes to a cluster, and holds no credential for one.

## What it is built on

| Part | Its job | Where |
|------|---------|-------|
| [Crossplane](https://www.crossplane.io) | turns the three kinds into objects, and keeps them that way | every cluster; you install it |
| [Traefik](https://traefik.io) | the door of each cluster, out and in | every cluster; you install it |
| [CoreDNS](https://coredns.io) | answers the fleet's names with the cluster's own Traefik | every cluster; MilkyDNS runs a small one of its own |
| MilkyDNS's functions | the logic behind the three kinds | in Crossplane |
| The caller check | a Traefik plugin: may this cluster call this service? | in Traefik, where services are shared |
| The fleet server | serves one file, the member list | the hub |

Only the last three are code of MilkyDNS. No new proxy, agent or controller runs beside your workloads.

## What each kind creates

| Kind | Creates | Namespace |
|------|---------|-----------|
| [`XFleet`](reference/xfleet.md) | the member list, two copies of the server for it, its route, and a NetworkPolicy that lets only Traefik in | `milkydns-system`, on the hub |
| [`XCluster`](reference/xcluster.md) | the gateway, two copies of CoreDNS, the admission policy, and for every other cluster its address, how to trust it and one route | `milkydns-system` |
| [`XServiceExport`](reference/xserviceexport.md) | a route and its caller check; a NetworkPolicy if you ask for isolation | the team's own |

Everything is an ordinary Kubernetes, Gateway API or Traefik object, which you can read with `kubectl`. [Labels, annotations and names](reference/labels.md) lists them.
Without Gateway API, a cluster that only calls others can use Traefik's `IngressRoute` instead.

## Who connects to whom

Open these, and nothing else, between clusters:

| From | To | Port | For |
|------|----|------|-----|
| every cluster | the hub's Traefik | 443 | the member list |
| a cluster that calls | Traefik of each cluster that shares | 443 | requests, and the check that it can be reached |

Both come from two places: the nodes that run **Traefik**, and those that run **Crossplane**, whose functions pull the list and check the peers. If you restrict what leaves
your cluster, allow both.

Inside a cluster:

| From | To | Port |
|------|----|------|
| pods | the cluster's Traefik | 80 |
| the cluster's DNS | MilkyDNS's CoreDNS | 53 |

> [!WARNING]
>
> Traefik adds the cluster's certificate to what arrives on port 80. Keep that port closed to people you do not trust:
> [Join a cluster](guides/join-a-cluster.md#keep-port-80-to-yourselves).

## How it keeps up

Crossplane runs each function about once a minute, and every 15 seconds while something is wrong.

```mermaid
sequenceDiagram
    participant H as Hub
    participant X as XCluster
    participant T as This cluster
    participant P as Other clusters
    loop about every minute
        X->>H: the member list, please
        H-->>X: who belongs, and where
        X->>T: update gateway, DNS and routes
        X->>P: can I reach you?
        P-->>X: any answer means yes
    end
```

An `XServiceExport` reads the members from its cluster's `XCluster`, updates the caller check, then makes a call that must be refused. Only if it is, `Protected` is true.

## When a part stops

| This stops | What still works | What does not |
|------------|------------------|---------------|
| the hub | all calls, and the checks between clusters | clusters joining, leaving or moving |
| Crossplane in a cluster | all calls: the objects are there | changes, and a removed cluster being refused |
| MilkyDNS's CoreDNS | every other name in the cluster | names of the fleet, in this cluster |
| Traefik in a cluster | the cluster itself | every call out of it and into it |
| another cluster | calls to all the others | calls to that one get a 502 |

Traefik is the part that carries every call, so run several copies of it. MilkyDNS does not install or scale it.

## Who is trusted with what

| Who holds | Can |
|-----------|-----|
| the fleet CA's key | sign any cluster into the fleet. Keep it offline: [Certificates](certificates.md) |
| the hub | take a cluster out, and say at which address a cluster is found. It cannot let anybody into a service, or pass for another cluster |
| a cluster's certificate | call what is shared with that cluster |
| a team's namespace | share its own services, with members of the fleet only |

If the fleet CA's key is kept on the hub, the hub can do all of it.

Crossplane gets one extra role, `deploy/crossplane.yaml`, for the objects above. It is not `cluster-admin`, and gives no access to pods or roles.
