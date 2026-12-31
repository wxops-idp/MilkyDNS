---
title: "Demo: secrets"
parent: Guides
nav_order: 8
description: "External Secrets in one cluster reads one secret from OpenBao in another, without a stored password."
---

# Demo: secrets
{: .no_toc }

OpenBao runs in cluster `gpu`. External Secrets in cluster `a` reads one secret from it, and brings it to two namespaces. No password is stored anywhere in `a`.
{: .fs-5 .fw-300 }

```mermaid
flowchart LR
    subgraph A["Cluster a"]
        ES["1, 4. External Secrets"] -->|"a token of a's own"| TA["Traefik"]
        ES --> S1["Secret in demo-secrets-one"]
        ES --> S2["Secret in demo-secrets-two"]
    end
    subgraph G["Cluster gpu"]
        TG["Traefik<br/>3. may a call?"] --> B["1, 2. OpenBao<br/>who is it, and what may it read?"]
    end
    TA ==>|"mutual TLS"| TG
```

1. TOC
{:toc}

> [!WARNING]
>
> This OpenBao runs in dev mode: everything is in memory, and lost at a restart. It is for learning, never for real secrets.

You need what [the first demo](demo-web-server.md#before-you-begin) needs, and Helm, `openssl` and Python 3.

> [!TIP]
>
> **In a hurry?** A script does steps 1 to 4 for you, in about a minute. The four words are the context and the name of the cluster with OpenBao, then of the one that reads:
>
> ```bash
> git clone https://github.com/wxops-idp/MilkyDNS && cd MilkyDNS/examples/demos
> secrets/setup.sh gpu gpu a a
> ```
>
> The steps below do the same by hand, and say why.

## Step 1. Install both programs

OpenBao in `gpu`, with a random root token that never leaves the cluster, and External Secrets in `a`:

```bash
helm --kube-context gpu upgrade --install openbao openbao --repo https://openbao.github.io/openbao-helm --version 0.30.9 \
  -n demo-openbao --create-namespace --wait --set server.dev.enabled=true,server.dev.devRootToken=$(openssl rand -hex 24) \
  --set server.authDelegator.enabled=false,injector.enabled=false
helm --kube-context a upgrade --install external-secrets external-secrets --repo https://charts.external-secrets.io --version 3.0.0 \
  -n demo-external-secrets --create-namespace --wait \
  --set webhook.create=false,certController.create=false,rbac.serviceAccountTokenCreate=false
```

`authDelegator` and `serviceAccountTokenCreate` are rights that neither of them needs here.

## Step 2. Tell OpenBao whom to believe

This helper runs `bao` inside OpenBao's own pod:

```bash
bao() {
  kubectl --context gpu -n demo-openbao exec -i openbao-0 -- sh -c \
    'export BAO_ADDR=http://127.0.0.1:8200 BAO_TOKEN=$VAULT_DEV_ROOT_TOKEN_ID; exec bao "$@"' bao "$@"
}
```

Two secrets: one to share, and one that nobody may read, to see the difference.

```bash
openssl rand -hex 12 | tr -d '\n' | bao kv put secret/demo/shared password=-
openssl rand -hex 12 | tr -d '\n' | bao kv put secret/demo/private password=-
```

Every Kubernetes signs the tokens of its ServiceAccounts, and publishes the key to check them. OpenBao gets the key of `a`, so it never has to call `a`. The small script
only changes the format of the key:

```bash
bao auth enable -path=a jwt
curl -fLO \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/hack/e2e/automation/jwks-to-pem.py
kubectl --context a get --raw /openid/v1/jwks | python3 jwks-to-pem.py |
  bao write auth/a/config jwt_validation_pubkeys=-
```

Then what may be read, and by whom: one path, one ServiceAccount, and only with a token made for OpenBao:

```bash
echo 'path "secret/data/demo/shared" { capabilities = ["read"] }' | bao policy write demo-shared -
bao write auth/a/role/external-secrets role_type=jwt user_claim=sub bound_audiences=openbao \
  bound_subject=system:serviceaccount:demo-external-secrets:openbao-login token_policies=demo-shared token_ttl=5m
```

## Step 3. Share OpenBao with one cluster

```bash
kubectl --context gpu apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/secrets/openbao.yaml
kubectl --context gpu -n demo-openbao wait xserviceexport/openbao --for=condition=Protected --timeout=2m
```

## Step 4. Read it in the other one

```bash
kubectl --context a apply -f \
  https://raw.githubusercontent.com/wxops-idp/MilkyDNS/main/examples/demos/secrets/external-secrets.yaml
kubectl --context a wait clustersecretstore/demo-openbao --for=condition=Ready --timeout=1m
kubectl --context a -n demo-secrets-one wait secret/shared --for=create --timeout=1m
kubectl --context a -n demo-secrets-two wait secret/shared --for=create --timeout=1m
```

| In that file | Does |
|--------------|------|
| ServiceAccount `openbao-login`, and a Role | the one identity that External Secrets may ask a token for |
| `ClusterSecretStore` | where OpenBao is, a fleet name, and how to log in |
| `ClusterExternalSecret` | brings the secret to every namespace with the label `demo-secrets` |

## Step 5. See it arrive

```bash
kubectl --context a get secret shared -n demo-secrets-one
kubectl --context a get secret shared -n demo-secrets-two
```

Change it, and both have the new one within about 15 seconds, the `refreshInterval` of the example:

```bash
echo -n changed | bao kv put secret/demo/shared password=-
sleep 20; kubectl --context a get secret shared -n demo-secrets-one -o jsonpath='{.data.password}' | base64 -d
```

## Two doors, one after the other

| Door | Asks | Decided by |
|------|------|------------|
| MilkyDNS | may this **cluster** call OpenBao? | `allowedClusters` |
| OpenBao | which **workload** is it, and what may it read? | a login with a ServiceAccount's token |

OpenBao knows the public key with which cluster `a` signs its tokens. It never has to call `a`, and the login opens one path only. We tried another ServiceAccount, another audience,
the same name in another cluster, and another path: all refused.

This is the pattern for every service that must know more than the cluster.

## Good to know

- **OpenBao away, or `a` off the list:** the Secrets stay, with their last value. The next refresh after it is back brings the new one.
- **Both Traefiks can read the secret.** Mutual TLS is between the clusters; inside each one it is [plain HTTP](../architecture.md#who-is-trusted-with-what). If that is too open for your
  secrets, do not share OpenBao this way yet.
- External Secrets uses its `vault` provider here, because OpenBao speaks the same API.

## Is MilkyDNS the right way for this?

Without it, OpenBao usually needs a public address, where everybody can knock, or a VPN to every cluster that reads. Here strangers do not get as far as its login, and it takes one `XServiceExport`, after
[joining once](../what-is-milkydns.md#what-it-saves-and-what-it-costs). **Step 2 stays the same in every case:** who may read what is OpenBao's work, and MilkyDNS does not save you that.

**Take another way** if the secret must be encrypted all the way to OpenBao: give OpenBao a certificate of its own and a VPN or a TCP load balancer in front, or use a service mesh. If all
your clusters run in one cloud, its own secret store is less work.

## Remove it

```bash
kubectl --context a delete clusterexternalsecret/demo-shared clustersecretstore/demo-openbao
kubectl --context a delete namespace demo-secrets-one demo-secrets-two
helm --kube-context a -n demo-external-secrets uninstall external-secrets
helm --kube-context gpu -n demo-openbao uninstall openbao
kubectl --context a delete namespace demo-external-secrets
kubectl --context gpu delete namespace demo-openbao
```
