# Keywords and target zone

A map for learning and for later choices: where MilkyDNS plays, the words to search for, and what could be swapped. The design is in
[concept.md](concept.md), the dependencies in [components.md](components.md).

## Target zone

| Zone | Layer | Topics |
|---|---|---|
| **Ours**: we configure it | L7, and TLS below it | service names, HTTP and gRPC routing, mTLS between gateways, who may call what |
| **Next to us**: we rely on it | L3/L4 | a gateway address that peers can reach, TCP `:443`, NetworkPolicy inside a cluster |
| **Watching**: not in v0.1.0 | L4 to L7 | raw TCP (databases), failover to the nearest cluster, identity per workload, clusters behind NAT |
| **Not ours** | L3, or another job | pod networks, VPN, BGP and OSPF, UDP, provisioning clusters, users' login (PerAuth) |

Names: `wxops.internal` is the fleet's DNS zone by default, and `clusterset.local` is reserved for the Kubernetes multi-cluster standard.

## Keywords, along one request

`Pod → CoreDNS → local gateway → remote gateway → Service`

| Step | Search for | Why it matters here |
|---|---|---|
| DNS | `stub domain`, `CoreDNS template plugin`, `split-horizon DNS`, `DNS TTL` | every fleet name must lead to the local gateway |
| DNS in a pod | `ndots`, `search domains`, `FQDN trailing dot` | our names have four dots and pods default to `ndots:5`: extra lookups come first |
| HTTP | `Host header routing`, `reverse proxy`, `HTTP/2`, `h2c`, `gRPC`, `server-sent events` | Host carries the service's name across both gateways |
| TLS | `TLS 1.3 handshake`, `mutual TLS`, `SNI`, `ALPN`, `TLS termination vs passthrough` | SNI names the gateway, Host names the service |
| Certificates | `X.509 SAN`, `CSR`, `SPIFFE ID`, `X509-SVID`, `intermediate CA`, `CA rotation`, `trust bundle` | the certificate is the cluster's identity |
| Authorisation | `authentication vs authorization`, `ForwardAuth`, `ext_authz`, `policy as code` | a valid certificate does not mean the call is allowed |
| Kubernetes | `Gateway API HTTPRoute`, `BackendTLSPolicy`, `EndpointSlice`, `NetworkPolicy`, `ClusterSet`, `ServiceExport` | the objects MilkyDNS writes, or takes its words from |
| Middleware | `Traefik middleware`, `ExtensionRef`, `rate limiting`, `circuit breaker`, `Traefik plugin` (Yaegi, WASM) | behaviour added to a service without changing it |
| Balancing | `GSLB`, `active health check`, `weighted round robin`, `outlier detection`, `locality failover` | for names that span clusters, later |
| Control loop | `reconcile loop`, `Crossplane composition function`, `pull vs push`, `level-triggered`, `static stability` | how clusters follow the fleet, and survive without the hub |

## What could be swapped

| Part | Today | Could become | A reason to look again |
|---|---|---|---|
| Gateway | Traefik ([ADR-003](adr/003-traefik-gateway.md)) | Envoy Gateway, Istio gateway, Cilium Gateway API | planned after v0.1.0: users keep the gateway they have |
| Caller check | a Traefik plugin ([ADR-004](adr/004-caller-check.md)) | `kyverno-authz`, OPA or Authorino behind `ForwardAuth` | Traefik drops or breaks plugins, or rules need more than a cluster name |
| Fleet CA | a static root made with `openssl`, and OpenBao under it ([ADR-007](adr/007-joining-and-certificates.md)) | step-ca or a cloud private CA under the same root | OpenBao is more than a team wants to run |
| Certificate renewal | cert-manager recommended, by hand possible | SPIRE | identity per workload |
| Fleet names | CoreDNS `template` | CoreDNS `multicluster` with `ServiceImport` | location-free names |
| Fleet file | a file over mTLS | an OCI artifact, `ClusterProfile`, Open Cluster Management | approvals, history or placement are needed |
| The path between clusters | our two gateways | Skupper, a mesh, Submariner | NAT, workload identity, or pod IPs are needed |

## References

**Start here**

- [The Illustrated TLS 1.3 Connection](https://tls13.xargs.org): the handshake, byte by byte
- [DNS for Services and Pods](https://kubernetes.io/docs/concepts/services-networking/dns-pod-service/): search domains and `ndots`
- [Gateway API: TLS](https://gateway-api.sigs.k8s.io/guides/tls/) and [SPIFFE concepts](https://spiffe.io/docs/latest/spiffe-about/spiffe-concepts/)
- [SIG Multicluster](https://multicluster.sigs.k8s.io): ClusterSet, `ServiceExport`, `ClusterProfile`

**Standards**

| Topic | Document |
|---|---|
| DNS | [RFC 1034](https://www.rfc-editor.org/rfc/rfc1034), [RFC 1035](https://www.rfc-editor.org/rfc/rfc1035) |
| HTTP, HTTP/2 | [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110), [RFC 9113](https://www.rfc-editor.org/rfc/rfc9113) |
| TLS 1.3, SNI | [RFC 8446](https://www.rfc-editor.org/rfc/rfc8446), [RFC 6066](https://www.rfc-editor.org/rfc/rfc6066) |
| Certificates, CSR | [RFC 5280](https://www.rfc-editor.org/rfc/rfc5280), [RFC 2986](https://www.rfc-editor.org/rfc/rfc2986) |
| Multi-cluster services | [KEP-1645](https://github.com/kubernetes/enhancements/tree/master/keps/sig-multicluster/1645-multi-cluster-services-api) |
| Client certificates at a gateway, and to a backend | [GEP-91](https://gateway-api.sigs.k8s.io/geps/gep-91/), [GEP-3155](https://gateway-api.sigs.k8s.io/geps/gep-3155/) |

**See it yourself**

```bash
# search domains being tried, from inside a pod
dig +search +showsearch vllm.ai-suite.gpu.wxops.internal
# the TLS handshake, the certificate and its names
openssl s_client -connect example.com:443 -servername example.com </dev/null
```
