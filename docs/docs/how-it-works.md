---
title: How it works, and the proof
parent: Getting started
nav_order: 7
description: "The questions a platform team and an application team ask before they trust MilkyDNS, and what we saw when we tried."
---

# How it works, and the proof
{: .no_toc }

MilkyDNS was not designed on paper only. Each idea was first tried by hand, with standard objects and `curl`, and became a kind only after it worked. This page shows what
was asked, how it works, and what we saw.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Two teams, one line between them

```mermaid
flowchart LR
    subgraph P["Platform team"]
        XF["Once: XFleet, XCluster,<br/>certificate, Traefik, DNS"]
        XE["Per service: XServiceExport"]
    end
    subgraph A["Application team"]
        S["Its Service"]
        N["Callers: a name, over HTTP"]
    end
    A -->|"asks: this port, these clusters"| XE
```

| | Platform team | Application team |
|---|---------------|------------------|
| Decides | which clusters belong to the fleet, and what is shared | which clusters it asks for |
| Writes | an `XFleet`, an `XCluster` in each cluster, and an `XServiceExport` per shared service | its Service, as always |
| Never has to | change the application | touch a certificate, a gateway or DNS |

A team cannot share anything by itself: only `wxops:platform-admin` and `cluster-admin` may. And the hub cannot let anybody into a service of another cluster.

## One call, step by step

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        POD["Pod"] -->|"1. a name"| DNS["DNS"]
        POD -->|"2. plain HTTP"| TA["Traefik a"]
    end
    subgraph G["Cluster gpu"]
        TG["Traefik gpu"] -->|"4. is a allowed?"| CC["Caller check"]
        CC -->|"5. yes"| S["Service"]
    end
    TA ==>|"3. mutual TLS"| TG
```

1. Every name of the fleet leads to the pod's own Traefik.
2. The pod sends plain HTTP. It knows nothing about the other cluster.
3. Traefik connects to the other cluster's Traefik. Each side proves its name with a certificate.
4. The caller check, a small plugin, reads the caller's name from that certificate, and looks it up in the service's list.
5. Only then does the request reach the service, with its `Host` unchanged.

## What the application team asks

| Question | What we did | What we saw |
|----------|-------------|-------------|
| Do I have to change my application? | called another cluster with plain `curl` from a pod | it works by name; only the address is new |
| Does it work for more than small requests? | sent 20 MB, and made a gRPC call | both arrive whole, gRPC with its trailers |
| Who can call my service? | called it as a cluster on the list, and as a member that is not | 200, and 403 |
| Can somebody pretend to be an allowed cluster? | sent a forged certificate header; used the right name signed by another CA | 403; no connection at all |
| Does my own rate limit still count? | allowed a burst of 3, then made 10 calls | 3 answered, 7 refused with 429; refused clusters never used it up |
| Can a call stay open for long? | kept a stream open for 15 minutes, and a silent connection for 10 | every line arrived, in order |
| Do my local callers notice? | called a shared service from inside its own cluster | it answers, unless you ask for `isolation` |

## What the platform team asks

| Question | What we did | What we saw |
|----------|-------------|-------------|
| What if the hub is down? | switched its server off, then restarted Traefik and Crossplane | calls between clusters go on |
| Can a member go through one cluster into another? | tried to reach a third cluster through a second one, with a member's certificate | 404: a gateway passes nobody on |
| What if a cluster leaves? | took it off the `XFleet`, and left it in an export's list | refused within a minute or two |
| What if the caller check is missing? | ran Traefik without the plugin | nothing is shared, and the export says why |
| Can a team go around it? | tried as a user with every right on routes | a route on the fleet's gateway is refused; the user's other routes are not touched |
| Does it disturb our public sites? | ran a public `Ingress` on the same Traefik | it answers as before, and asks nobody for a certificate |
| Can somebody take a name of the fleet? | tried an `Ingress`, an `IngressRoute` and an `HTTPRoute` for it | refused, for administrators too |
| Must we restart to renew a certificate? | replaced the Secret | the new one is used within seconds |
| Can we move to cert-manager and OpenBao without an outage? | moved a cluster, renewed four times and moved back, under constant calls | 5800 of 5800 calls answered |
| Can we replace the fleet CA in a running fleet? | replaced it with a new key, in three steps | no call failed |

## What it costs

Measured by hand, with both clusters on one machine:

| Cost | How much |
|------|----------|
| Two gateways on the way | 0.55 ms for a call, against 0.13 ms directly inside a cluster. A real network adds its own time |
| The caller check | about 0.04 ms of it |
| DNS | 8 lookups for a call instead of 2, answered inside the cluster. `ndots: 2` in the pod's `dnsConfig` avoids it |

## Two real clusters, far apart

One at home behind NAT, one in a data centre; k3s on both, the same address range on both, about 170 ms for a round trip over the internet:

| Question | What we saw |
|----------|-------------|
| What does MilkyDNS add to the distance? | about 6 ms: a call took 175 ms |
| Does distance slow DNS down? | no: 1 to 2 ms, because no question leaves the cluster. Locally, with up to 700 ms of added lag, it stayed at 1 ms |
| Is it steady? | 900 calls each way, one a second: none failed |
| What can the internet read? | neither the service's name nor the content |
| What does the first call after a pause cost? | three round trips: Traefik closes a connection after 90 quiet seconds |
| What if the link is cut without a sign? | calls wait until the caller gives up, and work again up to a minute after the link is back. We want to [do better]({{ site.repo_url }}/blob/main/development-docs/rfc/005-far-apart.md) |

## See it yourself

| You are | Start with |
|---------|------------|
| curious | [Try it on your machine](guides/try-it-locally.md): two clusters, and every behaviour one at a time |
| in a platform team | [Join a cluster](guides/join-a-cluster.md), and [Certificates](certificates.md) |
| in an application team | [Share a service](guides/share-a-service.md) |

The first experiments are still in the repository. They need no Crossplane and no MilkyDNS, only standard objects that you can read, so they show what the kinds do for you:

| Experiment | Asks | Needs |
|------------|------|-------|
| [`poc/way-out`]({{ site.repo_url }}/tree/main/poc/way-out) | can a pod that knows only a name call a service in another cluster? | two small clusters, about 80 seconds |
| [`poc/caller-check`]({{ site.repo_url }}/tree/main/poc/caller-check) | can Traefik let in only the clusters that a service allows? | one small cluster, about a minute |

```bash
poc/caller-check/run.sh
poc/way-out/run.sh
```

Each prints one line per question, `PASS` or `FAIL`, and removes its clusters. What the kinds do is tested the same way, by `make e2e`.

## What we have not proven yet

- managed clusters, and clusters behind a cloud's load balancer
- heavy load, and several copies of Traefik
- upgrading MilkyDNS while calls run
- the DNS step on [some distributions](guides/forward-dns.md#what-was-tried)
- OpenBao with storage, unsealing and several copies: only its dev mode was used
