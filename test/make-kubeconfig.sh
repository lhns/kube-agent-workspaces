#!/usr/bin/env bash
# Writes a kubeconfig for the tester account, valid for 7 days. Run in Git Bash as cluster admin.
set -euo pipefail
out=${1:-$HOME/.kube/agent-test.yaml}
jp() { kubectl config view --minify --flatten --raw -o "jsonpath=$1"; }
server=$(jp '{.clusters[0].cluster.server}')
ca=$(jp '{.clusters[0].cluster.certificate-authority-data}')
[ -n "$ca" ] || { echo "the current context has no certificate-authority-data" >&2; exit 1; }
token=$(kubectl -n agent-test create token tester --duration=168h)
umask 077
mkdir -p "$(dirname "$out")"
cat > "$out" <<EOF
apiVersion: v1
kind: Config
clusters:
  - name: cluster
    cluster: {server: "$server", certificate-authority-data: "$ca"}
users:
  - name: tester
    user: {token: "$token"}
contexts:
  - name: agent-test
    context: {cluster: cluster, user: tester, namespace: agent-test}
current-context: agent-test
EOF
echo "wrote $out"
