# ADRs

Lifecycle: Proposed → Accepted → (Superseded by ADR-NNN). Copy [`TEMPLATE.md`](TEMPLATE.md); number in order.

| ADR | Decision | Status |
|---|---|---|
| [001](001-project-shape.md) | One Crossplane Project, built with the `crossplane` CLI v2.5.0; the API is a hand-written `definition.yaml`; logic in embedded functions | Accepted |
| [002](002-l7-only.md) | Connect clusters at L7 only, HTTP and gRPC first, by configuring existing projects | Accepted |
| [003](003-traefik-gateway.md) | Traefik first, for its middleware; Envoy Gateway next, once the concept is proven | Accepted |
| [004](004-caller-check.md) | The caller check is a small Traefik plugin that reads the verified certificate | Accepted |
| [005](005-names.md) | A service is called `<service>.<namespace>.<cluster>.<zone>`, and every name leads to the local gateway | Accepted |
| [006](006-pull-only.md) | Every cluster pulls the member list from the hub; the hub never writes to a cluster | Accepted |
| [007](007-joining-and-certificates.md) | A static fleet CA starts the fleet and backs it up; cert-manager with OpenBao is recommended for renewal, never required | Accepted |
| [008](008-cluster-availability.md) | Every cluster checks that it can reach its peers securely, and shows the result | Accepted |
| [009](009-fleet-server.md) | The hub serves the member list with a small server of our own | Accepted |
