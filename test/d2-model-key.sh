#!/usr/bin/env bash
# Test D2, part 1: gives proxy a the DeepSeek key from the secret `open-model`; client a only knows a placeholder.
# Run or approved by the owner, because it puts a real key into use. It prints no key.
set -euo pipefail
export MSYS_NO_PATHCONV=1 KUBECONFIG="${KUBECONFIG:-$(cygpath -m ~/.kube/agent-test.yaml)}"
cd "$(dirname "$0")"

kubectl delete pod iron-a --ignore-not-found --grace-period=5
kubectl apply -f manifests/d-iron-proxy.yaml
kubectl wait --for=condition=Ready pod/iron-a --timeout=40s

try() {
  kubectl exec client-a -- curl -s -m 15 -o /dev/null -w "$1: %{http_code}\n" --cacert /work/ca.pem \
    -H "Authorization: Bearer $2" https://api.deepseek.com/models
}
try "with the placeholder (expect 200)" placeholder-deepseek
try "with anything else (expect 401)" something-else
