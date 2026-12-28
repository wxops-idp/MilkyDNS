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

New here? Read these first, a few minutes each:

| Page | Answers |
|------|---------|
| [What is MilkyDNS](what-is-milkydns.md) | is this for me? |
| [Concepts](concepts.md) | which words do I need? |
| [Architecture](architecture.md) | what runs where, and what happens when it stops? |
| [Certificates](certificates.md) | how do clusters trust each other? |
| [How it works, and the proof](how-it-works.md) | why should I believe it? |

1. TOC
{:toc}

## Requirements

| Tool | Version |
|------|---------|
| Kubernetes | 1.34 or newer |
| Crossplane | v2.5 or newer |
| Traefik | v3.8, with its Gateway API provider or its CRDs |

## Install

> [!NOTE]
>
> There is no release yet. Until then, build it [from source](#from-source).

```bash
VERSION=vX.Y.Z   # from the releases

# Crossplane needs permission for what MilkyDNS creates, and the namespace it works in. The role is added to Crossplane's own; it is never `cluster-admin`
DEPLOY=https://raw.githubusercontent.com/wxops-idp/MilkyDNS/$VERSION/deploy
kubectl apply -f $DEPLOY/namespace.yaml -f $DEPLOY/crossplane.yaml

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
kubectl api-resources --api-group=wxops.cloud # show full of `wxops.cloud` api installed in your cluster
kubectl get configuration milkydns            # INSTALLED True, HEALTHY True
kubectl get xrd                               # one per kind, all ESTABLISHED
kubectl get functions | grep -e "milkydns"    # MilkyDNS's functions, all HEALTHY
```

## From source

With the `crossplane` CLI v2.5.0 and Docker: `make run` builds the project and runs it on a local kind control plane; `make stop` removes it.

## Next steps

- [Join a cluster]({{ site.baseurl }}{% link docs/guides/join-a-cluster.md %}): from here to the first call by name
- [Share a service]({{ site.baseurl }}{% link docs/guides/share-a-service.md %}): one resource in your own namespace
- [Reference]({{ site.baseurl }}{% link docs/reference/index.md %}): every kind
- [Guides]({{ site.baseurl }}{% link docs/guides/index.md %}): common tasks
