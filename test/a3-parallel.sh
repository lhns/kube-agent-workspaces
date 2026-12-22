#!/usr/bin/env bash
# A3: do sandboxes that start at the same moment get their network? (gVisor PR 17815)
# Runs bubblewrap as Codex does. Usage: test/a3-parallel.sh NODE...
# `control` instead of a node name runs it in the pod harness-probe, started before the update.
set -euo pipefail
export KUBECONFIG=${KUBECONFIG:-$(cygpath -m ~/.kube/agent-test.yaml 2>/dev/null || echo ~/.kube/agent-test.yaml)} MSYS_NO_PATHCONV=1
bwrap=/workspace/codex/lib/node_modules/@openai/codex/node_modules/@openai/codex-linux-x64/vendor/x86_64-unknown-linux-musl/codex-resources/bwrap

read -r -d '' probe <<'S' || true
b=$1; cd "$(mktemp -d)"
# Each sandbox writes its own exit code: bash's `wait -n` also reports 127 for a job that
# ended before the wait, which looks like a failure.
run() { "$b" --unshare-all --die-with-parent --ro-bind / / --proc /proc --dev /dev -- sh -c 'sleep 0.05' 2>>err; echo $? >>codes; }
for n in 2:40 4:40 8:32 32:8; do
  p=${n%:*}; : >codes
  for _ in $(seq "${n#*:}"); do
    for _ in $(seq "$p"); do run & done
    wait
  done
  printf '%s at once: %s of %s failed; ' "$p" "$(grep -vcx 0 codes)" "$(wc -l <codes)"
done
echo; sort err | uniq -c | head -3
S

for node in "$@"; do
  if [ "$node" = control ]; then
    echo "control: $(kubectl exec harness-probe -- bash -c "$probe" _ $bwrap)"
    continue
  fi
  kubectl apply -f - >/dev/null <<Y
apiVersion: v1
kind: Pod
metadata: {name: a3-parallel, namespace: agent-test}
spec:
  nodeSelector: {kubernetes.io/hostname: $node}
  runtimeClassName: gvisor
  restartPolicy: Never
  automountServiceAccountToken: false
  terminationGracePeriodSeconds: 1
  securityContext: {runAsNonRoot: true, runAsUser: 1000, runAsGroup: 1000}
  containers:
    - name: probe
      image: debian:bookworm-slim
      command: [sleep, "900"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
      resources: {requests: {cpu: 500m, memory: 256Mi}, limits: {memory: 1Gi}}
Y
  trap 'kubectl delete pod a3-parallel --now --ignore-not-found >/dev/null' EXIT
  kubectl wait --for=condition=Ready pod/a3-parallel --timeout=90s >/dev/null || { kubectl describe pod a3-parallel | tail -4; kubectl delete pod a3-parallel --now >/dev/null; continue; }
  kubectl exec harness-probe -- cat $bwrap | kubectl exec -i a3-parallel -- sh -c 'cat >/tmp/bwrap && chmod +x /tmp/bwrap'
  echo "$(kubectl get pod a3-parallel -o jsonpath='{.spec.nodeName}'): $(kubectl exec a3-parallel -- bash -c "$probe" _ /tmp/bwrap)"
  kubectl delete pod a3-parallel --now --wait >/dev/null
done
