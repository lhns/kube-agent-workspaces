#!/usr/bin/env bash
# End-to-end check on a throwaway kind cluster. Needs docker, kind, kubectl, helm, go and curl.
# It only ever talks to the context of its own cluster, through its own kubeconfig.
#
# kind has no gVisor, and kube-vnet is not installed (only its VirtualNetwork definition), so this
# proves nothing about isolation between sandboxes.
#
# KEEP=1 keeps the cluster; WORK names the directory for the kubeconfig and other files.
set -euo pipefail

export MSYS_NO_PATHCONV=1 # Git Bash would rewrite paths inside the pods

AGENT_SANDBOX=${AGENT_SANDBOX:-v1.0.15}
PASEO=ghcr.io/getpaseo/paseo:0.22.2
IRON=ironsh/iron-proxy:0.65.0
CLUSTER=kaw-e2e
NS=agent-workspaces

cd "$(dirname "$0")/.."
WORK=${WORK:-$(mktemp -d)}
mkdir -p "$WORK"
if command -v cygpath >/dev/null; then WORK=$(cygpath -m "$WORK"); fi
KC=$WORK/kubeconfig

k() { kubectl --kubeconfig "$KC" --context "kind-$CLUSTER" -n "$NS" "$@"; }
kaw() { "$WORK/kaw$(go env GOEXE)" --kubeconfig "$KC" --context "kind-$CLUSTER" -n "$NS" "$@"; }
in_sandbox() { k exec demo -c session-server -- "$@"; }
step() { printf '\n== %s\n' "$*"; }
fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }

# wait_for SECONDS WHAT COMMAND...
wait_for() {
  local deadline=$((SECONDS + $1)) what=$2
  shift 2
  until "$@" >/dev/null 2>&1; do
    [ "$SECONDS" -lt "$deadline" ] || fail "timeout: $what"
    sleep 3
  done
}
phase_is() { [ "$(k get ws demo -o jsonpath='{.status.phase}')" = "$1" ]; }
gone() { ! k get "$1" "$2"; }

finish() {
  status=$?
  if [ "$status" -ne 0 ]; then
    step "state at failure"
    k get ws,sandbox,deploy,pod,pvc -o wide || true
    k get ws -o yaml || true
    k describe pod demo | tail -30 || true
    k logs deploy/kaw-kube-agent-workspaces --tail=50 || true
    k logs deploy/demo-proxy -c tls --tail=30 || true
  fi
  if [ "${KEEP:-}" != 1 ]; then
    kind delete cluster --name "$CLUSTER" --kubeconfig "$KC"
  fi
  exit "$status"
}

step "build"
go build -o "$WORK/kaw$(go env GOEXE)" ./cmd/kaw
docker build -q -t kaw-e2e:dev .
for image in "$PASEO" "$IRON"; do docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image"; done

step "cluster"
kind get clusters 2>/dev/null | grep -qx "$CLUSTER" || kind create cluster --name "$CLUSTER" --kubeconfig "$KC"
trap finish EXIT
kind export kubeconfig --name "$CLUSTER" --kubeconfig "$KC"
kind load docker-image --name "$CLUSTER" kaw-e2e:dev
# Loading multi-platform images fails with some Docker image stores; the node then pulls them.
for image in "$PASEO" "$IRON"; do kind load docker-image --name "$CLUSTER" "$image" || true; done

step "agent-sandbox $AGENT_SANDBOX and the VirtualNetwork definition"
curl -fsSL -o "$WORK/sandbox.yaml" "https://github.com/kubernetes-sigs/agent-sandbox/releases/download/$AGENT_SANDBOX/sandbox.yaml"
curl -fsSL -o "$WORK/vnet.yaml" \
  https://raw.githubusercontent.com/lhns/kube-vnet/main/config/crd/bases/kube-vnet.lhns.de_virtualnetworks.yaml
k apply --server-side -f "$WORK/sandbox.yaml" -f "$WORK/vnet.yaml" >/dev/null
kubectl --kubeconfig "$KC" --context "kind-$CLUSTER" -n agent-sandbox-system rollout status deploy --timeout=300s

step "install the chart"
k get namespace "$NS" >/dev/null 2>&1 || k create namespace "$NS"
SECRET=dummy-$RANDOM$RANDOM$RANDOM
k create secret generic dummy-grant --from-literal=key="$SECRET"
cat >"$WORK/values.yaml" <<EOF
image: {repository: kaw-e2e, tag: dev, pullPolicy: Never}
config:
  profiles:
    default:
      image: $PASEO
      runtimeClassName: ""
      resources:
        requests: {cpu: 100m, memory: 512Mi}
        limits: {memory: 3Gi}
      vendorHosts: [api.anthropic.com]
      allowedHosts: [github.com, example.com]
  grants:
    - name: dummy
      hosts: [httpbin.org]
      secret: {name: dummy-grant, key: key}
      env: DUMMY_TOKEN
EOF
helm upgrade --install kaw charts/kube-agent-workspaces --kubeconfig "$KC" --kube-context "kind-$CLUSTER" \
  -n "$NS" -f "$WORK/values.yaml" --wait --timeout 5m

step "a workspace reaches Running"
kaw create demo --owner tester --repo https://github.com/octocat/Hello-World --ref test --grant dummy --size 1Gi --wait
kaw list

step "session server"
in_sandbox curl -fsS --noproxy '*' http://127.0.0.1:6767/api/health
echo
in_sandbox curl -fsS --noproxy '*' "$(k get ws demo -o jsonpath='{.status.url}')/api/health"
echo

step "the repository is cloned at the ref"
[ "$(in_sandbox git -C /workspace/Hello-World rev-parse --abbrev-ref HEAD)" = test ] || fail "wrong branch"
in_sandbox ls /workspace/Hello-World

step "proxy: allowed and refused hosts"
code() { in_sandbox curl -s -o /dev/null -w '%{http_code}' --max-time 30 "$@" || true; }
[ "$(code https://example.com/)" = 200 ] || fail "allowed host"
refused=$(code https://www.wikipedia.org/)
case $refused in 000 | 403) echo "refused host: $refused" ;; *) fail "host outside the allow list answered $refused" ;; esac
# Vendor names lead to the second proxy, which leaves TLS alone: the certificate is the vendor's.
vendor=$(in_sandbox curl -sv -o /dev/null --max-time 30 https://api.anthropic.com/ 2>&1) || fail "vendor host: $vendor"
grep -E 'issuer:|< HTTP' <<<"$vendor"
grep -q 'proxy CA' <<<"$vendor" && fail "vendor TLS was opened"

step "the secret stays in the proxy"
[ "$(in_sandbox printenv DUMMY_TOKEN)" = placeholder-dummy ] || fail "placeholder"
pod=$(k get pod demo -o yaml)
for needle in "$SECRET" "$(printf %s "$SECRET" | base64)" dummy-grant; do
  grep -qF -- "$needle" <<<"$pod" && fail "the pod spec mentions the secret"
done
! in_sandbox env | grep -qF "$SECRET" || fail "secret in the environment"
[ "$(in_sandbox ls /ca)" = ca.crt ] || fail "more than the certificate in /ca"
echoed=$(in_sandbox sh -c 'curl -s --max-time 30 -H "Authorization: Bearer $DUMMY_TOKEN" https://httpbin.org/headers' || true)
if grep -qF "Bearer $SECRET" <<<"$echoed"; then
  echo "the proxy swapped the placeholder"
elif grep -qF placeholder-dummy <<<"$echoed"; then
  fail "placeholder not swapped"
else
  echo "NOT PROVEN: httpbin.org did not answer: $echoed"
fi

step "network policy (kind's own, informational)"
direct=$(code --noproxy '*' https://example.com/)
if [ "$direct" = 000 ]; then echo "enforced: no direct way out"; else echo "NOT enforced: direct request answered $direct"; fi

step "stop and start keep the volume"
in_sandbox sh -c 'echo kept >/workspace/Hello-World/kept && echo home >/home/paseo/kept'
ca=$(k get secret demo-proxy-ca -o jsonpath='{.data.ca\.crt}')
kaw stop demo
wait_for 180 "phase Off" phase_is Off
gone pod demo || fail "sandbox pod still there"
[ "$(k get deploy demo-proxy -o jsonpath='{.spec.replicas}')" = 0 ] || fail "proxy not scaled to 0"
kaw start demo
wait_for 300 "phase Running" phase_is Running
[ "$(in_sandbox cat /workspace/Hello-World/kept /home/paseo/kept | tr '\n' ' ')" = "kept home " ] || fail "files lost"
[ "$(k get secret demo-proxy-ca -o jsonpath='{.data.ca\.crt}')" = "$ca" ] || fail "CA replaced"

step "a removed grant restarts the proxy only"
uid=$(k get pod demo -o jsonpath='{.metadata.uid}')
k patch ws demo --type merge -p '{"spec":{"grants":[]}}'
no_secret() { [ -z "$(k get deploy demo-proxy -o jsonpath='{.spec.template.spec.containers[0].env}')" ]; }
wait_for 60 "secret removed from the proxy" no_secret
k rollout status deploy/demo-proxy --timeout=180s
wait_for 180 "phase Running" phase_is Running
[ "$(k get pod demo -o jsonpath='{.metadata.uid}')" = "$uid" ] || fail "sandbox restarted"

step "delete removes all but the volume"
kaw delete demo
for object in sandbox/demo pod/demo deployment/demo-proxy service/demo-proxy configmap/demo-proxy \
  serviceaccount/demo-proxy secret/demo-proxy-ca virtualnetwork/demo-proxy service/demo; do
  wait_for 120 "$object gone" gone "${object%/*}" "${object#*/}"
done
[ "$(k get pvc demo-home -o jsonpath='{.status.phase}')" = Bound ] || fail "volume gone"
kaw create demo --owner tester
wait_for 60 "kept volume refused" phase_is Error
k get ws demo -o jsonpath='{.status.message}'
echo

step "PASS"
