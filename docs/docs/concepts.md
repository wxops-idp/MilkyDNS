---
title: Concepts
description: "How a call travels from one cluster to another, and the three kinds that describe a fleet."
parent: Getting started
nav_order: 2
---

# Concepts
{: .no_toc }

The few words you need: a fleet, its hub, its clusters, and what they share. New here? Start with [What is MilkyDNS](what-is-milkydns.md).
{: .fs-5 .fw-300 }

1. TOC
{:toc}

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
| service | `vllm` | the `XServiceExport`, usually called like the Service |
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
- An export is ready only after a call that must be refused was refused.
- A cluster that leaves the fleet is refused, even by a team that still lists it.
- Only the owning cluster decides who may call its services. The hub cannot.
- An administrator approves each new cluster. Its private key never leaves it.
- The check is per cluster: every workload in an allowed cluster can call the service.

## Next steps

- [Architecture](architecture.md): what runs where, and what happens when it stops
- [Getting started](getting-started.md): install MilkyDNS
- [Reference](reference/index.md): every kind
