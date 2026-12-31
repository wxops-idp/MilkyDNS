# RFCs

Lifecycle: Draft → Accepted → Implemented (or Declined, Withdrawn). Discuss in a GitHub issue first; copy [`TEMPLATE.md`](TEMPLATE.md); number in order.
The `Status` column is what's next.

| RFC | Proposal | Status |
|---|---|---|
| [001](001-first-version.md) | Call a service in another cluster by name: `XFleet`, `XCluster`, `XServiceExport` | Accepted — phase 4: tried on two real clusters; next: v0.1.0-rc.2, then v0.1.0 |
| [002](002-perauth.md) | Log in once, reach every cluster: MilkyDNS with PerAuth | Draft — waits for RFC-001 |
| [003](003-one-name-many-clusters.md) | One name for a service that runs in several clusters | Draft — pools of clusters; after v0.1.0, its experiment can come sooner |
| [004](004-machines-outside.md) | Machines outside the clusters: virtual machines, CI runners, laptops | Draft — after v0.1.0; its experiment can come sooner |
| [005](005-far-apart.md) | Clusters far apart, and services that know who calls | Draft — from the results of phase 4; after v0.1.0 |
