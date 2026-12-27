---
title: Certificates
parent: Getting started
nav_order: 4
description: "What a cluster's certificate is for, how it is checked on every call, and what to do when it is renewed, expires or is stolen."
---

# Certificates
{: .no_toc }

A cluster's certificate says who it is. Everything between clusters depends on it, so this page shows what is in it, who checks it, and how to replace it.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## What it is for

| Without it | With it |
|------------|---------|
| anyone who reaches a gateway could call its services | only clusters signed into the fleet get a connection |
| a caller could say that it is another cluster | the name is inside the certificate, and only the holder of the key can use it |
| a wrong address could answer in a peer's place | the peer must prove its name before anything is sent |

One **fleet CA** signs one certificate for each cluster. Every cluster trusts that CA, and no other.

## What is in it

The certificate of cluster `a`, which is also the hub:

```text
issuer = wxops fleet CA
URI:spiffe://wxops.internal/cluster/a
DNS:gw.a.wxops.internal
DNS:fleet.wxops.internal
```

| Name | Says | Used for |
|------|------|----------|
| `spiffe://<trust domain>/cluster/<name>` | **who** the cluster is | deciding whether it may call a service, and join the fleet |
| `gw.<name>.<zone>` | **where** its gateway is | a caller checks that it reached the right cluster |
| `fleet.<zone>` | the hub, only there | a cluster checks that the member list comes from the hub |

### Why a SPIFFE name

[SPIFFE](https://spiffe.io) is a standard way to write *who* somebody is. MilkyDNS uses only the way to write the name: its software, SPIRE, is not needed.

- It cannot be mistaken for the name of a website.
- The trust domain keeps two fleets apart, even if both have a cluster called `a`.
- Service meshes write identities the same way.

Today it names a cluster: every workload in `a` is `a`.

## How a call is checked

```mermaid
sequenceDiagram
    participant A as Traefik in a
    participant G as Traefik in gpu
    participant P as Caller check
    participant S as whoami
    A->>G: I want gw.gpu.wxops.internal
    G->>A: certificate of gpu
    Note over A: 1. signed by the fleet CA, and really gw.gpu?
    A->>G: certificate of a, and proof of its key
    Note over G: 2. signed by the fleet CA, and not expired?
    A->>G: the request, for whoami.demo.gpu
    G->>P: the request, with the verified certificate
    Note over P: 3. may cluster a call this service?
    P->>S: yes
    P-->>A: no, 403
```

| Check | Done by | If it fails |
|-------|---------|-------------|
| 1. Is this the right peer? | Traefik in the calling cluster | nothing is sent; the pod gets a gateway error |
| 2. Is the caller in the fleet? | Traefik in the called cluster | no connection |
| 3. May it call this service? | MilkyDNS's plugin in that Traefik | 403 |

The plugin reads the name from the certificate that Traefik verified, never from a header, which anybody can write.

## When does it expire?

You decide when you sign it. `kubectl get xcluster` shows the date, and `CERTIFICATE` turns `False` when a quarter of its life is left, or 30 days if that is less. That is a warning:
everything still works. Automation renews before it, when a third is left.

```bash
kubectl get xcluster -o jsonpath='{range .items[*]}{.metadata.name} {.status.certificate}{"\n"}{end}'
```

| Lifetime | Good for |
|----------|----------|
| a year, by hand | a few clusters, and somebody who gets a reminder |
| 30 days or less, automated | many clusters, or strict rules |

> [!WARNING]
>
> There is no revocation list. A stolen certificate works until it expires, so a shorter life is safer.

## Renew it

The purpose is to replace the certificate before it expires, with no interruption: old and new are both valid, and signed by the same CA.

```mermaid
flowchart LR
    K["New key and request, in the cluster"] --> S["Signed by the fleet CA"]
    S --> R["Secret milkydns-cluster-tls replaced"]
    R --> T["Traefik uses it within seconds, no restart"]
    R --> X["XCluster shows the new date"]
```

1. Create and sign one, as in [Join a cluster, step 2](guides/join-a-cluster.md#step-2-sign-the-clusters-certificate).
2. Replace the Secret:

   ```bash
   kubectl -n milkydns-system create secret tls milkydns-cluster-tls --cert=cluster.crt --key=cluster.key \
     --dry-run=client -o yaml | kubectl apply -f -
   ```

3. Look at the date again. `Joined` stays `True`.

No other cluster changes anything.

**Automatically:** anything that writes the same Secret will do. We recommend [cert-manager](https://cert-manager.io) with [OpenBao](https://openbao.org), whose own CA is signed
by the fleet CA. The certificate signed by hand is then the way to join, and the backup if the automation fails.

## What to do when

| What happened | What you see | What to do |
|---------------|--------------|------------|
| It expires soon | `CertificateHealthy=False`, `ExpiresSoon` | renew it |
| **It has expired** | `CertificateHealthy=False`, `Expired`, and `Joined=False`. The cluster is cut off, both ways; connections that are open already go on for a while | renew it: everything works again, and nothing else is needed |
| The wrong one was stored | `BadCertificate`, `… not for cluster a` | store the right one |
| The automation stopped | the date does not move | sign one by hand with the fleet CA, and replace the Secret |
| **The key of one cluster was stolen** | nothing: it looks like the real cluster | see [below](#a-clusters-key-was-stolen) |
| A cluster leaves | | take it off the `XFleet`: every export refuses it within a minute or two |
| **The fleet CA must be replaced** | | see [below](#replace-the-fleet-ca) |

### A cluster's key was stolen

Whoever has it can call what that cluster may call. A new certificate does not help, because the old one still works. The name has to go:

1. Take the cluster off the `XFleet`. Every export refuses the old name within a minute or two, even if it is still in `allowedClusters`.
2. Sign a certificate with a **new name**, such as `gpu2`.
3. List the new name, let the cluster join again with it, and put it in `allowedClusters` where it is needed.

### Replace the fleet CA

Because it gets old, its key is lost, or it was stolen. The purpose of the order below is that at every moment, every cluster trusts what the others present:

```mermaid
flowchart LR
    A["1. Everyone trusts both: the old and the new CA"] --> B["2. Every cluster gets a certificate of the new CA"]
    B --> C["3. Everyone trusts only the new CA"]
```

1. In every cluster, put both certificates into `ca.crt` of the ConfigMap `milkydns-fleet-ca`, one after the other.
2. Sign a new certificate for every cluster, and replace its Secret.
3. In every cluster, take the old CA out of the ConfigMap.

Do not begin a step before every cluster has finished the one before. **If the CA was stolen,** do not wait: until step 3, the thief can sign a certificate for any
cluster.

> [!NOTE]
>
> Tested: joining, renewing by hand, a wrong certificate, one from another CA, and one signed by a second CA under the fleet CA. Not tested yet: replacing the fleet CA,
> and cert-manager with OpenBao.

## Look at one yourself

```bash
kubectl -n milkydns-system get secret milkydns-cluster-tls -o jsonpath='{.data.tls\.crt}' | base64 -d \
  | openssl x509 -noout -issuer -enddate -ext subjectAltName
```
