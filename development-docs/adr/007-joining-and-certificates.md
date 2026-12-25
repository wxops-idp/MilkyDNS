# ADR-007: The first certificate is signed by hand; after that, cert-manager renews it through OpenBao over mTLS

## Status

Accepted — 2026-12-25

## Context

Every hub route requires a client certificate, and a new cluster has none. Something outside the fleet must vouch for it once.

## Decision

**Joining, once.** An administrator creates the key and a signing request in the new cluster, adds the cluster to the `XFleet`, signs the request on the
hub, and stores the certificate and the fleet CA in the cluster. The private key never leaves it.

**Renewing, automatic.** cert-manager in the cluster logs in to OpenBao with its current certificate and gets the next one.

**The certificate**

| Field | Value |
|---|---|
| SAN, URI | `spiffe://<trust domain>/cluster/<name>`, exactly one: the only name the caller check trusts |
| CN | `<name>`: for gateways that can only match the subject, never used by ours |
| SAN, DNS | `gw.<name>.<zone>`, if the cluster exports: what a caller expects from the gateway |
| Usage | client, and server if the cluster exports |
| Lifetime | 30 days, renewed after 20 |

- OpenBao has one role per cluster, which signs that cluster's names only.
- The hub's gateway passes TLS through to OpenBao, which must see the certificate itself.
- `XCluster` names an `issuerRef`, so another CA can take OpenBao's place.

Not chosen: a login with a ServiceAccount token (needs a hub route without mTLS), and a CA per cluster (a stolen one could sign other clusters' names).

## Consequences

- A cluster offline for more than 10 days at the wrong moment must be joined again by hand.
- **Leaving:** removing the entry from the `XFleet` removes the routes to that cluster within about a minute. Its own calls are refused where it is no longer
  in `allowedClusters`; elsewhere its certificate works until it expires, unless exports are also checked against the member list.
- A stolen fleet CA is the whole fleet. Replacing it needs a period in which every cluster trusts both.
- A renewed certificate is used without restarting Traefik ([measured](../../poc/way-out/README.md)).

To prove in RFC-001 phase 3: cert-manager logs in with the certificate it is about to replace, several times in a row. If that fails, the ServiceAccount
login is the fallback, and the kinds do not change.
