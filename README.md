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

Call a service in another Kubernetes cluster by its name. The clusters keep their own networks, every call is encrypted, and only the clusters you choose get in.

Say your GPUs are in one cluster, and the applications that need them are in others. The cluster that owns the service says who may call it, in one resource:

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        PA["Pod calls<br/>vllm.ai-suite<br/>.gpu.wxops.internal"] -->|"plain HTTP"| TA["Traefik"]
    end
    subgraph B["Cluster b"]
        PB["Pod calls<br/>the same name"] -->|"plain HTTP"| TB["Traefik"]
    end
    subgraph G["Cluster gpu"]
        TG["Traefik<br/>who is calling?"] -->|"a: yes"| S["Service vllm"]
        TG -->|"b: no"| R["403"]
        X["<b>XServiceExport</b> vllm<br/>port: 8000<br/>allowedClusters: a"] -.->|"decides"| TG
    end
    TA ==>|"mutual TLS"| TG
    TB ==>|"mutual TLS"| TG
    classDef own fill:#d5f0dc,stroke:#2e7d4f,color:#12351f
    classDef no fill:#fbe0dd,stroke:#b3402f,color:#4a1710
    class X own
    class R no
```

The green box is all you write to share a service: [see it as YAML](examples/xserviceexport.yaml).

> [!NOTE]
>
> v0.1.0 is being prepared: use the newest [release candidate](https://github.com/wxops-idp/MilkyDNS/releases). It runs on kind, and between two k3s clusters on the
> internet, one of them behind NAT.

## What you get from MilkyDNS

- **Sharing a service takes one resource.** It names the port and the clusters. Nobody touches a certificate, a gateway or DNS.
- **Protection you can see.** A service says that it is protected only after a call that must be refused was refused.
- **Mutual TLS between clusters.** Each one proves who it is with a certificate. A header or an address proves nothing.
- **No hub in the way.** Calls go straight from cluster to cluster, and go on while the hub is down.
- **A hub without keys to your clusters.** They pull what they need. The hub can take access away but not give it.
- **Nothing exotic to learn.** [Crossplane](https://www.crossplane.io/), [Traefik](https://traefik.io), [CoreDNS](https://coredns.io) and ordinary Kubernetes objects: no sidecar, no tunnel, no joined network.

## The whole picture

[![A hub with the member list, and two clusters: a pod in one calls a service in the other, from Traefik to Traefik over mutual TLS](docs/assets/images/milkydns-general.png)](docs/assets/images/milkydns-general.png)

The hub only keeps the member list. Calls go from Traefik to Traefik, and never through the hub.
[Architecture](https://wxops-idp.github.io/MilkyDNS/docs/architecture.html) explains every part.

## See it work

One command starts two local clusters, joins them, and shares a service between them, in about 5 minutes:

```bash
git clone https://github.com/wxops-idp/MilkyDNS && cd MilkyDNS
make demo
```

![Two clusters join; a pod in a calls a service in gpu by its name: 404 while nothing is shared, 403 while a is not allowed, then 200; a stranger without a certificate is refused](assets/demo/milkydns-demo.gif)

[The same as a video](assets/demo/milkydns-demo.mp4), and [how it is recorded](assets/demo/README.md).

| It uses | |
|---|---|
| Memory | about 2.8 GB for both clusters together. Have 4 GB free |
| CPU | about a third of one core once it runs, and more while it builds and starts |
| Disk | about 6 GB, for images and the two clusters |
| Tools | Docker, [kind](https://kind.sigs.k8s.io), kubectl, Helm, openssl, Go 1.26 and the [`crossplane` CLI](https://docs.crossplane.io/latest/cli/) v2.5.0 |
| Tested on | Linux only |

`make e2e-clean stop` removes the clusters again. Docker keeps the downloaded images.

## Where to start

| | Read | To learn |
|---|---|---|
| **The story** | [What is MilkyDNS](https://wxops-idp.github.io/MilkyDNS/docs/what-is-milkydns.html) | the problem, the limits, and whether it is for you |
| | [Why CoreDNS, and the other parts](https://wxops-idp.github.io/MilkyDNS/docs/why-coredns.html) | how a name comes back into your cluster, and what inspired us |
| | [How it works, and the proof](https://wxops-idp.github.io/MilkyDNS/docs/how-it-works.html) | what teams ask before they trust it, and what we saw |
| **The guides** | [Getting started](https://wxops-idp.github.io/MilkyDNS/docs/getting-started.html) | how to install it on your own clusters |
| | [Join a cluster](https://wxops-idp.github.io/MilkyDNS/docs/guides/join-a-cluster.html) | certificate, gateway and DNS, once per cluster |
| | [Share a service](https://wxops-idp.github.io/MilkyDNS/docs/guides/share-a-service.html) | one resource, in the service's own namespace |
| | [Move to managed certificates](https://wxops-idp.github.io/MilkyDNS/docs/guides/managed-certificates.html) | how cert-manager and OpenBao renew them |
| | [Four demos](https://wxops-idp.github.io/MilkyDNS/docs/guides/) | a web server, central monitoring, secrets, and Argo CD Agent, each between two clusters |
| **Explore** | `make demo`, then [Try it on your machine](https://wxops-idp.github.io/MilkyDNS/docs/guides/try-it-locally.html) | every behaviour, one at a time: the demo has done step 1 |
| | [Architecture](https://wxops-idp.github.io/MilkyDNS/docs/architecture.html) | what runs where, and what happens when a part stops |
| | [The caller check](https://wxops-idp.github.io/MilkyDNS/docs/caller-check.html) | the plugin that decides which cluster may call which service |

Looking something up? [Troubleshooting](https://wxops-idp.github.io/MilkyDNS/docs/troubleshooting.html) starts from what you see, and the reference has every field of the three kinds:

| Kind | You say | Where |
|---|---|---|
| [`XFleet`](https://wxops-idp.github.io/MilkyDNS/docs/reference/xfleet.html) | which clusters belong together | one cluster, the hub |
| [`XCluster`](https://wxops-idp.github.io/MilkyDNS/docs/reference/xcluster.html) | this cluster is a member | every cluster, once |
| [`XServiceExport`](https://wxops-idp.github.io/MilkyDNS/docs/reference/xserviceexport.html) | this service is shared, with these clusters | beside the service |

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md); for agents, [AGENTS.md](AGENTS.md). Decisions and plans live in [`development-docs/`](development-docs/README.md).

## License

[Apache-2.0](LICENSE)
