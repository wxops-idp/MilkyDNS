---
title: Upgrade MilkyDNS
description: "Take a cluster to a newer version of MilkyDNS while calls go on."
parent: Guides
nav_order: 5
---

# Upgrade MilkyDNS
{: .no_toc }

One cluster after the other, the hub first. Calls go on meanwhile, also between a cluster that has the new version and one that does not yet: Traefik and CoreDNS carry them, and an
upgrade restarts neither.

1. TOC
{:toc}

## Before you start

Read the [release notes]({{ site.repo_url }}/releases) of the new version. If they say that `deploy/` changed, apply those files first, as in [Install](../getting-started.md#install).

## Step 1. Name the new version

```bash
VERSION=vX.Y.Z   # the new one
PACKAGE=ghcr.io/wxops-idp/milkydns

kubectl patch configuration.pkg milkydns --type=merge -p "{\"spec\":{\"package\":\"$PACKAGE:$VERSION\"}}"

# until Crossplane has read it
until kubectl get lock.pkg lock -o jsonpath="{.packages[?(@.source==\"$PACKAGE\")].version}" | grep -qx "$VERSION"; do sleep 1; done
```

It now says `HEALTHY False` and `incompatible with constraint`. That is expected: this version needs its own functions, and Crossplane does not replace the old ones by itself.

## Step 2. Give it its functions

Crossplane's `Lock` lists which ones the new version needs. This sets each of MilkyDNS's three functions to it, and touches no other:

```bash
kubectl get lock.pkg lock -o jsonpath="{range .packages[?(@.source==\"$PACKAGE\")].dependencies[*]}{.package}@{.constraints}{\"\\n\"}{end}" |
while read -r image; do
  name=$(echo "$image" | sed 's|^ghcr.io/||; s|@.*||; s|/|-|; s|_||')
  kubectl patch function.pkg "$name" --type=merge -p "{\"spec\":{\"package\":\"$image\"}}"
done

kubectl wait configuration.pkg milkydns --for=condition=Healthy --timeout=5m
```

For up to 15 seconds or so the `XCluster`, `XFleet` and `XServiceExport` say `SYNCED False`. What they made stays.

## Step 3. On the hub, take the new fleet server

Its image is saved in the `XFleet`, so an upgrade does not change it. This takes the one of the new version. Leave it out if you chose an image yourself:

```bash
kubectl patch xfleet <name> --type=merge -p '{"spec":{"server":{"image":null}}}'
```

CoreDNS is the same in each `XCluster`: [Change an image](../reference/xcluster.md#change-an-image).

## Step 4. Check it

```bash
kubectl get configurationrevision.pkg            # the new version is Active and HEALTHY True
kubectl get xfleet,xcluster,xserviceexport -A    # SYNCED and READY are True
```

## Go back

The same steps with the old version. If only step 1 was done, naming the old version again is enough.

## Or let Crossplane do step 2

Crossplane can replace the functions itself when it is started with `--enable-dependency-version-upgrades`. It is an alpha feature, off by default, and works for every package in the cluster,
not only for MilkyDNS.

## What we saw

`v0.1.0-rc.1` to `v0.1.0-rc.2`, on two k3s clusters over the internet, with about three calls a second in each direction:

| | |
|---|---|
| Calls | 1156, none failed; the slowest took 0.56 s |
| Time for steps 1 and 2 | 13 s and 16 s |
| `SYNCED False` | about 15 s on the hub, 10 s on the other |
| Other packages of Crossplane in the same cluster | unchanged |
