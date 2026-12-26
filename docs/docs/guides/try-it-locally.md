---
title: Try it on your machine
parent: Guides
nav_order: 2
description: "Two local clusters, and every behaviour of XFleet and XCluster one at a time, with what to expect."
---

# Try it on your machine
{: .no_toc }

Two kind clusters on one machine, and every behaviour of `XFleet` and `XCluster`, one at a time, with what to expect.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Step 1. Start the clusters

With Docker, kind, helm, openssl and the `crossplane` CLI v2.5.0, in a copy of the repository:

```text
make run
make e2e-setup
```

| Cluster | Is | Has |
|---------|----|-----|
| `crossplane-milkydns` | the hub, and cluster `a` | Crossplane, MilkyDNS, Traefik |
| `milkydns-gpu` | the peer, cluster `gpu` | Traefik with the caller check, and services to call; no MilkyDNS |

> [!NOTE]
>
> `make run` makes the first cluster your current `kubectl` context. `make e2e-setup` starts `cloud-provider-kind`, which gives each Traefik an address, in a container
> with access to Docker's socket.

## Step 2. Prepare a terminal

In the repository's folder. Only this terminal talks to the hub; your own context stays as it is.

```bash
export KUBECONFIG=$PWD/_output/e2e/hub.kubeconfig
export E=$PWD/_output/e2e C=$PWD/_output/e2e/certs
export HUB=$(cat $E/hub.address) PEER=$(cat $E/gpu.address)
echo "hub $HUB, gpu $PEER"
```

## Step 3. The hub serves the member list

```bash
kubectl apply -f - <<EOF
apiVersion: wxops.cloud/v1alpha1
kind: XFleet
metadata:
  name: wxops
spec:
  zone: wxops.internal
  trustDomain: wxops.internal
  clusters:
    - name: a
      gateway:
        address: $HUB
    - name: gpu
      gateway:
        address: $PEER
  gatewayServiceRef:
    namespace: traefik
    name: traefik
EOF
kubectl wait xfleet/wxops --for=jsonpath='{.status.ready}'=true --timeout=2m
kubectl get xfleet
kubectl -n milkydns-system get deploy,svc,gateway,httproute,networkpolicy
```

A member reads it. Expect the list, as JSON:

```bash
curl -s --cacert $C/fleet.crt --cert $C/gpu.crt --key $C/gpu.key --resolve fleet.wxops.internal:443:$HUB https://fleet.wxops.internal/fleet.json
```

Without a certificate, then with one of another CA. Expect two TLS errors, `certificate required` and `unknown ca`:

```bash
curl -sS --cacert $C/fleet.crt --resolve fleet.wxops.internal:443:$HUB https://fleet.wxops.internal/fleet.json || true
curl -sS --cacert $C/fleet.crt --cert $C/stranger-a.crt --key $C/stranger-a.key --resolve fleet.wxops.internal:443:$HUB https://fleet.wxops.internal/fleet.json || true
```

## Step 4. A cluster joins

```bash
kubectl apply -f - <<EOF
apiVersion: wxops.cloud/v1alpha1
kind: XCluster
metadata:
  name: a
spec:
  hub:
    host: fleet.wxops.internal
    address: $HUB
  gatewayServiceRef:
    namespace: traefik
    name: traefik
EOF
kubectl wait xcluster/a --for=condition=RoutesReady --timeout=3m
kubectl get xcluster
kubectl get xcluster a -o jsonpath='{range .status.members[*]}{.name} {.address}{"\n"}{end}'
```

What it created for the peer, all standard objects:

```bash
kubectl -n milkydns-system get svc,endpointslice,backendtlspolicy,httproute | grep peer-gpu
```

## Step 5. A pod calls another cluster by name

The one manual step, forwarding the zone in the cluster's own DNS:

```bash
DNS=$(kubectl get xcluster a -o jsonpath='{.status.dnsAddress}')
kubectl -n kube-system get cm coredns -o jsonpath='{.data.Corefile}' | sed '/^wxops.internal:53 {/,/^}/d' > /tmp/Corefile
printf '\nwxops.internal:53 {\n    forward . %s\n}\n' "$DNS" >> /tmp/Corefile
kubectl -n kube-system create cm coredns --from-file=Corefile=/tmp/Corefile --dry-run=client -o yaml | kubectl replace -f -
kubectl -n kube-system rollout restart deploy/coredns
kubectl -n kube-system rollout status deploy/coredns --timeout=60s
```

An application that knows names, and nothing about certificates:

```bash
kubectl run app --image=curlimages/curl:8.11.1 --command -- sleep infinity
kubectl wait pod/app --for=condition=Ready --timeout=60s
kubectl exec app -- curl -s http://whoami.demo.gpu.wxops.internal
```

Expect `Hostname: whoami-…`, a pod of the other cluster, and `Host: whoami.demo.gpu.wxops.internal`. Then what is not allowed:

```bash
for n in whoami.demo.gpu private.demo.gpu nothing.demo.gpu whoami.demo.mars; do
  printf '%-20s ' $n; kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://$n.wxops.internal
done
```

| Name | Expect | Because |
|---|---|---|
| `whoami.demo.gpu` | 200 | it allows `a` |
| `private.demo.gpu` | 403 | it allows nobody |
| `nothing.demo.gpu` | 404 | it is not exported |
| `whoami.demo.mars` | 404 | no such cluster |

## Step 6. Who can be reached

```bash
kubectl get xcluster a -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
```

Switch the peer off. It takes one to two minutes; the annotation only makes Crossplane look sooner. Expect `gpu Unavailable no connection…`:

```bash
kubectl --kubeconfig $E/gpu.kubeconfig -n traefik scale deploy/traefik --replicas=0
kubectl --kubeconfig $E/gpu.kubeconfig -n traefik wait pod -l app.kubernetes.io/name=traefik --for=delete --timeout=60s
for i in 1 2 3; do kubectl annotate xcluster a look=$i --overwrite > /dev/null; sleep 5; done
kubectl get xcluster a -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
```

And on again. Expect `gpu Available`:

```bash
kubectl --kubeconfig $E/gpu.kubeconfig -n traefik scale deploy/traefik --replicas=1
kubectl --kubeconfig $E/gpu.kubeconfig -n traefik rollout status deploy/traefik --timeout=60s
sleep 5; kubectl annotate xcluster a look=on --overwrite > /dev/null; sleep 5
kubectl get xcluster a -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
```

## Step 7. The hub goes away

The `XFleet` is paused, or Crossplane would start its server again:

```bash
kubectl annotate xfleet wxops crossplane.io/paused=true
kubectl -n milkydns-system scale deploy/milkydns-fleet --replicas=0
kubectl -n milkydns-system wait pod -l app.kubernetes.io/name=milkydns-fleet --for=delete --timeout=60s
kubectl annotate xcluster a look=off --overwrite > /dev/null; sleep 8
kubectl get xcluster
kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://whoami.demo.gpu.wxops.internal
```

Expect `HUB False`, `JOINED True`, and still 200. Bring it back:

```bash
kubectl annotate xfleet wxops crossplane.io/paused-
kubectl -n milkydns-system rollout status deploy/milkydns-fleet --timeout=2m
```

## Step 8. Why it cannot join

Give the cluster another cluster's certificate. Expect `Joined=False`, `BadCertificate`, `…/cluster/gpu, not for cluster a`:

```bash
kubectl -n milkydns-system create secret tls milkydns-cluster-tls --cert=$C/gpu.crt --key=$C/gpu.key --dry-run=client -o yaml | kubectl apply -f -
kubectl annotate xcluster a look=bad --overwrite > /dev/null; sleep 5
kubectl get xcluster a -o jsonpath='{range .status.conditions[?(@.type=="Joined")]}{.status} {.reason}: {.message}{"\n"}{end}'
```

Its own again:

```bash
kubectl -n milkydns-system create secret tls milkydns-cluster-tls --cert=$C/a.crt --key=$C/a.key --dry-run=client -o yaml | kubectl apply -f -
kubectl annotate xcluster a look=good --overwrite > /dev/null
kubectl wait xcluster/a --for=condition=Joined --timeout=2m
```

## Step 9. Without Gateway API

The same with Traefik's own `IngressRoute`. Expect no `Gateway` or `HTTPRoute`, and still 200:

```bash
kubectl patch xfleet wxops --type=merge -p '{"spec":{"routes":"IngressRoute"}}'
kubectl patch xcluster a --type=merge -p '{"spec":{"routes":"IngressRoute"}}'
sleep 15; kubectl wait xcluster/a --for=condition=RoutesReady --timeout=2m
kubectl -n milkydns-system get gateway,httproute,ingressroute
kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://whoami.demo.gpu.wxops.internal
```

## Step 10. Leave the fleet

Take the peer off the list. Its route goes, and a call gets 404:

```bash
kubectl patch xfleet wxops --type=json -p '[{"op":"remove","path":"/spec/clusters/1"}]'
kubectl -n milkydns-system rollout status deploy/milkydns-fleet --timeout=2m
for i in 1 2 3; do sleep 5; kubectl annotate xcluster a look=leave$i --overwrite > /dev/null; done; sleep 5
kubectl get xcluster a -o jsonpath='{.status.members[*].name}{"\n"}'
kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://whoami.demo.gpu.wxops.internal
```

## Step 11. Clean up

```bash
kubectl delete pod app --grace-period=0 --force
kubectl delete xcluster a --cascade=foreground
kubectl delete xfleet wxops --cascade=foreground
unset KUBECONFIG
```

`make e2e-clean`, then `make stop`, remove the clusters.

## If something seems slow

A change to an `XFleet` takes seconds, and a cluster pulls it within about a minute. Look at the `RESPONSIVE` column if it takes longer:

```bash
kubectl get xfleet,xcluster
```

`False` means that Crossplane saw too many changes in a short time, as when the same object is created and deleted again and again. It then looks at it only now and
then, for five minutes.
