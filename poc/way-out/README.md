# Proof: the way out

**Question:** can a pod that knows only a name, and nothing about certificates, call a service in another cluster through its own Traefik?

**Answer:** yes, with standard Gateway API objects and no code. In the docs: [How it works, and the proof](../../docs/docs/how-it-works.md). The way in is the [caller check](../caller-check/README.md), reused here.

## Run it

Needs Docker, kind, helm, kubectl and openssl. About 80 seconds, on two temporary kind clusters with their own kubeconfigs.

```bash
./run.sh
ROUTES=IngressRoute ./run.sh   # cluster a without Gateway API
KEEP=1 ./run.sh   # keeps both clusters; delete them with: kind delete clusters milkydns-a milkydns-gpu
```

## What is set up

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        POD["Pod: curl"] -->|"1. DNS"| D["Cluster DNS, then our CoreDNS"]
        POD -->|"2. plain HTTP"| TA["Traefik a"]
    end
    subgraph G["Cluster gpu"]
        TG["Traefik gpu + plugin"] --> S["whoami, gRPC"]
    end
    TA ==>|"3. mTLS, as cluster a"| TG
```

One peer takes four objects in the calling cluster, whatever the number of services it exports:

| Object | Says |
|---|---|
| `Service` without a selector, and its `EndpointSlice` | the address of the peer's gateway |
| `BackendTLSPolicy` | the name it must prove, and the fleet CA |
| `HTTPRoute` for `*.gpu.wxops.internal` | every name of that cluster goes there |

The certificate to present is set once, on the `Gateway` (`tls.backend.clientCertificateRef`).

## Scenarios

| Scenario | Expected |
|---|---|
| Any fleet name, from a pod | the address of its own gateway |
| A service that allows `a` | 200, and `Host` unchanged |
| A service that does not allow `a` | 403 |
| A service that is not exported, or a cluster that is not in the fleet | 404 |
| A peer that proves another name than expected | 500, and it gets no request |
| A 20 MB upload | arrives whole |
| A gRPC call | works, with its trailers |
| Another member asking this gateway to reach a third cluster | 404 |
| The plain HTTP listener | has no port outside the cluster |
| The cluster's certificate is replaced | used without a restart |
| The peer is down, then back | 502, then 200 |

## Results

2026-12-27, Traefik v3.8.3, Kubernetes v1.36.4: all 15 checks pass, and the same 15 with `IngressRoute` in cluster `a`. A standard `Ingress` cannot do it: its wildcard covers one part of a name, and `<service>.<namespace>` is two. Measured once by hand, both clusters on one machine:

- **Latency:** 0.55 ms through both gateways, against 0.13 ms for a direct call inside `gpu` (median of 2900). A real network adds its own round trip.
- **Certificate:** a new one was in use 0.8 s after its Secret changed.
- **DNS:** one call makes 8 lookups instead of 2. Our names have four dots and pods default to `ndots:5`, so the search domains are tried as well.

**Not covered:** clusters on different networks, streaming for minutes, load, several replicas, renewal through OpenBao. kind has
no hook for a stub domain, so `run.sh` edits the `coredns` ConfigMap.
