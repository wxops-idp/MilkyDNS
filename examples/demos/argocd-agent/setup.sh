#!/usr/bin/env bash
# Demo 4: Argo CD Agent. One Argo CD in one cluster decides what runs in another, which nobody has to reach from outside.
# setup.sh <kubectl context of the central cluster> <its name in the fleet> <kubectl context of the other> <its name in the fleet>
set -euo pipefail
[ $# = 4 ] || { sed -n 3p "$0"; exit 1; }
CENTRAL=$1 central=$2 EDGE=$3 edge=$4; cd "$(dirname "$0")"
names() { sed "s/\.gpu\.wxops/.$central.wxops/; s/^    - a\$/    - $edge/"; }
argocd() { helm --kube-context "$1" upgrade --install argocd argo-cd --repo https://argoproj.github.io/argo-helm --version 10.21.1 -n demo-argocd --create-namespace --wait --timeout 4m -f "$2" >/dev/null; }

# 1. Argo CD in both: the central one keeps the applications, the other one deploys them
argocd "$CENTRAL" argocd-central.values & argocd "$EDGE" argocd-edge.values; wait $!

# 2. The agent's central part, shared with one cluster
kubectl kustomize central | kubectl --context "$CENTRAL" apply --server-side -f - >/dev/null
names <share.yaml | kubectl --context "$CENTRAL" apply -f -
kubectl --context "$CENTRAL" -n demo-argocd rollout status deploy/argocd-agent-principal --timeout=2m
kubectl --context "$CENTRAL" -n demo-argocd wait xserviceexport/argocd-agent --for=condition=Protected --timeout=2m

# 3. The agent, and the one namespace it may fill
kubectl --context "$EDGE" apply -f rights.yaml
kubectl kustomize edge | names | kubectl --context "$EDGE" apply --server-side -f - >/dev/null
kubectl --context "$EDGE" -n demo-argocd rollout status deploy/argocd-agent-agent --timeout=2m

# 4. One application, written in the central cluster
kubectl --context "$CENTRAL" apply -f application.yaml
for state in sync.status=Synced health.status=Healthy; do
  kubectl --context "$CENTRAL" -n demo-a wait application/guestbook --for=jsonpath="{.status.${state%=*}}=${state#*=}" --timeout=3m
done
