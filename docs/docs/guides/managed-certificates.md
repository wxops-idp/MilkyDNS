---
title: Move to managed certificates
parent: Guides
nav_order: 4
description: "Let cert-manager and OpenBao renew each cluster's certificate, one cluster at a time, and go back whenever you like."
---

# Move to managed certificates
{: .no_toc }

A fleet starts with certificates signed by hand. This guide lets cert-manager and OpenBao renew them instead: one cluster at a time, with no failed call, and with a way back.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Should you?

| By hand | Managed |
|---------|---------|
| nothing more to install | cert-manager in every cluster, and OpenBao on the hub |
| somebody has to remember, about once a year | nobody has to remember |
| a stolen certificate is good for up to a year | a stolen certificate is good for a month at most |

We recommend it as soon as a fleet has more than a few clusters. It is never required, and both kinds work side by side: **the fleet CA does not change, so no other cluster
notices who has moved.**

What it looks like once `gpu` has moved. New is what is green:

```mermaid
flowchart TB
    subgraph O["Offline, with the administrator"]
        CA["Fleet CA"]
    end
    subgraph H["The hub (a)"]
        SA["Certificate of a"] -->|"used by"| TA["Traefik, with the caller check"]
        TA -->|"4. gpu is allowed"| B["OpenBao, with a CA of its own"]
    end
    subgraph G["Cluster gpu"]
        CG["cert-manager"] -->|"2. asks for a certificate"| TG["Traefik"]
        CG -->|"6. stores"| SG["Certificate of gpu"]
        SG -->|"7. used by"| TG
    end
    CA -->|"signed by hand, as before"| SA
    CA -->|"1. signs once"| B
    TG ==>|"3. mutual TLS"| TA
    B -.->|"5. signs, for the names of gpu only"| CG
    classDef new fill:#d5f0dc,stroke:#2e7d4f,color:#12351f
    class B,CG new
```

| In the picture | What happens | You set it up in |
|----------------|--------------|------------------|
| **Once** | | |
| 1. signs once | the fleet CA signs OpenBao's CA. Its key is then offline again | [step 1](#step-1-give-openbao-a-ca-once) |
| **At every renewal,** by itself | | |
| 2. asks for a certificate | cert-manager sends a signing request, with a login that lasts 10 minutes. The private key never leaves `gpu`, and no password is stored in it | [step 4](#step-4-look-first) |
| 3. mutual TLS | the request goes to the hub like any other call, with the certificate `gpu` has now | it is there already |
| 4. gpu is allowed | only clusters that you name reach OpenBao | [step 3](#step-3-share-openbao-with-the-clusters-that-move) |
| 5. signs | OpenBao checks the login, and signs for the names of `gpu` only. The answer comes back the way the request went | [step 2](#step-2-let-one-cluster-sign-in-for-its-own-names-only) |
| 6. stores, 7. used by | the new certificate replaces the old one in the same Secret, and Traefik uses it within seconds | [step 5](#step-5-move) |

Cluster `a` trusts the new certificate without any change: the fleet CA signed OpenBao's CA, and that signed the certificate of `gpu`.

## Before you begin

| Needed | Where |
|--------|-------|
| a fleet that works, with [certificates signed by hand](join-a-cluster.md). Keep those: they are the way back | everywhere |
| [cert-manager](https://cert-manager.io/docs/installation/) | every cluster that moves |
| [OpenBao](https://openbao.org/docs/), in namespace `openbao`, Service `openbao`, port 8200 | the hub |
| the fleet's names forwarded by the [cluster's DNS](join-a-cluster.md#step-5-forward-the-fleets-names) | every cluster that moves |

> [!WARNING]
>
> OpenBao will be able to sign for every cluster. Run it as [its documentation](https://openbao.org/docs/) says: sealed, with storage and backups. Its dev mode is for tests only:
> it forgets everything, and its administrator's token is known to all.

The `bao` commands are for OpenBao's administrator. The zone is `wxops.internal`, the hub is cluster `a`, and `gpu` is the one that moves.

## Step 1. Give OpenBao a CA, once

Its CA is signed by the fleet CA. The fleet CA's key is needed only here.

```bash
bao secrets enable -max-lease-ttl=43800h pki
bao write -field=csr pki/intermediate/generate/internal common_name="OpenBao" key_type=ec key_bits=256 > openbao.csr
printf 'basicConstraints=critical,CA:TRUE,pathlen:0\nkeyUsage=critical,keyCertSign,cRLSign\n' > ca.ext
openssl x509 -req -in openbao.csr -CA fleet-ca.crt -CAkey fleet-ca.key -CAcreateserial -days 1825 -extfile ca.ext -out openbao.crt
bao write pki/intermediate/set-signed certificate=- < openbao.crt
```

## Step 2. Let one cluster sign in, for its own names only

The role says what OpenBao signs for `gpu`, and nothing else:

```bash
CLUSTER=gpu ZONE=wxops.internal
bao write pki/roles/$CLUSTER allowed_domains=$CLUSTER,gw.$CLUSTER.$ZONE allowed_uri_sans=spiffe://$ZONE/cluster/$CLUSTER \
  allow_bare_domains=true allow_subdomains=false allow_localhost=false allow_ip_sans=false allow_wildcard_certificates=false \
  key_type=ec key_bits=256 max_ttl=720h
printf 'path "pki/sign/%s" { capabilities = ["update"] }\n' $CLUSTER | bao policy write sign-$CLUSTER -
```

The login uses a ServiceAccount of `gpu`. OpenBao checks its token with the cluster's **public** key, so the hub never calls the cluster. Get the key in `gpu`, and turn it into
the format that OpenBao reads with
[this small script]({{ site.repo_url }}/blob/main/hack/e2e/automation/jwks-to-pem.py):

```bash
kubectl --kubeconfig $GPU get --raw /openid/v1/jwks | python3 jwks-to-pem.py > gpu.pem
```

```bash
bao auth enable -path=$CLUSTER jwt
bao write auth/$CLUSTER/config jwt_validation_pubkeys=- < gpu.pem
bao write auth/$CLUSTER/role/renew role_type=jwt user_claim=sub token_policies=sign-$CLUSTER token_ttl=1m \
  bound_audiences=vault://milkydns-system/openbao bound_subject=system:serviceaccount:milkydns-system:renew
```

> [!NOTE]
>
> If your provider replaces the ServiceAccount keys of a cluster, the login stops until the new public key is stored. `CertificateHealthy` warns long before the certificate
> expires.

For the hub itself, do the same with `CLUSTER=a`, and add `,fleet.$ZONE` to `allowed_domains`.

## Step 3. Share OpenBao with the clusters that move

On the hub:

```bash
kubectl apply -f - <<EOF
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: openbao
  namespace: openbao
spec:
  serviceRef:
    port: 8200
  allowedClusters:
    - gpu
EOF
kubectl -n openbao wait xserviceexport/openbao --for=condition=Protected --timeout=2m
```

The hub is not on the list. It reaches its own OpenBao at `http://openbao.openbao:8200`.

## Step 4. Look first

In `gpu`, cert-manager gets a login, and a **trial** certificate in a Secret of its own. The certificate in use is not touched.

```bash
kubectl --kubeconfig $GPU apply -f - <<EOF
apiVersion: v1
kind: ServiceAccount
metadata:
  name: renew
  namespace: milkydns-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: renew
  namespace: milkydns-system
rules:
  - apiGroups: [""]
    resources: ["serviceaccounts/token"]
    resourceNames: ["renew"]
    verbs: ["create"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: renew
  namespace: milkydns-system
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: renew
subjects:
  - kind: ServiceAccount
    name: cert-manager
    namespace: cert-manager
---
apiVersion: cert-manager.io/v1
kind: Issuer
metadata:
  name: openbao
  namespace: milkydns-system
spec:
  vault:
    server: http://openbao.openbao.a.wxops.internal
    path: pki/sign/gpu
    auth:
      kubernetes:
        mountPath: /v1/auth/gpu
        role: renew
        serviceAccountRef:
          name: renew
EOF
```

```bash
request() { cat <<EOF
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: $1
  namespace: milkydns-system
spec:
  secretName: $1
  commonName: gpu
  uris:
    - spiffe://wxops.internal/cluster/gpu
  dnsNames:
    - gw.gpu.wxops.internal
  usages: [client auth, server auth, digital signature]
  duration: 720h
  privateKey:
    algorithm: ECDSA
    size: 256
  issuerRef:
    name: openbao
EOF
}
request trial | kubectl --kubeconfig $GPU apply -f -
kubectl --kubeconfig $GPU -n milkydns-system wait certificate/trial --for=condition=Ready --timeout=90s
kubectl --kubeconfig $GPU -n milkydns-system get secret trial -o jsonpath='{.data.tls\.crt}' | base64 -d > trial.crt
openssl verify -CAfile fleet-ca.crt -untrusted trial.crt trial.crt
```

Expect `trial.crt: OK`: it leads to the fleet CA that everybody trusts. If it does not work, nothing has happened yet: `kubectl describe issuer` and
`kubectl describe certificaterequest` in `milkydns-system` say why.

> [!WARNING]
>
> An `Issuer` in `milkydns-system`, not a `ClusterIssuer`. That one can be used from every namespace, and whoever used it would become this cluster.

## Step 5. Move

Keep the certificate signed by hand, then let cert-manager take over the real Secret, and renew at once:

```bash
kubectl --kubeconfig $GPU -n milkydns-system get secret milkydns-cluster-tls -o jsonpath='{.data.tls\.crt}' | base64 -d > by-hand.crt
(umask 077; kubectl --kubeconfig $GPU -n milkydns-system get secret milkydns-cluster-tls -o jsonpath='{.data.tls\.key}' | base64 -d > by-hand.key)
request milkydns-cluster-tls | kubectl --kubeconfig $GPU apply -f -
sleep 5
kubectl --kubeconfig $GPU -n milkydns-system patch certificate milkydns-cluster-tls --subresource=status --type=merge \
  -p '{"status":{"conditions":[{"type":"Issuing","status":"True","reason":"Moved","message":"renew now","lastTransitionTime":"'$(date -u +%FT%TZ)'"}]}}'
```

> [!WARNING]
>
> **`Ready` does not mean moved.** cert-manager adopts a certificate that is still valid, says `Ready`, and leaves it alone until near its end. The last command tells it to renew
> now, as `cmctl renew` does. Only the next step shows who signed the certificate in use.

## Step 6. Look again

```bash
sleep 20
kubectl --kubeconfig $GPU get xcluster gpu -o jsonpath='{.status.certificate}{"\n"}'
kubectl --kubeconfig $GPU get xcluster gpu
```

`signedBy` is OpenBao's CA now, `JOINED` and `CERTIFICATE` are `True`, and on the other clusters `gpu` stays `Available`. From here on it renews by itself, when a third of its
life is left.

## Go back

At any moment, and only in this cluster. cert-manager lets go, the Secret stays, and the certificate signed by hand is stored again:

```bash
kubectl --kubeconfig $GPU -n milkydns-system delete certificate milkydns-cluster-tls
kubectl --kubeconfig $GPU -n milkydns-system create secret tls milkydns-cluster-tls --cert=by-hand.crt --key=by-hand.key --dry-run=client -o yaml \
  | kubectl --kubeconfig $GPU replace -f -
```

Look at the date of the one you store: if it has expired, [sign another one](join-a-cluster.md#step-2-sign-the-clusters-certificate).

## Join and leave, once OpenBao is there

**Join:** the administrator lets OpenBao sign the first certificate, from the request made in the new cluster, instead of using the fleet CA's key:

```bash
bao write -format=json pki/sign/$CLUSTER csr=- ttl=720h < cluster.csr
```

Store `certificate` followed by the first entry of `ca_chain` in `tls.crt`. The request needs the names in it: add
`-addext "subjectAltName=URI:spiffe://$ZONE/cluster/$CLUSTER,DNS:gw.$CLUSTER.$ZONE"` to the `openssl req` command.

**Leave:** take the cluster off the `XFleet`, then take its login and its role, so that it gets no new certificate:

```bash
bao auth disable $CLUSTER
bao delete pki/roles/$CLUSTER
```

## When it breaks

| What happened | What works | What to do |
|---------------|------------|------------|
| OpenBao or the hub is off | every call, until the certificate expires | repair it: cert-manager goes on by itself. If that takes too long, [go back](#go-back) |
| OpenBao has lost its data | the same | steps 1 and 2 again. It gets another CA under the same fleet CA, so no cluster has to change whom it trusts |
| **The certificate has expired** | nothing to or from this cluster, **OpenBao included**: it cannot renew itself | sign one by hand and store it. cert-manager then goes on |

> [!NOTE]
>
> The login token crosses one stretch in clear: from cert-manager to Traefik, inside the cluster. It works for 10 minutes. Whoever reads it there can ask for a certificate of
> this one cluster.
