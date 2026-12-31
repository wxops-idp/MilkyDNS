---
title: Troubleshooting
description: "From what you see, such as a 403 or a name that does not resolve, to the cause and the fix."
nav_order: 5
---

# Troubleshooting
{: .no_toc }

Start from what you see. Most causes are also in the status, in words.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Look here first

```bash
kubectl get xcluster                # in both clusters: JOINED, HUB, ROUTES and CERTIFICATE should be True
kubectl get xserviceexport -A       # where the service runs
kubectl describe xcluster <name>    # the message of each condition says what to do
```

Every reason is explained in the reference: [`XCluster`](reference/xcluster.md), [`XServiceExport`](reference/xserviceexport.md).

## A call fails

| You see | Cause | Fix |
|---------|-------|-----|
| `Could not resolve host` | the cluster's DNS does not forward the zone, or forwards it to an old address | [The name does not resolve](#the-name-does-not-resolve) |
| `403`, `this cluster may not call this service` | the calling cluster is not in `allowedClusters`, or no longer in the `XFleet` | add it where it is missing |
| `404` | the name is wrong, the service is not shared, or that cluster is not in the fleet | compare it with `HOST` in `kubectl get xserviceexport -A` |
| `421` | the other cluster changed its `routes`, and Traefik still uses the old connection | wait: it is closed after 90 seconds without a call |
| `429` | the service's own rate limit | the `Middleware` in its `extensionRefs` |
| `500` | the other gateway did not prove its name | `status.peers` of the `XCluster` says `its certificate is wrong`: see [Certificates](certificates.md#what-to-do-when) |
| `502`, `504` | the other cluster cannot be reached on port 443, or the service has no ready pod | `status.peers`, then `AVAILABLE` of the export |
| `503`, `no available server` | the service was shared a moment ago | wait two seconds |
| nothing at all, until your own timeout | the link between the clusters was cut without a sign | give every call a timeout. After the link is back, it can take a minute until calls work again |
| cut after 60 seconds | the call takes longer than that to **send**, and the calling cluster has `routes: IngressRoute` | use `routes: GatewayAPI` in the calling cluster |

`status.peers` shows how this cluster sees each of the others:

```bash
kubectl get xcluster <name> -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
```

**A peer is `Unavailable`, but calls to it work?** It is far away, and answers later than the check waits. Raise `healthCheck.timeout` in the [`XFleet`](reference/xfleet.md).

**A peer is `Unavailable` with `no answer within`, and its public address can change?** Compare it with the address in the `XFleet`, and put the new one there. If it is the hub's, change
`spec.hub.address` in the `XCluster` of every other cluster too. Calls work again after some seconds.

**The package says `incompatible with constraint` after an upgrade?** Its functions are still the old ones: [step 2 of the upgrade](guides/upgrade.md#step-2-give-it-its-functions).

## The name does not resolve

Compare the address in the cluster's DNS with the one MilkyDNS has now:

```bash
kubectl get xcluster <name> -o jsonpath='{.status.dnsAddress}{"\n"}'
kubectl -n kube-system get configmap coredns coredns-custom kube-dns -o yaml --ignore-not-found | grep -A2 wxops.internal
```

- **No block for the zone:** [add it](guides/forward-dns.md). On Talos an upgrade of Kubernetes removes it.
- **Another address:** the `XCluster` was deleted and created again, which gives its DNS a new address. Put the new one in the block.
- **The same address:** ask it directly, as in [step 5 of joining](guides/join-a-cluster.md#step-5-forward-the-fleets-names). If it answers, look for a [NodeLocal DNSCache](guides/forward-dns.md#nodelocal-dnscache).

## A cluster does not join

| `JOINED False`, with | Fix |
|----------------------|-----|
| `NoCertificate`, `NoFleetCA` | [store them](guides/join-a-cluster.md#step-3-store-them-in-the-cluster) |
| `BadCertificate` | the message says whether it expired, is another cluster's, or has another CA |
| `NeverPulled` | the hub cannot be reached on port 443: `HubReachable` says why |
| `NotListed` | add the cluster to the `XFleet` on the hub, with exactly the same name |

## A service is not shared

| `PROTECTED False`, with | Fix |
|-------------------------|-----|
| `NotServed` | load the [caller check](getting-started.md#add-the-caller-check-to-traefik) into Traefik. Nobody gets in until then |
| `Open` | **delete the export at once**, then find out what lets the call through |

- **`forbidden: User … cannot get resource "xserviceexports"`:** only `cluster-admin` and `wxops:platform-admin` may share a service: ask the platform team. See [who is trusted with what](architecture.md#who-is-trusted-with-what).
- **A message that begins with `milkydns:`** comes from the admission policy: see [what it refuses](reference/labels.md#what-the-admission-policy-refuses).

## The upgrade of Traefik stops with `nil pointer … forwardingTimeouts`

`helm upgrade --reuse-values` kept the old chart's defaults, and the newer chart has a section that they lack. Nothing was changed. Use `--reset-then-reuse-values` instead, and upgrade
[Gateway API too](getting-started.md#traefik-and-gateway-api-belong-together).

## Your own site stopped, or `FrontendValidationConflict`

Another `Gateway` uses the same port of Traefik. Give MilkyDNS [a port of its own](guides/join-a-cluster.md#beside-your-own-sites).

Still stuck? [Open an issue]({{ site.repo_url }}/issues/new/choose), with the output of the first three commands.
