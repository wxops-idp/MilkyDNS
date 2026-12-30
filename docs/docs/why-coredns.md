---
title: Why CoreDNS, and the other parts
parent: Getting started
nav_order: 6
description: "The open source parts MilkyDNS is made of, why CoreDNS is the one that brings the names home, and the work that inspired it."
---

# Why CoreDNS, and the other parts
{: .no_toc }

MilkyDNS is mostly other people's good work, put together. This page says what each part does, why CoreDNS is the one that makes it feel simple, and where the ideas come from.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## It starts with a name

An application does not want to know about clusters, gateways or certificates. It wants a name to call.

Inside one cluster, Kubernetes gives it one, and CoreDNS usually answers it. Between clusters that ends. The name moves out, to Route 53 or another DNS, with a load balancer behind it,
and an internal call now depends on something outside.

```mermaid
flowchart LR
    P["Pod"] -->|"1. who is vllm?"| R["DNS outside the cluster"]
    P -->|"2. calls"| L["Load balancer"] --> S["vllm in gpu"]
```

MilkyDNS brings the name back in. Every cluster answers the names of the whole fleet **by itself**:

```mermaid
flowchart LR
    P["Pod"] -->|"1. who is vllm?"| D["CoreDNS in the same cluster"]
    P -->|"2. calls"| T["Traefik in the same cluster"] ==>|"mutual TLS"| S["vllm in gpu"]
```

## What CoreDNS does here

MilkyDNS runs a small CoreDNS of its own in every cluster. The cluster's own DNS is told once to forward one zone to it. This is all of its configuration:

{% raw %}
```text
wxops.internal:53 {
    errors
    ready :8080
    template IN A wxops.internal {
        answer "{{ .Name }} 60 IN A 10.96.80.12"
    }
    template IN AAAA wxops.internal {
        rcode NOERROR
    }
}
```
{% endraw %}

The cluster's own DNS stays yours: MilkyDNS never changes it, and [one block](guides/forward-dns.md) connects the two.

**Every name of the fleet gets the same answer: this cluster's own Traefik.** That one decision gives a lot:

| Because the answer is always the same | You get |
|---------------------------------------|---------|
| it needs no list of services | nothing to copy between clusters, and nothing that can be out of date |
| it never names another cluster's address | address ranges may overlap, and no pod has to reach a pod of another cluster |
| no DNS question leaves the cluster | names still resolve while the hub or another cluster is down |
| a new service needs no new record | sharing it is one resource, and its name works at once |

CoreDNS makes this possible because it is built from plugins: `template` answers from a pattern, with no data behind it. And because many clusters run CoreDNS already, one `forward`
block is enough to connect the two.

> [!NOTE]
>
> DNS only shows the way to the door. It does not protect anything: a name that resolves is not a permission. That is the work of the next parts.

## The other parts

Follow one call, and each part has one job:

```mermaid
flowchart LR
    P["Pod"] -->|"1. the name"| D["CoreDNS"]
    P -->|"2. plain HTTP"| T1["Traefik"]
    T1 ==>|"3. mutual TLS"| T2["Traefik in gpu"]
    T2 -->|"4. may a call this?"| C["Caller check"]
    C -->|"5. yes"| S["Service"]
```

| Part | Its job | Without it |
|------|---------|------------|
| **CoreDNS** | turns a fleet name into this cluster's own door | every application would need an address, or a DNS outside |
| **Traefik** | chooses the cluster from the name, and carries the call | every pod would have to find and reach other clusters |
| **Mutual TLS,** with one fleet CA | each cluster proves who it is | anybody who finds the address could call |
| **[The caller check](caller-check.md)** | may this cluster call this service? | every member could call everything that is shared |
| **Crossplane** | turns three kinds into all these objects, and keeps them that way | you would write them by hand, for every cluster and service |

cert-manager and OpenBao can [renew the certificates](guides/managed-certificates.md); you choose. [Architecture](architecture.md) shows what runs where.

## Where the ideas come from

MilkyDNS did not start from nothing. These made us curious, and each is worth your time:

| Source | What we learned | What we do differently |
|--------|-----------------|------------------------|
| [CoreDNS for Hybrid and Multi-cloud](https://www.youtube.com/watch?v=7ZQgIECUEwg), Yong Tang, KubeCon Europe 2020 | "DNS is a nice indirection": one CoreDNS can answer for several clusters and clouds | there, CoreDNS returns the addresses of pods, so all of them must be routable and must not overlap. We return only our own gateway |
| [Kubernetes Multi-Clustering the Easy Way](https://itnext.io/kubernetes-multi-clustering-the-easy-way-f0d9ce78160d), ITNEXT | CoreDNS and an Ingress can be enough, without a service mesh | our focus is who may call: mutual TLS, and a check for each service |
| [Submariner's Lighthouse](https://submariner.io/getting-started/architecture/service-discovery/#lighthouse-dns-server) | a DNS server of its own beside the cluster's CoreDNS, which forwards one zone to it. We do the same | Lighthouse keeps the addresses of exported services, and Submariner connects the networks. We keep no addresses and connect no networks |
| [Multi-Cluster Services API](https://github.com/kubernetes-sigs/mcs-api), Kubernetes SIG Multicluster | sharing is a decision of the owner, written beside the service: `ServiceExport` | there, a name means the service wherever it runs. Ours names the cluster, and says who may call. MilkyDNS is not an implementation of that API |
| [Skupper](https://skupper.io) | sharing one service, instead of joining networks. And only one side has to be reachable, because the other one dials out | Skupper carries any TCP service, over a network of its own routers. We use the Traefik that is there already, and speak HTTP and gRPC only |

None of these projects is behind MilkyDNS or has endorsed it. Look at them first if you need what they are made for: Submariner for pods that reach
pods, the Multi-Cluster Services API for one name of a service in many clusters, and Skupper for a cluster that nothing can connect to, or for a database.

**Thank you** to the people who wrote, recorded and maintain them, and to CoreDNS, Traefik, Crossplane, cert-manager and OpenBao.

## Next steps

- [What is MilkyDNS](what-is-milkydns.md): the problem, and whether it is for you
- [Architecture](architecture.md): how a cluster knows its neighbours
- [Try it on your machine](guides/try-it-locally.md): step 5 is the first call by name
