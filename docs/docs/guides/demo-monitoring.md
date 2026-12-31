---
title: "Demo: central monitoring"
parent: Guides
nav_order: 7
description: "Grafana Alloy in one cluster sends metrics to a central Alloy in another, and catches up after an outage."
---

# Demo: central monitoring
{: .no_toc }

A Grafana Alloy in cluster `a` sends a few metrics to a central one in `gpu`, by its name. Neither has a certificate, and no database is needed: the central one prints what arrives.
{: .fs-5 .fw-300 }

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        E["2. Alloy<br/>measures itself"] -->|"remote write"| TA["Traefik"]
        E -->|"OTLP over gRPC"| TA
    end
    subgraph G["Cluster gpu"]
        TG["Traefik<br/>caller check"] --> M["Service metrics"] --> C["1. Central Alloy<br/>3. prints what arrives"]
        TG --> O["Service otlp"] --> C
    end
    TA ==>|"mutual TLS"| TG
```

1. TOC
{:toc}

You need what [the first demo](demo-web-server.md#before-you-begin) needs, and about 100 MiB of memory in each cluster.

## Step 1. The central one

```bash
kubectl --context gpu apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/monitoring/central.yaml
kubectl --context gpu -n demo-monitoring wait xserviceexport --all --for=condition=Protected --timeout=3m
```

One Alloy listens in two ways, and each has a Service and an `XServiceExport` of its own: `metrics` for Prometheus remote write, and `otlp` for OpenTelemetry. gRPC needs one line more, in
the Service: `appProtocol: kubernetes.io/h2c`. You need one of the two; the demo sends both ways to compare.

## Step 2. The one that sends

```bash
kubectl --context a apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/monitoring/edge.yaml
kubectl --context a -n demo-monitoring rollout status deploy/edge
```

This Alloy reads its own numbers every 15 seconds, keeps four of them, adds the label `cluster="a"`, and sends them to two fleet names over plain HTTP. Encryption begins at its cluster's Traefik.

## Step 3. See them arrive

After half a minute:

```bash
kubectl --context gpu -n demo-monitoring logs deploy/central --since=1m |
  grep -oE 'process_resident_memory_bytes\{[^}]*\} [0-9.e+]+'
```

One line with `way="remote_write"` and one with `otelcol`, both with `cluster="a"`.

## When the central one is away

We took it away for one to seven minutes and counted what was missing afterwards:

| What happens | Remote write | OTLP, with Alloy's defaults | OTLP, as in the example |
|--------------|--------------|-----------------------------|-------------------------|
| it is away | nothing lost | about half lost | nothing lost |
| it refuses the cluster, 403 | **everything of that time** | **everything of that time** | not tried |

- **For OTLP, set two things,** as [`edge.yaml`]({{ site.repo_url }}/blob/main/examples/demos/monitoring/edge.yaml) does: `max_elapsed_time = "0s"`, so that it never gives up, and
  `num_consumers = 1`, so that samples arrive in order. The central one skips a sample that is older than the last.
- **A 403 is final for both.** Taking a cluster off `allowedClusters` loses its data until it is back on the list.
- **The label `cluster` is the sender's own word.** MilkyDNS checks which cluster calls, but does not tell the service.
- **Do not alert on Traefik's code for gRPC.** It counts good calls as `code="2"`.

## Is MilkyDNS the right way for this?

Without it, the central one usually needs a public address with a certificate and a password for each sender, or a VPN to every cluster that sends. Here it needs an `XServiceExport` for each way in, and
the sender one URL. The next cluster that sends is one more name in `allowedClusters`, after it has [joined once](../what-is-milkydns.md#what-it-saves-and-what-it-costs).

**Take another way** if your monitoring is a hosted service: it has an address and a login already. Also if one cluster belongs to several customers: MilkyDNS lets in the whole cluster, so
the central one still needs a login to tell them apart.

## Remove it

```bash
kubectl --context a delete namespace demo-monitoring
kubectl --context gpu delete namespace demo-monitoring
```
