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

<!-- One line per kind, as it lands: a bold link to its page (as in the guides index), then what it is. -->
