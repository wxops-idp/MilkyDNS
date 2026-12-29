# The end-to-end set-up

| | One cluster | Two clusters |
|---|---|---|
| Set up | `make run`, `make e2e-basic-setup` | `make run`, `make e2e-setup`, `make e2e-automation` |
| Test | `make e2e-basic`: five tests, about 3 minutes | `make e2e`: every test, about 40 minutes |
| Shows | that the concept works: each kind does its job. `gpu` is only on the list, and the tests call with its certificate | that pods really call each other, also while the hub, a certificate or the fleet CA changes |
| Where | GitHub, when code changes | your own machine, for a new feature or a change to the core |

`make run`, then `make e2e-setup`:

| Cluster | Is | Has |
|---|---|---|
| `crossplane-milkydns` | the hub, and cluster `a` | Crossplane, MilkyDNS, Traefik |
| `milkydns-gpu` | the spoke `gpu` | the same, with the caller check's plugin, and the services of `exports.yaml` |

`exports.yaml` has two applications and three `XServiceExport`s. No cluster has joined yet: the tests, or you, create the `XFleet` and both `XCluster`s.

To explore by hand: [Try it on your machine](../../docs/docs/guides/try-it-locally.md).

Kubeconfigs, certificates and both gateways' addresses are left in `_output/e2e`. The tests use only those clusters, whatever kubectl's current context is.

**Managed certificates:** `make e2e-automation`, before a cluster joins, adds cert-manager and OpenBao. The fleet still starts with certificates signed by hand, because
that is where every user begins; `automation/renew.sh` prints what moves one cluster. OpenBao runs in dev mode: in memory, with the token `root`, and any cluster that may
call it could take it over. It is for tests only.

**LoadBalancer Services** get their address from [cloud-provider-kind](https://github.com/kubernetes-sigs/cloud-provider-kind), a real cloud controller for kind. It
runs in one container, `milkydns-load-balancer`, with access to Docker's socket, and starts one small proxy per Service. It serves every kind cluster on the machine.
`make e2e-clean` stops it.

**Without it,** for example where Docker's socket must not be shared, a Service can use the node's own address, which `kube-proxy` then answers:

```bash
kubectl -n traefik patch svc traefik --subresource=status --type=merge -p '{"status":{"loadBalancer":{"ingress":[{"ip":"<node address>"}]}}}'
```
