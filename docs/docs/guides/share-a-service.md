---
title: Share a service
parent: Guides
nav_order: 2
description: "Let other clusters call a Service of yours, limit how often, and close its pods to everybody else."
---

# Share a service
{: .no_toc }

For a team with a Service in a cluster of the fleet: let the clusters you choose call it, and nobody else.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Before you begin

The platform team does this once in your cluster:

| Needed | Check |
|--------|-------|
| the cluster [has joined](join-a-cluster.md), with a gateway and `routes: GatewayAPI` | `kubectl get xcluster` says `JOINED True` |
| the caller check is loaded in Traefik | see [below](#load-the-caller-check-once) |

## Step 1. Share it

In the Service's namespace, name the port and the clusters that may call:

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

```bash
kubectl -n ai-suite wait xserviceexport/vllm --for=condition=Protected --timeout=2m
kubectl -n ai-suite get xserviceexport
```

`HOST` is the name to give to the others. `PROTECTED True` means that MilkyDNS called the service as a cluster that is not allowed, and was refused.

**For gRPC,** the Service's port also needs `appProtocol: kubernetes.io/h2c`, so that Traefik speaks HTTP/2 to the pods:

```yaml
ports:
  - port: 5000
    appProtocol: kubernetes.io/h2c
```

## Step 2. Call it

From any pod in cluster `a`, over plain HTTP:

```bash
curl http://vllm.ai-suite.gpu.wxops.internal
```

| Answer | Means |
|--------|-------|
| `403`, `this cluster may not call this service` | the cluster is not in `allowedClusters`, or no longer in the fleet |
| `404` | the name is wrong, or not shared: look at the export's conditions |
| `502` | the other cluster cannot be reached, or has no ready pod |

## Who gets in

- Only the clusters in `allowedClusters`. An empty list means nobody.
- The check is per cluster: **every** workload in cluster `a` can call it. If that is too much, the service must check its callers itself.
- A cluster that the fleet no longer lists is refused within a minute or two, even if you still list it. `status.ignored` shows it.
- Taking a cluster off your list works within seconds, on open connections too.

## Limit how often

Any `Middleware` of Traefik in your namespace can be added. It runs after the caller check, so refused calls never reach it:

```yaml
apiVersion: traefik.io/v1alpha1
kind: Middleware
metadata:
  name: limit
  namespace: ai-suite
spec:
  rateLimit:
    average: 10
    burst: 20
```

```yaml
spec:
  extensionRefs:
    - name: limit
```

If the `Middleware` is deleted, nobody gets in, and the export says `NoExtension`.

## Close it to the rest of your cluster

Sharing a service changes nothing for its callers inside your cluster. To let only the gateway and the callers you name reach its pods:

```yaml
spec:
  isolation:
    allowFrom:
      - namespaceSelector:
          matchLabels:
            kubernetes.io/metadata.name: monitoring
```

> [!WARNING]
>
> Everybody who is not listed is cut off at once: other applications, and monitoring too. List them first. It works only where the cluster's network enforces
> NetworkPolicy.

## Stop sharing

```bash
kubectl -n ai-suite delete xserviceexport vllm
```

The Service itself is not touched.

## Load the caller check, once

For the platform team, in every cluster that shares services. Clusters that only call others do not need it. Add one file to the values you install Traefik with:

```bash
curl -fLO https://raw.githubusercontent.com/wxops-idp/MilkyDNS/$VERSION/deploy/traefik/callercheck.yaml
helm upgrade traefik traefik --repo https://traefik.github.io/charts -n traefik -f your-values.yaml -f callercheck.yaml
```

Traefik restarts. The file holds the plugin's source, about 60 lines to read, and switches on Traefik's Gateway API provider.

> [!NOTE]
>
> Tested with Traefik's own Helm chart. The Traefik that comes with k3s is configured by a `HelmChartConfig`, which is not tested yet.

## If somebody goes around it

An admission policy refuses a route that a team attaches to the fleet's gateway by hand, and changes to what MilkyDNS generated. It says so with a message that begins with
`milkydns:`. It concerns nothing else in the cluster: see [what it refuses](../reference/labels.md#what-the-admission-policy-refuses).
