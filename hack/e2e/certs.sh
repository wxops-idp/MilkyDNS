#!/usr/bin/env bash
# Throwaway certificates for the end-to-end tests, in $1, as ADR-007 describes them: one per cluster, signed by one fleet CA.
set -euo pipefail
mkdir -p "$1"; cd "$1"
ca() { openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj "/CN=$1" -keyout "$1.key" -out "$1.crt" 2>/dev/null; }
leaf() { # file, CA, cluster, more names
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$3" -keyout "$1.key" -out "$1.csr" 2>/dev/null
  openssl x509 -req -in "$1.csr" -CA "$2.crt" -CAkey "$2.key" -CAcreateserial -days "${DAYS:-30}" -out "$1.crt" \
    -extfile <(printf 'subjectAltName=URI:spiffe://wxops.internal/cluster/%s%s\nextendedKeyUsage=clientAuth,serverAuth\n' "$3" "${4:-}") 2>/dev/null
}
# A fleet CA that is there already is used: cert-manager may have made it.
[ -f fleet.crt ] || ca fleet
ca stranger
leaf a fleet a ,DNS:gw.a.wxops.internal,DNS:fleet.wxops.internal   # the hub is cluster a
leaf gpu fleet gpu ,DNS:gw.gpu.wxops.internal
leaf b fleet b
leaf stranger-a stranger a ,DNS:gw.a.wxops.internal,DNS:fleet.wxops.internal
