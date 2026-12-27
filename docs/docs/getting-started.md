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

New to MilkyDNS? Read the [Concepts](concepts.md) first: what it does, in five minutes. [Certificates](certificates.md) explains how clusters trust each other.

1. TOC
{:toc}

## Requirements

| Tool | Version |
|------|---------|
| Kubernetes | 1.34 or newer |
| Crossplane | v2.5 or newer |
| Traefik | v3.8, with its Gateway API provider or its CRDs |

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

Crossplane needs permission for what MilkyDNS creates, and the namespace it works in. The role is added to Crossplane's own; it is never `cluster-admin`:

```bash
REPO=https://raw.githubusercontent.com/wxops-idp/MilkyDNS/$VERSION
kubectl apply -f $REPO/deploy/namespace.yaml -f $REPO/deploy/crossplane.yaml
```

## Check it

```bash
kubectl get configuration milkydns   # INSTALLED True, HEALTHY True
kubectl get xrd                       # one per kind, all ESTABLISHED
```

## From source

With the `crossplane` CLI v2.5.0 and Docker: `make run` builds the project and runs it on a local kind control plane; `make stop` removes it.

## Next steps

- [Join a cluster]({{ site.baseurl }}{% link docs/guides/join-a-cluster.md %}): from here to the first call by name
- [Reference]({{ site.baseurl }}{% link docs/reference/index.md %}): every kind
- [Guides]({{ site.baseurl }}{% link docs/guides/index.md %}): common tasks
