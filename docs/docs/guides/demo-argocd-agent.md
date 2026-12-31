---
title: "Demo: Argo CD Agent"
parent: Guides
nav_order: 9
description: "One Argo CD decides what runs in another cluster. The agent there calls home by name, with no public address, no certificate and no password of its own."
---

# Demo: Argo CD Agent
{: .no_toc }

You write an application in cluster `gpu`, and it runs in cluster `a`. Nobody has to reach `a`, and `gpu` holds no key to it: the agent in `a` calls home, through MilkyDNS.
{: .fs-5 .fw-300 }

```mermaid
flowchart LR
    subgraph G["Cluster gpu: decides"]
        YOU["You"] -->|"4. Application guestbook"| NS["Namespace demo-a"]
        P["1, 2. Argo CD's kinds,<br/>the agent's central part"] --- NS
        TG["Traefik<br/>caller check"] -->|"adds: this is demo-a"| P
    end
    subgraph A["Cluster a: runs it"]
        AG["3. Agent"] -->|"a fleet name"| TA["Traefik"]
        AG -->|"Application"| CD["1. Argo CD"] -->|"deploys"| APP["guestbook"]
    end
    TA ==>|"mutual TLS, one stream<br/>open all the time"| TG
```

1. TOC
{:toc}

## Before you begin

- What [the first demo](demo-web-server.md#before-you-begin) needs, and Helm and `git`.
- **No Argo CD in either cluster yet:** the demo installs its own, with the same kinds.
- About 50 MiB of memory in `gpu`, and 200 MiB in `a`.

> [!TIP]
>
> **In a hurry?** A script does steps 1 to 4 for you, in one to two minutes. The four words are the context and the name of the central cluster, then of the other one:
>
> ```bash
> git clone https://github.com/wxops-idp/MilkyDNS && cd MilkyDNS/examples/demos
> argocd-agent/setup.sh gpu gpu a a
> ```
>
> The steps below do the same by hand, and say why.

## Step 1. Argo CD in both clusters

The work is split. `gpu` only keeps the applications, so it gets Argo CD's kinds and its Redis. `a` deploys them, so it gets the parts that read Git and create objects:

```bash
helm --kube-context gpu upgrade --install argocd argo-cd --repo https://argoproj.github.io/argo-helm --version 10.21.1 \
  -n demo-argocd --create-namespace --wait -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/argocd-agent/argocd-central.values
helm --kube-context a upgrade --install argocd argo-cd --repo https://argoproj.github.io/argo-helm --version 10.21.1 \
  -n demo-argocd --create-namespace --wait -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/argocd-agent/argocd-edge.values
```

By default Argo CD may do everything in its cluster. Here it may not: the values for `a` leave that right out, and step 3 gives it one namespace.

## Step 2. The agent's central part, and who may call it

```bash
kubectl kustomize "https://github.com/wxops-idp/MilkyDNS//examples/demos/argocd-agent/central?ref=main" |
  kubectl --context gpu apply --server-side -f -
kubectl --context gpu apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/argocd-agent/share.yaml
kubectl --context gpu -n demo-argocd wait xserviceexport/argocd-agent --for=condition=Protected --timeout=2m
```

The first line installs what the project publishes, with a few settings changed: plain gRPC, because MilkyDNS does the encryption, and "believe the header `X-Demo-Agent`". So
[`share.yaml`]({{ site.repo_url }}/blob/main/examples/demos/argocd-agent/share.yaml) has to make that header true:

| Part of it | Why |
|------------|-----|
| `allowedClusters: [a]` | only cluster `a` gets as far as the header |
| `extensionRefs`, a `Middleware` | writes `demo-a` into the header, **over** whatever the caller sent |
| `isolation` | nobody inside `gpu` can go around Traefik and send a header of their own |
| the namespace `demo-a`, and a Secret | how Argo CD knows the agent: as a cluster of that name |

> [!WARNING]
>
> Without that `Middleware`, any pod in `a` can say that it is another agent. We tried it: it was believed.

## Step 3. The agent

```bash
kubectl --context a apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/argocd-agent/rights.yaml
kubectl kustomize "https://github.com/wxops-idp/MilkyDNS//examples/demos/argocd-agent/edge?ref=main" |
  kubectl --context a apply --server-side -f -
kubectl --context a -n demo-argocd rollout status deploy/argocd-agent-agent --timeout=2m
```

It gets one address, `argocd-agent.demo-argocd.gpu.wxops.internal`, and nothing to prove who it is: Traefik shows the cluster's certificate for it. `rights.yaml` is the one namespace that Argo CD
may fill, `demo-argocd-app`.

## Step 4. One application

Written in `gpu`, in the namespace that belongs to the agent:

```bash
kubectl --context gpu apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/argocd-agent/application.yaml
kubectl --context gpu -n demo-a wait application/guestbook --for=jsonpath='{.status.sync.status}'=Synced --timeout=3m
kubectl --context gpu -n demo-a wait application/guestbook --for=jsonpath='{.status.health.status}'=Healthy --timeout=3m
```

`Healthy` in `gpu` is what the agent reported. The pod is in the other cluster:

```bash
kubectl --context a -n demo-argocd-app get pods
```

## What we saw

Between two real clusters, one at home and one in a data centre:

| Question | Result |
|----------|--------|
| How long until it runs? | 22 seconds, and its status was back after 27 |
| How long does a change take? | 8 of 8 arrived, most in less than a second |

- **The web UI is off,** and so are the live view and the logs of pods, which need a second connection. We did not try them.
- **One more cluster** needs an `XServiceExport` and a `Middleware` of its own, because the header has one fixed value. We want MilkyDNS to
  [tell the service who calls]({{ site.repo_url }}/blob/main/development-docs/rfc/005-far-apart.md).

## Is MilkyDNS the right way for this?

The agent needs no VPN in either case: it calls out by itself. What MilkyDNS saves is the work with ports and certificates.
[Lab 04: argocd-agent](https://kubewekend.xeusnguyen.xyz/examples/argocd-apps/labs/04-argocd-agent/) of Kubewekend builds the same connection without MilkyDNS, and explains every part of the
agent on the way. It is the best way to see what is done for you here:

| To connect one agent | By hand, as in the lab | Here |
|----------------------|------------------------|------|
| A way in | a port of its own for the central part, and a rule in its `NetworkPolicy` | the gateway's port 443, which every shared service uses |
| The server's certificate | one that names the address and is issued again when that changes | none: the agent calls a name |
| The agent's certificate | one for each agent, brought to its cluster | none: the cluster has one already |
| Who signs them | a CA only for this program | the fleet's CA |
| Where the agent calls | an IP address and a port | `argocd-agent.demo-argocd.gpu.wxops.internal` |
| The next service between the clusters | the same work again, in that program's own way | one more `XServiceExport` |

**Take the way by hand** with one agent and nothing else to share: [joining two clusters](../what-is-milkydns.md#what-it-saves-and-what-it-costs) is work too, once. The lab also goes further than this demo, with the web UI, the live view
and the logs of pods.

## In the agent's own documentation

- [Service mesh](https://argocd-agent.readthedocs.io/latest/configuration/service-mesh/): the mode used here, in which something in front of the central part encrypts, and says who calls. The page
  is about Istio and Linkerd; MilkyDNS takes their place. It warns that nobody may get around that front: this is what `isolation` and the `Middleware` are for.
- [Agent modes](https://argocd-agent.readthedocs.io/latest/concepts/agent-modes/): `managed`, as here, or `autonomous`, where the applications are written in the agent's cluster. We did not try
  the second.
- [Getting started](https://argocd-agent.readthedocs.io/latest/getting-started/kubernetes/): the whole set-up with its own certificates.

## Remove it

The application first, so that Argo CD cleans up after itself:

```bash
kubectl --context gpu -n demo-a delete application guestbook
kubectl --context a delete namespace demo-argocd-app
kubectl kustomize "https://github.com/wxops-idp/MilkyDNS//examples/demos/argocd-agent/edge?ref=main" |
  kubectl --context a delete -f -
kubectl kustomize "https://github.com/wxops-idp/MilkyDNS//examples/demos/argocd-agent/central?ref=main" |
  kubectl --context gpu delete -f -
kubectl --context gpu delete -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/argocd-agent/share.yaml
for c in a gpu; do
  helm --kube-context $c -n demo-argocd uninstall argocd
  kubectl --context $c delete namespace demo-argocd
  kubectl --context $c delete crd applications.argoproj.io applicationsets.argoproj.io appprojects.argoproj.io
done
```
