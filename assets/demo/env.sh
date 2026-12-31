# The demo's shell, set up off camera: kubectl contexts a and gpu, both gateways' addresses, and a make that keeps its output in a log.
demo_dir=${MILKYDNS_DEMO_DIR:?build.sh sets it}
cd "${MILKYDNS_ROOT:?build.sh sets it}"
make() {
  local start=$SECONDS
  if env -u KUBECONFIG make "$@" >>"$demo_dir/make.log" 2>&1; then
    printf '✓ done in %dm%02ds\n' $(((SECONDS - start) / 60)) $(((SECONDS - start) % 60))
  else
    echo "make $* failed" | tee "$demo_dir/failed"
    return 1
  fi
}
export KUBECONFIG=$demo_dir/kubeconfig
export A=$(cat _output/e2e/hub.address 2>/dev/null) GPU=$(cat _output/e2e/gpu.address 2>/dev/null)
PS1='demo $ '
clear
