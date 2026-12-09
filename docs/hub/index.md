---
title: Home
layout: default
nav_order: 1
permalink: /
description: "Documentation for every project: guides, references and examples, one site per project."
---

<div class="brand-hero">
  <img src="{{ '/assets/images/logo.png' | relative_url }}" alt="{{ site.title }} logo">
  <div>
    <h1>{{ site.title }}</h1>
    <p class="brand-tagline">{{ site.tagline }}</p>
  </div>
</div>

## Projects

Each project has its own docs site with its own search. Pick one to start.

{% include project_cards.html %}

## How the docs are organised

- Every project keeps its docs in its own repository and publishes them under this domain
  (`{{ site.url }}/<project>/`), so each project can grow and release on its own.
- When a major version is replaced, its docs stay available as an **archived** site, linked on the
  project card.
- Projects hosted elsewhere are linked from here and open on their own domain.
