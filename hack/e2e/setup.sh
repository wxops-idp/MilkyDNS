#!/usr/bin/env bash
# After `make run`: Traefik and the certificates of cluster a on the control plane, and the peer cluster gpu, which has a gateway but no MilkyDNS.
# Writes both kubeconfigs, the certificates and the clusters' addresses to _output/e2e.
set -euo pipefail
cd "$(dirname "$0")/../.."
OUT=$PWD/_output/e2e; POC=poc/caller-check; HUB=crossplane-milkydns; PEER=milkydns-gpu
kind get clusters 2>/dev/null | grep -qx "$HUB" || { echo "no control plane: make run first"; exit 1; }
if kind get clusters 2>/dev/null | grep -qx "$PEER"; then echo "$PEER exists already: make e2e-clean first"; exit 1; fi
rm -rf "$OUT"; mkdir -p "$OUT"; umask 077
hack/e2e/certs.sh "$OUT/certs"
curl -sfL https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml -o "$OUT/gateway-api.yaml"

traefik() { # cluster, helm arguments: Traefik, answering on 80 and 443 of the node's address as behind a cloud's load balancer
  local k=$OUT/$1.kubeconfig; shift
  kubectl --kubeconfig "$k" apply --server-side -f "$OUT/gateway-api.yaml"
  helm --kubeconfig "$k" upgrade --install traefik traefik --repo https://traefik.github.io/charts --version 43.4.0 -n traefik --create-namespace \
    --set service.spec.type=LoadBalancer --timeout 3m "$@"
  local ip; ip=$(kubectl --kubeconfig "$k" get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
  kubectl --kubeconfig "$k" -n traefik patch svc traefik --subresource=status --type=merge -p "{\"status\":{\"loadBalancer\":{\"ingress\":[{\"ip\":\"$ip\"}]}}}"
  kubectl --kubeconfig "$k" -n traefik rollout status deploy/traefik --timeout=3m
}
hub() {
  kind get kubeconfig --name "$HUB" >"$OUT/hub.kubeconfig"
  local k="kubectl --kubeconfig $OUT/hub.kubeconfig"
  $k apply -f deploy/namespace.yaml
  $k -n milkydns-system create secret generic milkydns-cluster-tls --type=kubernetes.io/tls --from-file=tls.crt="$OUT/certs/a.crt" --from-file=tls.key="$OUT/certs/a.key" \
    --dry-run=client -o yaml | $k apply -f -
  $k -n milkydns-system create configmap milkydns-fleet-ca --from-file=ca.crt="$OUT/certs/fleet.crt" --dry-run=client -o yaml | $k apply -f -
  # The fleet server's image, under the name fn-fleet uses, so that nothing is pulled.
  local image; image=$(sed -n 's/^\timage *= "\(.*\)"$/\1/p' functions/fn-fleet/fleet.go)
  docker build -q -t "$image" images/fleet-server; kind load docker-image "$image" --name "$HUB"
  traefik hub -f hack/e2e/hub-values.yaml
}
gpu() {
  kind create cluster --name "$PEER" -q --kubeconfig "$OUT/gpu.kubeconfig" --wait 90s
  local k="kubectl --kubeconfig $OUT/gpu.kubeconfig" p='experimental.localPlugins.callercheck.source'
  $k create ns traefik; $k create ns demo
  $k -n traefik create secret tls gateway-tls --cert="$OUT/certs/gpu.crt" --key="$OUT/certs/gpu.key"
  $k -n traefik create configmap fleet-ca --from-file=ca.crt="$OUT/certs/fleet.crt"
  traefik gpu -f "$POC/values.yaml" --set-file "$p.go\.mod=$POC/plugin/go.mod" --set-file "$p.\.traefik\.yml=$POC/plugin/.traefik.yml" \
    --set-file "$p.callercheck\.go=$POC/plugin/callercheck.go"
  $k apply -f "$POC/manifests.yaml" -f poc/way-out/gpu-extra.yaml
  $k -n demo rollout status deploy/whoami --timeout=90s; $k -n demo rollout status deploy/grpc --timeout=90s
}
hub >"$OUT/hub.log" 2>&1 & A=$!; gpu >"$OUT/gpu.log" 2>&1 & B=$!
wait $A || { tail -5 "$OUT/hub.log"; exit 1; }; wait $B || { tail -5 "$OUT/gpu.log"; exit 1; }
for c in hub gpu; do
  kubectl --kubeconfig "$OUT/$c.kubeconfig" get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}' >"$OUT/$c.address"
  echo "$c: $(cat "$OUT/$c.address")"
done
