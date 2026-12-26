#!/usr/bin/env bash
# Throwaway certificates in $1: a fleet CA, the gateway, clusters a and b, cluster a signed by a stranger, and a and b signed by an
# automation CA (as OpenBao would hold) that the fleet CA signed.
set -euo pipefail
mkdir -p "$1"; cd "$1"
ca() { openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj "/CN=$1" -keyout "$1.key" -out "$1.crt" 2>/dev/null; }
leaf() { # name, CA, SAN, usage
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$1" -keyout "$1.key" -out "$1.csr" 2>/dev/null
  openssl x509 -req -in "$1.csr" -CA "$2.crt" -CAkey "$2.key" -CAcreateserial -days 2 -out "$1.crt" \
    -extfile <(printf 'subjectAltName=%s\nextendedKeyUsage=%s\n' "$3" "$4") 2>/dev/null
}
ca fleet; ca stranger
leaf gateway fleet "DNS:gw.gpu.wxops.internal,DNS:*.demo.gpu.wxops.internal,DNS:public.example.test" serverAuth
leaf a fleet URI:spiffe://wxops.internal/cluster/a clientAuth
leaf b fleet URI:spiffe://wxops.internal/cluster/b clientAuth
leaf fake-a stranger URI:spiffe://wxops.internal/cluster/a clientAuth
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=automation -keyout automation.key -out automation.csr 2>/dev/null
openssl x509 -req -in automation.csr -CA fleet.crt -CAkey fleet.key -CAcreateserial -days 2 -out automation.crt \
  -extfile <(printf 'basicConstraints=critical,CA:TRUE,pathlen:0\nkeyUsage=critical,keyCertSign\n') 2>/dev/null
for c in a b; do
  leaf "auto-$c" automation "URI:spiffe://wxops.internal/cluster/$c" clientAuth
  cat automation.crt >>"auto-$c.crt"   # a certificate is presented with the CA that signed it
done
