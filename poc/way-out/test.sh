#!/usr/bin/env bash
# The scenarios. $1: the folder with a.kubeconfig, gpu.kubeconfig and certs.
set -uo pipefail
W=$1; C=$W/certs; Z=demo.gpu.wxops.internal; fail=0
a() { kubectl --kubeconfig "$W/a.kubeconfig" "$@"; }; gpu() { kubectl --kubeconfig "$W/gpu.kubeconfig" "$@"; }
pod() { a -n demo exec app -c curl -- curl -s -m 10 "$@"; }
is() { if [[ $2 == $3 ]]; then echo "PASS  $1  ($2)"; else echo "FAIL  $1: got '$2', want '$3'"; fail=1; fi; }
code() { pod -o /dev/null -w '%{http_code}' "$@"; }

is "a fleet name leads to the pod's own gateway" "$(pod -o /dev/null -w '%{remote_ip}' http://whoami.$Z)" "$(a -n traefik get svc egress -o jsonpath='{.spec.clusterIP}')"
is "a pod calls a service in another cluster by name, over plain HTTP" "$(code http://whoami.$Z)" 200
is "the service sees its own name in Host" "$(pod http://whoami.$Z | tr -d '\r' | grep '^Host:')" "Host: whoami.$Z"
is "a service that does not allow this cluster refuses it" "$(code http://private.$Z)" 403
is "a service that is not exported is not found" "$(code http://nothing.$Z)" 404
is "a cluster that is not in the fleet is not found" "$(code http://whoami.demo.mars.wxops.internal)" 404
is "a peer that cannot prove its name gets no request" "$(code http://whoami.demo.bank.wxops.internal)" "50?"
is "a large upload arrives whole" "$(a -n demo exec app -c curl -- sh -c "head -c 20000000 /dev/zero | curl -s -m 20 -o /dev/null -w '%{http_code} %{size_upload}' --data-binary @- http://whoami.$Z")" "200 20000000"
is "a gRPC call crosses, with its trailers" "$(a -n demo exec app -c curl -- sh -c "printf '\0\0\0\0\0' | curl -s -m 10 --http2-prior-knowledge -D - -o /dev/null -H 'content-type: application/grpc' -H 'te: trailers' --data-binary @- http://grpc.$Z/grpc.health.v1.Health/Check" | tr -d '\r' | grep -i '^grpc-status')" "grpc-status: 0"

AIP=$(a get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
APORT=$(a -n traefik get svc traefik -o jsonpath='{.spec.ports[?(@.name=="websecure")].nodePort}')
is "a member cannot use this gateway to reach a third cluster" "$(curl -s -m 5 -o /dev/null -w '%{http_code}' --cacert "$C/fleet.crt" --cert "$C/b.crt" --key "$C/b.key" --resolve "gw.gpu.wxops.internal:$APORT:$AIP" -H "Host: whoami.$Z" "https://gw.gpu.wxops.internal:$APORT/")" 404
is "the way out has no port outside the cluster" "$(a -n traefik get svc -o jsonpath='{range .items[*]}{range .spec.ports[?(@.nodePort)]}{.name} {end}{end}')" "websecure "

cert() { a -n traefik create secret tls cluster-tls --cert="$C/$1.crt" --key="$C/$1.key" --dry-run=client -o yaml | a apply -f - >/dev/null 2>&1; }
until_code() { local got=; for _ in $(seq 40); do got=$(code "http://whoami.$Z"); [ "$got" = "$1" ] && break; sleep 0.5; done; echo "$got"; }
cert b; is "a replaced certificate is used without a restart: as b, refused" "$(until_code 403)" 403
cert a; is "and as a again, let in" "$(until_code 200)" 200

gpu -n traefik scale deploy/traefik --replicas=0 >/dev/null; gpu -n traefik wait pod -l app.kubernetes.io/name=traefik --for=delete --timeout=40s >/dev/null 2>&1
is "a peer that is down gives a gateway error" "$(code "http://whoami.$Z")" "50?"
gpu -n traefik scale deploy/traefik --replicas=1 >/dev/null; gpu -n traefik rollout status deploy/traefik --timeout=40s >/dev/null
is "it works again when the peer is back" "$(until_code 200)" 200
exit $fail
