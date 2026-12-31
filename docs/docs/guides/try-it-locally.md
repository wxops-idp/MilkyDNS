---
title: Try it on your machine
parent: Guides
nav_order: 5
description: "Two local clusters, and every behaviour of the three kinds one at a time, with what to expect."
---

# Try it on your machine
{: .no_toc }

Two kind clusters on one machine, and every behaviour of the three kinds, one at a time, with what to expect.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

> [!TIP]
>
> **First visit?** Run `make demo` instead: one command, about 5 minutes, and you see a service shared and refused. Then come back: step 1 is done already, so go on from step 2,
> and pick the steps you are curious about.

The main steps of this page, recorded:

<video class="brand-video" controls muted loop playsinline preload="none" poster="{{ '/assets/images/milkydns-demo.jpg' | relative_url }}" aria-label="Two clusters join; a pod in a calls a service in gpu by its name: 404 while nothing is shared, 403 while a is not allowed, then 200; a stranger without a certificate is refused">
  <source src="{{ '/assets/images/milkydns-demo.mp4' | relative_url }}" type="video/mp4">
</video>

## Step 1. Start the clusters

```mermaid
flowchart LR
    subgraph H["crossplane-milkydns: the hub, and cluster a"]
        LA["Load balancer"] --> TA["Traefik"]
        MA["Crossplane, MilkyDNS"]
    end
    subgraph G["milkydns-gpu: the spoke"]
        LG["Load balancer"] --> TG["Traefik, with the caller check"]
        MG["Crossplane, MilkyDNS"]
        S["whoami, gRPC"]
    end
```

With Docker, kind, kubectl, helm, openssl, Go 1.26 and the `crossplane` CLI v2.5.0, in a copy of the repository:

```text
make run
make e2e-setup
```

| Cluster | Is | Has |
|---------|----|-----|
| `crossplane-milkydns` | the hub, and cluster `a` | Crossplane, MilkyDNS, Traefik |
| `milkydns-gpu` | a spoke, cluster `gpu` | the same, and three services shared with `XServiceExport` |

> [!NOTE]
>
> `make run` makes the first cluster your current `kubectl` context. `make e2e-setup` starts `cloud-provider-kind`, which gives each Traefik an address, in a container
> with access to Docker's socket.

## Step 2. Prepare a terminal

In the repository's folder. In this terminal, `kubectl` talks to the hub, and `kubectl --kubeconfig $GPU` to the spoke. Your own context stays as it is.

```bash
export KUBECONFIG=$PWD/_output/e2e/hub.kubeconfig
export E=$PWD/_output/e2e C=$PWD/_output/e2e/certs
export HUB=$(cat $E/hub.address) PEER=$(cat $E/gpu.address) GPU=$E/gpu.kubeconfig
echo "hub $HUB, gpu $PEER"
```

> [!NOTE]
>
> Some steps change an annotation called `look` on an `XCluster`. It only makes Crossplane act now instead of within a minute, so that you do not have to wait.
> MilkyDNS does not read it, and nothing needs it in normal use: see [Labels, annotations and names](../reference/labels.md#make-crossplane-look-now).

## Step 3. The hub serves the member list

```mermaid
flowchart LR
    M["curl, with a member's certificate"] -->|"allowed"| T
    N["curl, with none or a stranger's"] -.->|"refused in the TLS handshake"| T
    subgraph H["Hub"]
        T["Traefik, port 443"] --> F["Fleet server: the list"]
        X["XFleet"] -->|"creates"| F
    end
```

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

Your machine is not a member of the fleet, so it does not know the name `fleet.wxops.internal`. `--resolve` tells `curl` which address to use for it, in that one
command. The name in TLS, the certificate check and the `Host` header stay the real ones.

> [!NOTE]
>
> **Why not nip.io?** It puts the address in the name, as in `fleet.172.18.0.7.nip.io`. Here that does not work:
>
> - The certificate says `fleet.wxops.internal`, so another name is refused.
> - In a cluster, a fleet name must lead to that cluster's own Traefik, which adds the certificate. nip.io gives everyone the same address.
> - It needs a service on the internet; the fleet's names stay inside.
>
> Pods need neither: from step 5 on, they use the cluster's DNS.

A member reads it. Expect the list, as JSON:

```bash
curl -s --cacert $C/fleet.crt --cert $C/gpu.crt --key $C/gpu.key --resolve fleet.wxops.internal:443:$HUB https://fleet.wxops.internal/fleet.json
```

Without a certificate, then with one of another CA. Expect two TLS errors, `certificate required` and `unknown ca`:

```bash
curl -sS --cacert $C/fleet.crt --resolve fleet.wxops.internal:443:$HUB https://fleet.wxops.internal/fleet.json || true
curl -sS --cacert $C/fleet.crt --cert $C/stranger-a.crt --key $C/stranger-a.key --resolve fleet.wxops.internal:443:$HUB https://fleet.wxops.internal/fleet.json || true
```

## Step 4. The clusters join

```mermaid
flowchart LR
    subgraph H["Hub"]
        F["The list"]
    end
    subgraph A["Cluster a"]
        XA["XCluster a"] -->|"creates"| RA["Gateway, DNS, a route to gpu"]
    end
    subgraph G["Cluster gpu"]
        XG["XCluster gpu"] -->|"creates"| RG["Gateway, DNS, a route to a"]
    end
    XA -->|"pulls"| F
    XG -->|"pulls"| F
```

The hub's own cluster, `a`:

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

The spoke, `gpu`, from its own cluster. The hub's address and its certificate are all it knows:

```bash
kubectl --kubeconfig $GPU apply -f - <<EOF
apiVersion: wxops.cloud/v1alpha1
kind: XCluster
metadata:
  name: gpu
spec:
  hub:
    host: fleet.wxops.internal
    address: $HUB
  gatewayServiceRef:
    namespace: traefik
    name: traefik
EOF
kubectl --kubeconfig $GPU wait xcluster/gpu --for=condition=RoutesReady --timeout=3m
kubectl --kubeconfig $GPU get xcluster
```

The hub holds no credential for the spoke. Look for one:

```bash
kubectl get secret -A | grep gpu || echo "none"
```

What `a` created for its peer, all standard objects:

```bash
kubectl -n milkydns-system get svc,endpointslice,backendtlspolicy,httproute | grep peer-gpu
```

## Step 5. A pod calls another cluster by name

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        P["Pod"] -->|"1. who is whoami.demo.gpu.wxops.internal?"| K["The cluster's DNS"]
        K -->|"2. forwards only wxops.internal"| D["MilkyDNS's DNS"]
        D -.->|"3. this cluster's Traefik"| P
        P -->|"4. plain HTTP"| TA["Traefik a"]
    end
    subgraph G["Cluster gpu"]
        TG["Traefik gpu"] -->|"6. a is allowed"| S["whoami"]
    end
    TA ==>|"5. mTLS, as cluster a"| TG
```

First, ask MilkyDNS's DNS directly, before the cluster's DNS is changed. The address in the answer must be the one of the last line, Traefik's own:

```bash
DNS=$(kubectl get xcluster a -o jsonpath='{.status.dnsAddress}')
kubectl run dnstest --image=busybox:1.36 --restart=Never -- nslookup whoami.demo.gpu.wxops.internal $DNS
kubectl wait pod/dnstest --for=jsonpath='{.status.phase}'=Succeeded --timeout=3m
kubectl logs dnstest; kubectl delete pod dnstest
kubectl -n traefik get svc traefik -o jsonpath='{.spec.clusterIP}{"\n"}'
```

Then the one manual step: the cluster's own DNS forwards the zone, and only the zone, to MilkyDNS's. Everything else is resolved as before.

> [!WARNING]
>
> This is the DNS of the whole cluster. The restart below only saves a minute on a test cluster. **On a real one, do not restart it:** CoreDNS reloads a changed file
> by itself, and goes on with the old one if the new one has a mistake. A restarted pod with a mistake does not start.
> [Forward the fleet's names](forward-dns.md) shows where the block goes on each distribution.

```bash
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

> [!NOTE]
>
> **What `XServiceExport` changes here.** The first three answers come from `gpu`, and each service there is shared by one `XServiceExport`:
>
> | | By hand, before | With `XServiceExport` |
> |---|---|---|
> | To share a service | write a route, and a caller check with the right list | name the port and the clusters |
> | If the caller check is forgotten | every cluster of the fleet gets in, and nobody notices | it cannot be: the route is always made with it, and an admission policy refuses one without |
> | If a cluster leaves the fleet | it gets in until somebody edits the list | it is refused by itself |
> | Is it really protected? | you hope so | `PROTECTED True`, only after a call that must be refused was refused |

See the protection of `gpu`, and what was created for it:

```bash
kubectl --kubeconfig $GPU -n demo get xserviceexport
kubectl --kubeconfig $GPU -n demo get httproute,middleware
```

### The same with gRPC

`gpu` also shares a gRPC service, `grpc.demo.gpu`, which answers gRPC's standard health check. `curl` can speak it: gRPC is a `POST` over HTTP/2, and the five zero bytes
are an empty message.

```bash
GRPC="curl -s --http2-prior-knowledge -H 'content-type: application/grpc' -H 'te: trailers' --data-binary @-"
kubectl exec app -- sh -c "printf '\0\0\0\0\0' | $GRPC -D - -o /tmp/answer http://grpc.demo.gpu.wxops.internal/grpc.health.v1.Health/Check; od -An -tx1 /tmp/answer"
```

Expect `HTTP/2 200` and `grpc-status: 0`, which means OK. The last line is the answer: `08 01` at its end says `SERVING`. `grpc-status` comes *after* the answer, in a
trailer, so it only arrives if both gateways really carry gRPC and not only HTTP.

A method that does not exist. Expect `grpc-status: 12`, "unimplemented": the gRPC server itself says so, in the other cluster.

```bash
kubectl exec app -- sh -c "printf '\0\0\0\0\0' | $GRPC -D - -o /dev/null http://grpc.demo.gpu.wxops.internal/grpc.health.v1.Health/Nothing" | grep -i grpc-status
```

The caller check holds for gRPC too. `b` is not on the list of this service. Expect `403`:

```bash
printf '\0\0\0\0\0' | curl -s -o /dev/null -w '%{http_code}\n' --cacert $C/fleet.crt --cert $C/b.crt --key $C/b.key --resolve gw.gpu.wxops.internal:443:$PEER \
  -H 'Host: grpc.demo.gpu.wxops.internal' -H 'content-type: application/grpc' -H 'te: trailers' --data-binary @- https://gw.gpu.wxops.internal/grpc.health.v1.Health/Check
```

> [!NOTE]
>
> A gRPC Service needs `appProtocol: kubernetes.io/h2c` on its port, so that Traefik speaks HTTP/2 to its pods. Look at it with
> `kubectl --kubeconfig $GPU -n demo get service grpc -o yaml`.

## Step 6. Share a service yourself

```mermaid
flowchart LR
    subgraph G["Cluster gpu"]
        P["Pod"] --> TG["Traefik gpu"]
    end
    subgraph A["Cluster a"]
        X["XServiceExport web"] -->|"creates"| C["Route, and the caller check: gpu"]
        TA["Traefik a"] --> C --> S["Service web"]
    end
    TG ==>|"mTLS, as cluster gpu"| TA
```

What `gpu` shares, and with whom:

```bash
kubectl --kubeconfig $GPU -n demo get xserviceexport
```

Now the other way round: a service in `a`, for `gpu`.

```bash
kubectl create namespace shop
kubectl -n shop create deployment web --image=traefik/whoami:v1.11 --port=80
kubectl -n shop expose deployment web --port=80
kubectl apply -f - <<EOF
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: web
  namespace: shop
spec:
  serviceRef:
    port: 80
  allowedClusters:
    - gpu
EOF
kubectl -n shop wait xserviceexport/web --for=condition=Protected --timeout=2m
kubectl -n shop get xserviceexport
```

Call it from a pod in `gpu`, which asks MilkyDNS's DNS directly here, so that the DNS of `gpu` need not be changed. Expect 200:

```bash
GDNS=$(kubectl --kubeconfig $GPU get xcluster gpu -o jsonpath='{.status.dnsAddress}')
kubectl --kubeconfig $GPU -n demo run caller --image=curlimages/curl:8.11.1 \
  --overrides='{"spec":{"dnsPolicy":"None","dnsConfig":{"nameservers":["'$GDNS'"]}}}' --command -- sleep infinity
kubectl --kubeconfig $GPU -n demo wait pod/caller --for=condition=Ready --timeout=60s
kubectl --kubeconfig $GPU -n demo exec caller -- curl -s -o /dev/null -w '%{http_code}\n' http://web.shop.a.wxops.internal
```

`b` has a certificate of the fleet, but is not on the list. Expect `this cluster may not call this service`:

```bash
curl -s --cacert $C/fleet.crt --cert $C/b.crt --key $C/b.key --resolve gw.a.wxops.internal:443:$HUB -H 'Host: web.shop.a.wxops.internal' https://gw.a.wxops.internal/
```

Take `gpu` off the list too. Expect 403 within seconds:

```bash
kubectl -n shop patch xserviceexport web --type=merge -p '{"spec":{"allowedClusters":[]}}'
sleep 5; kubectl --kubeconfig $GPU -n demo exec caller -- curl -s -o /dev/null -w '%{http_code}\n' http://web.shop.a.wxops.internal
```

## Step 7. Who can be reached

```mermaid
flowchart LR
    XA["XCluster a"] -->|"mTLS call to the gateway of gpu"| TG["Traefik gpu"]
    TG -.->|"any answer: Available"| XA
    TG -.->|"none, or a wrong certificate: Unavailable, and why"| XA
```

Each cluster sees for itself: about once a minute, and every 15 seconds while a peer is unavailable. `a` first looked before `gpu` had joined, so give it a
moment. From `a`, then from `gpu`, expect `Available`:

```bash
kubectl wait xcluster/a --for=jsonpath='{.status.peers[?(@.name=="gpu")].state}'=Available --timeout=2m
kubectl get xcluster a -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
kubectl --kubeconfig $GPU get xcluster gpu -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
```

Switch the peer off. By itself, `a` notices within one to two minutes. Expect `gpu Unavailable no connection…`:

```bash
kubectl --kubeconfig $GPU -n traefik scale deploy/traefik --replicas=0
kubectl --kubeconfig $GPU -n traefik wait pod -l app.kubernetes.io/name=traefik --for=delete --timeout=60s
for i in 1 2 3; do kubectl annotate xcluster a look=$i --overwrite > /dev/null; sleep 5; done
kubectl get xcluster a -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
```

And on again. Expect `gpu Available`:

```bash
kubectl --kubeconfig $GPU -n traefik scale deploy/traefik --replicas=1
kubectl --kubeconfig $GPU -n traefik rollout status deploy/traefik --timeout=60s
sleep 5; kubectl annotate xcluster a look=on --overwrite > /dev/null; sleep 5
kubectl get xcluster a -o jsonpath='{range .status.peers[*]}{.name} {.state} {.reason}{"\n"}{end}'
```

## Step 8. The hub goes away

```mermaid
flowchart LR
    F["The hub's list: off"]
    subgraph A["Cluster a"]
        XA["XCluster a, with the last list"] --- TA["Traefik a: the same routes"]
    end
    XA -.->|"cannot pull: HUB False"| F
    TA ==>|"calls go on: 200"| TG["Traefik gpu"]
```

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

## Step 9. Why it cannot join

```mermaid
flowchart LR
    S["Secret milkydns-cluster-tls, with the certificate of gpu"] --> X["XCluster a"]
    X --> Q["Does the certificate name cluster a?"]
    Q -->|"yes"| J["Joined True"]
    Q -->|"no"| B["Joined False, BadCertificate"]
```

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

## Step 10. Managed certificates, and back

**Now:** you signed both certificates by hand. Nothing renews them, so each cluster is cut off on the day its certificate expires.

```mermaid
flowchart LR
    CA["Fleet CA's key, in your hands"] -->|"signs by hand"| SA["Certificate of a"]
    CA -->|"signs by hand"| SG["Certificate of gpu"]
    SA --> TA["Traefik a"]
    SG --> TG["Traefik gpu"]
    TA <==>|"mutual TLS"| TG
```

**After this step:** `gpu` renews its own. New in this step is what is green:

```mermaid
flowchart TB
    subgraph H["crossplane-milkydns: the hub, and cluster a"]
        CH["cert-manager"] -->|"1. makes"| CA["Fleet CA"]
        CA -->|"2. signs once"| B["OpenBao, with a CA of its own"]
        CA -->|"signed by hand, as before"| SA["Certificate of a"]
        SA -->|"used by"| TA["Traefik, with the caller check"]
        TA -->|"5. gpu is allowed"| B
    end
    subgraph G["milkydns-gpu: cluster gpu"]
        CG["cert-manager"] -->|"3. asks for a certificate"| TG["Traefik"]
        CG -->|"7. stores"| SG["Certificate of gpu"]
        SG -->|"8. used by"| TG
    end
    TG ==>|"4. mutual TLS"| TA
    B -.->|"6. signs, for the names of gpu only"| CG
    classDef new fill:#d5f0dc,stroke:#2e7d4f,color:#12351f
    class CH,B,CG new
```

| Step | What happens | Why |
|------|--------------|-----|
| **Once,** when you install it | | |
| 1. makes | cert-manager on the hub creates the fleet CA | both clusters trust it, and so all that it signs. A real fleet has one already |
| 2. signs once | the fleet CA signs OpenBao's own CA | OpenBao can sign for the fleet, and never holds the fleet CA's key |
| **At every renewal,** by itself | | |
| 3. asks for a certificate | cert-manager in `gpu` sends a signing request, with a login that lasts 10 minutes | the private key never leaves `gpu` |
| 4. mutual TLS | Traefik in `gpu` connects to the hub with the certificate it has now | each side proves who it is |
| 5. gpu is allowed | the caller check finds `gpu` on the list of OpenBao's `XServiceExport` | any other cluster gets a 403 |
| 6. signs | OpenBao checks the login and signs. The answer comes back the way the question went | a stolen login of `gpu` gets no certificate for `a` |
| 7. stores | cert-manager writes it to the Secret `milkydns-cluster-tls` | the same Secret that you filled by hand |
| 8. used by | Traefik takes the new one within seconds, without a restart | calls go on |

Step 4 needs a certificate that is still valid. Once it has expired, `gpu` cannot renew by itself: [sign one by hand](managed-certificates.md#when-it-breaks), and it goes on from there.

| Signed by | What | Trusted because |
|-----------|------|-----------------|
| the fleet CA | the certificate of `a`, and the CA of OpenBao | every cluster trusts the fleet CA |
| OpenBao | the certificate of `gpu` | the fleet CA signed OpenBao's CA |

**What it touches:** only who signs the certificate of `gpu`. The certificate of `a`, your services, their names and the calls between the clusters stay as they are.

First install what does the work: cert-manager on both clusters, and OpenBao in dev mode on the hub, shared with `gpu`. It takes a minute or two:

```bash
make e2e-automation
```

> [!NOTE]
>
> Only in this demo, the command also makes a new fleet CA with cert-manager, and signs both certificates by hand with it. A real fleet keeps its fleet CA: see
> [Move to managed certificates](managed-certificates.md).

The DNS of `gpu` has to forward the fleet's names, as in step 5, so that cert-manager finds OpenBao:

```bash
GDNS=$(kubectl --kubeconfig $GPU get xcluster gpu -o jsonpath='{.status.dnsAddress}')
kubectl --kubeconfig $GPU -n kube-system get cm coredns -o jsonpath='{.data.Corefile}' | sed '/^wxops.internal:53 {/,/^}/d' > /tmp/Corefile
printf '\nwxops.internal:53 {\n    forward . %s\n}\n' "$GDNS" >> /tmp/Corefile
kubectl --kubeconfig $GPU -n kube-system create cm coredns --from-file=Corefile=/tmp/Corefile --dry-run=client -o yaml | kubectl --kubeconfig $GPU replace -f -
kubectl --kubeconfig $GPU -n kube-system rollout restart deploy/coredns
kubectl --kubeconfig $GPU -n kube-system rollout status deploy/coredns --timeout=60s
```

Let cert-manager take over, and renew at once. `renew.sh` prints what [the guide](managed-certificates.md) explains:

```bash
kubectl -n openbao wait xserviceexport/openbao --for=condition=Protected --timeout=2m
hack/e2e/automation/renew.sh gpu http://openbao.openbao.a.wxops.internal milkydns-cluster-tls | kubectl --kubeconfig $GPU apply -f -
sleep 5
kubectl --kubeconfig $GPU -n milkydns-system patch certificate milkydns-cluster-tls --subresource=status --type=merge \
  -p '{"status":{"conditions":[{"type":"Issuing","status":"True","reason":"Moved","message":"renew now","lastTransitionTime":"'$(date -u +%FT%TZ)'"}]}}'
sleep 20; kubectl --kubeconfig $GPU annotate xcluster gpu look=moved --overwrite > /dev/null; sleep 5
kubectl --kubeconfig $GPU get xcluster gpu -o jsonpath='{.status.certificate}{"\n"}'
kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://whoami.demo.gpu.wxops.internal
```

Expect `signedBy` to be `openbao-…`, and 200. It lives for one hour here, and is renewed every five minutes: look again later. Now back to the one signed by hand:

```bash
kubectl --kubeconfig $GPU -n milkydns-system delete certificate milkydns-cluster-tls
kubectl --kubeconfig $GPU -n milkydns-system create secret tls milkydns-cluster-tls --cert=$C/gpu.crt --key=$C/gpu.key --dry-run=client -o yaml | kubectl --kubeconfig $GPU replace -f -
sleep 5; kubectl --kubeconfig $GPU annotate xcluster gpu look=back --overwrite > /dev/null; sleep 5
kubectl --kubeconfig $GPU get xcluster gpu -o jsonpath='{.status.certificate.signedBy}{"\n"}'
kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://whoami.demo.gpu.wxops.internal
```

Expect `wxops fleet CA`, and 200.

## Step 11. Without Gateway API

```mermaid
flowchart LR
    X["XCluster a"] -->|"routes: GatewayAPI"| G["Gateway, HTTPRoute, BackendTLSPolicy"]
    X -->|"routes: IngressRoute"| I["IngressRoute, TLSOption, ServersTransport"]
    G --> T["Traefik a"]
    I --> T
    T ==>|"the same call"| P["Traefik gpu"]
```

The same with Traefik's own `IngressRoute`. Expect no `Gateway` or `HTTPRoute`, and still 200:

```bash
kubectl patch xfleet wxops --type=merge -p '{"spec":{"routes":"IngressRoute"}}'
kubectl patch xcluster a --type=merge -p '{"spec":{"routes":"IngressRoute"}}'
sleep 15; kubectl wait xcluster/a --for=condition=RoutesReady --timeout=2m
kubectl -n milkydns-system get gateway,httproute,ingressroute
kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://whoami.demo.gpu.wxops.internal
```

## Step 12. Leave the fleet

```mermaid
sequenceDiagram
    participant H as Hub, XFleet
    participant A as Cluster a
    participant G as Cluster gpu
    Note over H: gpu is taken off the list
    A->>H: pulls the list
    Note over A: removes its route to gpu
    G->>H: pulls the list
    Note over G: not listed: removes its routes
    Note over H,G: the hub calls nobody
```

Take `gpu` off the list. In `a` its route goes, and a call gets 404:

```bash
kubectl patch xfleet wxops --type=json -p '[{"op":"remove","path":"/spec/clusters/1"}]'
kubectl -n milkydns-system rollout status deploy/milkydns-fleet --timeout=2m
for i in 1 2 3; do sleep 5; kubectl annotate xcluster a look=leave$i --overwrite > /dev/null; done; sleep 5
kubectl get xcluster a -o jsonpath='{.status.members[*].name}{"\n"}'
kubectl exec app -- curl -s -o /dev/null -w '%{http_code}\n' http://whoami.demo.gpu.wxops.internal
```

Nobody told `gpu`. It pulls the list by itself, and finds that it has left. Expect `False NotListed`:

```bash
kubectl --kubeconfig $GPU annotate xcluster gpu look=leave --overwrite > /dev/null; sleep 5
kubectl --kubeconfig $GPU get xcluster gpu -o jsonpath='{range .status.conditions[?(@.type=="Joined")]}{.status} {.reason}: {.message}{"\n"}{end}'
```

## Step 13. Clean up

```bash
kubectl delete pod app --grace-period=0 --force
kubectl delete namespace shop
kubectl --kubeconfig $GPU -n demo delete pod caller --grace-period=0 --force
kubectl delete xcluster a --cascade=foreground
kubectl --kubeconfig $GPU delete xcluster gpu --cascade=foreground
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
