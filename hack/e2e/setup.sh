#!/usr/bin/env bash
# After `make run`: a second control plane with MilkyDNS, gpu, and on both Traefik, a load balancer and the cluster's certificate.
# "basic" as an argument leaves gpu out: one cluster, for the tests that GitHub runs.
# Writes the kubeconfigs, the certificates and the gateways' addresses to _output/e2e. No cluster has joined yet: the tests, or you, do that.
set -euo pipefail
cd "$(dirname "$0")/../.."
OUT=$PWD/_output/e2e; HUB=crossplane-milkydns; PEER=milkydns-gpu
kind get clusters 2>/dev/null | grep -qx "$HUB" || { echo "no control plane: make run first"; exit 1; }
rm -rf "$OUT"; mkdir -p "$OUT"; umask 077
hack/e2e/certs.sh "$OUT/certs"
curl -sfL https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml -o "$OUT/gateway-api.yaml"
IMAGE=$(sed -n 's/^ *default: \(.*fleet-server:.*\)$/\1/p' apis/xfleets/definition.yaml)   # the fleet server's, under the name XFleet uses: nothing is pulled
docker build -q -t "$IMAGE" components/fleet-server >/dev/null
TEST_IMAGES=$(sed -n 's/.*image: "\([^"]*\)".*/\1/p' tests/*.go | sort -u)

# The CLI makes the cluster it runs current: go back to the one that was.
WAS=$(kubectl config current-context 2>/dev/null || true)
back() { [ -z "$WAS" ] || kubectl config use-context "$WAS" >/dev/null; }
trap back EXIT
if [ "${1:-}" != basic ]; then
  make -s run CONTROL_PLANE="$PEER" >"$OUT/gpu-run.log" 2>&1 || { tail -5 "$OUT/gpu-run.log"; exit 1; }
fi
hack/e2e/load-balancer.sh start

member() { # kubeconfig's name, cluster in the fleet, kind cluster, helm arguments
  local k="kubectl --kubeconfig $OUT/$1.kubeconfig" name=$1 cert=$2 kind=$3; shift 3
  kind get kubeconfig --name "$kind" >"$OUT/$name.kubeconfig"
  kind load docker-image "$IMAGE" --name "$kind"
  for i in $TEST_IMAGES; do docker exec "$kind-control-plane" crictl pull "$i" & done # so that no test waits for a download; one that fails is tried again there
  $k -n milkydns-system create secret tls milkydns-cluster-tls --cert="$OUT/certs/$cert.crt" --key="$OUT/certs/$cert.key" --dry-run=client -o yaml | $k apply -f -
  $k -n milkydns-system create configmap milkydns-fleet-ca --from-file=ca.crt="$OUT/certs/fleet.crt" --dry-run=client -o yaml | $k apply -f -
  $k apply --server-side -f "$OUT/gateway-api.yaml"
  helm --kubeconfig "$OUT/$name.kubeconfig" upgrade --install traefik traefik --repo https://traefik.github.io/charts --version 43.4.0 -n traefik --create-namespace \
    --timeout 3m "$@"
  $k -n traefik rollout status deploy/traefik --timeout=3m
  $k -n traefik wait svc/traefik --for=jsonpath='{.status.loadBalancer.ingress[0].ip}' --timeout=2m
  $k -n traefik get svc traefik -o jsonpath='{.status.loadBalancer.ingress[0].ip}' >"$OUT/$name.address"
  wait # for the test images
}
gpu() {
  local k="kubectl --kubeconfig $OUT/gpu.kubeconfig"
  member gpu gpu "$PEER" -f deploy/traefik/callercheck.yaml -f hack/e2e/gpu-values.yaml
  $k apply -f hack/e2e/exports.yaml
  $k -n demo rollout status deploy/whoami --timeout=90s; $k -n demo rollout status deploy/grpc --timeout=90s
}
member hub a "$HUB" -f deploy/traefik/callercheck.yaml -f hack/e2e/hub-values.yaml >"$OUT/hub.log" 2>&1 & A=$!
if [ "${1:-}" != basic ]; then
  gpu >"$OUT/gpu.log" 2>&1 & B=$!
  wait $B || { tail -5 "$OUT/gpu.log"; exit 1; }
fi
wait $A || { tail -5 "$OUT/hub.log"; exit 1; }
for f in "$OUT"/*.address; do echo "$(basename "$f" .address): $(cat "$f")"; done
