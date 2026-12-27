---
title: What is MilkyDNS
description: "MilkyDNS lets a workload call a service in another Kubernetes cluster by its name, safely, without joining the clusters' networks."
parent: Getting started
nav_order: 1
---

# What is MilkyDNS
{: .no_toc }

MilkyDNS lets a workload in one Kubernetes cluster call a service in another by its name. The call is encrypted, and only the clusters you choose get in.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

> [!NOTE]
>
> The first version is being built, and has no release yet. Everything on this page works on local clusters: [Try it on your machine](guides/try-it-locally.md).

## The problem

A service runs in one cluster and a workload in another needs it: a model on the GPU cluster, a shared secret store, a central monitoring stack.

| The usual answers | What they cost |
|-------------------|----------------|
| Join the clusters' networks | tunnels, routes, and address ranges that must never overlap; everything is reachable until you forbid it |
| Put the service on the internet | a public address, and a login for something that was only meant for your own clusters |
| Run a service mesh everywhere | a proxy beside your workloads or on your nodes, in every cluster |

MilkyDNS joins the **services** instead. Each cluster keeps its own network, and only what a team shares can be reached.

## What it looks like

The team that owns the service, in cluster `gpu`:

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: vllm
  namespace: ai-suite
spec:
  serviceRef:
    port: 8000
  allowedClusters:
    - a
```

Any pod in cluster `a`:

```bash
curl http://vllm.ai-suite.gpu.wxops.internal
```

There is no certificate, tunnel or address in either of them. The platform team set up both clusters once; from then on, teams share services on their own.

## Why the name

Every cluster is a planet, and MilkyDNS is the milky way between them. The parts of a galaxy exist already: Crossplane, Traefik, CoreDNS and Kubernetes' own objects.
MilkyDNS is what binds them together, and it stays small on purpose.

## What it is not

- **Not a network.** No pod can reach a pod of another cluster directly, and no address range is shared.
- **Not a service mesh.** Nothing is added to your pods, and calls inside a cluster do not change.
- **Not a DNS server for the internet.** Its names exist only inside your clusters.
- **Not a tool to create clusters.** It connects the ones you have.

## Is it for you?

It fits if you run several clusters, already use [Crossplane](https://www.crossplane.io) and [Traefik](https://traefik.io) or are willing to, and your services speak HTTP or
gRPC.

| If you | Look at |
|--------|---------|
| already run a service mesh in every cluster | Istio or Linkerd multicluster |
| need pod-to-pod networking, UDP or raw TCP between clusters | Submariner or Cilium ClusterMesh |
| must share from a cluster that nothing can connect to | Skupper |
| want to send users to the nearest cluster | k8gb |

One limit to know before you start: access is given to a **cluster**. Every workload in an allowed cluster can call the service.

## Next steps

- [Concepts](concepts.md): how a call travels, and the three kinds
- [Architecture](architecture.md): what runs where
- [Try it on your machine](guides/try-it-locally.md)
