---
title: Getting started
description: "Install MilkyDNS on a cluster with Crossplane, and create a first resource."
nav_order: 2
has_children: true
---

# Getting started
{: .no_toc }

Install the Configuration package, then create a first resource.
{: .fs-5 .fw-300 }

New to MilkyDNS? Read the [Concepts](concepts.md) first: what it does, in five minutes.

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
  name: milkydns
spec:
  package: ghcr.io/wxops-idp/milkydns:$VERSION
EOF
kubectl wait configuration/milkydns --for=condition=Healthy --timeout=10m
```

## Check it

```bash
kubectl get configuration milkydns   # INSTALLED True, HEALTHY True
kubectl get xrd                       # one per kind, all ESTABLISHED
```

## From source

With the `crossplane` CLI v2.5.0 and Docker: `make run` builds the project and runs it on a local kind control plane; `make stop` removes it.

## Next steps

- [Reference]({{ site.baseurl }}{% link docs/reference/index.md %}): every kind
- [Guides]({{ site.baseurl }}{% link docs/guides/index.md %}): common tasks
