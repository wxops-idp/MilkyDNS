#!/usr/bin/env bash
# The caller check, end to end on a temporary kind cluster with its own kubeconfig. KEEP=1 keeps the cluster.
set -euo pipefail
cd "$(dirname "$0")"
NAME=milkydns-poc; W=$(mktemp -d); export KUBECONFIG=$W/kubeconfig
if kind get clusters 2>/dev/null | grep -qx "$NAME"; then echo "a kind cluster named $NAME already exists: delete it first"; exit 1; fi
cleanup() { if [ -n "${KEEP:-}" ]; then echo "kept: export KUBECONFIG=$KUBECONFIG"; else kind delete cluster --name "$NAME" -q; rm -rf "$W"; fi; }
trap cleanup EXIT
./certs.sh "$W/certs"
kind create cluster --name "$NAME" -q --wait 90s
kubectl apply --server-side -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml >/dev/null
kubectl create ns traefik; kubectl create ns demo
kubectl -n traefik create secret tls gateway-tls --cert="$W/certs/gateway.crt" --key="$W/certs/gateway.key"
kubectl -n traefik create configmap fleet-ca --from-file=ca.crt="$W/certs/fleet.crt"
P='experimental.localPlugins.callercheck.source'
helm install traefik traefik --repo https://traefik.github.io/charts --version 43.4.0 -n traefik -f values.yaml --wait --timeout 3m \
  --set-file "$P.go\.mod=plugin/go.mod" --set-file "$P.\.traefik\.yml=plugin/.traefik.yml" --set-file "$P.callercheck\.go=plugin/callercheck.go" >/dev/null
kubectl -n demo create secret tls gateway-tls --cert="$W/certs/gateway.crt" --key="$W/certs/gateway.key"
kubectl -n demo create secret generic fleet-ca --from-file=ca.crt="$W/certs/fleet.crt"
kubectl apply -f manifests.yaml -f ingress.yaml >/dev/null
kubectl -n demo rollout status deploy/whoami --timeout=90s
for _ in $(seq 30); do ./test.sh "$W/certs" >/dev/null && break; sleep 1; done   # until Traefik has read the routes
./test.sh "$W/certs"
