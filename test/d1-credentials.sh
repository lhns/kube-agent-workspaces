#!/usr/bin/env bash
# Test D1: does iron-proxy swap a placeholder for the real value, and does the pod never hold it?
# All values are made up. They are sent to the public echo service httpbin.org.
KUBECONFIG="${AGENT_TEST_KUBECONFIG:-$HOME/.kube/agent-test.yaml}"
# kubectl on Windows can't read Git Bash paths such as /c/Users.
command -v cygpath >/dev/null && KUBECONFIG=$(cygpath -m "$KUBECONFIG")
export KUBECONFIG MSYS_NO_PATHCONV=1
kubectl -n agent-test get pod client-a client-b iron-a iron-b >/dev/null || { echo "can't reach the test pods, nothing was tested" >&2; exit 1; }

ask() { # pod, placeholder
  kubectl -n agent-test exec "$1" -- curl -s -m 15 --cacert /work/ca.pem \
    -H "Authorization: Bearer $2" https://httpbin.org/headers | grep -i '"authorization"'
}
echo "client a, own placeholder   (expect real-value-of-a):"; ask client-a placeholder-a
echo "client b, own placeholder   (expect real-value-of-b):"; ask client-b placeholder-b
echo "client a, b's placeholder   (expect placeholder-b):";   ask client-a placeholder-b
echo "real value in pod a's environment or files (expect 0):"
kubectl -n agent-test exec client-a -- sh -c '{ env; cat /ca/* /work/ca.pem; } | grep -c real-value'
echo "real value in proxy a's log (expect 0):"
kubectl -n agent-test logs iron-a --tail=2000 | grep -c real-value
true
