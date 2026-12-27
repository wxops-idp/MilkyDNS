#!/usr/bin/env bash
# What a platform team sets up in OpenBao: a CA signed by the fleet CA, and for each cluster a login and a role that signs only its names.
# $1: the hub's kubeconfig. Then one <cluster>=<kubeconfig> for each cluster. Run it again after a restart: dev mode forgets everything.
set -euo pipefail
cd "$(dirname "$0")"; HUB=$1; shift
ZONE=wxops.internal
k() { kubectl --kubeconfig "$HUB" "$@"; }
bao() { k -n openbao exec -i openbao-0 -- env BAO_ADDR=http://127.0.0.1:8200 BAO_TOKEN=root bao "$@"; }
quiet() { local out; out=$("$@" 2>&1) || { echo "$out" >&2; return 1; }; }

if ! bao secrets list | grep -q '^pki/'; then
  quiet bao secrets enable -max-lease-ttl=43800h pki
  NAME=openbao-$(date +%s)
  CSR=$(bao write -field=csr pki/intermediate/generate/internal common_name="$NAME" key_type=ec key_bits=256 | base64 -w0)
  # cert-manager signs the request with the fleet CA, whose key does not leave its Secret.
  k apply -f - <<Y
apiVersion: cert-manager.io/v1
kind: CertificateRequest
metadata:
  name: $NAME
  namespace: fleet-ca
spec:
  request: $CSR
  isCA: true
  duration: 43800h
  usages: [cert sign, crl sign]
  issuerRef:
    name: fleet-ca
Y
  k -n fleet-ca wait "certificaterequest/$NAME" --for=condition=Ready --timeout=60s
  k -n fleet-ca get certificaterequest "$NAME" -o jsonpath='{.status.certificate}' | base64 -d | quiet bao write pki/intermediate/set-signed certificate=-
fi
for c in "$@"; do
  cluster=${c%%=*} config=${c#*=}
  quiet bao write "pki/roles/$cluster" allowed_domains="$cluster,gw.$cluster.$ZONE${HUB_NAMES:+$([ "$config" = "$HUB" ] && echo ",$HUB_NAMES")}" allow_bare_domains=true allow_subdomains=false \
    allow_localhost=false allow_ip_sans=false allow_wildcard_certificates=false \
    allowed_uri_sans="spiffe://$ZONE/cluster/$cluster" key_type=ec key_bits=256 server_flag=true client_flag=true max_ttl=720h
  bao auth list | grep -q "^$cluster/" || quiet bao auth enable -path="$cluster" jwt
  kubectl --kubeconfig "$config" get --raw /openid/v1/jwks | python3 jwks-to-pem.py | quiet bao write "auth/$cluster/config" jwt_validation_pubkeys=-
  printf 'path "pki/sign/%s" { capabilities = ["update"] }\n' "$cluster" | quiet bao policy write "sign-$cluster" -
  quiet bao write "auth/$cluster/role/renew" role_type=jwt user_claim=sub bound_audiences=vault://milkydns-system/openbao \
    bound_subject=system:serviceaccount:milkydns-system:renew token_policies="sign-$cluster" token_ttl=1m
  echo "openbao: $cluster may renew its own certificate"
done
