# ADR-009: The hub serves the member list with a small server of our own

## Status

Accepted — 2026-12-26

## Context

Every cluster pulls one file from the hub ([ADR-006](006-pull-only.md)). Something must serve it, on the cluster that knows the whole fleet. A general web server brings
a shell, packages and features that this job does not need, and every one of them is something to patch.

## Decision

`components/fleet-server` is a Go program with the standard library only. It answers `GET /fleet.json` and `/healthz`, and refuses everything else. It does not list, write,
redirect or log what callers send. Traefik in front of it asks for the fleet certificate.

**It can do nothing else, even if it is taken over:**

- the image holds one binary: no shell, no package, no other file
- not root, a read-only filesystem, no capabilities, the default seccomp profile, limits on CPU and memory
- no ServiceAccount token
- a NetworkPolicy: only Traefik may call it, and it may call nothing

**Kept safe by us:** Go is its only dependency. `make vuln` and an image scan run in CI, the release signs the image, and updates of Go are proposed automatically.

Not chosen: nginx or another ready image (much more than needed inside), and serving the file from the Kubernetes API (it would expose the hub's API).

## Consequences

- One more image to build, sign and release. A new Go security release means a new release of ours.
- The NetworkPolicy protects only where the cluster's network enforces it.
- `spec.server.image` can name a copy in a private registry.
