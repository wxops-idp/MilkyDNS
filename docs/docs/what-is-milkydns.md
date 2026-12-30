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
> v0.1.0 is being prepared: use the newest release candidate. To see everything on this page first: [Try it on your machine](guides/try-it-locally.md).

## The problem

GPUs are expensive, so they often sit in one cluster while the applications run in others. The model already has a name in its own cluster, `vllm.ai-suite`. For an application
in another cluster to call it, somebody usually has to set up:

- a DNS record, in Route 53 or another DNS outside Kubernetes
- a load balancer, and a certificate for it
- a firewall rule

That is for one internal call, and again for the next service. The name now lives far from the service it belongs to, often with another team, and every call depends on it. A
shared secret store or a central monitoring stack has the same problem.

| The usual answers | What they cost |
|-------------------|----------------|
| Join the clusters' networks | tunnels, routes, and address ranges that must not overlap, or a translation between them; everything is reachable until you forbid it |
| A load balancer and a DNS record for each service | the work above, every time; two places to keep in step |
| Put the service on the internet | a public address, and a login for something that was only meant for your own clusters |
| Run a service mesh everywhere | a proxy beside your workloads or on your nodes, in every cluster |

MilkyDNS joins the **services** instead. Each cluster keeps its own network, and only what you share can be reached.

- **The name stays in Kubernetes,** next to its service. There is no record to create anywhere else.
- **One firewall rule for each cluster that shares,** port 443, however many services it shares.
- **Any CNI will do,** and address ranges may overlap. Only the optional `isolation` needs a network that enforces NetworkPolicy.

Users on the internet still need your public DNS and load balancer: MilkyDNS is for calls between your own clusters.

## What it looks like

In cluster `gpu`, where the service runs:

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

There is no certificate, tunnel or address in either of them. The platform team set up both clusters once; from then on, sharing a service is this one resource.

## Why the name

Every cluster is a planet, and MilkyDNS is the milky way between them. The parts of a galaxy exist already: Crossplane, Traefik, CoreDNS and Kubernetes' own objects.
MilkyDNS is what binds them together, and it stays small on purpose.

## What it saves, and what it costs

We joined two real clusters: one at home behind NAT, one in a data centre. Both use the same address ranges, because both kept the defaults of k3s. To join their networks, one of them would
need new addresses, or something that translates; Submariner, for example, has [Globalnet](https://submariner.io/getting-started/architecture/globalnet/) for that. MilkyDNS did not have to know.

| Step | Took | How often |
|------|------|-----------|
| Install MilkyDNS | 15 and 25 seconds | once per cluster |
| Join: both see each other | 24 seconds | once per cluster |
| The cluster's DNS knows the names | 46 and 77 seconds | once per cluster |
| Share a service, until it is proven that strangers are refused | 17 seconds | per service |

That is the machines' time. **Yours comes on top, once:** a CA and a certificate per cluster, Traefik with the caller check, Crossplane, and port 443 open. Afterwards, certificates have to be
renewed, and the parts kept up to date. We did not build the other ways to time them, so we give no number for them.

**For one service, once, that may not be worth it.** It pays from the second service on, because only the last row is left.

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

## Limits

| | |
|---|---|
| Access | is given to a **cluster**: every workload in an allowed cluster can call the service. The service is not told which cluster it was |
| Encryption | between the clusters. Inside each one, the call is plain HTTP |
| Protocols | HTTP and gRPC. No UDP and no raw TCP |
| Clusters in a fleet | at most 100, each with a name of up to 50 characters |
| Shared services | a name of up to 54 characters |
| Gateways | an IP address, not a hostname, and port 443 |
| `XCluster` | one per cluster |

**Tested on** kind, and on two k3s clusters: one at home behind NAT with port 443 forwarded, one in a data centre with Calico. [What we saw](how-it-works.md#two-real-clusters-far-apart).

**Not tested yet:** IPv6, heavy load, clusters with several nodes, managed Kubernetes, and upgrading MilkyDNS.

## Next steps

- [Concepts](concepts.md): how a call travels, and the three kinds
- [Architecture](architecture.md): what runs where
- [Try it on your machine](guides/try-it-locally.md)
