#!/usr/bin/env bash
# End-to-end check on a throwaway kind cluster. Needs docker, kind and go.
# kubectl, helm and kaw run inside the cluster's node, so it works with a remote Docker too and
# never touches a kubeconfig of yours.
#
# kind has no gVisor, and kube-vnet is not installed (only its VirtualNetwork definition), so this
# proves nothing about isolation between sandboxes or between users' home servers.
#
# LiteLLM is on, in front of a fake provider (test/litellm/mock.py). OpenCode and omp are
# tried only if PASEO has them, as image/ does.
#
# KEEP=1 keeps the cluster; CLUSTER names it, for runs side by side.
set -euo pipefail

export MSYS_NO_PATHCONV=1 # Git Bash would rewrite paths inside containers

AGENT_SANDBOX=${AGENT_SANDBOX:-v1.0.15}
HELM=v3.16.3
PASEO=${PASEO:-ghcr.io/getpaseo/paseo:0.22.2} # or a local build of image/
# Of the home servers: plain Paseo, not the workspace image with its harnesses. With
# plugin/Dockerfile on top, the plugin is checked too.
HOME_IMAGE=${HOME_IMAGE:-ghcr.io/getpaseo/paseo:0.22.2}
CLUSTER=${CLUSTER:-kaw-e2e}
# The server of the Git accounts (ADR 0035): inside the cluster, so it is listed, at an address
# of the Service range that is fixed for that.
FORGEJO_IMAGE=codeberg.org/forgejo/forgejo:17
FORGEJO_IP=10.96.100.100
MOCK_IMAGE=python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e
PUBLIC=kaw.example.com # what browsers would call the gateway
NODE=$CLUSTER-control-plane
NS=agent-workspaces

cd "$(dirname "$0")/.."
WORK=$(mktemp -d)
if command -v cygpath >/dev/null; then WORK=$(cygpath -m "$WORK"); fi
KC=$WORK/kubeconfig # for kind only, so that it leaves ~/.kube alone

node() { docker exec -i "$NODE" "$@"; }
kc() { node kubectl --kubeconfig /etc/kubernetes/admin.conf "$@" </dev/null; }
k() { kc -n "$NS" "$@"; }
kaw() { node kaw --kubeconfig /etc/kubernetes/admin.conf -n "$NS" "$@" </dev/null; }
in_sandbox() { k exec demo -c session-server -- "$@"; }
# as_user USER CURL_ARGS... asks the gateway from the pod that stands for the sign-in proxy.
as_user() {
  local user=$1
  shift
  k exec front -- curl -sS --max-time 30 -H "Host: $PUBLIC" -H "Remote-User: $user" -H 'Remote-Groups: users,agents' "$@"
}
gw=http://kaw-kube-agent-workspaces-gateway:8080
api=$gw/.kaw/api/v1
status() { as_user "$@" -o /dev/null -w '%{http_code}'; }
# change USER METHOD PATH [BODY] is a browser's write: token, cookie and origin. Prints body and status.
change() {
  local user=$1 method=$2 path=$3 body=${4:-} token
  token=$(as_user "$user" "$api/me" | sed -n 's/.*"csrf":"\([^"]*\)".*/\1/p')
  as_user "$user" -X "$method" -H "X-Kaw-CSRF: $token" -H "Cookie: kaw_csrf=$token" -H "Origin: http://$PUBLIC" \
    ${body:+--data "$body"} -w '\n%{http_code}' "$api/$path"
}
upgrade() { # USER ORIGIN, prints the status line of a WebSocket upgrade through the gateway
  { as_user "$1" -i -N --max-time 5 -H "Origin: $2" -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
    -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' "$gw/ws" 2>/dev/null || true; } | head -1
}
# obj USER NAME is the object of the sandbox that USER made through the gateway as NAME (ADR 0026).
obj() { printf '%s-%s' "$2" "$(printf %s "$1" | sha256sum | cut -c1-6)"; }
home_of() { k get users -o "jsonpath={.items[?(@.spec.name=='$1')].metadata.name}"; }
# home_paseo USER ARGS... runs the CLI against the user's home server.
home_paseo() {
  local user=$1
  shift
  k exec "deploy/home-$(home_of "$user")" -c host-sync -- paseo host "$@" --host 127.0.0.1:6767
}
# hosts USER prints "label status serverID" for every saved host of the user's home server.
hosts() {
  home_paseo "$1" ls --json | node_in_front 'for (const h of JSON.parse(require("fs").readFileSync(0))) console.log(h.label, h.status, h.serverId)'
}
node_in_front() { docker exec -i "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" exec -i front -- node -e "$@"; }
host_is() { local list; list=$(hosts "$1") && grep -q "^$2 $3 " <<<"$list"; }
no_host() { local list; list=$(hosts "$1") && ! grep -q "^$2 " <<<"$list"; }
ws_is() { local ws; ws=$(as_user "$1" "$api/workspaces/$2") && grep -q "\"phase\":\"$3\"" <<<"$ws"; }
# Captured first: under pipefail, grep -q leaving early fails the writer and the check.
ui_of() { local page; page=$(as_user "$1" -H 'Accept: text/html' -H 'X-Forwarded-Proto: https' "$gw/") && grep -q __PASEO_INITIAL_DAEMON_CONNECTION__ <<<"$page"; }
litellm=deploy/kaw-kube-agent-workspaces-litellm
# Inside a workspace, curl reads only the lower case http_proxy.
in_ws() {
  local ws=$1
  shift
  k exec "$ws" -c session-server -- sh -c 'export http_proxy="$HTTP_PROXY"; '"$*"
}
# post WORKSPACE PATH BODY prints the answer and the status of one call with the workspace's key.
post() {
  in_ws "$1" 'curl -s --max-time 60 -w " %{http_code}" -H "Authorization: Bearer $LITELLM_API_KEY" -H "Content-Type: application/json" \
    --data '"'$3'"' "$LITELLM_BASE_URL/'"$2"'"'
}
chat() { post "$1" chat/completions '{"model":"mock","max_tokens":1000,"messages":[{"role":"user","content":"hi"}]}'; }
of_ws() { k get ws "$1" -o "jsonpath=$2"; }
models_ready() { [ "$(of_ws "$1" '{.status.conditions[?(@.type=="ModelsReady")].status}')" = "$2" ]; }
spent() { local s; s=$(of_ws "$1" '{.status.cost.spend}') && [ -n "$s" ] && [ "$s" != 0 ]; }
# key_aliases asks LiteLLM itself, with the master key it holds.
key_aliases() {
  k exec "$litellm" -- python3 -c 'import json,os,urllib.request
r = urllib.request.Request("http://127.0.0.1:4000/key/list?return_full_object=true&size=100", headers={"Authorization": "Bearer " + os.environ["LITELLM_MASTER_KEY"]})
print(*[k.get("key_alias") for k in json.load(urllib.request.urlopen(r))["keys"]], sep="\n")'
}
no_key_of() { local list; list=$(key_aliases) && ! grep -q "^$1-" <<<"$list"; }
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
no_requests() { local list; list=$(k get diskdeletions -o name) && [ -z "$list" ]; }
phase_is() { [ "$(k get ws demo -o jsonpath='{.status.phase}')" = "$1" ]; }
gone() { [ -z "$(k get "$1" "$2" --ignore-not-found -o name)" ]; }

finish() {
  status=$?
  if [ "$status" -ne 0 ]; then
    step "state at failure"
    k get ws,sandbox,deploy,pod,pvc -o wide || true
    k get ws -o yaml || true
    k describe pod demo | tail -30 || true
    k get events --sort-by=.lastTimestamp | tail -20 || true
    k logs deploy/kaw-kube-agent-workspaces --tail=50 || true
    k logs deploy/demo-proxy -c tls --tail=30 || true
    k logs "$litellm" --tail=80 || true
    k logs deploy/cost-a-proxy -c tls --tail=30 || true
    k get users,cm,svc || true
    k get users -o yaml || true
    k logs deploy/kaw-kube-agent-workspaces-gateway --tail=50 || true
    for d in $(k get deploy -l workspaces.lhns.github.io/role=home -o name); do
      k logs "$d" -c plugin || true
      k logs "$d" -c session-server --tail=30 || true
      k logs "$d" -c host-sync --tail=30 || true
    done
  fi
  if [ "${KEEP:-}" != 1 ]; then
    kind delete cluster --name "$CLUSTER" --kubeconfig "$KC"
  fi
  exit "$status"
}

step "cluster"
kind get clusters 2>/dev/null | grep -qx "$CLUSTER" || kind create cluster --name "$CLUSTER" --kubeconfig "$KC"
trap finish EXIT

step "build and load"
arch=$(node uname -m)
case $arch in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -o "$WORK/kaw" ./cmd/kaw
docker build -q -t "$CLUSTER:dev" .
docker cp "$WORK/kaw" "$NODE:/usr/local/bin/kaw"
node chmod 755 /usr/local/bin/kaw
# Not `kind load`, which fails with some snapshotters; containerd unpacks the image when used.
docker save "$CLUSTER:dev" | node ctr --namespace=k8s.io images import --no-unpack -
for image in "$PASEO" "$HOME_IMAGE" "$FORGEJO_IMAGE"; do
  if docker image inspect "$image" >/dev/null 2>&1; then
    docker save "$image" | node ctr --namespace=k8s.io images import --no-unpack -
  fi
done
node sh -c "curl -fsSL https://get.helm.sh/helm-$HELM-linux-$arch.tar.gz | tar -xz -C /usr/local/bin --strip-components=1 linux-$arch/helm"

step "agent-sandbox $AGENT_SANDBOX and the VirtualNetwork definition"
k delete namespace "$NS" --ignore-not-found --timeout=5m # leftovers of an earlier run
kc apply --server-side \
  -f "https://github.com/kubernetes-sigs/agent-sandbox/releases/download/$AGENT_SANDBOX/sandbox.yaml" \
  -f https://raw.githubusercontent.com/lhns/kube-vnet/main/config/crd/bases/kube-vnet.lhns.de_virtualnetworks.yaml >/dev/null
kc -n agent-sandbox-system rollout status deployment/agent-sandbox-controller --timeout=5m

step "install the chart"
k create namespace "$NS"
SECRET=dummy-$RANDOM$RANDOM$RANDOM
k create secret generic dummy-grant --from-literal=key="$SECRET"
# "front" stands for the sign-in proxy, the only address the gateway believes; "stranger" is any other.
for pod in front stranger; do
  k run "$pod" --image="$HOME_IMAGE" --image-pull-policy=IfNotPresent --restart=Never --command -- sleep infinity
done
k wait --for=condition=Ready pod/front pod/stranger --timeout=5m
# The fake provider, which stands for the internet: LiteLLM's policy lets nothing private out.
provider_key=sk-provider-$RANDOM$RANDOM
k create secret generic provider --from-literal=key="$provider_key"
k create secret generic llm-secrets --from-literal=masterKey="sk-$RANDOM$RANDOM$RANDOM" \
  --from-literal=saltKey="sk-$RANDOM$RANDOM$RANDOM" --from-literal=postgresPassword="pg$RANDOM$RANDOM$RANDOM" \
  --from-literal=accountsToken="accounts-$RANDOM$RANDOM$RANDOM"
# Forgejo over TLS with a CA of its own, as a server on a private network has.
forgejo=forgejo.$NS.svc.cluster.local
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj "//CN=kaw e2e CA" \
  -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" -keyout "$WORK/git-ca.key" -out "$WORK/git-ca.crt" 2>/dev/null
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj "//CN=forgejo" -keyout "$WORK/forgejo.key" -out "$WORK/forgejo.csr" 2>/dev/null
printf 'subjectAltName=DNS:%s\n' "$forgejo" >"$WORK/san"
openssl x509 -req -in "$WORK/forgejo.csr" -CA "$WORK/git-ca.crt" -CAkey "$WORK/git-ca.key" -CAcreateserial -days 2 -extfile "$WORK/san" -out "$WORK/forgejo.crt" 2>/dev/null
for f in forgejo.crt forgejo.key; do docker cp "$WORK/$f" "$NODE:/root/$f"; done
k create secret generic forgejo-tls --from-file=/root/forgejo.crt --from-file=/root/forgejo.key
docker cp test/litellm/mock.py "$NODE:/root/mock.py"
k create configmap mock --from-file=/root/mock.py
docker exec -i "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" apply -f - <<EOF
apiVersion: v1
kind: Pod
metadata: {name: mock, labels: {app: mock}}
spec:
  containers:
    - name: mock
      image: $MOCK_IMAGE
      command: [python, -u, /mock/mock.py]
      volumeMounts: [{name: mock, mountPath: /mock}]
    # The same as a vendor of users' accounts, whose address is fixed: https://api.deepseek.com.
    - name: vendor
      image: $MOCK_IMAGE
      command: [python, -u, /mock/mock.py, "8443", /tls/forgejo.crt, /tls/forgejo.key]
      volumeMounts: [{name: mock, mountPath: /mock}, {name: tls, mountPath: /tls}]
  volumes: [{name: mock, configMap: {name: mock}}, {name: tls, secret: {secretName: forgejo-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: mock}
spec:
  selector: {app: mock}
  ports: [{name: http, port: 8000}, {name: vendor, port: 443, targetPort: 8443}]
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: litellm-to-mock}
spec:
  podSelector: {matchLabels: {app.kubernetes.io/name: kube-agent-workspaces-litellm}}
  policyTypes: [Egress]
  egress: [{to: [{podSelector: {matchLabels: {app: mock}}}]}]
EOF
front=$(k get pod front -o jsonpath='{.status.podIP}')
dns=$(kc -n kube-system get service kube-dns -o jsonpath='{.spec.clusterIP}')
node rm -rf /root/chart # not /tmp, which is a tmpfs that docker cp cannot reach
docker cp charts/kube-agent-workspaces "$NODE:/root/chart"
# Helm installs crds/ once and never upgrades them: a kept cluster needs them applied.
if [ -n "$(kc get crd workspaces.workspaces.lhns.github.io --ignore-not-found -o name)" ]; then
  kc apply -f /root/chart/crds
fi
node helm upgrade --install kaw /root/chart --kubeconfig /etc/kubernetes/admin.conf -n "$NS" \
  --wait --timeout 15m -f - <<EOF
image: {repository: $CLUSTER, tag: dev, pullPolicy: Never}
gateway:
  enabled: true
  publicHost: $PUBLIC
  trustedProxyCIDRs: [$front/32]
  requiredGroup: agents
networkPolicy:
  dns:
    cidrs: [$dns/32]
config:
  home:
    # Not the patched build: the patch has its own test.
    image: $HOME_IMAGE
    runtimeClassName: ""
    resources:
      requests: {cpu: 50m, memory: 256Mi}
      limits: {memory: 2Gi}
  profiles:
    default:
      image: $PASEO
      runtimeClassName: ""
      resources:
        requests: {cpu: 100m, memory: 512Mi}
        limits: {memory: 3Gi}
      vendorHosts: [api.anthropic.com]
      allowedHosts: [github.com, api.github.com, example.com]
  grants:
    - name: dummy
      hosts: [httpbin.org]
      secret: {name: dummy-grant, key: key}
      env: DUMMY_TOKEN
accounts:
  enabled: true
  gitServers:
    - url: https://$forgejo:3443
      addresses: [$FORGEJO_IP]
      ca: |
$(sed 's/^/        /' "$WORK/git-ca.crt")
litellm:
  enabled: true
  existingSecret: llm-secrets
  workspaceBudget: "5"
  userBudget: "20"
  models:
    # Priced here, so that the sums don't depend on LiteLLM's list: \$0.014 a call of the mock.
    - name: mock
      # Not openai/: LiteLLM would send /v1/messages and /v1/responses to the server's /responses.
      model: custom_openai/mock
      apiBase: http://mock:8000/v1
      apiKey: {name: provider, key: key}
      inputCostPerToken: 0.000001
      outputCostPerToken: 0.000002
      maxOutputTokens: 1000
EOF

# LiteLLM takes the mock for the vendor of the accounts. Its certificate is another server's.
vendor=$(k get service mock -o jsonpath='{.spec.clusterIP}')
k patch "$litellm" --type strategic -p '{"spec":{"template":{"spec":{"hostAliases":[{"ip":"'"$vendor"'","hostnames":["api.deepseek.com"]}],"containers":[{"name":"litellm","env":[{"name":"SSL_VERIFY","value":"False"}]}]}}}}'
k rollout status "$litellm" --timeout=10m

step "a workspace reaches Running"
kaw create demo --owner tester --repo https://github.com/octocat/Hello-World --ref test --grant dummy --size 1Gi --wait
kaw list

step "session server"
in_sandbox curl -fsS --noproxy '*' http://127.0.0.1:6767/api/health
echo
# From another pod: the sandbox itself resolves no cluster names.
k exec front -- curl -fsS "$(k get ws demo -o jsonpath='{.status.url}')/api/health"
echo

step "the repository is cloned at the ref"
[ "$(in_sandbox git -C /workspace/Hello-World rev-parse --abbrev-ref HEAD)" = test ] || fail "wrong branch"
in_sandbox ls /workspace/Hello-World
step "a repository that can't be cloned doesn't keep a sandbox from starting"
kaw create noclone --owner tester --repo https://example.com/nobody/private.git --size 1Gi --wait
# An empty folder of the repository's name, which the session user can write in, and no leftover.
k exec noclone -c session-server -- sh -c 'cd /workspace/private && test -z "$(ls -A)" && touch probe && test ! -e /workspace/.clone-private' || fail "the folder of a failed clone"
says_not_cloned() { grep -q 'not cloned' <<<"$(of_ws noclone '{.status.message}')"; }
wait_for 60 "the status says so" says_not_cloned
# What the gateway turns into repositoryMissing.
[ "$(of_ws noclone '{.status.conditions[?(@.type=="RepositoryCloned")].status}')" = False ] || fail "no RepositoryCloned condition"
kaw delete noclone

step "proxy: allowed and refused hosts"
code() { in_sandbox curl -s -o /dev/null -w '%{http_code}' --max-time 30 "$@" || true; }
[ "$(code https://example.com/)" = 200 ] || fail "allowed host"
refused=$(code https://www.wikipedia.org/)
case $refused in 000 | 403) echo "refused host: $refused" ;; *) fail "host outside the allow list answered $refused" ;; esac
# Vendor names lead to the second proxy, which leaves TLS alone: the certificate is the vendor's.
vendor=$(in_sandbox curl -sv -o /dev/null --max-time 30 https://api.anthropic.com/ 2>&1) || fail "vendor host: $vendor"
grep -E 'issuer:|< HTTP' <<<"$vendor"
! grep -q 'proxy CA' <<<"$vendor" || fail "vendor TLS was opened"

step "no DNS in the sandbox"
in_sandbox getent hosts demo-proxy api.anthropic.com || fail "hosts file"
! in_sandbox getent hosts example.com || fail "a public name resolves"
! in_sandbox getent hosts kubernetes.default.svc.cluster.local || fail "a cluster name resolves"

step "the secret stays in the proxy"
[ "$(in_sandbox printenv DUMMY_TOKEN)" = placeholder-dummy ] || fail "placeholder"
pod=$(k get pod demo -o yaml)
for needle in "$SECRET" "$(printf %s "$SECRET" | base64)" dummy-grant; do
  ! grep -qF -- "$needle" <<<"$pod" || fail "the pod spec mentions the secret"
done
environment=$(in_sandbox env)
! grep -qF -- "$SECRET" <<<"$environment" || fail "secret in the environment"
[ "$(in_sandbox ls /ca)" = ca.crt ] || fail "more than the certificate in /ca"
echoed=$(in_sandbox sh -c 'curl -s --max-time 30 -H "Authorization: Bearer $DUMMY_TOKEN" https://httpbin.org/headers' || true)
if grep -qF "Bearer $SECRET" <<<"$echoed"; then
  echo "the proxy swapped the placeholder"
elif grep -qF placeholder-dummy <<<"$echoed"; then
  fail "placeholder not swapped"
else
  echo "NOT PROVEN: httpbin.org did not answer: $echoed"
fi
# Over plain HTTP the placeholder must stay. The policy lets only 443 out, so port 80 is opened
# for this check: the rule of the proxy itself is on trial here.
plain() { in_sandbox sh -c 'curl -s -x "$HTTP_PROXY" --max-time 30 -H "Authorization: Bearer $DUMMY_TOKEN" http://httpbin.org/headers' || true; }
! grep -qF -- "$SECRET" <<<"$(plain)" || fail "the secret went out over plain HTTP"
docker exec -i "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" apply -f - <<EOF
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: proxy-port-80}
spec:
  podSelector: {matchLabels: {workspaces.lhns.github.io/role: proxy}}
  policyTypes: [Egress]
  egress: [{to: [{ipBlock: {cidr: 0.0.0.0/0}}], ports: [{port: 80}]}]
EOF
sleep 5 # until the rule is in place
echoed=$(plain)
k delete networkpolicy proxy-port-80
! grep -qF -- "$SECRET" <<<"$echoed" || fail "the secret went out over plain HTTP"
if grep -qF placeholder-dummy <<<"$echoed"; then
  echo "over plain HTTP the placeholder stays"
else
  echo "NOT PROVEN: httpbin.org did not answer over HTTP: $echoed"
fi

step "network policy (kind's own, informational)"
direct=$(code -k --noproxy '*' https://1.1.1.1/)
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
no_secret() { ! k get deploy demo-proxy -o jsonpath='{.spec.template.spec.containers[0].env}' | grep -q GRANT_; }
wait_for 60 "secret removed from the proxy" no_secret
k rollout status deploy/demo-proxy --timeout=180s
wait_for 180 "phase Running" phase_is Running
[ "$(k get pod demo -o jsonpath='{.metadata.uid}')" = "$uid" ] || fail "sandbox restarted"

step "a Git server a user opened: for reading, and its git paths only (ADR 0035)"
public=https://codeberg.org/forgejo/governance.git
closed() { [[ $(code "$1") == @(000|403) ]]; }
closed "$public/info/refs?service=git-upload-pack" || fail "codeberg.org is open before anyone opened it"
uid=$(k get pod demo -o jsonpath='{.metadata.uid}')
k patch ws demo --type merge -p '{"spec":{"gitServers":["codeberg.org"]}}'
reachable() { [ "$(code "$public/info/refs?service=git-upload-pack")" = 200 ]; }
wait_for 180 "the server is opened" reachable
k rollout status deploy/demo-proxy --timeout=180s
in_sandbox git clone -q --depth 1 "$public" /tmp/opened || fail "clone from the opened server"
for url in "$public/git-receive-pack" https://codeberg.org/api/v1/repos/search https://codeberg.org/forgejo/governance "$public/info/lfs/objects/batch"; do
  [ "$(code -X POST "$url")" = 403 ] || fail "open beyond reading: $url"
done
closed https://gitlab.com/a/b.git/info/refs || fail "another server"
[ "$(k get pod demo -o jsonpath='{.metadata.uid}')" = "$uid" ] || fail "sandbox restarted"
k patch ws demo --type merge -p '{"spec":{"gitServers":[]}}'
shut() { closed "$public/info/refs?service=git-upload-pack"; }
wait_for 180 "closed again" shut

step "gateway: who gets in"
[ "$(k exec front -- curl -s -o /dev/null -w '%{http_code}' -H "Host: $PUBLIC" "$api/me")" = 401 ] || fail "no user"
[ "$(k exec front -- curl -s -o /dev/null -w '%{http_code}' -H 'Remote-User: alice' -H 'Remote-Groups: users' "$api/me")" = 403 ] || fail "group"
[ "$(k exec stranger -- curl -s -o /dev/null -w '%{http_code}' -H 'Remote-User: alice' -H 'Remote-Groups: agents' "$api/me")" = 403 ] || fail "untrusted address"

step "gateway: each user creates a workspace"
for user in alice bob; do
  out=$(change "$user" POST workspaces "{\"name\":\"e2e-$user\",\"storage\":\"1Gi\"}")
  # The app adds the first project with the ID of this very answer.
  grep -q '"serverID":"srv_' <<<"$out" || fail "created without its server ID: $out"
  grep -qx 201 <<<"$out" || fail "create: $out"
done
grep -q 400 <<<"$(change bob POST workspaces '{"name":"x","owner":"alice"}')" || fail "owner accepted"
[ "$(status alice -X DELETE "$api/workspaces/e2e-alice")" = 403 ] || fail "change without token"
for user in alice bob; do
  wait_for 300 "e2e-$user Running" ws_is "$user" "e2e-$user" Running
done
list=$(as_user alice "$api/workspaces")
grep -q '"name":"e2e-alice"' <<<"$list" || fail "own workspace missing: $list"
! grep -qE 'e2e-bob|"demo"' <<<"$list" || fail "sees another's: $list"
[ "$(status alice "$api/workspaces/e2e-bob")" = 404 ] || fail "another's workspace"
grep -qx 404 <<<"$(change alice DELETE workspaces/e2e-bob)" || fail "another's workspace deleted"

step "gateway: the UI and a WebSocket through to the home server"
for user in alice bob; do
  wait_for 300 "UI of $user" ui_of "$user"
done
page=$(as_user alice -H 'Accept: text/html' -H 'X-Forwarded-Proto: https' "$gw/")
grep -q "\"listen\":\"$PUBLIC:443\",\"useTls\":true" <<<"$page" || fail "the UI would not use TLS"
line=$(upgrade alice "http://$PUBLIC")
grep -q ' 101 ' <<<"$line" || fail "upgrade: $line"
line=$(upgrade alice http://evil.example.com)
grep -q ' 403 ' <<<"$line" || fail "upgrade from another origin: $line"
[ "$(status alice --path-as-is "$gw/x/..%2f.kaw/api/v1/me")" = 404 ] || fail "path trick"

step "home servers list their user's workspaces only"
server_id() { as_user "$1" "$api/workspaces/e2e-$1" | sed -n 's/.*"serverID":"\([^"]*\)".*/\1/p'; }
for user in alice bob; do
  wait_for 180 "e2e-$user online at $user's" host_is "$user" "e2e-$user" online
  grep -q "^e2e-$user online $(server_id "$user")$" <<<"$(hosts "$user")" || fail "server ID: $(hosts "$user")"
done
! grep -q e2e-bob <<<"$(hosts alice)" || fail "alice's home server knows bob's workspace"
! grep -q e2e-alice <<<"$(hosts bob)" || fail "bob's home server knows alice's workspace"
home=deploy/home-$(home_of alice)
k exec "$home" -c session-server -- sh -c 'test ! -e /var/run/secrets/kubernetes.io/serviceaccount' || fail "token in the home server"
if k exec "$home" -c session-server -- curl -s -o /dev/null --max-time 10 https://example.com/; then
  echo "NOT enforced: the home server reached the internet"
else
  echo "enforced: no way out of the home server"
fi

step "the home server runs the plugin"
home=deploy/home-$(home_of alice)
if k exec "$home" -c session-server -- test -e /opt/kaw/plugin; then
  plugin_runs() { local list; list=$(k exec "$home" -c host-sync -- paseo plugin ls --host 127.0.0.1:6767) && grep -q 'kube-agent-workspaces.*running' <<<"$list"; }
  wait_for 120 "the plugin runs" plugin_runs
  k exec "$home" -c host-sync -- paseo plugin ls --host 127.0.0.1:6767
else
  echo "NOT PROVEN: $HOME_IMAGE has no plugin"
fi

step "gateway: two users, one name"
server_id_of() { as_user "$1" "$api/workspaces/$2" | sed -n 's/.*"serverID":"\([^"]*\)".*/\1/p'; }
out=$(change bob POST workspaces '{"name":"e2e-alice","storage":"1Gi"}')
grep -qx 201 <<<"$out" || fail "another's name: $out"
grep -qx 409 <<<"$(change bob POST workspaces '{"name":"e2e-alice"}')" || fail "own name used twice"
wait_for 300 "bob's e2e-alice Running" ws_is bob e2e-alice Running
ws_is alice e2e-alice Running || fail "alice's stopped"
[ "$(server_id_of alice e2e-alice)" != "$(server_id_of bob e2e-alice)" ] || fail "one sandbox for two users"
for user in alice bob; do
  ! grep -qF "$(obj "$user" e2e-alice)" <<<"$(as_user "$user" "$api/workspaces")" || fail "object name shown to $user"
  wait_for 180 "e2e-alice online at $user's" host_is "$user" e2e-alice online
done
! grep -qF "$(server_id_of bob e2e-alice)" <<<"$(hosts alice)" || fail "alice's home server knows bob's"
# Without a repository it starts empty; the host name is the user's name for it.
k exec "$(obj bob e2e-alice)" -c session-server -- sh -c 'test -z "$(ls -A /workspace)" && [ "$(hostname)" = e2e-alice ]' || fail "a folder nobody asked for, or the host name"
grep -qx 202 <<<"$(change bob DELETE workspaces/e2e-alice)" || fail "delete bob's e2e-alice"

step "gateway: stop, start and delete"
grep -qx 200 <<<"$(change alice PATCH workspaces/e2e-alice '{"powerState":"Off"}')" || fail "stop"
wait_for 300 "e2e-alice Off" ws_is alice e2e-alice Off
not_online() { local list; list=$(hosts alice) && grep -q '^e2e-alice ' <<<"$list" && ! grep -q '^e2e-alice online ' <<<"$list"; }
wait_for 120 "stopped workspace offline and still listed" not_online
grep -qx 200 <<<"$(change alice PATCH workspaces/e2e-alice '{"powerState":"On"}')" || fail "start"
wait_for 300 "e2e-alice Running" ws_is alice e2e-alice Running
wait_for 180 "host online again" host_is alice e2e-alice online
# An entry the user made is theirs.
home_paseo alice add elsewhere.invalid:6767 --label by-hand
out=$(change alice DELETE workspaces/e2e-alice)
grep -q "\"volume\":\"$(obj alice e2e-alice)-home\"" <<<"$out" || fail "delete: $out"
wait_for 180 "host removed" no_host alice e2e-alice
grep -q '^by-hand ' <<<"$(hosts alice)" || fail "the user's own entry was removed"
grep -qx 202 <<<"$(change bob DELETE workspaces/e2e-bob)" || fail "delete bob's"

step "gateway: kept disks"
disks_of() { as_user "$1" "$api/disks"; }
listed() { local list; list=$(disks_of "$1") && grep -q "\"name\":\"$2\"" <<<"$list"; }
for user in alice bob; do
  wait_for 60 "e2e-$user listed as $user's disk" listed "$user" "e2e-$user"
done
! grep -qE 'e2e-bob|"demo"|uid' <<<"$(disks_of alice)" || fail "alice's disks: $(disks_of alice)"
grep -qx 404 <<<"$(change alice DELETE disks/e2e-bob)" || fail "another's disk"
[ "$(status alice -X DELETE "$api/disks/e2e-alice")" = 403 ] || fail "delete without token"
# The workspace that is still there.
kaw create demo2 --owner alice --size 1Gi >/dev/null
wait_for 120 "demo2's volume" k get pvc demo2-home
grep -qx 409 <<<"$(change alice DELETE disks/demo2)" || fail "disk in use"
# Without a repository it starts with an empty folder, on a new volume.
wait_for 300 "demo2 Running" ws_is alice demo2 Running
k exec demo2 -c session-server -- touch /workspace/probe || fail "/workspace is not writable"
kaw delete demo2
wait_for 60 "demo2 listed" listed alice demo2
out=$(change alice DELETE disks/e2e-alice)
grep -qx 202 <<<"$out" || fail "delete disk: $out"
wait_for 180 "volume gone" gone pvc "$(obj alice e2e-alice)-home"
wait_for 60 "request done" no_requests
! listed alice e2e-alice || fail "still listed"
k get pvc "$(obj bob e2e-bob)-home" "$(obj bob e2e-alice)-home" demo2-home >/dev/null || fail "another volume went"
listed bob e2e-alice || fail "bob's disk of the same name went"
# The name is free again.
out=$(change alice POST workspaces '{"name":"e2e-alice","storage":"1Gi"}')
grep -qx 201 <<<"$out" || fail "name reused: $out"
wait_for 300 "e2e-alice Running again" ws_is alice e2e-alice Running
grep -qx 202 <<<"$(change alice DELETE workspaces/e2e-alice)" || fail "delete again"
step "gateway: a deleted sandbox is restored from its disk"
server_of() { as_user alice "$api/workspaces/e2e-back" | sed -n 's/.*"serverID":"\([^"]*\)".*/\1/p'; }
in_back() { k exec "$(obj alice e2e-back)" -c session-server -- "$@"; }
out=$(change alice POST workspaces '{"name":"e2e-back","storage":"1Gi","repository":{"url":"https://github.com/octocat/Hello-World","ref":"test"}}')
grep -qx 201 <<<"$out" || fail "create: $out"
wait_for 300 "e2e-back Running" ws_is alice e2e-back Running
in_back sh -c 'echo survived >/workspace/Hello-World/survives'
first=$(server_of)
grep -qx 202 <<<"$(change alice DELETE workspaces/e2e-back)" || fail "delete e2e-back"
wait_for 60 "e2e-back listed" listed alice e2e-back
grep -q '"url":"https://github.com/octocat/Hello-World"' <<<"$(disks_of alice)" || fail "no repository: $(disks_of alice)"
out=$(change alice POST workspaces '{"name":"e2e-back","restore":true}')
grep -qx 201 <<<"$out" || fail "restore: $out"
grep -q '"url":"https://github.com/octocat/Hello-World"' <<<"$out" || fail "restored without repository: $out"
wait_for 300 "e2e-back restored" ws_is alice e2e-back Running
[ "$(in_back cat /workspace/Hello-World/survives)" = survived ] || fail "the file is gone"
! listed alice e2e-back || fail "still listed as kept"
second=$(server_of)
[ "$second" != "$first" ] || fail "same server ID"
# The volume remembers the first ID; the new one must win.
wait_for 180 "the restored sandbox online" host_is alice e2e-back online
grep -q "^e2e-back online $second$" <<<"$(hosts alice)" || fail "server ID: $(hosts alice)"
grep -qx 202 <<<"$(change alice DELETE workspaces/e2e-back)" || fail "delete the restored one"

step "gateway: a disk kept long enough is deleted"
back=$(obj alice e2e-back)-home
young=$(obj bob e2e-bob)-home
a=workspaces.lhns.github.io
# annotation VOLUME NAME
annotation() { k get pvc "$1" -o "jsonpath={.metadata.annotations.workspaces\\.lhns\\.github\\.io/$2}"; }
dated() { [ -n "$(annotation "$1" kept-until)" ]; }
for volume in "$back" "$young" demo2-home; do
  wait_for 120 "$volume is dated" dated "$volume"
done
wait_for 60 "e2e-back listed with its day" eval 'grep -q "\"name\":\"e2e-back\"[^}]*\"deletesAt\"" <<<"$(disks_of alice)"'
# backdate VOLUME DAYS writes on it what says it was kept since so long and is to go now. The date
# is after the controller's start, so that it gets no day more for a time without one.
backdate() {
  k annotate pvc "$1" --overwrite "$a/kept-since=$(date -u -d "$2 days ago" +%FT%TZ)" "$a/kept-until=$(date -u +%FT%TZ)" \
    "$a/kept-days=14" "$a/kept-volume=$(k get pvc "$1" -o jsonpath='{.metadata.uid}')" >/dev/null
}
# Restored: in use again, so marks on it say nothing.
grep -qx 201 <<<"$(change alice POST workspaces '{"name":"demo2","restore":true}')" || fail "restore demo2"
wait_for 300 "demo2 restored" ws_is alice demo2 Running
backdate demo2-home 15
backdate "$young" 13 # a day short of 14
was=$(annotation "$young" kept-until)
backdate "$back" 15
# Volumes aren't watched: a change of the User makes the controller look now.
for user in alice bob; do
  k annotate user "$(home_of "$user")" --overwrite e2e/look="$SECONDS" >/dev/null
done
wait_for 180 "the due volume gone" gone pvc "$back"
wait_for 60 "request done" no_requests
! listed alice e2e-back || fail "still listed"
# Both were looked at, and stay.
moved() { [ "$(annotation "$young" kept-until)" != "$was" ]; }
wait_for 180 "the date of the one not due put right" moved
cleared() { [ -z "$(annotation demo2-home kept-since)" ]; }
wait_for 180 "no marks on the restored one" cleared
for volume in "$young" demo2-home; do
  [ "$(k get pvc "$volume" -o jsonpath='{.metadata.uid}{" "}{.metadata.deletionTimestamp}' | wc -w)" = 1 ] || fail "$volume went"
done
listed bob e2e-bob || fail "bob's disk went"
grep -q "disk deleted: it was kept long enough" <<<"$(k logs deploy/kaw-kube-agent-workspaces)" || fail "not logged"
kaw delete demo2

# The gateway only asks (ADR 0020).
gateway_sa=system:serviceaccount:$NS:kaw-kube-agent-workspaces-gateway
for verb in get list delete; do
  [ "$(k auth can-i "$verb" persistentvolumeclaims --as="$gateway_sa" || true)" = no ] || fail "the gateway may $verb volumes"
done

step "my setup: a file reaches a running and a new sandbox, and goes with the switch (ADR 0046)"
setup_of() { k exec "$(obj alice "$1")" -c session-server -- cat /etc/kaw/setup/setup.json; }
in_setup() { local s; s=$(setup_of "$1") && grep -q "$2" <<<"$s"; }
not_in_setup() { local s; s=$(setup_of "$1") && ! grep -q "$2" <<<"$s"; }
out=$(change alice POST workspaces '{"name":"e2e-set","storage":"1Gi"}')
grep -qx 201 <<<"$out" || fail "create: $out"
grep -q '"useSetup":true' <<<"$out" || fail "a new sandbox without the setup: $out"
wait_for 300 "e2e-set Running" ws_is alice e2e-set Running
out=$(change alice PUT setup/file '{"path":"~/e2e-note","content":"from <the> API & more"}')
grep -qx 200 <<<"$out" || fail "save: $out"
wait_for 60 "the file in the running sandbox" in_setup e2e-set 'from <the> API & more'
out=$(change alice POST workspaces '{"name":"e2e-set2","storage":"1Gi"}')
grep -qx 201 <<<"$out" || fail "create: $out"
wait_for 300 "e2e-set2 Running" ws_is alice e2e-set2 Running
in_setup e2e-set2 'e2e-note' || fail "the file is not in a new sandbox at its start"
grep -qx 200 <<<"$(change alice PATCH workspaces/e2e-set '{"useSetup":false}')" || fail "switch off"
wait_for 60 "the file gone with the switch off" not_in_setup e2e-set 'e2e-note'
in_setup e2e-set2 'e2e-note' || fail "the other sandbox lost it"
for ws in e2e-set e2e-set2; do
  cm=$(obj alice "$ws")-setup
  grep -qx 202 <<<"$(change alice DELETE "workspaces/$ws")" || fail "delete $ws"
  wait_for 120 "the ConfigMap of $ws gone" gone cm "$cm"
done
# Without a sandbox of theirs nothing makes the User again.
grep -qx 200 <<<"$(change carol PUT setup/script '{"content":"true"}')" || fail "save without a sandbox"
carol=$(k get users -o "jsonpath={.items[?(@.spec.name=='carol')].metadata.name}")
[ -n "$(k get setup "$carol" -o name)" ] || fail "no Setup"
k delete user "$carol" >/dev/null
wait_for 60 "the setup gone with its user" gone setup "$carol"

step "gateway: no name inside the cluster can be opened"
for server in kubernetes.default.svc "kubernetes.default.svc.cluster.local" 10.96.0.1 localhost "$PUBLIC"; do
  out=$(change alice POST workspaces '{"name":"e2e-inside","storage":"1Gi","gitServers":["'"$server"'"]}')
  grep -qx 400 <<<"$out" || fail "$server: $out"
done

step "accounts reach a running sandbox, without a restart or a new proxy (ADR 0038)"
if ! in_sandbox test -e /etc/kaw/accounts-live.sh; then
  echo "NOT PROVEN: $PASEO doesn't follow the accounts"
else
  out=$(change alice POST workspaces '{"name":"e2e-live","storage":"1Gi"}')
  grep -qx 201 <<<"$out" || fail "create: $out"
  wait_for 300 "e2e-live Running" ws_is alice e2e-live Running
  live=$(obj alice e2e-live)
  in_live() { k exec "$live" -c session-server -- sh -c 'export http_proxy="$HTTP_PROXY"; '"$1"; }
  # The spec asks for 10 s; a small runner gets more.
  limit=${KAW_E2E_ACCOUNT_MS:-20000}
  # timed WHAT COMMAND... waits for it and says how long it took since $since.
  timed() {
    local what=$1 took
    shift
    until "$@" >/dev/null 2>&1; do
      [ $(($(date +%s) - since)) -lt 60 ] || fail "timeout: $what"
      sleep 0.3
    done
    took=$(($(date +%s%3N) - since_ms))
    printf '%s after %d.%d s\n' "$what" $((took / 1000)) $((took % 1000 / 100))
    [ "$took" -le "$limit" ] || fail "$what took too long"
  }
  now() { since=$(date +%s) since_ms=$(date +%s%3N); }
  # call ID MODEL TEXT, with the stand-in the sandbox has for the account.
  account_call() {
    in_live 'curl -sN --max-time 200 -w " %{http_code}" -H "Authorization: Bearer placeholder_account_'"$1"'" -H "Content-Type: application/json" \
      --data '"'"'{"model":"deepseek-v4-pro","stream":true,"messages":[{"role":"user","content":"'"$2"'"}]}'"'"' "$LITELLM_BASE_URL/chat/completions"'
  }
  answers() { local out; out=$(account_call "$1" hi) && grep -q 'word3.* 200$' <<<"${out//$'\n'/ }"; }
  refuses() { local out; out=$(account_call "$1" hi) && grep -q ' 401$' <<<"${out//$'\n'/ }"; }
  listed_in() { local out; out=$(in_live "paseo provider $1") && grep -q "$2" <<<"$out"; }
  unlisted_in() { local out; out=$(in_live "paseo provider $1") && ! grep -q "$2" <<<"$out"; }
  add_account() {
    out=$(change alice POST accounts "{\"provider\":\"deepseek\",\"label\":\"$1\",\"key\":\"sk-made-up-$RANDOM$RANDOM\",\"harnesses\":[\"claude\",\"codex\",\"opencode\",\"omp\"]}")
    grep -qx 201 <<<"$out" || fail "adding an account: $out"
    id=$(sed -n 's/.*"id":"\(a[0-9a-f]*\)".*/\1/p' <<<"$out")
  }
  wait_for 120 "Paseo takes connections" listed_in ls claude
  # Says in the sandbox, as Paseo tells the app, when each agent has another account than before,
  # or one less. "changes" waits for all four and prints the seconds since $since_ms.
  docker exec -i "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" exec -i "$live" -c session-server -- sh -c 'cat >/tmp/changes.mjs' <<'JS'
import { createLeanHostClient } from "/opt/paseo/packages/client/dist/node/lean.js";
const client = createLeanHostClient("127.0.0.1:6767", { clientId: "e2e", clientType: "cli", appVersion: "0.22.2", connectTimeoutMs: 15000, reconnect: { enabled: false } });
await client.connect();
const agents = { claude: "Claude Code", codex: "Codex", opencode: "OpenCode", omp: "omp" };
const look = async () => {
  const { entries } = await client.getProvidersSnapshot({});
  const of = (agent) =>
    agent === "claude" || agent === "codex"
      ? entries.filter((e) => new RegExp(`^kaw-${agent}-a[0-9a-f]{12}$`).test(e.provider)).map((e) => e.provider)
      : (entries.find((e) => e.provider === agent)?.models ?? []).map((m) => m.id.split("/")[0]).filter((id) => id.startsWith("kaw-"));
  return Object.fromEntries(Object.keys(agents).map((agent) => [agent, [...new Set(of(agent))].sort().join()]));
};
const before = await look();
const left = new Set(Object.keys(agents));
console.log("ready");
for (const end = Date.now() + 90000; left.size && Date.now() < end; await new Promise((f) => setTimeout(f, 200))) {
  const now = await look();
  for (const agent of left) if (now[agent] !== before[agent]) left.delete(agent), console.log(Date.now(), agents[agent]);
}
await client.close();
process.exit(left.size ? 1 : 0);
JS
  watch_changes() {
    in_live '/usr/local/bin/node /tmp/changes.mjs' >"$WORK/changes" &
    watching=$!
    wait_for 60 "the watcher" grep -q ready "$WORK/changes"
  }
  changes() { # WHAT
    local at agent took
    wait "$watching" || fail "$1: not in every agent: $(cat "$WORK/changes")"
    while read -r at agent; do
      [ "$at" != ready ] || continue
      took=$((at - since_ms))
      printf '%s, %s: %d.%d s\n' "$1" "$agent" $((took / 1000)) $((took % 1000 / 100))
      [ "$took" -le "$limit" ] || fail "$1, $agent took too long"
    done <"$WORK/changes"
  }
  sandbox_uid=$(k get pod "$live" -o jsonpath='{.metadata.uid}')
  proxy_uid=$(k get pod -l "workspaces.lhns.github.io/name=$live,workspaces.lhns.github.io/role=proxy" -o jsonpath='{.items[*].metadata.uid}')
  [ -n "$proxy_uid" ] || fail "no proxy pod"

  watch_changes
  now; add_account First; first=$id
  timed "a call with a new account" answers "$first"
  changes "a new account"
  # A long answer to each of a chat and a bare call, while the accounts change.
  account_call "$first" "[long]" >"$WORK/long" &
  long=$!
  chat=$(in_live "cd /workspace && paseo run -q --no-wait --provider omp/kaw-$first/deepseek-v4-pro '[long]' 2>/dev/null" | tail -1)
  sleep 5
  watch_changes
  now; add_account Second; second=$id
  timed "a call with a second account" answers "$second"
  changes "a second account"
  now; grep -qx 200 <<<"$(change alice PATCH "accounts/$second" '{"label":"Renamed"}')" || fail "rename"
  timed "the new name" listed_in ls "kaw-codex-$second .*Codex · Renamed"
  watch_changes
  now; grep -qx 202 <<<"$(change alice DELETE "accounts/$second")" || fail "remove"
  timed "a removed account's calls refused" refuses "$second"
  changes "a removed account"
  kill -0 "$long" 2>/dev/null || fail "the long answer ended before the changes did"
  wait "$long" || fail "the long answer broke off"
  grep -q word479 "$WORK/long" && grep -q 'DONE' "$WORK/long" || fail "the long answer is not whole"
  whole() { in_live "paseo logs $chat" | grep -q word479; }
  wait_for 90 "the chat's long answer is whole" whole
  in_live "cd /workspace && timeout 100 paseo run -q --provider opencode/kaw-$first/deepseek-v4-pro hi" >/dev/null || fail "a chat in OpenCode with the new account"
  [ "$(k get pod "$live" -o jsonpath='{.metadata.uid}')" = "$sandbox_uid" ] || fail "sandbox restarted"
  [ "$(k get pod -l "workspaces.lhns.github.io/name=$live,workspaces.lhns.github.io/role=proxy" -o jsonpath='{.items[*].metadata.uid}')" = "$proxy_uid" ] || fail "the proxy was replaced"
  grep -q '"restartNeeded":\[\]' <<<"$(as_user alice "$api/accounts")" || fail "a restart is asked for"
  # What changed while it was off is there after the start.
  grep -qx 200 <<<"$(change alice PATCH workspaces/e2e-live '{"powerState":"Off"}')" || fail "stop"
  wait_for 300 "e2e-live Off" ws_is alice e2e-live Off
  grep -qx 202 <<<"$(change alice DELETE "accounts/$first")" || fail "remove"
  add_account Third
  grep -qx 200 <<<"$(change alice PATCH workspaces/e2e-live '{"powerState":"On"}')" || fail "start"
  wait_for 300 "e2e-live Running" ws_is alice e2e-live Running
  wait_for 60 "the account added while it was off" listed_in ls "kaw-codex-$id"
  unlisted_in ls "kaw-codex-$first" || fail "the account removed while it was off"
  # The chat of the removed account keeps its history.
  whole || fail "the chat lost its history"
  grep -qx 202 <<<"$(change alice DELETE "accounts/$id")" || fail "remove"
  grep -qx 202 <<<"$(change alice DELETE workspaces/e2e-live)" || fail "delete e2e-live"
fi

step "Git accounts: added through the gateway, chosen for a sandbox, the token in its proxy (ADR 0035)"
if ! in_sandbox test -x /usr/local/bin/kaw-git-credential; then
  echo "NOT PROVEN: $PASEO has no login for Git accounts"
else
  docker exec -i "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" apply -f - <<EOF
apiVersion: v1
kind: Pod
metadata: {name: forgejo, labels: {app: forgejo}}
spec:
  securityContext: {fsGroup: 1000}
  containers:
    - name: forgejo
      image: $FORGEJO_IMAGE
      env:
        - {name: FORGEJO__security__INSTALL_LOCK, value: "true"}
        - {name: FORGEJO__database__DB_TYPE, value: sqlite3}
        - {name: FORGEJO__server__PROTOCOL, value: https}
        - {name: FORGEJO__server__HTTP_PORT, value: "3443"}
        - {name: FORGEJO__server__ROOT_URL, value: "https://$forgejo:3443/"}
        - {name: FORGEJO__server__CERT_FILE, value: /tls/forgejo.crt}
        - {name: FORGEJO__server__KEY_FILE, value: /tls/forgejo.key}
      volumeMounts: [{name: tls, mountPath: /tls}]
  volumes: [{name: tls, secret: {secretName: forgejo-tls, defaultMode: 0440}}]
---
apiVersion: v1
kind: Service
metadata: {name: forgejo}
spec: {clusterIP: $FORGEJO_IP, selector: {app: forgejo}, ports: [{port: 3443}]}
---
# As the chart's README says for a server in the cluster: the policy sees the pod's address.
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: {name: proxies-to-forgejo}
spec:
  podSelector: {matchLabels: {workspaces.lhns.github.io/role: proxy}}
  policyTypes: [Egress]
  egress: [{to: [{podSelector: {matchLabels: {app: forgejo}}}], ports: [{protocol: TCP, port: 3443}]}]
EOF
  k wait --for=condition=Ready pod/forgejo --timeout=5m
  in_forgejo() { k exec forgejo -- "$@"; }
  forgejo_up() { in_forgejo curl -ksf https://127.0.0.1:3443/api/v1/version; }
  wait_for 180 "Forgejo answers" forgejo_up
  sleep 5 # its database is still being set up
  in_forgejo su git -c "forgejo admin user create --username ann --password made-up-Pw1 --email ann@example.com --must-change-password=false" >/dev/null
  fj_token=$(in_forgejo su git -c "forgejo admin user generate-access-token --username ann --token-name e2e --scopes write:repository,write:issue,read:user --raw" | tail -1)
  in_forgejo curl -ksSf -u ann:made-up-Pw1 -H 'Content-Type: application/json' -d '{"name":"priv","private":true,"auto_init":true,"default_branch":"main"}' \
    https://127.0.0.1:3443/api/v1/user/repos >/dev/null

  # Each answer as the page reads it at that moment.
  out=$(change alice POST accounts "{\"provider\":\"git\",\"server\":\"https://$forgejo:3443\",\"key\":\"$fj_token\"}")
  grep -qx 201 <<<"$out" && grep -q '"kind":"forgejo"' <<<"$out" && grep -q '"login":"ann"' <<<"$out" && grep -q "\"server\":\"https://$forgejo:3443\"" <<<"$out" ||
    fail "adding the account: ${out//$fj_token/TOKEN}"
  ! grep -qF "$fj_token" <<<"$out" || fail "the token was answered"
  id=$(sed -n 's/.*"id":"\(a[0-9a-f]*\)".*/\1/p' <<<"$out")
  list=$(as_user alice "$api/accounts")
  grep -q "\"git\":{\"signIn\":false,\"accounts\":\[{\"id\":\"$id\"" <<<"$list" || fail "listed: $list"
  found=$(as_user alice "$api/accounts/git/repositories?query=priv")
  grep -q "\"account\":\"$id\",\"nameWithOwner\":\"ann/priv\"" <<<"$found" || fail "search: $found"
  out=$(change alice POST git/check "{\"url\":\"https://$forgejo:3443/ann/priv.git\"}")
  grep -q '"state":"login"' <<<"$out" || fail "check: $out"
  out=$(change alice POST workspaces "{\"name\":\"e2e-git\",\"storage\":\"1Gi\",\"repository\":{\"url\":\"https://$forgejo:3443/ann/priv.git\"},\"gitAccounts\":[\"$id\"]}")
  grep -qx 201 <<<"$out" && grep -q "\"gitAccounts\":\[\"$id\"\]" <<<"$out" && grep -q '"serverID":"srv_' <<<"$out" || fail "create with the account: $out"
  wait_for 300 "e2e-git Running" ws_is alice e2e-git Running
  box=$(obj alice e2e-git)
  in_git() { k exec "$box" -c session-server -- sh -c "$1"; }
  in_git 'test -f /workspace/priv/README.md' || fail "the private repository wasn't cloned at the start"
  in_git 'cd /workspace/priv && git commit -q --allow-empty -m e2e && git push -q origin HEAD:main' || fail "push"
  [ "$(in_git 'cd /workspace/priv && git log -1 --format=%an')" = ann ] || fail "the commit has another name"
  seen=$(in_git 'env; cat /etc/kaw/git/* ~/.gitconfig 2>/dev/null; ls -R /git 2>/dev/null; true')
  ! grep -qF "$fj_token" <<<"$seen" || fail "the sandbox sees the token"
  uid=$(k get pod "$box" -o jsonpath='{.metadata.uid}')
  fetches() { in_git 'cd /workspace/priv && git fetch -q'; }
  fetches_not() { ! fetches; }
  out=$(change alice PATCH workspaces/e2e-git '{"gitAccounts":[]}')
  grep -q '"gitAccounts":\[\]' <<<"$out" || fail "taking the account away: $out"
  wait_for 180 "without the account" fetches_not
  out=$(change alice PATCH workspaces/e2e-git "{\"gitAccounts\":[\"$id\"]}")
  wait_for 180 "with it again" fetches
  [ "$(k get pod "$box" -o jsonpath='{.metadata.uid}')" = "$uid" ] || fail "sandbox restarted"
  # Asked for in one request with the sandbox, and nobody asks again: made in the real Paseo.
  if ! in_sandbox test -e /etc/kaw/projects.js; then
    echo "NOT PROVEN: $PASEO makes no projects"
  else
    out=$(change alice POST workspaces '{"name":"e2e-proj","storage":"1Gi","project":{"kind":"folder","name":"My Things"}}')
    grep -qx 201 <<<"$out" && grep -q '"path":"/workspace/my-things"' <<<"$out" || fail "create with a project: $out"
    proj=$(obj alice e2e-proj)
    # lists NAME PATH: Paseo in the sandbox has the project, once.
    lists() {
      docker exec "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" exec "$proj" -c session-server -- paseo project ls --json |
        node_in_front 'const [name, path] = process.argv.slice(1); const l = JSON.parse(require("fs").readFileSync(0)).filter((p) => p.path === path); process.exit(l.length === 1 && l[0].name === name ? 0 : 1)' "$@"
    }
    wait_for 300 "the project asked for with the sandbox" lists "My Things" /workspace/my-things
    states() { [ "$(as_user alice "$api/workspaces/e2e-proj/projects" | grep -o '"state":"[a-z]*"' | tr -d '\n')" = "$1" ]; }
    wait_for 30 "the gateway says so" states '"state":"done"'
    # A private repository in the running sandbox, with its account: through the new proxy.
    out=$(change alice POST workspaces/e2e-proj/projects "{\"kind\":\"clone\",\"url\":\"https://$forgejo:3443/ann/priv.git\",\"gitAccounts\":[\"$id\"]}")
    grep -qx 201 <<<"$out" || fail "a project from the private server: $out"
    (wait_for 240 "the private repository as a project" lists priv /workspace/priv) || {
      # What the sandbox says about it, and its helpers.
      as_user alice "$api/workspaces/e2e-proj/projects"
      echo
      k logs "$proj" -c session-server | grep '^kaw' | tail -20
      k exec "$proj" -c session-server -- sh -c 'ps -eo pid,etime,args | grep "[p]rojects\|[g]it "; cat /etc/kaw/projects/projects.json'
      exit 1
    }
    k exec "$proj" -c session-server -- test -f /workspace/priv/README.md || fail "the clone is empty"
    # The one that was done made room.
    wait_for 30 "the gateway says so" states '"state":"done"'
    grep -qx 200 <<<"$(change alice PATCH workspaces/e2e-proj '{"powerState":"Off"}')" || fail "stop"
    wait_for 120 "e2e-proj Off" ws_is alice e2e-proj Off
    grep -q '"answered":false' <<<"$(as_user alice "$api/workspaces/e2e-proj/projects")" || fail "a stopped sandbox answered"
    grep -qx 200 <<<"$(change alice PATCH workspaces/e2e-proj '{"powerState":"On"}')" || fail "start"
    wait_for 300 "it is known after a restart" states '"state":"done"'
    lists priv /workspace/priv || fail "the project is gone after a restart"
    grep -qx 202 <<<"$(change alice DELETE workspaces/e2e-proj)" || fail "delete e2e-proj"
  fi
  grep -qx 202 <<<"$(change alice DELETE "accounts/$id")" || fail "removing the account"
  wait_for 180 "the removed account is gone from the proxy" fetches_not
  grep -q '"gitAccounts":\[\]' <<<"$(as_user alice "$api/workspaces/e2e-git")" || fail "the removed account is still listed"
  grep -qx 202 <<<"$(change alice DELETE workspaces/e2e-git)" || fail "delete e2e-git"
fi

step "the gateway's Role suffices"
logs=$(k logs deploy/kaw-kube-agent-workspaces-gateway)
! grep -i forbidden <<<"$logs" || fail "missing permissions"

step "the controller's Role suffices"
logs=$(k logs deploy/kaw-kube-agent-workspaces)
! grep -i forbidden <<<"$logs" || fail "missing permissions"
echo "errors logged: $(grep -c '"level":"ERROR"' <<<"$logs" || true)"

step "delete removes all but the volume"
kaw delete demo
for object in sandbox/demo pod/demo deployment/demo-proxy service/demo-proxy configmap/demo-proxy \
  serviceaccount/demo-proxy secret/demo-proxy-ca secret/demo-llm virtualnetwork/demo-proxy service/demo; do
  wait_for 120 "$object gone" gone "${object%/*}" "${object#*/}"
done
[ "$(k get pvc demo-home -o jsonpath='{.status.phase}')" = Bound ] || fail "volume gone"
kaw create demo --owner tester
wait_for 60 "kept volume refused" phase_is Error
k get ws demo -o jsonpath='{.status.message}'
echo

step "costs: two workspaces are counted apart"
kaw create cost-a --owner tester --wait
kaw create cost-b --owner tester --budget 0.02 --wait
for ws in cost-a cost-b; do
  wait_for 120 "$ws has its key" models_ready "$ws" True
done
[ "$(in_ws cost-a 'echo $LITELLM_API_KEY')" = placeholder-litellm ] || fail "placeholder"
value=$(k get secret cost-a-llm -o jsonpath='{.data.key}' | base64 -d)
! grep -qF -- "$value" <<<"$(in_ws cost-a env)" || fail "the key is in the sandbox"
out=$(chat cost-a)
grep -q ' 200$' <<<"$out" || fail "call: $out"
# The budget holds two calls of cost-b.
for i in 1 2 3 4 5; do
  out=$(chat cost-b)
  if ! grep -q ' 200$' <<<"$out"; then break; fi
done
echo "$out"
grep -q 'Budget has been exceeded' <<<"$out" || fail "no budget error: $out"
[ "$i" -gt 1 ] || fail "refused at once"
# The routes of Claude Code and Codex hold the same budget.
out=$(post cost-b messages '{"model":"mock","max_tokens":1000,"messages":[{"role":"user","content":"hi"}]}')
grep -q 'Budget has been exceeded' <<<"$out" || fail "no budget error by message: $out"
out=$(post cost-b responses '{"model":"mock","input":"hi"}')
grep -q 'Budget has been exceeded' <<<"$out" || fail "no budget error by response: $out"
# LiteLLM writes spend in batches and the status follows about once a minute.
more_than_a() { spent cost-a && spent cost-b && awk -v a="$(of_ws cost-a '{.status.cost.spend}')" -v b="$(of_ws cost-b '{.status.cost.spend}')" 'BEGIN { exit !(b > 1.5 * a) }'; }
wait_for 180 "the costs in the status" more_than_a
kaw list
grep -q 'cost-b .*/\$0.02 ' <<<"$(kaw list)" || fail "kaw list shows no cost"

step "costs: the user's month"
# The gateway makes a User for whoever asks; this one is the workspaces' owner.
month() { local me; me=$(as_user tester "$api/me") && grep -q '"cost":{"spend":"0\.[0-9]*[1-9][0-9]*","budget":"20"}' <<<"$me"; }
wait_for 180 "the user's cost" month
as_user tester "$api/me"
echo

step "costs: a raised budget lets it continue"
k patch ws cost-b --type merge -p '{"spec":{"budget":"1"}}'
budget_is() { [ "$(of_ws cost-b '{.status.cost.budget}')" = 1 ]; }
wait_for 60 "the raised budget" budget_is
out=$(chat cost-b)
grep -q ' 200$' <<<"$out" || fail "after raising: $out"

step "costs: what a workspace's key can reach"
docker exec -i "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" exec -i cost-a -c session-server -- \
  sh -c 'export http_proxy="$HTTP_PROXY"; BASE=$LITELLM_BASE_URL KEY=$LITELLM_API_KEY MODEL=mock OTHER=other exec bash -s' \
  <test/litellm/q9-workspace.sh
# Whatever got through reached the provider with its own key and none of the refused fields.
k exec mock -- python -c 'import json,urllib.request,sys
log = json.load(urllib.request.urlopen("http://127.0.0.1:8000/_log"))
bad = {f for e in log for f in e["fields"]} - {"model", "messages", "stream", "stream_options", "max_tokens", "max_completion_tokens", "tools", "store"}
auth = {e["auth"] for e in log}
sys.exit(f"fields {bad}, credentials {len(auth)}" if bad or auth != {"Bearer " + sys.argv[1]} else 0)' "$provider_key" || fail "the provider saw more"
# By address: the sandbox can't resolve the name.
address=$(k get service "${litellm#deploy/}" -o jsonpath='{.spec.clusterIP}')
direct=$(in_ws cost-a "curl -s -o /dev/null -w '%{http_code}' --noproxy '*' --max-time 10 http://$address:4000/v1/models || true")
if [ "$direct" = 000 ]; then echo "enforced: no direct way to LiteLLM"; else echo "NOT enforced: LiteLLM answered $direct directly"; fi

step "costs: OpenCode and omp answer through the workspace proxy"
if in_ws cost-a 'command -v opencode && command -v omp' >/dev/null; then
  for run in 'opencode run -m litellm/mock' 'omp -p --model litellm/mock'; do
    # With the pod's own variables only, as a session has them.
    out=$(k exec cost-a -c session-server -- sh -c "cd /workspace && timeout 240 $run 'say hi' </dev/null 2>&1") || fail "$run: $out"
    echo "$out" | tail -n 5
    # The mock streams these words.
    grep -q 'word0 word1' <<<"$out" || fail "$run: no reply of the model"
  done
else
  echo "NOT PROVEN: $PASEO has no harnesses"
fi

step "costs: the key of a deleted workspace is swept"
grep -q '^cost-b-' <<<"$(key_aliases)" || fail "no key of cost-b"
kaw delete cost-b
wait_for 180 "key of cost-b swept" no_key_of cost-b
grep -q '^cost-a-' <<<"$(key_aliases)" || fail "swept a live workspace's key"

step "costs: a workspace starts while LiteLLM is down"
k scale "$litellm" --replicas=0
k wait --for=delete pod -l app.kubernetes.io/name=kube-agent-workspaces-litellm --timeout=3m
kaw create cost-c --owner tester --wait
wait_for 60 "the condition says why" models_ready cost-c False
of_ws cost-c '{.status.conditions[?(@.type=="ModelsReady")].message}'
echo
logs=$(k logs deploy/kaw-kube-agent-workspaces)
! grep -i forbidden <<<"$logs" || fail "missing permissions"

step "PASS"
