---
title: Home
layout: default
nav_order: 1
permalink: /
description: "Call a service in another Kubernetes cluster by its name, over mutual TLS, without joining the clusters' networks. Built on Crossplane, Traefik and CoreDNS."
---

<div class="brand-hero">
  <img src="{{ '/assets/images/logo.png' | relative_url }}" alt="{{ site.title }} logo">
  <div>
    <h1>{{ site.title }}</h1>
    <p class="brand-tagline">{{ site.tagline }}</p>
    <a href="{{ site.baseurl }}{% link docs/getting-started.md %}" class="btn btn-primary fs-5 mr-2">Get started</a>
    <a href="{{ site.baseurl }}{% link docs/reference/index.md %}" class="btn fs-5 mr-2">Reference</a>
    <a href="{{ site.repo_url }}" class="btn fs-5">GitHub</a>
  </div>
</div>

<!-- Badges for the repository in _config.yml repo_url: the workflows, the coverage the Pages workflow publishes, the latest release, the licence. -->
{% assign gh = site.repo_url | remove: "https://github.com/" %}
<p class="brand-badges">
  <a href="{{ site.repo_url }}/actions/workflows/ci.yaml"><img alt="CI" src="{{ site.repo_url }}/actions/workflows/ci.yaml/badge.svg?branch=main"></a>
  <a href="{{ site.repo_url }}/actions/workflows/e2e.yaml"><img alt="E2E" src="{{ site.repo_url }}/actions/workflows/e2e.yaml/badge.svg?branch=main"></a>
  <a href="{{ site.repo_url }}/actions/workflows/ci.yaml"><img alt="Coverage" src="https://img.shields.io/endpoint?url={{ site.url }}{{ site.baseurl }}/badges/coverage.json"></a>
  <a href="{{ site.repo_url }}/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/{{ gh }}?include_prereleases&sort=semver"></a>
  <a href="{{ site.repo_url }}/actions/workflows/pages.yml"><img alt="Docs" src="{{ site.repo_url }}/actions/workflows/pages.yml/badge.svg?branch=main"></a>
  <a href="{{ site.repo_url }}/blob/main/LICENSE"><img alt="License" src="https://img.shields.io/github/license/{{ gh }}"></a>
</p>

Call a service in another Kubernetes cluster by its name. The clusters keep their own networks, every call is encrypted, and only the clusters you choose get in.
{: .fs-5 .fw-300 }

## What you get from MilkyDNS

- **Sharing a service takes one resource.** It names the port and the clusters. Nobody touches a certificate, a gateway or DNS. [Share a service]({{ site.baseurl }}{% link docs/guides/share-a-service.md %})
- **Protection you can see.** A service says that it is protected only after a call that must be refused was refused. [The proof]({{ site.baseurl }}{% link docs/how-it-works.md %})
- **Mutual TLS between clusters.** Each one proves who it is with a certificate. A header or an address proves nothing. [Certificates]({{ site.baseurl }}{% link docs/certificates.md %})
- **No hub in the way.** Calls go straight from cluster to cluster, and go on while the hub is down. [Architecture]({{ site.baseurl }}{% link docs/architecture.md %})
- **A hub without keys to your clusters.** They pull what they need. The hub never writes to them, and can take access away but not give it.
- **Nothing exotic to learn.** Crossplane, Traefik, CoreDNS and ordinary Kubernetes objects: no sidecar, no tunnel, no joined network.

## See it work

Real commands on two new clusters, from nothing to a refused stranger. The waiting is cut out.

<video class="brand-video" controls muted loop playsinline preload="none" poster="{{ '/assets/images/milkydns-demo.jpg' | relative_url }}" aria-label="Two clusters join; a pod in a calls a service in gpu by its name: 404 while nothing is shared, 403 while a is not allowed, then 200; a stranger without a certificate is refused">
  <source src="{{ '/assets/images/milkydns-demo.mp4' | relative_url }}" type="video/mp4">
</video>

On your own machine: `make demo`, from [a copy of the repository]({{ site.repo_url }}#see-it-work), in about 5 minutes.

## The whole picture

<a href="{{ '/assets/images/milkydns-general.png' | relative_url }}"><img class="brand-picture" src="{{ '/assets/images/milkydns-general.png' | relative_url }}" alt="A hub with the member list, and two clusters: a pod in one calls a service in the other, from Traefik to Traefik over mutual TLS"></a>

The hub only keeps the member list. Calls go from Traefik to Traefik, and never through the hub.
[Architecture]({{ site.baseurl }}{% link docs/architecture.md %}) explains every part.

## Where to start

### The story

New here? Why it exists, what it is made of, and why you can believe it.

<div class="brand-cards">
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/what-is-milkydns.md %}">
    <strong>What is MilkyDNS</strong>
    <span>A GPU in one cluster, an application in another: the problem, and whether this is for you.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/why-coredns.md %}">
    <strong>Why CoreDNS, and the other parts</strong>
    <span>How a name comes back into your cluster, and the work that inspired us.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/how-it-works.md %}">
    <strong>How it works, and the proof</strong>
    <span>The questions teams ask before they trust it, and what we saw when we tried.</span>
  </a>
</div>

### The guides

You have clusters to connect. One goal per page, from the first command to the check.

<div class="brand-cards">
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/join-a-cluster.md %}">
    <strong>Join a cluster</strong>
    <span>Certificate, gateway and DNS, once per cluster.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/share-a-service.md %}">
    <strong>Share a service</strong>
    <span>One resource, in the service's own namespace.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/managed-certificates.md %}">
    <strong>Move to managed certificates</strong>
    <span>Let cert-manager and OpenBao renew them, and go back whenever you like.</span>
  </a>
</div>

Then four demos between two clusters: [a web server]({{ site.baseurl }}{% link docs/guides/demo-web-server.md %}),
[central monitoring]({{ site.baseurl }}{% link docs/guides/demo-monitoring.md %}), [secrets]({{ site.baseurl }}{% link docs/guides/demo-secrets.md %}) and
[Argo CD Agent]({{ site.baseurl }}{% link docs/guides/demo-argocd-agent.md %}).

### Explore

You learn by trying, and by looking inside.

<div class="brand-cards">
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/try-it-locally.md %}">
    <strong>Try it on your machine</strong>
    <span>Two local clusters, and every behaviour one at a time.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/architecture.md %}">
    <strong>Architecture</strong>
    <span>What runs where, who connects to whom, and what happens when a part stops.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/caller-check.md %}">
    <strong>The caller check</strong>
    <span>The small plugin that decides which cluster may call which service.</span>
  </a>
</div>

Looking something up? The [Reference]({{ site.baseurl }}{% link docs/reference/index.md %}) has every kind and field, and
[Troubleshooting]({{ site.baseurl }}{% link docs/troubleshooting.md %}) starts from what you see.

> [!NOTE]
>
> v0.1.0 is being prepared: use the newest [release candidate]({{ site.repo_url }}/releases).
