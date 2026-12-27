#!/usr/bin/env bash
# The way out, end to end: a pod in cluster a calls services in cluster gpu, on two temporary kind clusters. KEEP=1 keeps them.
# ROUTES=IngressRoute uses Traefik's own objects in cluster a, instead of Gateway API.
set -euo pipefail
cd "$(dirname "$0")"
W=$(mktemp -d); CC=../caller-check
for c in a gpu; do if kind get clusters 2>/dev/null | grep -qx "milkydns-$c"; then echo "a kind cluster named milkydns-$c already exists: delete it first"; exit 1; fi; done
cleanup() {
  if [ -n "${KEEP:-}" ]; then echo "kept: $W/a.kubeconfig $W/gpu.kubeconfig"; return; fi
  kind delete cluster --name milkydns-a -q & kind delete cluster --name milkydns-gpu -q & wait; rm -rf "$W"
}
trap cleanup EXIT
"$CC/certs.sh" "$W/certs"
curl -sfL https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml -o "$W/gwapi.yaml"

cluster() { # name, then helm arguments
  local name=$1; shift; export KUBECONFIG=$W/$name.kubeconfig
  kind create cluster --name "milkydns-$name" -q --wait 90s
  kubectl apply --server-side -f "$W/gwapi.yaml"
  kubectl create ns traefik; kubectl create ns demo
  kubectl -n traefik create secret tls gateway-tls --cert="$W/certs/gateway.crt" --key="$W/certs/gateway.key"
  kubectl -n traefik create secret tls cluster-tls --cert="$W/certs/a.crt" --key="$W/certs/a.key"
  kubectl -n traefik create configmap fleet-ca --from-file=ca.crt="$W/certs/fleet.crt"
  helm install traefik traefik --repo https://traefik.github.io/charts --version 43.4.0 -n traefik --wait --timeout 3m "$@"
}
P='experimental.localPlugins.callercheck.source'
cluster a -f a-values.yaml >"$W/a.log" 2>&1 & A=$!
cluster gpu -f "$CC/values.yaml" --set-file "$P.go\.mod=$CC/plugin/go.mod" --set-file "$P.\.traefik\.yml=$CC/plugin/.traefik.yml" \
  --set-file "$P.callercheck\.go=$CC/plugin/callercheck.go" >"$W/gpu.log" 2>&1 & B=$!
wait $A || { tail -5 "$W/a.log"; exit 1; }; wait $B || { tail -5 "$W/gpu.log"; exit 1; }

a() { kubectl --kubeconfig "$W/a.kubeconfig" "$@"; }; gpu() { kubectl --kubeconfig "$W/gpu.kubeconfig" "$@"; }
gpu apply -f "$CC/manifests.yaml" -f gpu-extra.yaml >/dev/null
IP=$(gpu get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
PORT=$(gpu -n traefik get svc traefik -o jsonpath='{.spec.ports[?(@.name=="websecure")].nodePort}')
IMG=$(a -n kube-system get deploy coredns -o jsonpath='{.spec.template.spec.containers[0].image}')
fill() { sed "s/PEER_IP/$IP/; s/PEER_PORT/$PORT/; s#DNS_IMAGE#$IMG#; s/EGRESS_IP/${1:-0.0.0.0}/" a.yaml; }
sed -n '/^---/q;p' a.yaml | a apply -f - >/dev/null
fill "$(a -n traefik get svc egress -o jsonpath='{.spec.clusterIP}')" | a apply -f - >/dev/null
if [ "${ROUTES:-}" = IngressRoute ]; then
  a -n traefik delete httproute,backendtlspolicy,gateway --all >/dev/null
  a -n traefik create secret generic fleet-ca --from-file=ca.crt="$W/certs/fleet.crt" >/dev/null
  a apply -f a-ingressroute.yaml >/dev/null
fi
# The one line in the cluster's own DNS. kind has no separate hook, so its ConfigMap is edited.
D=$(a -n traefik get svc fleet-dns -o jsonpath='{.spec.clusterIP}')
{ a -n kube-system get cm coredns -o jsonpath='{.data.Corefile}'; printf '\nwxops.internal:53 {\n    forward . %s\n}\n' "$D"; } >"$W/Corefile"
a -n kube-system create cm coredns --from-file=Corefile="$W/Corefile" --dry-run=client -o yaml | a apply -f - >/dev/null 2>&1
a -n kube-system rollout restart deploy/coredns >/dev/null
a -n kube-system rollout status deploy/coredns --timeout=60s >/dev/null & a -n traefik rollout status deploy/fleet-dns --timeout=60s >/dev/null &
a -n demo wait pod/app --for=condition=Ready --timeout=60s >/dev/null & gpu -n demo rollout status deploy/whoami --timeout=60s >/dev/null &
gpu -n demo rollout status deploy/grpc --timeout=90s >/dev/null & wait
for _ in $(seq 20); do [ "$(a -n demo exec app -c curl -- curl -s -m 3 -o /dev/null -w '%{http_code}' http://whoami.demo.gpu.wxops.internal)" = 200 ] && break; sleep 1; done
./test.sh "$W"
