---
title: Home
layout: default
nav_order: 1
permalink: /
description: "Replace with one or two sentences about the project: shown in search results and link previews."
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

## What you can do

<!-- Replace the cards with the 3-6 things a reader comes for. Cards can be links (<a class="brand-card" href>). -->
<div class="brand-cards">
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/getting-started.md %}">
    <strong>Get started</strong>
    <span>Install the project and run it for the first time in a few minutes.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/guides/index.md %}">
    <strong>Guides</strong>
    <span>Step-by-step tasks: configure, operate and extend the project.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/reference/index.md %}">
    <strong>Reference</strong>
    <span>One page per kind: an example, every field and its status.</span>
  </a>
</div>

## Quick start

On a cluster with Crossplane v2.5 or newer, install a release (`vX.Y.Z`, from the [releases]({{ site.repo_url }}/releases)):

```bash
kubectl apply -f - <<EOF
apiVersion: pkg.crossplane.io/v1
kind: Configuration
metadata:
  name: milkydns
spec:
  package: ghcr.io/wxops-idp/milkydns:vX.Y.Z
EOF
kubectl wait configuration/milkydns --for=condition=Healthy --timeout=10m
```

Or build it from source on a local control plane: `make run`.
