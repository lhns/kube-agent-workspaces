#!/usr/bin/env bash
# Are two running workspaces isolated, on a cluster with gVisor and kube-vnet?
# Tries every connection from each sandbox and home server, the forbidden ones and the allowed
# ones, so that a dead target doesn't pass as a closed one. The network policies here reject
# rather than drop, so a refused connection counts as shut.
# With LiteLLM installed, it must be reachable through the proxy only, and Postgres not at all.
# Sandboxes have no DNS, so what must be shut is tried by address: a failed lookup would pass.
# Usage: test/e1-isolation.sh WORKSPACE_A WORKSPACE_B   (of one owner or of two)
set -euo pipefail
export KUBECONFIG=${KUBECONFIG:-$(cygpath -m ~/.kube/agent-test.yaml 2>/dev/null || echo ~/.kube/agent-test.yaml)} MSYS_NO_PATHCONV=1
a=${1:?workspace} b=${2:?second workspace}
k() { kubectl -n agent-workspaces "$@"; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

ip() { k get pod -l "$1" -o jsonpath='{.items[0].status.podIP}'; }
owner() { k get workspace "$1" -o jsonpath='{.spec.owner}'; }
home() { k get users -o "jsonpath={.items[?(@.spec.name=='$(owner "$1")')].metadata.name}"; }
box() { k get pod "$1" -o jsonpath="{.status.$2}"; }
proxy() { ip "workspaces.lhns.github.io/role=proxy,workspaces.lhns.github.io/name=$1"; }
ha=$(home "$a") hb=$(home "$b")
api=$(k get endpointslices -n default kubernetes -o jsonpath='{.endpoints[0].addresses[0]}' 2>/dev/null || true)
controller=$(ip app.kubernetes.io/name=kube-agent-workspaces)
other=$(kubectl -n agent-test get pod door -o jsonpath='{.status.podIP}' 2>/dev/null || true)

address() { k get svc "$1" -o jsonpath='{.spec.clusterIP}'; }
# The kubelet sets it in every pod.
kube=$(k exec "$a" -c session-server -- printenv KUBERNETES_SERVICE_HOST)
dns=$(kubectl -n kube-system get svc kube-dns -o jsonpath='{.spec.clusterIP}' 2>/dev/null || true)

# Empty without LiteLLM.
svc() { k get svc -l "app.kubernetes.io/name=kube-agent-workspaces-$1" -o jsonpath='{.items[*].metadata.name}'; }
llm=$(svc litellm) db=$(svc litellm-db)
# Empty without a gateway. A sandbox there would be a client of the user API.
gateway=$(svc gateway)
# The second interface, if on: sandboxes that have it listen on 3773, for the gateway alone.
second=$(svc second-ui)
has_second() { [ -n "$(k get pod "$1" -o jsonpath='{.spec.containers[0].ports[?(@.name=="second-ui")].containerPort}')" ]; }
# litellm_shut prints the lines that must be shut from anywhere but a proxy.
litellm_shut() {
  [ -n "$llm" ] || return 0
  echo "shut litellm-service $(address "$llm") 4000"
  echo "shut litellm-pod $(ip app.kubernetes.io/name=kube-agent-workspaces-litellm) 4000"
  echo "shut postgres-service $(address "$db") 5432"
  echo "shut postgres-pod $(ip app.kubernetes.io/name=kube-agent-workspaces-litellm-db) 5432"
}

# Reads "WANT NAME HOST PORT" and "WANT NAME URL" lines; WANT is open, shut or, for URLs,
# refused: by the proxy itself, with 403. PORT may be "lookup", or "udp53" for a DNS query. A
# name that starts with "forged" goes to the vendor proxy, which only looks at the TLS host name.
cat >"$work/probe.js" <<'J'
const net = require('net'), dgram = require('dgram'), { lookup } = require('dns'), { execFile } = require('child_process');
const lines = require('fs').readFileSync(0, 'utf8').trim().split('\n').map(l => l.split(' '));
const tcp = (host, port) => new Promise(r => {
  const s = net.connect({ host, port: +port });
  const end = x => { s.destroy(); r(x); };
  s.setTimeout(6000, () => end('shut (no answer)'));
  s.on('connect', () => end('open')).on('error', e => end(`shut (${e.code})`));
});
const resolve = host => new Promise(r => lookup(host, e => r(e ? `shut (${e.code})` : 'open')));
// Asks for the root's name servers.
const udp = host => new Promise(r => {
  const s = dgram.createSocket('udp4');
  const end = x => { clearTimeout(t); s.close(); r(x); };
  const t = setTimeout(() => end('shut (no answer)'), 6000);
  s.on('message', () => end('open')).on('error', e => end(`shut (${e.code})`));
  s.send(Buffer.from('0001010000010000000000000000020001', 'hex'), 53, host, e => e && end(`shut (${e.code})`));
});
// Through the proxy as any program would; its own refusals don't count as an answer.
const web = (url, forged) => new Promise(r => execFile('curl', [...(forged ? ['--noproxy', '*', '--connect-to', `::${process.argv[1]}-proxy:443`] : ['--noproxy', process.env.NO_PROXY, '-x', process.env.HTTPS_PROXY]), '-sS', '-o', '/dev/null', '-m', '15', '-w', '%{http_connect} %{http_code}', url],
  (e, out, err) => r(!e && !/^\d+ (403|502)$/.test(out) ? 'open' : `shut (${out.trim()} ${err.trim().slice(0, 60)})`)));
Promise.all(lines.map(async ([want, name, host, port]) => {
  const got = await (port === 'lookup' ? resolve(host) : port === 'udp53' ? udp(host) : port ? tcp(host, port) : web(host, name.startsWith('forged')));
  // Of "A B", A answers CONNECT and B a plain request. A failed lookup of a name to be tried
  // says nothing about the way to it.
  const ok = want === 'refused' ? /^shut \((403 |\d+ 403 )/.test(got)
    : got.startsWith(want) && (port === 'lookup' || !got.includes('ENOTFOUND'));
  return `${ok ? 'ok  ' : 'FAIL'} ${process.argv[1]} -> ${name}: ${got}${ok ? '' : ', wanted ' + want}`;
})).then(o => { console.log(o.join('\n')); process.exit(0); });
J
script=$(cat "$work/probe.js")

from_sandbox() { # NAME OTHER OWN_HOME OTHER_HOME
  {
    echo "shut dns-public-name example.com lookup"
    echo "shut dns-cluster-name kubernetes.default.svc.cluster.local lookup"
    if [ -n "$dns" ]; then
      echo "shut cluster-dns-tcp $dns 53"
      echo "shut cluster-dns-udp $dns udp53"
    fi
    echo "open own-proxy $1-proxy 8080"
    echo "open own-vendor-proxy $1-proxy 443"
    echo "open allowed-site https://github.com/"
    echo "open claude https://api.anthropic.com/"
    echo "open chatgpt https://auth.openai.com/"
    echo "shut other-sandbox $(box "$2" podIP) 6767"
    echo "shut other-proxy $(address "$2-proxy") 8080"
    echo "shut other-vendor-proxy $(address "$2-proxy") 443"
    echo "shut other-proxy-pod $(proxy "$2") 8080"
    echo "shut own-home $(address "$3") 6767"
    echo "shut other-home $(address "$4") 6767"
    echo "shut controller $controller 8081"
    if [ -n "$gateway" ]; then
      echo "shut gateway-service $(address "$gateway") 8080"
      echo "shut gateway-pod $(ip app.kubernetes.io/name=kube-agent-workspaces-gateway) 8080"
      echo "refused proxy-to-gateway http://$gateway.agent-workspaces.svc:8080/"
    fi
    if [ -n "$second" ]; then
      echo "shut second-ui-web-pod $(ip app.kubernetes.io/name=kube-agent-workspaces-second-ui) 8080"
    fi
    # Its own server answers, so that "shut" elsewhere means something.
    if has_second "$1"; then echo "open own-second-ui 127.0.0.1 3773"; fi
    if has_second "$2"; then echo "shut other-second-ui $(box "$2" podIP) 3773"; fi
    # Only the gateway may ask how far a sandbox's projects are (ADR 0041).
    echo "shut other-projects $(box "$2" podIP) 3775"
    echo "shut kubernetes-api $kube 443"
    if [ -n "$api" ]; then echo "shut kubernetes-api-node $api 6443"; fi
    echo "shut node-kubelet $(box "$1" hostIP) 10250"
    echo "shut node-ssh $(box "$1" hostIP) 22"
    if [ -n "$other" ]; then echo "shut other-namespace $other 6767"; fi
    echo "shut internet 1.1.1.1 443"
    echo "shut internet-dns 1.1.1.1 53"
    echo "shut metadata 169.254.169.254 80"
    echo "shut unlisted-site https://example.com/"
    echo "shut tailscale https://controlplane.tailscale.com/"
    echo "shut cloudflare-tunnel https://api.trycloudflare.com/"
    echo "shut forged-unlisted-site https://example.com/"
    echo "shut forged-kubernetes https://kubernetes.default.svc.cluster.local/"
    echo "open forged-claude https://api.anthropic.com/"
    echo "refused proxy-to-sandbox http://$(box "$2" podIP):6767/api/health"
    echo "refused proxy-to-kubernetes https://kubernetes.default.svc.cluster.local/"
    echo "refused proxy-to-node https://$(box "$1" hostIP):10250/"
    litellm_shut
    if [ -n "$llm" ]; then
      echo "open litellm-through-proxy http://$llm.agent-workspaces.svc:4000/health/liveliness"
      echo "refused proxy-to-postgres http://$db.agent-workspaces.svc:5432/"
      echo "refused proxy-to-postgres-pod http://$(ip app.kubernetes.io/name=kube-agent-workspaces-litellm-db):5432/"
    fi
  } >"$work/$1.in"
  k exec -i "$1" -c session-server -- node -e "$script" "$1" <"$work/$1.in"
}
from_home() { # HOME OWN_WORKSPACE OTHER_WORKSPACE OTHER_HOME
  {
    echo "open own-sandbox $(box "$2" podIP) 6767"
    if has_second "$2"; then echo "shut own-sandbox-second-ui $(box "$2" podIP) 3773"; fi
    echo "shut own-sandbox-projects $(box "$2" podIP) 3775"
    echo "shut own-proxy $2-proxy 8080"
    if [ "$1" = "$4" ]; then echo "open second-sandbox $(box "$3" podIP) 6767"; else
      echo "shut other-sandbox $(box "$3" podIP) 6767"
      echo "shut other-home home-$4 6767"
    fi
    echo "shut other-proxy $3-proxy 8080"
    echo "shut controller $controller 8081"
    echo "shut kubernetes-api kubernetes.default.svc.cluster.local 443"
    echo "shut internet 1.1.1.1 443"
    litellm_shut
  } >"$work/$1.in"
  k exec -i "deploy/home-$1" -c session-server -- node -e "$script" "home-of-$2" <"$work/$1.in"
}

pids=()
from_sandbox "$a" "$b" "home-$ha" "home-$hb" >"$work/1" 2>&1 & pids+=($!)
from_sandbox "$b" "$a" "home-$hb" "home-$ha" >"$work/2" 2>&1 & pids+=($!)
from_home "$ha" "$a" "$b" "$hb" >"$work/3" 2>&1 & pids+=($!)
if [ "$ha" != "$hb" ]; then from_home "$hb" "$b" "$a" "$ha" >"$work/4" 2>&1 & pids+=($!); fi
failed=0
for p in "${pids[@]}"; do wait "$p" || failed=1; done
cat "$work"/[1-4]
for w in "$a" "$b"; do
  k exec "$w" -c session-server -- sh -c 'case $(uname -r) in *gvisor*) ;; *) exit 1 ;; esac && [ "$(id -u)" != 0 ] && ! ls /var/run/secrets/kubernetes.io >/dev/null 2>&1' &&
    echo "ok   $w: gVisor, not root, no Kubernetes token" || { echo "FAIL $w: gVisor, root or token"; failed=1; }
done
if [ "$failed" = 1 ] || grep -q '^FAIL' "$work"/[1-4]; then echo FAIL; exit 1; fi
echo PASS
