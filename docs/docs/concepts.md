---
title: Concepts
description: "What MilkyDNS is, how a call travels from one cluster to another, and the three kinds that describe a fleet."
parent: Getting started
nav_order: 1
---

# Concepts
{: .no_toc }

Every cluster is a planet. MilkyDNS is the milky way between them: any workload can call a service on another planet by its name.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

> [!NOTE]
>
> MilkyDNS is being designed. This page describes what the first version will do; the kinds below cannot be installed yet.

## The problem

A service runs in one cluster and a workload in another needs it: a model on the GPU cluster, a shared database, a central monitoring stack.

The usual answer is to join the clusters' networks, with tunnels, routes and address ranges that must never overlap. MilkyDNS joins the **services**
instead. Each cluster keeps its own network, and only what a team exports can be reached.

## How a call travels

A pod in cluster `a` calls `http://vllm.ai-suite.gpu.wxops.internal`:

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        POD["Pod"] -->|"1. plain HTTP"| GA["Gateway"]
    end
    subgraph B["Cluster gpu"]
        GB["Gateway"] -->|"3. allowed"| SVC["Service vllm"]
    end
    GA ==>|"2. mutual TLS"| GB
```

1. The name leads to the pod's own gateway. The application changes nothing but the address it calls.
2. That gateway connects to cluster `gpu` over one encrypted connection, and each side proves who it is with a certificate.
3. The gateway of `gpu` checks that cluster `a` is allowed to call this service, then delivers the request.

The name says where the service lives:

| Part | Example | Meaning |
|------|---------|---------|
| service | `vllm` | the Kubernetes Service |
| namespace | `ai-suite` | its namespace |
| cluster | `gpu` | the cluster that owns it |
| zone | `wxops.internal` | your fleet |

## The three kinds

| Kind | In the story | What you declare | Where |
|------|--------------|------------------|-------|
| `XFleet` | the milky way | which clusters belong together | the hub cluster, once |
| `XCluster` | a planet | who this cluster is, and where its hub is | every cluster, once |
| `XServiceExport` | the signal a planet sends | which service to share, and which clusters may call it | beside the service |

Sharing a service takes one resource, written by the team that owns it:

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: vllm
  namespace: ai-suite
spec:
  serviceRef:
    name: vllm
    port: 8000
  allowedClusters:
    - a
```

## The hub

The hub is the cluster that holds the member list. It is not in the middle of your traffic:

```mermaid
flowchart LR
    A["Cluster a"] -.->|"pulls the member list"| HUB["Hub"]
    B["Cluster gpu"] -.->|"pulls the member list"| HUB
    A ==>|"requests"| B
```

- **Clusters pull; the hub never pushes.** It holds no credential for any cluster.
- **Each cluster shows which others are available**, as seen from where it stands.
- **If the hub is down**, clusters keep calling each other. New members and changes wait until it is back.

## Safe by default

- Nothing is shared until a team exports it, and an export with no allowed cluster lets nobody in.
- Only the owning cluster decides who may call its services. The hub cannot.
- An administrator approves each new cluster. Its private key never leaves it.
- The check is per cluster: every workload in an allowed cluster can call the service.

## What it is built on

MilkyDNS adds no DNS server, proxy or network of its own, only a small Traefik plugin that checks who is calling. A cluster that exports services loads it once,
which restarts Traefik. It configures projects you may already run:

| Project | Its part |
|---------|----------|
| [Crossplane](https://www.crossplane.io) | turns the three kinds into configuration, and keeps it that way |
| [Gateway API](https://gateway-api.sigs.k8s.io) with [Traefik](https://traefik.io) | the door of each cluster |
| [CoreDNS](https://coredns.io) | answers the fleet's names |

A fleet starts with one certificate authority of your own, and nothing more to install. For certificates that are short-lived and renew themselves, we
recommend [cert-manager](https://cert-manager.io) with [OpenBao](https://openbao.org).

## When to choose something else

| If you | Look at |
|--------|---------|
| already run a service mesh in every cluster | Istio or Linkerd multicluster |
| need pod-to-pod networking or UDP between clusters | Submariner or Cilium ClusterMesh |
| must export from a cluster nothing can connect to | Skupper |
| want to send users to the nearest cluster | k8gb |

## Next steps

- [Getting started](getting-started.md): install MilkyDNS
- [Reference](reference/index.md): every kind
