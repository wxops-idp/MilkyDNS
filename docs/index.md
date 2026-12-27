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

- **Sharing a service takes one resource.** A team names the port and the clusters. It never touches a certificate, a gateway or DNS. [Share a service]({{ site.baseurl }}{% link docs/guides/share-a-service.md %})
- **Protection you can see.** A service says that it is protected only after a call that must be refused was refused. [The proof]({{ site.baseurl }}{% link docs/how-it-works.md %})
- **Mutual TLS between clusters.** Each one proves who it is with a certificate. A header or an address proves nothing. [Certificates]({{ site.baseurl }}{% link docs/certificates.md %})
- **No hub in the way.** Calls go straight from cluster to cluster, and go on while the hub is down. [Architecture]({{ site.baseurl }}{% link docs/architecture.md %})
- **A hub without keys to your clusters.** They pull what they need. The hub never writes to them, and can take access away but not give it.
- **Nothing exotic to learn.** Crossplane, Traefik, CoreDNS and ordinary Kubernetes objects: no sidecar, no tunnel, no joined network.

## In one minute

A team in cluster `gpu` shares its service with cluster `a`:

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: vllm
  namespace: ai-suite
spec:
  serviceRef:
    port: 8000
  allowedClusters:
    - a
```

Any pod in cluster `a` calls it by name, over plain HTTP:

```bash
curl http://vllm.ai-suite.gpu.wxops.internal
```

```mermaid
flowchart LR
    P["Pod in a"] -->|"plain HTTP"| TA["Traefik a"]
    TA ==>|"mutual TLS"| TG["Traefik gpu"]
    TG -->|"a is allowed"| S["vllm"]
```

## Where to start

<div class="brand-cards">
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/what-is-milkydns.md %}">
    <strong>What is MilkyDNS</strong>
    <span>The problem it solves, and whether it is for you.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/try-it-locally.md %}">
    <strong>Try it on your machine</strong>
    <span>Two local clusters, and every behaviour one at a time.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/join-a-cluster.md %}">
    <strong>Join a cluster</strong>
    <span>For the platform team: certificate, gateway and DNS, once per cluster.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/share-a-service.md %}">
    <strong>Share a service</strong>
    <span>For the application team: one resource in your own namespace.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/architecture.md %}">
    <strong>Architecture</strong>
    <span>What runs where, who connects to whom, and what happens when a part stops.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/reference/index.md %}">
    <strong>Reference</strong>
    <span>One page per kind: an example, every field and its status.</span>
  </a>
</div>

> [!NOTE]
>
> The first version is being built, and has no release yet. From source, on a local cluster: `make run`.
