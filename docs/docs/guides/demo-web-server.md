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

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        P["2. Pod: curl"] -->|"a fleet name"| TA["Traefik"]
    end
    I["Anybody, with a browser"]
    subgraph G["Cluster gpu"]
        TG["Traefik"] -->|"caller check: a may"| S["1. Service web"]
        TG -->|"public name"| S
    end
    TA ==>|"mutual TLS"| TG
    I -->|"3. ordinary HTTPS"| TG
```

1. TOC
{:toc}

## Before you begin

- Two clusters that [have joined](join-a-cluster.md), with the caller check in `gpu`. `make demo` makes them on your machine.
- Two `kubectl` contexts, here called `a` and `gpu`.

Every file comes straight from [`examples/demos`]({{ site.repo_url }}/tree/main/examples/demos) on GitHub: open its address to read it first. **Do your clusters have other names?**
Download the file, change `a` and `gpu` in it, and apply your copy.

## Step 1. Share it

```bash
kubectl --context gpu apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/web/web.yaml
kubectl --context gpu -n demo-web wait xserviceexport/web --for=condition=Protected --timeout=2m
```

The file holds an ordinary Deployment and Service, and one `XServiceExport` that lets `a` in. `Protected` means that MilkyDNS made a call that must be refused, and it was.

## Step 2. Call it

```bash
kubectl --context a run call --rm -i --restart=Never --image=curlimages/curl:8.11.1 -- \
  -s http://web.demo-web.gpu.wxops.internal
```

`no available server`? The service was shared a moment ago: try again after two seconds.

The pod asks its own cluster for the name, gets the address of its own Traefik, and that one goes to `gpu`. The server answers with what it received. `Host` is the name you called. Nothing in it says which cluster called: a service that has to know must
[ask for a login](demo-secrets.md).

## Step 3. Also open to everybody

The same Service can have a public name, with an ordinary `Ingress` or Traefik's `IngressRoute`. [`web/public.yaml`]({{ site.repo_url }}/blob/main/examples/demos/web/public.yaml)
shows both; you need one.

```bash
kubectl --context gpu apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/web/public.yaml
GPU=203.0.113.20   # the address of gpu's gateway
curl -k --resolve ingress.example.test:443:$GPU https://ingress.example.test
```

| Door | Name | Who gets in |
|------|------|-------------|
| public | your own, `ingress.example.test` | everybody: no certificate is asked for |
| the fleet's | `web.demo-web.gpu.wxops.internal` | the clusters in `allowedClusters` |

The two do not mix. A public name is not served at the fleet's door, nor the other way round, and a public route for a name of the fleet
[is refused](../reference/labels.md#what-the-admission-policy-refuses).

## Is MilkyDNS the right way for this?

| To call one web server in another cluster | You set up |
|-------------------------------------------|------------|
| A public address | a DNS record, a certificate, and a login, because everybody can reach it |
| A VPN between the clusters | tunnels, routes, address ranges that do not collide, and rules for what may be reached |
| MilkyDNS, after [joining once](../what-is-milkydns.md#what-it-saves-and-what-it-costs) | one `XServiceExport` |

**Take another way** if everybody may see the server anyway: an ordinary `Ingress` is enough. Take a VPN or Submariner if pods must reach pods, or for anything that is not HTTP or gRPC.
[Other projects, and when to choose them](../what-is-milkydns.md#is-it-for-you).

## Remove it

```bash
kubectl --context gpu delete namespace demo-web
```
