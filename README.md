<p align="center">
  <img src="docs/assets/images/logo.png" alt="MilkyDNS" width="160">
</p>

<p align="center">
  <a href="https://github.com/wxops-idp/MilkyDNS/actions/workflows/ci.yaml"><img alt="CI" src="https://github.com/wxops-idp/MilkyDNS/actions/workflows/ci.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/wxops-idp/MilkyDNS/actions/workflows/e2e.yaml"><img alt="E2E" src="https://github.com/wxops-idp/MilkyDNS/actions/workflows/e2e.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/wxops-idp/MilkyDNS/actions/workflows/ci.yaml"><img alt="Coverage" src="https://img.shields.io/endpoint?url=https://wxops-idp.github.io/MilkyDNS/badges/coverage.json"></a>
  <a href="https://github.com/wxops-idp/MilkyDNS/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/wxops-idp/MilkyDNS?include_prereleases&sort=semver"></a>
  <a href="https://wxops-idp.github.io/MilkyDNS/"><img alt="Docs" src="https://github.com/wxops-idp/MilkyDNS/actions/workflows/pages.yml/badge.svg?branch=main"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/wxops-idp/MilkyDNS"></a>
</p>

**The mysterious milkyway to connect multi-cluster each other**

MilkyDNS is a [Crossplane](https://www.crossplane.io/) Configuration: every resource is a kind in the `wxops.cloud` API group.

## Kinds

| Kind | What it does |
|---|---|
| [`XFleet`](https://wxops-idp.github.io/MilkyDNS/docs/reference/xfleet.html) | Which clusters belong together; the hub serves the list to them |
| [`XCluster`](https://wxops-idp.github.io/MilkyDNS/docs/reference/xcluster.html) | One cluster's membership: it pulls the list and shows whom it can reach |
| [`XServiceExport`](https://wxops-idp.github.io/MilkyDNS/docs/reference/xserviceexport.html) | One Service, shared with the clusters a team names |

## Quick start

On a cluster with Crossplane v2.5 or newer:

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Configuration
metadata:
  name: milkydns
spec:
  package: ghcr.io/wxops-idp/milkydns:vX.Y.Z   # a version from the releases
```

From source, on a local kind control plane: `make run` (the `crossplane` CLI v2.5.0 and Docker), then `make e2e`; `make stop` removes it.

## Documentation

[wxops-idp.github.io/MilkyDNS](https://wxops-idp.github.io/MilkyDNS/) — getting started, guides and one reference page per kind.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md); for agents, [AGENTS.md](AGENTS.md). Decisions and plans live in [`development-docs/`](development-docs/README.md).

## License

[Apache-2.0](LICENSE)
