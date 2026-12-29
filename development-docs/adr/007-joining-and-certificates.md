# ADR-007: A static fleet CA starts the fleet and backs it up; cert-manager with OpenBao is recommended for renewal, never required

## Status

Accepted — 2026-12-26

## Context

Every connection between clusters needs a certificate from the fleet CA, and a new cluster has none: something outside the fleet must vouch for it. Short
certificates renewed automatically are safer, but a fleet that cannot start or recover without two more projects is fragile.

## Decision

**One static root.** The fleet CA is created once, when MilkyDNS is bootstrapped. Every cluster trusts it, and only it. Its key can stay offline.

**Two ways to sign, trusted alike**

| | By hand | Automatic, recommended |
|---|---|---|
| Signs | the fleet CA | OpenBao, with a CA of its own that the fleet CA signed |
| Renews | an administrator, with `openssl` | cert-manager |
| For | joining, small fleets, and backup | daily life: short certificates, nobody to remind |

**The interface is two objects** in `milkydns-system`. MilkyDNS reads them, and does not know who wrote them:

| Object | Holds | Written by |
|---|---|---|
| Secret `milkydns-cluster-tls` | the certificate, with the CA that signed it if that is not the root, and its key | an administrator or cert-manager |
| ConfigMap `milkydns-fleet-ca` | the fleet CA's certificate | an administrator, at bootstrap; automation never touches it |

They are apart because an issuer may write its own CA beside a certificate. Trusting that one would shut out every certificate signed by hand.

**Joining.** An administrator creates the key and a signing request in the new cluster, checks the name and signs with the fleet CA, adds the cluster to the
`XFleet`, stores the two objects and creates the `XCluster`. The private key never leaves the cluster. Automation can take over the Secret afterwards.

**Moving to OpenBao never touches the fleet CA.** Three events that must not be mixed up:

| Event | Who changes something | How often |
|---|---|---|
| **Move** a cluster to OpenBao, or back | that cluster only; both kinds of certificate have the same root | once, when it suits |
| **Renew** the fleet CA, with the same key | every cluster gets its new certificate; those it signed stay valid | every few years |
| **Replace** the fleet CA, with a new key | everybody, in order: trust both, replace every certificate, trust only the new one | if it was stolen or lost |

**OpenBao runs on the hub and is shared through MilkyDNS,** with an `XServiceExport`. cert-manager in each cluster logs in with a ServiceAccount token of 10 minutes, which
OpenBao checks with that cluster's public key: no password is stored, and the hub never calls a cluster. One login and one role per cluster sign only its names.

**cert-manager, not External Secrets, for this certificate.** Both can log in to OpenBao without a stored password. But cert-manager sends a signing request and keeps the
key, while External Secrets would let OpenBao make the key and send it. It also renews by the expiry date, not by a fixed interval. The `Issuer` lives in `milkydns-system`: a
`ClusterIssuer` could be used from every namespace to become this cluster. External Secrets is for what applications need, and shares the same OpenBao.

**Where the fleet CA's key lives** is the user's choice. Recommended: offline, and only OpenBao's CA is online. cert-manager on the hub can hold it instead, and renew it: then
whoever takes over the hub can sign for any cluster.

**When automation breaks,** the current certificate works until it expires. Before that, an administrator signs one with the fleet CA and replaces the
Secret. No other cluster changes anything. This is a manual step, not an automatic switch.

**Leaving does not wait for expiry.** A caller gets in only if it is in `allowedClusters` *and* still in the `XFleet`. MilkyDNS writes only the clusters
that are in both into the caller check. The hub can thus take access away, and never give it.

**Lifetimes are the user's choice.** MilkyDNS sets and enforces none; `XCluster` shows the expiry and warns before it. The guide suggests one year by hand,
and 30 days when automated, renewed after 20: 10 days to notice and repair.

**The certificate**

| Field | Value |
|---|---|
| SAN, URI | `spiffe://<trust domain>/cluster/<name>`, exactly one: the only name the caller check trusts |
| CN | `<name>`: for gateways that can only match the subject, never used by ours |
| SAN, DNS | `gw.<name>.<zone>`, if the cluster exports: what a caller expects from the gateway. On the hub also `fleet.<zone>` |
| Usage | client, and server if the cluster exports or is the hub |

## Consequences

- A fleet starts, and can always be repaired, with `openssl` and the fleet CA. Losing that key means joining every cluster again.
- Proven through Traefik and the caller check: both kinds of certificate are accepted under one root ([caller check](../../poc/caller-check/README.md)), and
  a replaced one is used without a restart ([way out](../../poc/way-out/README.md)).
  cert-manager with OpenBao works through MilkyDNS, there and back (`make e2e-automation`).
- An expired certificate cannot renew itself, because reaching OpenBao needs it. One signed by hand starts it again.
- The token crosses one stretch in clear, from cert-manager to its own Traefik. Whoever reads it there can ask for that cluster's certificate for up to 10 minutes.
- **cert-manager adopts a hand-signed certificate instead of replacing it:** it says `Ready`, and renews only near the end of that certificate's life. Moving has to be triggered,
  and checked by who signed the certificate in use.
- By hand, someone must remember to renew. An expired certificate cuts the cluster off, both ways.
- A removed cluster is refused once each peer has pulled the new list and rendered its exports again: a minute or two, or longer while the hub is down.
- There is no revocation list. A stolen certificate works until it expires, or until its cluster is removed from the `XFleet` and joins under a new name.
- Whoever signs decides who a cluster is. OpenBao needs one role per cluster, limited to that cluster's names.
- A stolen fleet CA is the whole fleet. Replacing it needs a period in which every cluster trusts both.
