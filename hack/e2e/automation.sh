#!/usr/bin/env bash
# After `make e2e-setup`, before any cluster has joined: cert-manager on both clusters, and OpenBao in dev mode on the hub, shared with gpu.
# The fleet still starts by hand, but under a fleet CA that cert-manager made: the certificates in _output/e2e/certs are signed again with it.
set -euo pipefail
cd "$(dirname "$0")/../.."
OUT=$PWD/_output/e2e HUB=$PWD/_output/e2e/hub.kubeconfig GPU=$PWD/_output/e2e/gpu.kubeconfig A=hack/e2e/automation
[ -s "$OUT/gpu.address" ] || { echo "make e2e-setup first"; exit 1; }
umask 077
chart() { # kubeconfig, name, repository, version, more arguments
  local k=$1 name=$2 repo=$3 version=$4; shift 4
  helm --kubeconfig "$k" upgrade --install "$name" "$name" --repo "$repo" --version "$version" -n "$name" --create-namespace --wait --timeout 4m "$@"
}
chart "$HUB" cert-manager https://charts.jetstack.io v1.22.0 --set crds.enabled=true >"$OUT/automation-1.log" 2>&1 & P1=$!
chart "$GPU" cert-manager https://charts.jetstack.io v1.22.0 --set crds.enabled=true >"$OUT/automation-2.log" 2>&1 & P2=$!
chart "$HUB" openbao https://openbao.github.io/openbao-helm 0.30.9 -f $A/openbao-values.yaml >"$OUT/automation-3.log" 2>&1 & P3=$!
n=1; for p in $P1 $P2 $P3; do wait $p || { tail -5 "$OUT/automation-$n.log"; exit 1; }; n=$((n + 1)); done

k() { kubectl --kubeconfig "$HUB" "$@"; }
k apply -f $A/fleet-ca.yaml >/dev/null
k -n fleet-ca wait certificate/fleet-ca issuer/fleet-ca --for=condition=Ready --timeout=60s >/dev/null
rm -rf "$OUT/certs"; mkdir -p "$OUT/certs"
for f in crt key; do k -n fleet-ca get secret fleet-ca -o jsonpath="{.data.tls\.$f}" | base64 -d >"$OUT/certs/fleet.$f"; done
hack/e2e/certs.sh "$OUT/certs"
for c in "$HUB a" "$GPU gpu"; do
  set -- $c
  kubectl --kubeconfig "$1" -n milkydns-system create secret tls milkydns-cluster-tls --cert="$OUT/certs/$2.crt" --key="$OUT/certs/$2.key" --dry-run=client -o yaml |
    kubectl --kubeconfig "$1" replace -f - >/dev/null
  kubectl --kubeconfig "$1" -n milkydns-system create configmap milkydns-fleet-ca --from-file=ca.crt="$OUT/certs/fleet.crt" --dry-run=client -o yaml |
    kubectl --kubeconfig "$1" replace -f - >/dev/null
done
HUB_NAMES=fleet.wxops.internal $A/openbao.sh "$HUB" a="$HUB" gpu="$GPU"
k apply -f - >/dev/null <<Y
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
Y
echo "ready: the fleet starts by hand, and each cluster can move to OpenBao with $A/renew.sh"
