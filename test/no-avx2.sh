#!/usr/bin/env bash
# Does the workspace image work on a CPU without AVX2? Run for every new image, on a worker
# that lacks it. Each agent makes one real request; without a login it must be refused by its
# provider or ask for a login, not crash.
# Usage: test/no-avx2.sh IMAGE [NODE]
set -euo pipefail
export KUBECONFIG=${KUBECONFIG:-$(cygpath -m ~/.kube/agent-test.yaml 2>/dev/null || echo ~/.kube/agent-test.yaml)} MSYS_NO_PATHCONV=1
image=${1:?image}
node=${2:-kube-worker-04}

trap 'kubectl delete pod no-avx2 --now --ignore-not-found >/dev/null' EXIT
kubectl apply -f - >/dev/null 2>&1 <<Y
apiVersion: v1
kind: Pod
metadata: {name: no-avx2, namespace: agent-test}
spec:
  nodeSelector: {kubernetes.io/hostname: $node}
  runtimeClassName: gvisor
  restartPolicy: Never
  automountServiceAccountToken: false
  terminationGracePeriodSeconds: 1
  securityContext: {runAsNonRoot: true, runAsUser: 1000, runAsGroup: 1000, fsGroup: 1000}
  containers:
    - name: probe
      image: $image
      env: [{name: DEEPSEEK_API_KEY, value: placeholder}]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
      resources: {requests: {cpu: 500m, memory: 512Mi}, limits: {memory: 2Gi}}
Y
kubectl wait --for=condition=Ready pod/no-avx2 --timeout=300s >/dev/null
kubectl exec -i no-avx2 -- bash -s <<'S'
! grep -qw avx2 /proc/cpuinfo || { echo "this CPU has AVX2: choose another node"; exit 1; }
mkdir -p /tmp/w && cd /tmp/w && git init -q .
try() { # NAME EXPECTED COMMAND...
  local name=$1 want=$2 code=0
  shift 2
  timeout 60 "$@" </dev/null >"/tmp/$name.log" 2>&1 || code=$?
  if [ "$code" = 1 ] && grep -qiE "$want" "/tmp/$name.log"; then echo "ok: $name"; else
    echo "FAIL: $name, exit $code: $(tail -c 300 "/tmp/$name.log")"; return 1
  fi
}
pids=()
try claude 'not logged in' claude -p hi & pids+=($!)
try codex 'not logged in' codex exec --skip-git-repo-check hi & pids+=($!)
try opencode 'authentication' opencode run -m deepseek/deepseek-v4-pro hi & pids+=($!)
try omp 'authentication' omp -p hi & pids+=($!)
try gh 'not logged' gh auth status & pids+=($!)
failed=0
for p in "${pids[@]}"; do wait "$p" || failed=1; done
for _ in $(seq 20); do
  n=$(paseo provider ls 2>/dev/null | grep -cE '^(claude|codex|opencode|omp) .* available ' || true)
  [ "$n" = 4 ] && break
  sleep 3
done
[ "$n" = 4 ] && echo "ok: Paseo finds all four" || { echo "FAIL: Paseo finds $n of 4"; failed=1; }
if mise use -g -q python@3.13 >/tmp/mise.log 2>&1 && "$(mise which python3)" -c 'import ctypes, hashlib, sqlite3, ssl'; then
  echo "ok: Python from mise"
else
  echo "FAIL: mise or its Python: $(tail -c 300 /tmp/mise.log)"; failed=1
fi
exit $failed
S
echo PASS
