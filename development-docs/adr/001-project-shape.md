# ADR-001: One Crossplane Project, built with the `crossplane` CLI v2.5.0, with embedded functions

## Status

Accepted — started from the W'xOps Crossplane project template.

## Context

A project of several packages, per-package versions and logic spread over unrelated tools is hard to read, debug and contribute to.

## Decision

- One Crossplane Project (`crossplane-project.yaml`), one Configuration package, one version: `vX.Y.Z`.
- One API group, `myproject.example.com`; kinds keep the `X` prefix.
- An API is its hand-written `apis/<plural>/definition.yaml` (the XRD) — not SimpleSchema, which always writes a Namespaced XRD without CEL rules. The
  CLI starts the composition and the functions' skeletons, and generates `schemas/`.
- Logic lives in embedded functions (`functions/<name>/`), in the languages listed in `spec.schemas.languages` (Go, Python or KCL), each
  unit-tested, with generated bindings from `schemas/`.

## Consequences

One install and one version for users; `schemas/` is never edited by hand and CI fails when it is out of date. The CLI's Project commands are beta.
