# Contributing to MilkyDNS

## Set up

Install the `crossplane` CLI v2.5.0, Docker, Go 1.26 or newer (the end-to-end tests are Go whatever the functions are written in), and for the docs Ruby
with Bundler. For Python functions, Python 3.11–3.13 (`make` creates the virtualenv in `_output/venv`); for KCL functions, the
[`kcl` CLI](https://www.kcl-lang.io/docs/user_docs/getting-started/install) v0.12.

```bash
curl -sL https://raw.githubusercontent.com/crossplane/cli/main/install.sh | XP_VERSION=v2.5.0 sh   # then move ./crossplane onto your PATH
```

Install the hooks once, so a mistake fails here and not in CI:

```bash
pip install pre-commit && pre-commit install   # or: pipx install pre-commit
```

| When | What runs | About |
|---|---|---|
| each commit | unit tests, lint and format, the API reference, Traefik's values, the Conventional Commit message | 10 seconds |
| each push | the package build with `schemas/` up to date, known vulnerabilities | 40 seconds |

Each runs only when a file it checks has changed, and is the same `make` target CI runs. The first run is slower: it builds the tools. `make vuln` can still fail in CI
without a change of yours, when a new vulnerability was published: run it, then update what it names.

## The change loop

1. **Change an API** in `apis/<plural>/definition.yaml`, then `make build` to regenerate the Go bindings in `schemas/` (never edit those by hand), and
   `make reference` to regenerate its page's tables. Give every field a `description`: what it is, then `Written into:` where the value ends up.
   `make reference-check` checks it.
2. **Change behaviour** in `functions/<name>/`, which run inside Crossplane and create the objects, or in `components/<name>/`, which run in the clusters:
   the fleet server on the hub, and the caller check inside Traefik (then also `make traefik-values`). Add a unit test whose name states the behaviour — `*_test.go`, `tests/test_*.py` or `lib/*_test.k`.
   `make test`, `make lint`.
3. **Try it**: `make run` builds everything and installs it on a local control plane, with every `deploy/*.yaml`; then `make e2e-basic-setup` and
   `make e2e-basic` prove on this one cluster that each kind works, as GitHub does; `make e2e-clean` and `make stop`. For calls between clusters or certificates, use two clusters:
   [hack/e2e](hack/e2e/README.md).
4. **Document it** on the kind's page in `docs/docs/reference/`; preview with `make docs-serve`.

A new kind follows the same steps with the CLI's generators — see [AGENTS.md](AGENTS.md), rule 2.

## When the XRD installs but never becomes Established

`kubectl get xrd` shows no `ESTABLISHED`, and `kubectl get events` says the CRD is invalid — most often a CEL rule whose estimated cost exceeds the
budget. Bound every array (`maxItems`) and string (`maxLength`) a rule touches. `make crd-check` validates every definition against the current cluster
without installing anything.

## Releasing

Versions are `vX.Y.Z` (`vX.Y.Z-rc.N` for a pre-release): the git tag, the Configuration package `ghcr.io/wxops-idp/milkydns:vX.Y.Z`, the fleet server's image and the
`CHANGELOG.md` section all carry the same one. Release from an up-to-date `main`, with [git-cliff](https://git-cliff.org) installed.

A release runs no end-to-end test again: that belongs to the change ([below](#commits-and-pull-requests)). `main` must be green. Never write `[skip ci]` in its commit: that skips the
Release workflow too. Then:

```bash
make release-notes VERSION=v0.1.0   # preview the notes, written from the Conventional Commits since the last tag
make release VERSION=v0.1.0         # unit tests, CHANGELOG.md, the chore(release) commit and the annotated tag; nothing is pushed
git push origin main v0.1.0         # the Release workflow: CI on the tag, then build, push, sign and publish the GitHub release
```

For highlights, breaking changes and upgrade steps, write [`release-notes/vX.Y.Z.md`](release-notes/README.md) — required when the release has a
breaking change; it opens the GitHub release, above the changelog. `make release` commits it in the release commit, together with `CHANGELOG.md`
and any change under `docs/` and `development-docs/`; commit everything else first.

GHCR creates new packages as private: make the Configuration, its `milkydns_fn-*` function packages and `milkydns-fleet-server` public after the first release.

## Versions that Dependabot does not see

We stay on a stable version that the tests passed with, and do not follow each new one. A security fix that concerns us is the exception. Look at them before a minor release:

| Version of | Written in |
|---|---|
| CoreDNS | `apis/xclusters/definition.yaml`, the default of `spec.dns.image` |
| Traefik's chart, Gateway API, `cloud-provider-kind`, cert-manager, OpenBao | `hack/e2e/`; the first two also in `docs/docs/getting-started.md` |
| Crossplane and its CLI | `Makefile`, `crossplane-project.yaml`, `.github/workflows/`, `AGENTS.md`, this page |
| golangci-lint, govulncheck | `Makefile` |
| KCL, git-cliff | `.github/workflows/` |
| What the demos install | `examples/demos/`, `docs/docs/guides/demo-*.md` |

## Commits and pull requests

- [Conventional Commits](https://www.conventionalcommits.org/): `feat(<kind>): …`, `fix: …`, `docs: …`, `chore(ci): …`.
- **A new feature, or a change to `functions/`, `components/`, `apis/` or `deploy/`:** run `make e2e` once on your own machine before the merge, on two clusters, about 50
  minutes with the set-up. GitHub only proves the concept, with five tests on one cluster. Docs, tests and releases do not need it.
- One change per pull request. CI must be green: lint, known vulnerabilities, generated files up to date, unit tests, end-to-end tests.
- A decision worth remembering becomes an ADR, and work spanning several pull requests an RFC, in [`development-docs/`](development-docs/README.md); both
  start as a GitHub issue.
