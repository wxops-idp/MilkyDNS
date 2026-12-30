---
title: Getting started
description: "Install MilkyDNS on a cluster with Crossplane, and create a first resource."
nav_order: 2
has_children: true
---

# Getting started
{: .no_toc }

Install the Configuration package, then create a first resource.
{: .fs-5 .fw-300 }

New here? Read these first, a few minutes each:

| Page | Answers |
|------|---------|
| [What is MilkyDNS](what-is-milkydns.md) | is this for me? |
| [Concepts](concepts.md) | which words do I need? |
| [Architecture](architecture.md) | what runs where, and what happens when it stops? |
| [Certificates](certificates.md) | how do clusters trust each other? |
| [The caller check](caller-check.md) | what does the plugin in the gateway do, and why? |
| [Why CoreDNS, and the other parts](why-coredns.md) | what is it made of, and where do the ideas come from? |
| [How it works, and the proof](how-it-works.md) | why should I believe it? |

1. TOC
{:toc}

## Requirements

| Tool | Version |
|------|---------|
| Kubernetes | 1.34 or newer |
| Crossplane | v2.5 or newer |
| Traefik | v3.8 or newer, [upgraded together with Gateway API](#traefik-and-gateway-api-belong-together) |
| Gateway API | v1.7.0, standard channel |

## Install

> [!NOTE]
>
> v0.1.0 is being prepared. Until it is out, use the newest release candidate from the [releases]({{ site.repo_url }}/releases).

```bash
VERSION=vX.Y.Z   # the newest one

# Crossplane needs permission for what MilkyDNS creates, and the namespace it works in
DEPLOY=https://raw.githubusercontent.com/wxops-idp/MilkyDNS/$VERSION/deploy
kubectl apply -f $DEPLOY/namespace.yaml -f $DEPLOY/crossplane.yaml

# The platform team's roles, wxops:platform-admin and wxops:platform-view. Bind them with a ClusterRoleBinding
kubectl apply -f $DEPLOY/roles.yaml

kubectl apply -f - <<EOF
apiVersion: pkg.crossplane.io/v1
kind: Configuration
metadata:
  name: milkydns
spec:
  package: ghcr.io/wxops-idp/milkydns:$VERSION
EOF
kubectl wait configuration/milkydns --for=condition=Healthy --timeout=10m
kubectl wait functions --all --for=condition=Healthy --timeout=5m   # they are ready a little later
```

## Check it

```bash
kubectl api-resources --api-group=wxops.cloud # show full of `wxops.cloud` api installed in your cluster
kubectl get configuration milkydns            # INSTALLED True, HEALTHY True
kubectl get xrd                               # one per kind, all ESTABLISHED
kubectl get functions                         # MilkyDNS's functions, all HEALTHY
```

## Add the caller check to Traefik

Only in clusters that **share** services; a cluster that only calls others does not need it. [What it is, and why](caller-check.md). Traefik must be v3.8 or newer.

### Traefik and Gateway API belong together

Traefik v3.8 is the first version that can ask callers for a certificate, and show its own to another cluster, with Gateway API. It needs Gateway API v1.7.0. See what you have:

```bash
helm list -A | grep traefik   # APP VERSION: v3.8 or newer
kubectl get crd gateways.gateway.networking.k8s.io -o yaml | grep bundle-version   # v1.7.0
```

If one of them is older, upgrade **both, Gateway API first.** The commands of the next two steps do it. Read
[Traefik's migration notes](https://doc.traefik.io/traefik/migrate/v3/) too if you use Traefik for other things.

> [!WARNING]
>
> Do not use `helm upgrade --reuse-values` to go to a newer chart. It keeps the old chart's defaults, and stops with
> `nil pointer evaluating interface {}.forwardingTimeouts`. Give your values as a file, as below, or use `--reset-then-reuse-values`.

### Install it

**First, Gateway API's own definitions,** if they are missing or older. Without them the upgrade below fails:

```bash
kubectl apply --server-side -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml
```

**Traefik is installed with Helm already.** Keep your values, and add one file. The commands say `-n traefik`: use the namespace that `helm list -A` shows, on k3s often `kube-system`.

```bash
CHART=43.4.0   # brings Traefik v3.8.3. If you have a newer one, keep yours
helm -n traefik get values traefik -o yaml > current-values.yaml  # what you set yourself

curl -fLO https://raw.githubusercontent.com/wxops-idp/MilkyDNS/$VERSION/deploy/traefik/callercheck.yaml
helm upgrade traefik traefik --repo https://traefik.github.io/charts --version $CHART -n traefik \
  -f current-values.yaml -f callercheck.yaml
kubectl -n traefik rollout status deploy/traefik
```

**You keep your values in Git.** Put `callercheck.yaml` beside them, and name it as one more values file, after your own. It sets only `providers.kubernetesGateway.enabled`,
`experimental.abortOnPluginFailure` and `experimental.localPlugins.callercheck`.

**Check it.** Traefik does not start with a broken plugin, so the rollout must finish, and this must print the plugin's name:

```bash
kubectl -n traefik get deploy traefik -o yaml | grep -o 'callercheck.moduleName=.*'
```

The real proof comes with your first [shared service](guides/share-a-service.md): `PROTECTED True` means that the plugin refused a call.

> [!WARNING]
>
> Traefik restarts. With one copy of it, your sites are away for a moment.

> [!NOTE]
>
> The chart now also creates a `Gateway` of its own, `traefik-gateway`. It does not disturb MilkyDNS. If you do not use it, add `--set gateway.enabled=false`.
>
> Tested with Traefik's own chart, version 43.4.0, on kind and on k3s. The Traefik that k3s installs by itself is configured by a `HelmChartConfig`, which is not tested yet.

## From source

To see it work first, `make demo` starts two local clusters and shares a service between them: [the README]({{ site.repo_url }}#see-it-work) has what it needs.

With the `crossplane` CLI v2.5.0, Go 1.26 and Docker: `make run` builds the project and runs it on a local kind control plane; `make stop` removes it.

## Uninstall

In this order, in the cluster that leaves:

1. On the hub, take the cluster off the `XFleet`.
2. Remove the block for the zone from the [cluster's DNS](guides/join-a-cluster.md#step-5-forward-the-fleets-names).
3. Delete the resources while Crossplane and MilkyDNS still run, because they clean up what was created:

   ```bash
   kubectl delete xserviceexport -A --all --cascade=foreground
   kubectl delete xcluster,xfleet --all --cascade=foreground
   ```

4. Delete MilkyDNS. Its functions do not go with the Configuration:

   ```bash
   kubectl delete configuration milkydns
   kubectl get functions -o name | grep milkydns | xargs kubectl delete
   kubectl delete clusterrole wxops:piece:milkydns-read wxops:piece:milkydns-write
   kubectl delete -f $DEPLOY/crossplane.yaml -f $DEPLOY/namespace.yaml
   ```

> [!WARNING]
>
> The last line deletes the namespace `milkydns-system`, with the cluster's key and certificate. Your Services, Traefik and Crossplane stay. So do
> `wxops:platform-admin` and `wxops:platform-view`, because other W'xOps projects use them too.

**On the hub, this ends the fleet's list.** The other clusters keep calling each other with the last one they pulled, but none can join, leave or move.

## Next steps

- [Join a cluster]({{ site.baseurl }}{% link docs/guides/join-a-cluster.md %}): from here to the first call by name
- [Share a service]({{ site.baseurl }}{% link docs/guides/share-a-service.md %}): one resource in your own namespace
- [Reference]({{ site.baseurl }}{% link docs/reference/index.md %}): every kind
- [Guides]({{ site.baseurl }}{% link docs/guides/index.md %}): common tasks
