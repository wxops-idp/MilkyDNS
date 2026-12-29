#!/usr/bin/env bash
# Calls the gateway as different clusters, through Gateway API and through Ingress. $1: the certificates' folder. SNI names the gateway, Host names the service.
set -uo pipefail
C=$1; fail=0; SNI=gw.gpu.wxops.internal
IP=$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
PORT=$(kubectl -n traefik get svc traefik -o jsonpath='{.spec.ports[?(@.name=="websecure")].nodePort}')
call() { # certificate or -, service, more curl arguments
  local crt=$1 svc=$2; shift 2; local id=(); [ "$crt" = - ] || id=(--cert "$C/$crt.crt" --key "$C/$crt.key")
  curl -s -m 5 --cacert "$C/fleet.crt" "${id[@]}" --resolve "$SNI:$PORT:$IP" \
    -H "Host: ${HOST:-$svc.demo.gpu.wxops.internal}" "$@" "https://$SNI:$PORT/"
}
check() { # name, wanted status or "tls" (refused in the TLS handshake), call arguments
  local name=$1 want=$2 got; shift 2; got=$(call "$@" -o /dev/null -w '%{http_code} %{errormsg}')
  case $got in "000 "*alert*|"000 "*"reset by peer"*) got=tls ;; *) got=${got%% *} ;; esac
  if [ "$got" = "$want" ]; then echo "PASS $got  $name"; else echo "FAIL $got, want $want  $name"; fail=1; fi
}
check "an allowed cluster gets in"                          200 a whoami
check "an allowed cluster gets in over HTTP/1.1"            200 a whoami --http1.1
check "a cluster that is not allowed is refused"            403 b whoami
check "no certificate: no connection"                       tls - whoami
check "the right name from a stranger's CA: no connection"  tls fake-a whoami
check "signed by the automation CA, under the same root: in"  200 auto-a whoami
check "the same for a cluster that is not allowed: refused" 403 auto-b whoami
check "a service that allows nobody refuses everyone"       403 a private
check "a missing middleware never opens the service"        404 a broken
check "a name nobody exported is not found"                 404 a nothing
INFO='Subject="CN=a";URI="spiffe://wxops.internal/cluster/a"'
check "a forged certificate header is ignored"              403 b whoami -H "X-Forwarded-Tls-Client-Cert-Info: $INFO" -H "X-Forwarded-Tls-Client-Cert: $(grep -v CERT "$C/a.crt" | tr -d '\n')"
h=$(call a whoami -D - -o /dev/null); grep -qi 'x-team-middleware: ran' <<<"$h" && echo "PASS      the team's middleware runs for an allowed cluster" || { echo "FAIL      the team's middleware did not run"; fail=1; }
h=$(call b whoami -D - -o /dev/null); grep -qi 'x-team-middleware' <<<"$h" && { echo "FAIL      the team's middleware ran for a refused cluster"; fail=1; } || echo "PASS      the team's middleware does not run for a refused cluster"
call a whoami | grep -q '^Host: whoami.demo.gpu.wxops.internal' && echo "PASS      the service sees its own name in Host" || { echo "FAIL      Host was changed"; fail=1; }
echo "-- Ingress, SNI names the gateway"; SNI=gw.demo.gpu.wxops.internal
check "an allowed cluster gets in"                          200 a ing
check "a cluster that is not allowed is refused"            403 b ing
check "no certificate: no connection"                       tls - ing
check "the right name from a stranger's CA: no connection"  tls fake-a ing
echo "-- Ingress, SNI names the service"; SNI=ing.demo.gpu.wxops.internal
check "an allowed cluster gets in"                          200 a ing
check "no certificate: no connection"                       tls - ing
echo "-- An ordinary public Ingress on the same Traefik"; SNI=public.example.test
HOST=$SNI check "it still needs no certificate"             200 - public
check "its name does not lead into an exported Ingress"     421 - ing
check "its name does not lead into an exported HTTPRoute"   421 - whoami
exit $fail
