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

Its key signs every cluster into the fleet. Keep it offline: nothing needs it between two joins.

```bash
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -days 3650 -subj "/CN=wxops fleet CA" \
  -keyout fleet-ca.key -out fleet-ca.crt
```

> [!WARNING]
>
> Whoever has `fleet-ca.key` can pass for any cluster. If it is lost, every cluster has to join again.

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

Both sides, for two clusters: [`examples/two-clusters`]({{ site.repo_url }}/tree/main/examples/two-clusters).

On the hub, add the cluster to the [`XFleet`](../reference/xfleet.md). In the cluster, create its [`XCluster`](../reference/xcluster.md), then wait:

```bash
kubectl wait xcluster/gpu --for=condition=RoutesReady --timeout=3m
```

## Step 5. Forward the fleet's names

The cluster's own DNS sends the zone to MilkyDNS, once. This is the address to use:

```bash
kubectl get xcluster gpu -o jsonpath='{.status.dnsAddress}{"\n"}'
```

| Distribution | Where |
|--------------|-------|
| k3s, AKS | ConfigMap `coredns-custom` in `kube-system`, a key ending in `.server` |
| RKE2 | `HelmChartConfig` `rke2-coredns`, a second entry of `servers` |
| EKS | the CoreDNS add-on's configuration, `corefile` |
| GKE | ConfigMap `kube-dns` in `kube-system`, `stubDomains` |
| Talos, kubeadm, kind | ConfigMap `coredns` in `kube-system` |

Everywhere but on GKE it is this block, with your address:

```text
wxops.internal:53 {
    forward . 10.96.0.53
}
```

> [!NOTE]
>
> Tested on kind. For the others, check the block against the distribution's own documentation.

## Step 6. Try it

From any pod, with a service that another cluster shares:

```bash
curl http://whoami.demo.gpu.wxops.internal
```

## Keep port 80 to yourselves

Pods reach other clusters through port 80 of this cluster's Traefik, which adds the cluster's certificate.

> [!WARNING]
>
> Anyone who can reach that port can do the same. If people you do not trust reach port 80 of Traefik, they can call the services that other clusters share with
> this one. Close it to them at the load balancer.

## Beside your own sites

A public site through `Ingress` on the same Traefik is not disturbed. A public **`Gateway`** on the same port is: all `Gateway`s on one port of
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

Sign a new certificate and replace the Secret. Traefik uses it within seconds, without a restart. `kubectl get xcluster` shows when the current one expires.
