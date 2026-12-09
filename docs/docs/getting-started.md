---
title: Getting started
description: "Install MyProject on a cluster with Crossplane, and create a first resource."
nav_order: 2
---

# Getting started
{: .no_toc }

Install the Configuration package, then create a first resource.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Requirements

| Tool | Version |
|------|---------|
| Kubernetes | 1.34 or newer |
| Crossplane | v2.5 or newer |

## Install

```bash
VERSION=vX.Y.Z   # from the releases
kubectl apply -f - <<EOF
apiVersion: pkg.crossplane.io/v1
kind: Configuration
metadata:
  name: myproject
spec:
  package: ghcr.io/my-org/myproject:$VERSION
EOF
kubectl wait configuration/myproject --for=condition=Healthy --timeout=10m
```

## Check it

```bash
kubectl get configuration myproject   # INSTALLED True, HEALTHY True
kubectl get xrd                       # one per kind, all ESTABLISHED
```

## From source

With the `crossplane` CLI v2.5.0 and Docker: `make run` builds the project and runs it on a local kind control plane; `make stop` removes it.

## Next steps

- [Reference]({{ site.baseurl }}{% link docs/reference/index.md %}): every kind
- [Guides]({{ site.baseurl }}{% link docs/guides/index.md %}): common tasks
