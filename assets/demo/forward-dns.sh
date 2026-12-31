#!/usr/bin/env bash
# The one change to cluster a's own DNS: forward the fleet's zone to MilkyDNS. Restarting CoreDNS only saves a minute, on a test cluster.
set -euo pipefail
k="kubectl --context a -n kube-system"
block="wxops.internal:53 {
    forward . $(kubectl --context a get xcluster a -o jsonpath='{.status.dnsAddress}')
}"
$k create cm coredns --from-literal=Corefile="$($k get cm coredns -o jsonpath='{.data.Corefile}' | sed '/^wxops.internal:53 {/,/^}/d')
$block" --dry-run=client -o yaml | $k replace -f - >/dev/null
$k rollout restart deploy/coredns >/dev/null
$k rollout status deploy/coredns --timeout=90s >/dev/null
echo "$block"
