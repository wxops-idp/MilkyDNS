---
title: "Demo: secrets"
parent: Guides
nav_order: 8
description: "External Secrets in one cluster reads one secret from OpenBao in another, without a stored password."
---

# Demo: secrets
{: .no_toc }

OpenBao runs in cluster `gpu`. External Secrets in cluster `a` reads one secret from it, and brings it to two namespaces. No password is stored anywhere in `a`.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

> [!WARNING]
>
> This OpenBao runs in dev mode: everything is in memory, and lost at a restart. It is for learning, never for real secrets.

You need what [the first demo](demo-web-server.md#before-you-begin) needs, and Helm, `openssl` and Python 3.

## Step 1. Set it up

```bash
secrets/setup.sh gpu gpu a a
```

The four words are the context and the name of the cluster with OpenBao, then of the one that reads. It takes about a minute.

## Step 2. See it arrive

```bash
kubectl --context a get secret shared -n demo-secrets-one
kubectl --context a get secret shared -n demo-secrets-two
```

A change in OpenBao arrives in both within about 15 seconds: that is the `refreshInterval` of the example.

## Two doors, one after the other

| Door | Asks | Decided by |
|------|------|------------|
| MilkyDNS | may this **cluster** call OpenBao? | `allowedClusters` |
| OpenBao | which **workload** is it, and what may it read? | a login with a ServiceAccount's token |

OpenBao knows the public key with which cluster `a` signs its tokens. It never has to call `a`, and the login opens one path only. We tried another ServiceAccount, another audience,
the same name in another cluster, and another path: all refused.

This is the pattern for every service that must know more than the cluster.

## Good to know

- **OpenBao away, or `a` off the list:** the Secrets stay, with their last value. The next refresh after it is back brings the new one.
- **Both Traefiks can read the secret.** Mutual TLS is between the clusters; inside each one it is [plain HTTP](../architecture.md#who-is-trusted-with-what). If that is too open for your
  secrets, do not share OpenBao this way yet.
- External Secrets uses its `vault` provider here, because OpenBao speaks the same API.

## Remove it

```bash
kubectl --context a delete clusterexternalsecret/demo-shared clustersecretstore/demo-openbao
kubectl --context a delete namespace demo-secrets-one demo-secrets-two
helm --kube-context a -n demo-external-secrets uninstall external-secrets
helm --kube-context gpu -n demo-openbao uninstall openbao
kubectl --context a delete namespace demo-external-secrets
kubectl --context gpu delete namespace demo-openbao
```
