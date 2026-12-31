#!/usr/bin/env bash
# Records the demo from nothing, two new kind clusters to a refused stranger, and builds milkydns-demo.gif and milkydns-demo.mp4.
# RECORD=0 re-composes the last recording without touching a cluster; FROM=n resumes recording at chapter n. See README.md.
set -euo pipefail
cd "$(dirname "$0")"
for tool in d2 vhs ttyd ffmpeg kubectl kind helm envsubst python3; do
  command -v "$tool" >/dev/null || { echo "missing: $tool" >&2; exit 1; }
done
RECORD=${RECORD:-1} FROM=${FROM:-1} CHAPTERS=9
export MILKYDNS_ROOT=$(cd ../.. && pwd) MILKYDNS_DEMO_DIR=$PWD/out/shell
KC=$MILKYDNS_DEMO_DIR/kubeconfig
# The crossplane CLI makes its cluster the current context: go back to yours. The demo's kubeconfig holds both clusters' keys.
WAS=$(kubectl config current-context 2>/dev/null || true)
back() { [ -z "$WAS" ] || kubectl config use-context "$WAS" >/dev/null 2>&1 || true; }
trap back EXIT
k() { kubectl --kubeconfig "$KC" "$@"; }

expect() { # the answer a chapter must have shown, asked again off camera
  local got; for _ in $(seq 30); do
    got=$(k --context a exec app -- curl -s -m 5 -o /dev/null -w '%{http_code}' http://hello.demo.gpu.wxops.internal || true)
    [ "$got" != "$1" ] || return 0; sleep 1
  done
  echo "expected $1, got $got" >&2; exit 1
}
before() { # off camera, between chapters
  case $1 in
    2) back
       python3 -I story.py kubeconfig "$MILKYDNS_ROOT/_output/e2e" "$KC"
       k --context a run app --image=curlimages/curl:8.11.1 --command -- sleep infinity >/dev/null
       k --context a wait pod/app --for=condition=Ready --timeout=3m >/dev/null ;;
    5) expect 404 ;;
    6) expect 404 ;;
    8) expect 403 ;;
    9) expect 200 ;;
  esac
}

if [ "$RECORD" = 1 ] && [ "$FROM" = 1 ]; then
  if kind get clusters 2>/dev/null | grep -qxE 'crossplane-milkydns|milkydns-gpu'; then
    echo "the demo starts from nothing: remove the clusters first (make e2e-clean stop)" >&2; exit 1
  fi
  rm -rf out && mkdir -p "$MILKYDNS_DEMO_DIR"
fi
python3 -I story.py tapes
python3 -I story.py frames   # every diagram state, before any recording: a D2 mistake fails here, not after ten minutes

for n in $(seq 1 $CHAPTERS); do
  if [ "$RECORD" = 1 ] && [ "$n" -ge "$FROM" ]; then
    before "$n"
    (cd "$MILKYDNS_ROOT" && vhs "assets/demo/out/$n.tape" >/dev/null)
    [ ! -f "$MILKYDNS_DEMO_DIR/failed" ] || { cat "$MILKYDNS_DEMO_DIR/failed"; echo "see out/shell/make.log" >&2; exit 1; }
  fi
  python3 -I story.py scene "$n"
done
python3 -I story.py join
rm -f "$KC"
du -h milkydns-demo.gif milkydns-demo.mp4
