<p align="center">
  <img src="docs/assets/images/logo.png" alt="MyProject" width="160">
</p>

<p align="center">
  <a href="https://github.com/my-org/myproject/actions/workflows/ci.yaml"><img alt="CI" src="https://github.com/my-org/myproject/actions/workflows/ci.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/my-org/myproject/actions/workflows/e2e.yaml"><img alt="E2E" src="https://github.com/my-org/myproject/actions/workflows/e2e.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/my-org/myproject/actions/workflows/ci.yaml"><img alt="Coverage" src="https://img.shields.io/endpoint?url=https://my-org.github.io/myproject/badges/coverage.json"></a>
  <a href="https://github.com/my-org/myproject/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/my-org/myproject?include_prereleases&sort=semver"></a>
  <a href="https://my-org.github.io/myproject/"><img alt="Docs" src="https://github.com/my-org/myproject/actions/workflows/pages.yml/badge.svg?branch=main"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/my-org/myproject"></a>
</p>

**One line that says what MyProject does.**

MyProject is a [Crossplane](https://www.crossplane.io/) Configuration: every resource is a kind in the `myproject.example.com` API group.

## Kinds

| Kind | What it does |
|---|---|

## Quick start

On a cluster with Crossplane v2.5 or newer:

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Configuration
metadata:
  name: myproject
spec:
  package: ghcr.io/my-org/myproject:vX.Y.Z   # a version from the releases
```

From source, on a local kind control plane: `make run` (the `crossplane` CLI v2.5.0 and Docker), then `make e2e`; `make stop` removes it.

## Documentation

[my-org.github.io/myproject](https://my-org.github.io/myproject/) — getting started, guides and one reference page per kind.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md); for agents, [AGENTS.md](AGENTS.md). Decisions and plans live in [`development-docs/`](development-docs/README.md).

## License

[Apache-2.0](LICENSE)
