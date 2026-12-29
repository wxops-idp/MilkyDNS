# RFC-004: Machines outside the clusters

## Status

Draft — 2026-12-28 · not in v0.1.0; only the experiment may come sooner · no issue yet

## Summary

A virtual machine, a CI runner or an administrator's laptop wants to call `whoami.demo.gpu.wxops.internal`, as a pod can. It started as a question about DNS over TLS or HTTPS.
But a name is the smaller half: the machine also needs a way in, an identity, and a permission.

## What a machine lacks

| | A pod has | A machine needs |
|---|---|---|
| A name that resolves | the cluster's DNS, and MilkyDNS's behind it | something that answers for the zone |
| A way in | its own Traefik, which adds the cluster's certificate | somebody who does the mTLS |
| An identity | its cluster's | one of its own, that can be taken away |
| A permission | its cluster is in `allowedClusters` | the same |

## Design

A sketch. Nothing is decided before the experiment.

### Option A, preferred: a machine is a very small member

The machine runs its own small gateway, as a cluster does: a Traefik that listens on `127.0.0.1` only, adds the machine's certificate, and calls the other clusters.

```mermaid
flowchart LR
    subgraph M["Machine"]
        P["Program"] -->|"a fleet name leads to 127.0.0.1"| T["Traefik, on 127.0.0.1 only"]
    end
    subgraph G["Cluster gpu"]
        TG["Traefik, caller check"] --> S["Service"]
    end
    T ==>|"mTLS, as the machine"| TG
```

- **The clusters may not have to change at all.** The `XFleet` already knows members without a gateway, that only call others. The machine gets a certificate as such a member,
  and teams allow it by name.
- **Taking it away works today:** off the `XFleet`, and every export refuses it within a minute or two.
- DNS is one line on the machine: every fleet name is `127.0.0.1`. Nobody has to be asked, so nothing has to be encrypted.
- Missing: something that writes the two configurations from the member list, with no Kubernetes there. A page to follow comes before a program.

### Option B: DNS over TLS or HTTPS, and no gateway on the machine

The hub answers fleet names with the address of the target cluster's gateway. From CoreDNS's documentation, it can serve both, ask for client certificates, and forward over
both, so this needs no code of ours. The machine then connects by itself. Two things stand in the way:

- **The certificate does not match.** A program expects `whoami.demo.gpu.wxops.internal`, and the gateway proves `gw.gpu.wxops.internal`. A wildcard covers one part of a name, and
  `<service>.<namespace>` is two: each gateway would need a name for every namespace.
- **Every program needs the machine's certificate,** and each has its own way to be given one, or none.

And every lookup depends on the hub, which [ADR-006](../adr/006-pull-only.md) avoids for clusters.

### Not here

People who open a web page belong to a login, not to a fleet certificate: that is [RFC-002](002-perauth.md), or an ordinary public site.

## What it needs before it is built

- **An own kind of name.** A machine should not pass for a cluster: `spiffe://<trust domain>/machine/<name>` beside `/cluster/<name>`. The caller check knows only clusters today.
- **Short certificates.** A laptop is lost more easily than a cluster. Days, not months, and renewed through [OpenBao](../adr/007-joining-and-certificates.md) like a cluster's.
- **Nobody else on the machine's port.** On `127.0.0.1`, every program and every user of that machine can call as the machine.

## Rollout

- [ ] The experiment, in `poc/`, by hand: a container without Kubernetes, with Traefik and one line of DNS, listed in the `XFleet` as a member without a gateway.
  - does it call a service in `gpu` by name, over HTTP and gRPC, with nothing changed in the clusters?
  - is it refused by a service that does not allow it, and after it was taken off the list?
  - the same with option B: what does an ordinary `curl` say?
- [ ] Decide from the results, and write the ADR: which option, and what a machine is called.
- [ ] A guide, with a certificate that renews itself. Then, if people need it, a small program that writes the configuration.

## Open questions

1. Who needs it first: a virtual machine, a CI runner, or a laptop? They differ in who may use them, and for how long.
2. Does a team allow machines one by one, or as a group? A group is close to the pools of [RFC-003](003-one-name-many-clusters.md).
3. Is DNS over TLS wanted for another reason, such as a rule that no DNS question may cross a network in clear? Then option B's first half stands on its own.
4. A runner lives for minutes, and the member list is pulled every minute. Can it join in time?
