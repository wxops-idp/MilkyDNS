---
title: Join a cluster
parent: Guides
nav_order: 1
description: "Sign a certificate for a cluster, list it in the fleet, and forward the fleet's names to it."
---

# Join a cluster
{: .no_toc }

From a cluster with Crossplane, Traefik and MilkyDNS to a member of the fleet that can call the others by name.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Step 1. Create the fleet CA, once

Its key signs every cluster into the fleet. Keep it offline: nothing needs it between two joins. `openssl` asks for a passphrase, and again at every signing.

```bash
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -days 3650 -subj "/CN=wxops fleet CA" \
  -keyout fleet-ca.key -out fleet-ca.crt
```

> [!WARNING]
>
> Whoever has `fleet-ca.key` can pass for any cluster. If it is lost, every cluster needs a
> certificate of a new one: see [Certificates](../certificates.md#replace-the-fleet-ca).

## Step 2. Sign the cluster's certificate

Where the cluster is administered, create the key and the request. The key stays there.

```bash
CLUSTER=gpu
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$CLUSTER" -keyout cluster.key -out cluster.csr
```

Where the fleet CA is, check that the request comes from that cluster, then sign it. How long it lasts is your choice; a year here.

```bash
ZONE=wxops.internal
cat > names.ext <<EOF
subjectAltName=URI:spiffe://$ZONE/cluster/$CLUSTER,DNS:gw.$CLUSTER.$ZONE
extendedKeyUsage=clientAuth,serverAuth
EOF
openssl x509 -req -in cluster.csr -CA fleet-ca.crt -CAkey fleet-ca.key -CAcreateserial -days 365 -extfile names.ext -out cluster.crt
```

For the hub, add `,DNS:fleet.$ZONE` to the names.

## Step 3. Store them in the cluster

```bash
kubectl -n milkydns-system create secret tls milkydns-cluster-tls --cert=cluster.crt --key=cluster.key
kubectl -n milkydns-system create configmap milkydns-fleet-ca --from-file=ca.crt=fleet-ca.crt
```

## Step 4. List it, and join

Both sides, for two clusters: [`examples/two-clusters`]({{ site.repo_url }}/tree/main/examples/two-clusters). `gatewayServiceRef` is the Service of your
Traefik: `helm list -A` shows its namespace, on k3s often `kube-system`.

On the hub, add the cluster to the [`XFleet`](../reference/xfleet.md). In the cluster, create its [`XCluster`](../reference/xcluster.md), then wait:

```bash
kubectl wait xcluster/gpu --for=condition=RoutesReady --timeout=3m
```

> [!WARNING]
>
> Create **one** `XCluster` per cluster: with two, no service can be shared. And do not delete it to repair something. Without it no call gets in or out, and a new one has
> another DNS address, which you must then put into the block of step 5.

## Step 5. Forward the fleet's names

The cluster's own DNS sends the zone to MilkyDNS, once. It is the DNS of every pod, so go in this order.

**First, ask MilkyDNS's DNS directly.** Nothing in the cluster changes yet. The address in the answer must be the one of the last line, this cluster's own Traefik:

```bash
DNS=$(kubectl get xcluster gpu -o jsonpath='{.status.dnsAddress}')
kubectl run dnstest --image=busybox:1.36 --restart=Never -- nslookup whoami.demo.gpu.wxops.internal $DNS
kubectl wait pod/dnstest --for=jsonpath='{.status.phase}'=Succeeded --timeout=3m
kubectl logs dnstest; kubectl delete pod dnstest
kubectl -n traefik get svc traefik -o jsonpath='{.spec.clusterIP}{"\n"}'
```

| Answer | Means |
|--------|-------|
| Traefik's address | go on |
| `REFUSED` | the name does not end with your fleet's zone |
| `connection timed out` | the DNS of MilkyDNS cannot be reached: look at `kubectl -n milkydns-system get pods` |

**Then add the block,** in the place that belongs to your distribution:

| Distribution | Where |
|--------------|-------|
| k3s, AKS | ConfigMap `coredns-custom` in `kube-system`, a key ending in `.server` |
| RKE2 | `HelmChartConfig` `rke2-coredns`, a second entry of `servers` |
| EKS | the CoreDNS add-on's configuration, `corefile` |
| GKE | ConfigMap `kube-dns` in `kube-system`, `stubDomains` |
| Talos, kubeadm, kind | ConfigMap `coredns` in `kube-system` |
| Any of them with NodeLocal DNSCache | ConfigMap `node-local-dns` in `kube-system`, instead of the above |

Everywhere but on GKE it is this block, with the address in `$DNS`:

```text
wxops.internal:53 {
    forward . 10.96.0.53
}
```

On k3s, if there is no `coredns-custom` yet:

```bash
kubectl -n kube-system create configmap coredns-custom --from-literal=milkydns.server="wxops.internal:53 {
    forward . $DNS
}"
```

Only names of this zone are sent to MilkyDNS. If its DNS fails, only they stop resolving.

**NodeLocal DNSCache** answers pods before the cluster's DNS does. By default it sends every name outside `cluster.local` to the node's own DNS, so a block in the
cluster's DNS is never used. `kubectl -n kube-system get daemonset node-local-dns` says whether you have it. Its block also needs the `bind` line of the other
blocks in that ConfigMap.

**Last, wait and try** as in step 6. If it fails there but the check above worked, the problem is in the block, not in MilkyDNS. To go back, remove the block.

> [!WARNING]
>
> This is the DNS of the whole cluster. Use the distribution's own hook where there is one: a file that the distribution manages is overwritten at its next update.
> Then wait instead of restarting: CoreDNS with the `reload` plugin takes a new file within a minute or two, and keeps the old one if the new one has a mistake.

> [!NOTE]
>
> Tested on kind and on k3s. The other rows come from each project's documentation or default configuration: try them on a test cluster first.

## Step 6. Try it

From any pod, with a service that another cluster shares:

```bash
curl http://whoami.demo.gpu.wxops.internal
```

A service that was shared a moment ago can answer 503 for about two seconds. Then try [a demo](index.md).

## Keep port 80 to yourselves

Pods reach other clusters through port 80 of this cluster's Traefik, which adds the cluster's certificate.

> [!WARNING]
>
> Anyone who can reach that port can do the same. If people you do not trust reach port 80 of Traefik, they can call the services that other clusters share with
> this one. Close it to them at the load balancer.

Try it from **outside** your network, where this must not answer. From inside a home network the router itself may answer:

```bash
curl -m 5 http://<the address of your gateway>
```

## Beside your own sites

A public site through `Ingress` or `IngressRoute` on the same Traefik is not disturbed, even [for a service that you also share](demo-web-server.md#also-open-to-everybody). A public **`Gateway`** on the same port is: all `Gateway`s on one port of
Traefik must ask for client certificates in the same way, and the older one wins. If yours was first, the `XFleet` or `XCluster` says
`Traefik refuses the gateway: FrontendValidationConflict`. If MilkyDNS was first, yours is refused.

Give MilkyDNS a port of its own: a second entry point in Traefik's Helm values, and a second Service in front of it, with its own address.

```yaml
ports:
  fleet:
    port: 9443
```

```yaml
apiVersion: v1
kind: Service
metadata:
  name: traefik-fleet
  namespace: traefik
spec:
  type: LoadBalancer
  selector:
    app.kubernetes.io/name: traefik
  ports:
    - name: http
      port: 80
      targetPort: web
    - name: https
      port: 443
      targetPort: fleet
```

Then name `traefik-fleet` in `gatewayServiceRef`, and its address in the `XFleet`.

## Renew

Sign a new certificate and replace the Secret. Traefik uses it within seconds, without a restart. [Certificates](../certificates.md) has the commands, and what to do
when one has expired or was stolen.
