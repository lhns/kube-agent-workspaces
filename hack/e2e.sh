#!/usr/bin/env bash
# End-to-end check on a throwaway kind cluster. Needs docker, kind and go.
# kubectl, helm and kaw run inside the cluster's node, so it works with a remote Docker too and
# never touches a kubeconfig of yours.
#
# kind has no gVisor, and kube-vnet is not installed (only its VirtualNetwork definition), so this
# proves nothing about isolation between sandboxes or between users' home servers.
#
# KEEP=1 keeps the cluster; CLUSTER names it, for runs side by side.
set -euo pipefail

export MSYS_NO_PATHCONV=1 # Git Bash would rewrite paths inside containers

AGENT_SANDBOX=${AGENT_SANDBOX:-v1.0.15}
HELM=v3.16.3
PASEO=${PASEO:-ghcr.io/getpaseo/paseo:0.22.2} # or a local build of image/
# Of the home servers: plain Paseo, not the workspace image with its harnesses.
HOME_IMAGE=${HOME_IMAGE:-ghcr.io/getpaseo/paseo:0.22.2}
CLUSTER=${CLUSTER:-kaw-e2e}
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
node_in_front() { docker exec -i "$NODE" kubectl --kubeconfig /etc/kubernetes/admin.conf -n "$NS" exec -i front -- node -e "$1"; }
host_is() { local list; list=$(hosts "$1") && grep -q "^$2 $3 " <<<"$list"; }
no_host() { local list; list=$(hosts "$1") && ! grep -q "^$2 " <<<"$list"; }
ws_is() { local ws; ws=$(as_user "$1" "$api/workspaces/$2") && grep -q "\"phase\":\"$3\"" <<<"$ws"; }
# Captured first: under pipefail, grep -q leaving early fails the writer and the check.
ui_of() { local page; page=$(as_user "$1" -H 'Accept: text/html' -H 'X-Forwarded-Proto: https' "$gw/") && grep -q __PASEO_INITIAL_DAEMON_CONNECTION__ <<<"$page"; }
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
    k get users,cm,svc || true
    k get users -o yaml || true
    k logs deploy/kaw-kube-agent-workspaces-gateway --tail=50 || true
    for d in $(k get deploy -l workspaces.lhns.github.io/role=home -o name); do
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
for image in "$PASEO" "$HOME_IMAGE"; do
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
front=$(k get pod front -o jsonpath='{.status.podIP}')
dns=$(kc -n kube-system get service kube-dns -o jsonpath='{.spec.clusterIP}')
node rm -rf /root/chart # not /tmp, which is a tmpfs that docker cp cannot reach
docker cp charts/kube-agent-workspaces "$NODE:/root/chart"
# Helm installs crds/ once and never upgrades them: a kept cluster needs them applied.
if [ -n "$(kc get crd workspaces.workspaces.lhns.github.io --ignore-not-found -o name)" ]; then
  kc apply -f /root/chart/crds
fi
node helm upgrade --install kaw /root/chart --kubeconfig /etc/kubernetes/admin.conf -n "$NS" \
  --wait --timeout 10m -f - <<EOF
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
      allowedHosts: [github.com, example.com]
  grants:
    - name: dummy
      hosts: [httpbin.org]
      secret: {name: dummy-grant, key: key}
      env: DUMMY_TOKEN
EOF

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
! grep -q 'proxy CA' <<<"$vendor" || fail "vendor TLS was opened"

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

step "gateway: who gets in"
[ "$(k exec front -- curl -s -o /dev/null -w '%{http_code}' -H "Host: $PUBLIC" "$api/me")" = 401 ] || fail "no user"
[ "$(k exec front -- curl -s -o /dev/null -w '%{http_code}' -H 'Remote-User: alice' -H 'Remote-Groups: users' "$api/me")" = 403 ] || fail "group"
[ "$(k exec stranger -- curl -s -o /dev/null -w '%{http_code}' -H 'Remote-User: alice' -H 'Remote-Groups: agents' "$api/me")" = 403 ] || fail "untrusted address"

step "gateway: each user creates a workspace"
for user in alice bob; do
  out=$(change "$user" POST workspaces "{\"name\":\"e2e-$user\",\"storage\":\"1Gi\"}")
  grep -qx 201 <<<"$out" || fail "create: $out"
done
out=$(change bob POST workspaces '{"name":"e2e-alice"}')
grep -q '"conflict"' <<<"$out" || fail "taken name: $out"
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
grep -q '"volume":"e2e-alice-home"' <<<"$out" || fail "delete: $out"
wait_for 180 "host removed" no_host alice e2e-alice
grep -q '^by-hand ' <<<"$(hosts alice)" || fail "the user's own entry was removed"
grep -qx 202 <<<"$(change bob DELETE workspaces/e2e-bob)" || fail "delete bob's"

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
  serviceaccount/demo-proxy secret/demo-proxy-ca virtualnetwork/demo-proxy service/demo; do
  wait_for 120 "$object gone" gone "${object%/*}" "${object#*/}"
done
[ "$(k get pvc demo-home -o jsonpath='{.status.phase}')" = Bound ] || fail "volume gone"
kaw create demo --owner tester
wait_for 60 "kept volume refused" phase_is Error
k get ws demo -o jsonpath='{.status.message}'
echo

step "PASS"
