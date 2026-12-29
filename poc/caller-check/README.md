# Proof: the caller check

**Question:** can Traefik let in only the clusters a service allows, and refuse every other member of the same fleet?

**Answer:** yes, with a small Traefik plugin. In the docs: [How it works, and the proof](../../docs/docs/how-it-works.md). This is RFC-001 phase 0; the decision and its alternatives are in
[ADR-004](../../development-docs/adr/004-caller-check.md).

## Run it

Needs Docker, kind, helm, kubectl, openssl and Go. It takes about a minute, on a temporary kind cluster with its own kubeconfig.

```bash
(cd ../../components/callercheck && go test ./...)   # the rules alone, no cluster
./run.sh                       # everything, through a real Traefik
KEEP=1 ./run.sh                # the same, and keeps the cluster to explore
```

## What is set up

One cluster plays `gpu`, the owner of the services. The callers are `curl` with different certificates.

```mermaid
flowchart LR
    A["a: allowed"] --> T
    B["b: a member, not allowed"] --> T
    N["no certificate"] --> T
    F["claims to be a, signed by a stranger"] --> T
    T["Traefik<br/>1. is the certificate from the fleet CA?"] --> P["Plugin<br/>2. is this cluster allowed?"]
    P --> M["Team middleware<br/>3. adds a header"] --> S["whoami"]
```

SNI names the gateway and `Host` names the service, as MilkyDNS plans.

## Scenarios

| Scenario | Expected | Where it is decided |
|---|---|---|
| Cluster `a`, allowed, over HTTP/2 and HTTP/1.1 | 200 | plugin |
| Cluster `b`, a valid certificate but not on the list | 403 | plugin |
| `b` sends a forged certificate header naming `a` | 403 | plugin: it never reads headers |
| `a` and `b` signed by an automation CA, itself signed by the fleet CA | 200 and 403, as if signed by hand | Traefik, then plugin |
| A service with an empty list | 403 for everyone | plugin |
| No certificate | refused in the TLS handshake | Traefik |
| The name `a`, signed by another CA | refused in the TLS handshake | Traefik |
| A route whose middleware is missing | 404, never open | Traefik |
| A name nobody exported | 404 | Traefik |
| The team's own middleware | runs for `a`, not for `b` | order of the route's filters |
| The service reads `Host` | its own name, unchanged | Traefik |

The main scenarios are repeated through a standard `Ingress`, with three more beside it:

| Scenario | Expected |
|---|---|
| SNI names the gateway, or the service | both work |
| An ordinary public `Ingress` on the same Traefik | 200, still without a certificate |
| Using the public name to reach an exported service | 421, through `Ingress` and through `HTTPRoute` |

The unit tests add what is hard to stage in a cluster: a certificate with two names, another trust domain, an unverified certificate, a wildcard in the list.

## Results

2026-12-27, Traefik v3.8.3, Kubernetes v1.36.4, one node: all 23 checks pass on Traefik's default plugin interpreter. They also passed on
Yaegi v2, before the automation CA was added.

Measured once by hand, not part of `run.sh`:

- about 0.04 ms added per request (median of 5000, against the same route without the plugin)
- a cluster taken off the list was refused 67 ms later, on a connection already open
- with `abortOnPluginFailure`, Traefik does not start when the plugin is broken

**Not covered:** the way out from the calling cluster and gRPC, both in [the other proof](../way-out/README.md); the Traefik bundled with k3s, load, several gateway replicas.

## Develop

| File | What it is |
|---|---|
| `../../components/callercheck/callercheck.go` | the plugin: read the certificate's name, look it up in the list |
| `../../components/callercheck/callercheck_test.go` | the rules, one test name each |
| `../../components/callercheck/.traefik.yml` | the manifest Traefik needs to load it |
| `certs.sh` | the fleet CA, a stranger's CA, and one certificate per caller |
| `../../deploy/traefik/callercheck.yaml` | the plugin as Helm values: `make traefik-values` after a change |
| `values.yaml` | the rest of Traefik's install configuration |
| `manifests.yaml`, `ingress.yaml` | the services, through Gateway API and through `Ingress` |
| `test.sh` | the scenarios above |
| `run.sh` | puts it all together |

A Traefik plugin is a plain Go package that Traefik interprets when it starts. There is nothing to compile, and no SDK. It exports:

- `Config` and `CreateConfig()`: the settings of the `Middleware`, `trustDomain` and `allowedClusters`
- `New()`: checks the settings and prepares the list
- `ServeHTTP()`: called on every request; answers 403, or passes the request on

To change a rule:

1. Add a case to `callercheck_test.go`, then change `callercheck.go`. Use the standard library only.
2. Run `go test ./...`. It does not prove that Traefik's interpreter accepts the code.
3. Add the scenario to `test.sh` if a caller can see it, and run `./run.sh`.

To explore a kept cluster, use the `KUBECONFIG` that `run.sh` prints:

```bash
kubectl -n demo get middleware,httproute,ingress
kubectl -n traefik logs deploy/traefik | grep -i plugin
# let b in instead of a, then call again
kubectl -n demo patch middleware allow-a --type=merge -p '{"spec":{"plugin":{"callercheck":{"allowedClusters":["b"]}}}}'
kind delete cluster --name milkydns-poc
```
