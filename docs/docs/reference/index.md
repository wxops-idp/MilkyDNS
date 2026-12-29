---
title: Reference
description: "One page per kind: what it does, its fields, an example and its status."
nav_order: 4
has_children: true
permalink: /docs/reference/
---

# Reference

One page per kind. Each has an example to start from, then every field — its format, the values it takes, what it is, and where it is written — and
its status, generated from the XRD by `make reference`.

The same descriptions are in the cluster:

```bash
kubectl explain <kind>.spec --recursive
```

| Kind | What it is | Written by |
|------|------------|------------|
| [**XFleet**](xfleet.md) | which clusters belong together | the platform team, once, on the hub |
| [**XCluster**](xcluster.md) | one cluster's membership | the platform team, once in every cluster |
| [**XServiceExport**](xserviceexport.md) | one Service, shared with the clusters named | the platform team, for each Service to share |

[Labels, annotations and names](labels.md) lists what these kinds put into a cluster.
