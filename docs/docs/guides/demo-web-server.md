---
title: "Demo: a web server"
parent: Guides
nav_order: 6
description: "A small web server in one cluster, called from another by its name, and also open to the public."
---

# Demo: a web server
{: .no_toc }

The smallest use of MilkyDNS: a web server in cluster `gpu`, called from cluster `a`. Then the same server gets a public name too.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Before you begin

- Two clusters that [have joined](join-a-cluster.md), with the caller check in `gpu`. `make demo` makes them on your machine.
- Two `kubectl` contexts, here called `a` and `gpu`. If your clusters have other names, change them in the commands and in the files.
- A copy of the repository: the commands run in [`examples/demos`]({{ site.repo_url }}/tree/main/examples/demos).

## Step 1. Share it

```bash
kubectl --context gpu apply -f web/web.yaml
kubectl --context gpu -n demo-web wait xserviceexport/web --for=condition=Protected --timeout=2m
```

The file holds an ordinary Deployment and Service, and one `XServiceExport` that lets `a` in.

## Step 2. Call it

```bash
kubectl --context a run call --rm -i --restart=Never --image=curlimages/curl:8.11.1 -- \
  -s http://web.demo-web.gpu.wxops.internal
```

`no available server`? The service was shared a moment ago: try again after two seconds.

The server answers with what it received. `Host` is the name you called. Nothing in it says which cluster called: a service that has to know must
[ask for a login](demo-secrets.md).

## Also open to everybody

The same Service can have a public name, with an ordinary `Ingress` or Traefik's `IngressRoute`. [`web/public.yaml`]({{ site.repo_url }}/blob/main/examples/demos/web/public.yaml)
shows both; you need one.

```bash
kubectl --context gpu apply -f web/public.yaml
GPU=203.0.113.20   # the address of gpu's gateway
curl -k --resolve ingress.example.test:443:$GPU https://ingress.example.test
```

| Door | Name | Who gets in |
|------|------|-------------|
| public | your own, `ingress.example.test` | everybody: no certificate is asked for |
| the fleet's | `web.demo-web.gpu.wxops.internal` | the clusters in `allowedClusters` |

The two do not mix. A public name is not served at the fleet's door, nor the other way round, and a public route for a name of the fleet
[is refused](../reference/labels.md#what-the-admission-policy-refuses).

## Remove it

```bash
kubectl --context gpu delete namespace demo-web
```
