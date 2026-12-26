#!/usr/bin/env bash
# start|stop cloud-provider-kind, which gives every LoadBalancer Service of the kind clusters on this machine an address of its own.
# It drives Docker through its socket. Without it: use the node's address, by patching the Service's status (see README.md here).
set -euo pipefail
NAME=milkydns-load-balancer; IMAGE=registry.k8s.io/cloud-provider-kind/cloud-controller-manager:v0.12.0
case "${1:-}" in
start)
  docker container inspect "$NAME" >/dev/null 2>&1 && exit 0
  if pgrep -f '(^|/)cloud-provider-kind( |$)' >/dev/null || docker ps --format '{{.Image}}' | grep -q cloud-provider-kind; then
    echo "cloud-provider-kind runs already: using it"; exit 0
  fi
  # Only its load balancer: Gateway API and Ingress are Traefik's here.
  docker run -d --rm --name "$NAME" --network kind -v /var/run/docker.sock:/var/run/docker.sock "$IMAGE" --gateway-channel=disabled --enable-default-ingress=false >/dev/null
  ;;
stop) docker stop -t 30 "$NAME" >/dev/null 2>&1 || true ;;
*) echo "usage: $0 start|stop"; exit 1 ;;
esac
