---
title: Guides
description: "Step-by-step guides: join a cluster to the fleet."
nav_order: 3
has_children: true
permalink: /docs/guides/
---

# Guides

Task-focused pages: each one takes the reader from a goal to a verified result. Start with
[Join a cluster]({{ site.baseurl }}{% link docs/guides/join-a-cluster.md %}), with
[the one change in your cluster's DNS]({{ site.baseurl }}{% link docs/guides/forward-dns.md %}), then
[share a service]({{ site.baseurl }}{% link docs/guides/share-a-service.md %}), and later
[move to managed certificates]({{ site.baseurl }}{% link docs/guides/managed-certificates.md %}) and
[upgrade]({{ site.baseurl }}{% link docs/guides/upgrade.md %}). Or see it all at work first:
[Try it on your machine]({{ site.baseurl }}{% link docs/guides/try-it-locally.md %}).

Four demos, each between two clusters. They start with a picture, explain every step, and say when another way is better; where there is a script, it is only the short way:

| Demo | Shows |
|------|-------|
| [A web server]({{ site.baseurl }}{% link docs/guides/demo-web-server.md %}) | the first call, and a service that is also public |
| [Central monitoring]({{ site.baseurl }}{% link docs/guides/demo-monitoring.md %}) | metrics sent to one place, and what happens when it is away |
| [Secrets]({{ site.baseurl }}{% link docs/guides/demo-secrets.md %}) | one OpenBao for two clusters, without a stored password |
| [Argo CD Agent]({{ site.baseurl }}{% link docs/guides/demo-argocd-agent.md %}) | one Argo CD decides what runs in another cluster, which nobody has to reach |
