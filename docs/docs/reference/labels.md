---
title: Labels, annotations and names
parent: Reference
nav_order: 8
description: "Every label and annotation MilkyDNS sets, the ones of Crossplane worth knowing, and the names of the objects it creates."
---

# Labels, annotations and names
{: .no_toc }

What MilkyDNS puts on the objects it creates, and what it calls them. It reads no label or annotation from you: everything is set in the kinds' fields.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Labels MilkyDNS sets

On every object it creates:

| Label | Value | Use |
|-------|-------|-----|
| `app.kubernetes.io/part-of` | `milkydns` | finds everything it made |
| `app.kubernetes.io/name` | the object's name, such as `milkydns-dns` | the Services and the NetworkPolicy select its pods by it |
| `kubernetes.io/service-name` | `peer-<cluster>` | only on a peer's EndpointSlice: Kubernetes ties it to the Service |

```bash
kubectl -n milkydns-system get deploy,svc,cm,gateway,httproute,endpointslice -l app.kubernetes.io/part-of=milkydns
```

The role in `deploy/crossplane.yaml` has `rbac.crossplane.io/aggregate-to-crossplane: "true"`, which adds its rules to Crossplane's own role.

## Annotations MilkyDNS sets

On the pods of two Deployments. Both programs read their configuration only when they start, so a new value starts new pods, one after the other:

| Annotation | On the pods of | Value |
|------------|----------------|-------|
| `wxops.cloud/fleet-revision` | `milkydns-fleet` | the revision of the member list being served |
| `wxops.cloud/answer` | `milkydns-dns` | the zone, and the address every fleet name is answered with |

Do not edit them: Crossplane sets them back.

## What the admission policy refuses

Only three things. No other route, gateway or `Ingress` of the cluster concerns it:

| You see | Do this instead |
|---------|-----------------|
| `milkydns: this object is generated` | change the `XServiceExport`, `XCluster` or `XFleet` it belongs to |
| `milkydns: the fleet's gateway takes only routes with the caller check` | [share the service](../guides/share-a-service.md), or attach the route to a gateway of your own |
| `milkydns: this host name belongs to the fleet` | use a host name that is not under `<cluster>.<zone>`; to share the service, use an [`XServiceExport`](../guides/share-a-service.md) |

Crossplane may do all three, and cluster administrators the first two. A route that matches **every** host is not refused: with a high priority it can take the
fleet's calls, as it can take those of every site on the same Traefik.

## Crossplane's, worth knowing

| Key | On | What it does |
|-----|----|--------------|
| `crossplane.io/composite` (label) | every object it creates | the `XFleet` or `XCluster` it belongs to |
| `crossplane.io/composition-resource-name` (annotation) | the same | the object's name inside the function, such as `peer-gpu-httproute` |
| `crossplane.io/paused: "true"` (annotation) | an `XFleet` or `XCluster`, by you | Crossplane leaves it and its objects alone until the annotation is removed |

> [!WARNING]
>
> A paused `XCluster` does not pull the list any more. It does not learn of new or removed clusters.

## Make Crossplane look now

An `XCluster` looks at the hub and its peers about once a minute. Any change to it makes Crossplane look at once, so an annotation with any name will do:

```bash
kubectl annotate xcluster <name> look="$(date +%s)" --overwrite
```

This is only for impatient testing. `look` means nothing to MilkyDNS, and nothing needs it in normal use. Not many times a minute: Crossplane throttles an object that
changes too often.

## Names

All in `milkydns-system`, except what an export makes, and the admission policy, which belongs to no namespace:

| Name | Kind | Made by |
|------|------|---------|
| `milkydns-cluster-tls` | Secret | you, or cert-manager: this cluster's certificate |
| `milkydns-fleet-ca` | ConfigMap | you: the fleet CA |
| `milkydns-fleet` | the list, its server, its route | `XFleet` |
| `milkydns-cluster` | the gateway | `XCluster` |
| `milkydns-dns` | the DNS for the fleet's names | `XCluster` |
| `peer-<cluster>` | the way to one other cluster | `XCluster` |
| `milkydns-<export>` | in the export's namespace: its route, its caller check and, if asked for, its NetworkPolicy | `XServiceExport` |
| `milkydns-fleet-gateway` | the admission policy that refuses routes around the caller check | `XCluster` |
