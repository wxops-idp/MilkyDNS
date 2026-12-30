---
title: Forward the fleet's names
parent: Guides
nav_order: 3
description: "Find out which DNS your cluster runs, and add one block to it: k3s, RKE2, kubeadm, Talos, EKS, AKS, GKE, OpenShift and NodeLocal DNSCache."
---

# Forward the fleet's names
{: .no_toc }

The cluster's own DNS sends one zone to MilkyDNS. This page helps you to find out which DNS your cluster has, and where the one block belongs.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Two DNS servers, and who owns them

```mermaid
flowchart LR
    P["Pod"] -->|"every name"| C["The cluster's DNS<br/>yours, or your distribution's"]
    C -->|"only wxops.internal"| M["MilkyDNS's CoreDNS<br/>made by XCluster"]
    C -->|"all other names"| O["as before"]
```

> [!NOTE]
>
> **MilkyDNS never changes the cluster's DNS by itself.** Every pod depends on it, and most distributions own its configuration: two owners of one file would overwrite each other. So
> MilkyDNS tells you the address, `status.dnsAddress`, and you add the block. Once: the address stays the same as long as the `XCluster` exists.

## Step 1. Find out what you have

```bash
# +k3s1, +rke2r1, -eks or -gke names the distribution
kubectl version | grep Server
# Does CoreDNS read files of yours?
kubectl -n kube-system get configmap coredns -o jsonpath='{.data.Corefile}' | grep import
# Is there a DNS cache on every node?
kubectl get daemonset -A | grep node-local-dns
```

The first line that fits is yours:

| You see | Go to |
|---------|-------|
| a version with `-gke` | [GKE](#gke) |
| `node-local-dns` | [NodeLocal DNSCache](#nodelocal-dnscache), **and** the line below that fits |
| `import …/*.server` | [CoreDNS that reads `coredns-custom`](#coredns-that-reads-coredns-custom): k3s, AKS, DigitalOcean |
| a version with `+rke2` | [RKE2](#rke2) |
| a version with `-eks` | [EKS](#eks) |
| `kubectl get dns.operator default` answers | [OpenShift](#openshift) |
| none of them | [Plain CoreDNS](#plain-coredns): kubeadm, kind, Talos |

## Step 2. Add the block

First [ask MilkyDNS's DNS directly](join-a-cluster.md#step-5-forward-the-fleets-names), and keep its address for the commands below:

```bash
DNS=$(kubectl get xcluster gpu -o jsonpath='{.status.dnsAddress}')
```

### CoreDNS that reads `coredns-custom`

The simplest case, and safe from updates: the distribution leaves this ConfigMap to you. The command adds one key, and keeps the others.

```bash
kubectl -n kube-system create configmap coredns-custom --from-literal=milkydns.server="wxops.internal:53 {
    forward . $DNS
}" --dry-run=client -o yaml | kubectl apply --server-side -f -
```

On AKS, then restart it, as [its guide](https://learn.microsoft.com/en-us/azure/aks/coredns-custom) asks: `kubectl -n kube-system rollout restart deployment coredns`.

### Plain CoreDNS

You change the Corefile itself. Keep a copy of it first:

```bash
kubectl -n kube-system get configmap coredns -o jsonpath='{.data.Corefile}' > Corefile.before
{ cat Corefile.before; printf '\nwxops.internal:53 {\n    forward . %s\n}\n' "$DNS"; } > Corefile
kubectl -n kube-system create configmap coredns --from-file=Corefile --dry-run=client -o yaml |
  kubectl apply --server-side --force-conflicts -f -
```

| | At an upgrade of Kubernetes |
|---|---|
| kubeadm | your block is kept |
| Talos | **your block is lost:** `talosctl upgrade-k8s` [writes Talos' own Corefile](https://docs.siderolabs.com/kubernetes-guides/advanced-guides/upgrading-kubernetes) again. Repeat this step after it |

### RKE2

Its Helm chart writes the Corefile, from the list `servers`. **Your list replaces the whole one,** so it must hold the default entry too. Compare the first entry with the Corefile you
have: `kubectl -n kube-system get configmap rke2-coredns-rke2-coredns -o yaml`.

```bash
kubectl apply -f - <<EOF
apiVersion: helm.cattle.io/v1
kind: HelmChartConfig
metadata:
  name: rke2-coredns
  namespace: kube-system
spec:
  valuesContent: |-
    servers:
      - zones: [{zone: ., use_tcp: true}]
        port: 53
        plugins:
          - name: errors
          - {name: health, configBlock: lameduck 10s}
          - name: ready
          - name: kubernetes
            parameters: in-addr.arpa ip6.arpa
            configBlock: |-
              pods insecure
              fallthrough in-addr.arpa ip6.arpa
              ttl 30
          - {name: prometheus, parameters: "0.0.0.0:9153"}
          - {name: forward, parameters: . /etc/resolv.conf}
          - {name: cache, parameters: 30}
          - name: loop
          - name: reload
          - name: loadbalance
      - zones: [{zone: wxops.internal, use_tcp: true}]
        port: 53
        plugins:
          - {name: forward, parameters: . $DNS}
EOF
```

If you have a `HelmChartConfig` called `rke2-coredns` already, add `servers` to its values instead.

### EKS

The CoreDNS add-on owns the Corefile. Give it the **whole** file, as [AWS describes](https://aws.amazon.com/blogs/containers/amazon-eks-add-ons-advanced-configuration/):

```bash
kubectl -n kube-system get configmap coredns -o jsonpath='{.data.Corefile}' > Corefile.before
{ cat Corefile.before; printf '\nwxops.internal:53 {\n    forward . %s\n}\n' "$DNS"; } > Corefile
{ echo 'corefile: |'; sed 's/^/  /' Corefile; } > values.yaml

# What was set before, such as replicaCount: add it to values.yaml
aws eks describe-addon --cluster-name <cluster> --addon-name coredns --query addon.configurationValues --output text

aws eks update-addon --cluster-name <cluster> --addon-name coredns \
  --configuration-values file://values.yaml --resolve-conflicts OVERWRITE
```

Without the add-on, it is [plain CoreDNS](#plain-coredns). EKS Auto Mode is not covered here.

### GKE

The ConfigMap `kube-dns` holds a list of zones, [`stubDomains`](https://cloud.google.com/kubernetes-engine/docs/concepts/kube-dns). NodeLocal DNSCache reads it too.

```bash
kubectl -n kube-system patch configmap kube-dns --type merge -p "
data:
  stubDomains: |
    {\"wxops.internal\": [\"$DNS\"]}
"
```

If `stubDomains` holds something already, use `kubectl edit` and add to the list. With Cloud DNS in VPC scope, GKE
[does not read this ConfigMap](https://cloud.google.com/kubernetes-engine/docs/how-to/cloud-dns).

### OpenShift

The DNS Operator owns the Corefile. Tell the operator, in its object `default`:

```bash
oc patch dns.operator/default --type merge -p "
spec:
  servers:
    - name: milkydns
      zones: [wxops.internal]
      forwardPlugin:
        upstreams: [\"$DNS\"]
"
```

If `servers` holds something already, use `oc edit dns.operator/default` and add to the list.

### NodeLocal DNSCache

It answers pods before the cluster's DNS does, and sends every name outside `cluster.local` straight to the node's own DNS. So this cache **never uses** a block in the
cluster's DNS. It reads zones from a ConfigMap `kube-dns`, [in the format of GKE](https://kubernetes.io/docs/tasks/administer-cluster/nodelocaldns/#stub-domain-configuration):

```bash
kubectl -n kube-system create configmap kube-dns --from-literal=stubDomains="{\"wxops.internal\": [\"$DNS\"]}" \
  --dry-run=client -o yaml | kubectl apply --server-side -f -
```

The cache takes it over within about two minutes. Add the block to the cluster's own DNS as well: some pods may still ask it directly.

If that ConfigMap has `stubDomains` already, add to its list instead. On RKE2, see [its own settings](https://docs.rke2.io/networking/networking_services) for this cache.

## Step 3. Check it

Wait two minutes instead of restarting: every copy of CoreDNS takes the new file by itself, each in its own time. Then ask as any pod does, for a name of the fleet and for one of the cluster:

```bash
kubectl run dnstest --image=busybox:1.36 --restart=Never -- sh -c \
  'nslookup -type=a whoami.demo.gpu.wxops.internal; nslookup -type=a kubernetes.default.svc.cluster.local'
kubectl wait pod/dnstest --for=jsonpath='{.status.phase}'=Succeeded --timeout=3m
kubectl logs dnstest; kubectl delete pod dnstest
```

The first answer must be the address of this cluster's own Traefik.

| For the fleet's name you see | Means |
|------------------------------|-------|
| `NXDOMAIN` | the block is not used, or not by every copy yet: wait, then look for a [NodeLocal DNSCache](#nodelocal-dnscache) |
| `SERVFAIL`, or no answer | the block is used, but the address in it is wrong, or MilkyDNS's DNS is away |

> [!WARNING]
>
> **A mistake in the file can wait to hurt you.** A running CoreDNS keeps the old file, so everything looks fine. But a CoreDNS that restarts with it does not start. Look at the log after
> every change: `kubectl -n kube-system logs -l k8s-app=kube-dns --tail=20`.

## Go back

Take the block, or the key `milkydns.server`, out again. For plain CoreDNS:

```bash
kubectl -n kube-system create configmap coredns --from-file=Corefile=Corefile.before --dry-run=client -o yaml |
  kubectl apply --server-side --force-conflicts -f -
```

Only the names of the fleet stop resolving.

## What was tried

| Where | How we know |
|-------|-------------|
| k3s | in use, on two clusters |
| plain CoreDNS, NodeLocal DNSCache | tried on kind |
| RKE2 | its Helm chart makes the right Corefile from it; not tried on a cluster |
| AKS, DigitalOcean, EKS, GKE, OpenShift, Talos | from each project's documentation: try it on a test cluster first |

Did it work on yours, or not? [Tell us]({{ site.repo_url }}/issues/new/choose), so that this table grows.
