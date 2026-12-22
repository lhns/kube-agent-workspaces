#!/usr/bin/env bash
# Test D5: deleting a proxy ends its sandbox's access. Test D7: a second proxy passes vendor traffic unopened.
# No credentials are involved. Deletes and recreates only the test pod iron-a.
cd "$(dirname "$0")" || exit 1
KUBECONFIG="${AGENT_TEST_KUBECONFIG:-$HOME/.kube/agent-test.yaml}"
command -v cygpath >/dev/null && KUBECONFIG=$(cygpath -m "$KUBECONFIG")
export KUBECONFIG MSYS_NO_PATHCONV=1
k() { kubectl -n agent-test "$@"; }

k apply -f manifests/d-iron-sni.yaml >/dev/null 2>&1
k wait --for=condition=Ready pod/client-a pod/iron-a pod/iron-sni --timeout=60s >/dev/null ||
  { echo "the test pods aren't ready, nothing was tested" >&2; exit 1; }
sleep 4 # until the network rules for a new pod are in place

visit() { # proxy, host, curl options
  local proxy=$1 host=$2; shift 2
  echo "$host through $proxy:"
  k exec client-a -- curl -sv -m 10 -x "http://$proxy:8080" "$@" -o /dev/null -w '  http %{http_code}\n' "https://$host/" 2>&1 |
    grep -E 'issuer:|  http [0-9]'
}
echo "== D7: iron-a shows our throwaway CA as issuer, iron-sni must show a public one"
visit iron-a api.anthropic.com --cacert /work/ca.pem
visit iron-sni api.anthropic.com
visit iron-sni chatgpt.com
echo "== D7: a host that isn't on the list (expect http 000)"
visit iron-sni example.com

echo "== D5: before and after deleting proxy a (expect 200, then 000)"
get() { k exec client-a -- curl -s -m 8 --cacert /work/ca.pem -o /dev/null -w '  http %{http_code}\n' https://httpbin.org/get 2>/dev/null; }
get
k delete pod iron-a --grace-period=1 >/dev/null
get
k apply -f manifests/d-iron-proxy.yaml >/dev/null 2>&1
k wait --for=condition=Ready pod/iron-a --timeout=60s
