#!/usr/bin/env bash
# Demo 3: OpenBao in one cluster, External Secrets in another. Dev mode: everything is in memory and lost at a restart. Never like this in production.
# setup.sh <kubectl context of the owner> <its name in the fleet> <kubectl context of the caller> <its name in the fleet>
set -euo pipefail
[ $# = 4 ] || { sed -n 3p "$0"; exit 1; }
OWNER=$1 owner=$2 CALLER=$3 caller=$4; cd "$(dirname "$0")"
names() { sed "s/\.gpu\.wxops/.$owner.wxops/; s/^    - a\$/    - $caller/; s/path: a #/path: $caller #/" "$1"; }
# The root token is random, and used only inside the pod.
bao() { kubectl --context "$OWNER" -n demo-openbao exec -i openbao-0 -- sh -c 'export BAO_ADDR=http://127.0.0.1:8200 BAO_TOKEN=$VAULT_DEV_ROOT_TOKEN_ID; exec bao "$@"' bao "$@"; }

printf 'server: {dev: {enabled: true, devRootToken: %s}, authDelegator: {enabled: false}, resources: {limits: {memory: 256Mi}}}\ninjector: {enabled: false}\n' "$(openssl rand -hex 24)" |
  helm --kube-context "$OWNER" upgrade --install openbao openbao --repo https://openbao.github.io/openbao-helm --version 0.30.9 -n demo-openbao --create-namespace --wait --timeout 3m -f - >/dev/null &
helm --kube-context "$CALLER" upgrade --install external-secrets external-secrets --repo https://charts.external-secrets.io --version 3.0.0 -n demo-external-secrets --create-namespace --wait --timeout 3m \
  --set webhook.create=false,certController.create=false,rbac.serviceAccountTokenCreate=false >/dev/null
wait $!

openssl rand -hex 12 | tr -d '\n' | bao kv put secret/demo/shared password=- >/dev/null
openssl rand -hex 12 | tr -d '\n' | bao kv put secret/demo/private password=- >/dev/null # nobody may read this one
# How OpenBao recognises the caller: by the public keys of its Kubernetes, one ServiceAccount, and one audience. What it may do: read one path.
bao auth list | grep -q "^$caller/" || bao auth enable -path="$caller" jwt >/dev/null
kubectl --context "$CALLER" get --raw /openid/v1/jwks | python3 ../../../hack/e2e/automation/jwks-to-pem.py | bao write "auth/$caller/config" jwt_validation_pubkeys=- >/dev/null
echo 'path "secret/data/demo/shared" { capabilities = ["read"] }' | bao policy write demo-shared - >/dev/null
bao write "auth/$caller/role/external-secrets" role_type=jwt user_claim=sub bound_audiences=openbao \
  bound_subject=system:serviceaccount:demo-external-secrets:openbao-login token_policies=demo-shared token_ttl=5m >/dev/null

names openbao.yaml | kubectl --context "$OWNER" apply -f -
kubectl --context "$OWNER" -n demo-openbao wait xserviceexport/openbao --for=condition=Protected --timeout=90s
names external-secrets.yaml | kubectl --context "$CALLER" apply -f -
kubectl --context "$CALLER" wait clustersecretstore/demo-openbao --for=condition=Ready --timeout=60s
