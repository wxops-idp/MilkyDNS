#!/usr/bin/env bash
# `make demo`: two local clusters, joined, and one service shared between them. Run it again at any time: what is there already is used, never replaced.
set -euo pipefail
cd "$(dirname "$0")/.."
OUT=$PWD/_output/e2e LOG=$PWD/_output/demo.log HUB_CLUSTER=crossplane-milkydns GPU_CLUSTER=milkydns-gpu NAME=hello.demo.gpu.wxops.internal
START=$SECONDS
say() { printf '\n\033[1m%s\033[0m\n' "$*"; }
fail() { printf '\n%s\n' "$*" >&2; exit 1; }
quiet() { "$@" >>"$LOG" 2>&1 || { tail -15 "$LOG" >&2; fail "It stopped here. The whole log: $LOG"; }; }
hub() { kubectl --kubeconfig "$OUT/hub.kubeconfig" "$@"; }
gpu() { kubectl --kubeconfig "$OUT/gpu.kubeconfig" "$@"; }

missing=""; for c in docker kind kubectl helm openssl curl go crossplane; do command -v $c >/dev/null || missing="$missing $c"; done
[ -z "$missing" ] || fail "Please install first:$missing"
docker info >/dev/null 2>&1 || fail "Docker does not run."
mkdir -p _output; : >"$LOG"
# The crossplane CLI makes its cluster the current context: go back to yours.
WAS=$(kubectl config current-context 2>/dev/null || true)
back() { [ -z "$WAS" ] || kubectl config use-context "$WAS" >/dev/null 2>&1 || true; }
trap back EXIT

say "1. Two clusters: a, where an application runs, and gpu, where a service runs"
if [ -s "$OUT/hub.address" ] && [ -s "$OUT/gpu.address" ]; then
  hub get --raw /readyz >/dev/null 2>&1 && gpu get --raw /readyz >/dev/null 2>&1 || fail "The clusters of an earlier run do not answer. Remove them: make e2e-clean stop"
  echo "   There already: using them."
else
  # Started here, but not finished: go on. Made by somebody else: leave it alone.
  if [ ! -f _output/demo-started ] && kind get clusters 2>/dev/null | grep -qxE "$HUB_CLUSTER|$GPU_CLUSTER"; then
    fail "A cluster called $HUB_CLUSTER or $GPU_CLUSTER is there already, and this demo did not make it. If you do not need it: make e2e-clean stop"
  fi
  touch _output/demo-started
  echo "   About 3 minutes, and longer the first time, when images are downloaded."
  quiet make run
  quiet make e2e-setup
  rm _output/demo-started
fi
HUB=$(cat "$OUT/hub.address") GPU=$(cat "$OUT/gpu.address")

say "2. They join: the hub lists both, and each one pulls the list"
membership() { printf 'apiVersion: wxops.cloud/v1alpha1\nkind: XCluster\nmetadata: {name: %s}\nspec: {hub: {host: fleet.wxops.internal, address: %s}, gatewayServiceRef: {namespace: traefik, name: traefik}}\n' "$1" "$HUB"; }
hub get xfleet wxops >/dev/null 2>&1 || quiet hub apply -f - <<Y
apiVersion: wxops.cloud/v1alpha1
kind: XFleet
metadata: {name: wxops}
spec:
  zone: wxops.internal
  trustDomain: wxops.internal
  clusters: [{name: a, gateway: {address: $HUB}}, {name: gpu, gateway: {address: $GPU}}]
  gatewayServiceRef: {namespace: traefik, name: traefik}
Y
quiet hub wait xfleet/wxops --for=jsonpath='{.status.ready}'=true --timeout=3m
hub get xcluster a >/dev/null 2>&1 || membership a | quiet hub apply -f -
gpu get xcluster gpu >/dev/null 2>&1 || membership gpu | quiet gpu apply -f -
quiet hub wait xcluster/a --for=condition=RoutesReady --timeout=3m
quiet gpu wait xcluster/gpu --for=condition=RoutesReady --timeout=3m

# The one manual step of joining: the cluster's DNS forwards the fleet's zone.
DNS=$(hub get xcluster a -o jsonpath='{.status.dnsAddress}')
corefile() { hub -n kube-system get cm coredns -o jsonpath='{.data.Corefile}'; }
if ! corefile | grep -A1 '^wxops.internal:53 {' | grep -qF "forward . $DNS"; then
  { corefile | sed '/^wxops.internal:53 {/,/^}/d'; printf '\nwxops.internal:53 {\n    forward . %s\n}\n' "$DNS"; } >_output/Corefile
  hub -n kube-system create cm coredns --from-file=Corefile=_output/Corefile --dry-run=client -o yaml | quiet hub replace -f -
  quiet hub -n kube-system rollout restart deploy/coredns
  quiet hub -n kube-system rollout status deploy/coredns --timeout=90s
fi
hub create namespace demo --dry-run=client -o yaml | quiet hub apply -f -
hub -n demo get pod app >/dev/null 2>&1 || quiet hub -n demo run app --image=curlimages/curl:8.11.1 --command -- sleep infinity
quiet hub -n demo wait pod/app --for=condition=Ready --timeout=3m
hub get xcluster; gpu get xcluster

call() { hub -n demo exec app -- curl -s -m 5 "$@" "http://$NAME" 2>/dev/null || true; }
expect() { # the answer that must come
  local got; for _ in $(seq 60); do got=$(call -o /dev/null -w '%{http_code}'); [ "$got" != "$1" ] || break; sleep 1; done
  [ "$got" = "$1" ] || fail "Expected $1, and got ${got:-nothing}. kubectl --kubeconfig $OUT/gpu.kubeconfig -n demo describe xserviceexport hello says why."
  printf '   \033[36m$ curl http://%s\033[0m\n   -> %s, %s\n' "$NAME" "$got" "$2"
}
quiet gpu -n demo delete xserviceexport hello --ignore-not-found --cascade=foreground --timeout=60s

say "3. A pod in a calls a service in gpu, by its name"
expect 404 "nothing is shared yet"

say "4. gpu shares it, with nobody so far"
tee _output/hello.yaml <<Y | sed 's/^/   /'
apiVersion: wxops.cloud/v1alpha1
kind: XServiceExport
metadata:
  name: hello
  namespace: demo
spec:
  serviceRef:
    name: whoami
    port: 80
  allowedClusters: []
Y
quiet gpu apply -f _output/hello.yaml
quiet gpu -n demo wait xserviceexport/hello --for=condition=Protected --timeout=2m
expect 403 "a is not on the list"

say "5. gpu allows a"
echo '   allowedClusters: ["a"]'
quiet gpu -n demo patch xserviceexport hello --type=merge -p '{"spec":{"allowedClusters":["a"]}}'
expect 200 "a is allowed"
call | grep -E '^(Hostname|Host)' | sed 's/^/      /'

say "Done, in $(((SECONDS - START) / 60))m $(((SECONDS - START) % 60))s."
cat <<T
   The pod sent plain HTTP to a name. Between the clusters the call went over mutual TLS, and gpu decided who gets in.

   Call it yourself:  kubectl --kubeconfig _output/e2e/hub.kubeconfig -n demo exec app -- curl -s http://$NAME
   Go on from here:   https://wxops-idp.github.io/MilkyDNS/docs/guides/try-it-locally.html
   Remove it all:     make e2e-clean stop
T
