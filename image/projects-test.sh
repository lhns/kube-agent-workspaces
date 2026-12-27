#!/usr/bin/env bash
# The projects a sandbox makes from the platform's list (projects.js, ADR 0041), in an image run as
# a pod would run it, with the real Paseo and, where the image has it, the second interface's real
# server. image/test.sh and second-ui/box/test.sh call it.
# Usage: image/projects-test.sh IMAGE
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
name=${KAW_TEST_NAME:-kaw-image-test}-projects

cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$name-home" "$name-work" "$name-list" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup
fail() {
  echo "FAIL: $*" >&2
  state >&2 || true
  docker logs --tail 40 "$name" 2>&1 | cut -c1-300 >&2 || true
  exit 1
}
ok() { echo "ok: $*"; }
run() { docker exec "$name" "$@"; }
within() { # SECONDS WHAT COMMAND...
  local end=$((SECONDS + $1)) what=$2
  shift 2
  until "$@" >/dev/null 2>&1; do
    [ $SECONDS -lt $end ] || fail "$what"
    sleep 1
  done
}
# As the gateway asks. The proxy's variables are set as in a pod, so nothing here may go there.
state() { run curl -fsS -m 5 http://127.0.0.1:3775/; }
said() { grep -qF -- "$1" <<<"$(state)"; }
list() { docker exec -i "$name" sh -c 'cat >/etc/kaw/projects/projects.json' <<<"$1"; }
paseo_has() { # NAME PATH
  run paseo project ls --json | docker exec -i "$name" node -e '
    const [name, path] = process.argv.slice(1);
    process.exit(JSON.parse(require("fs").readFileSync(0)).some((p) => p.name === name && p.path === path) ? 0 : 1)' "$1" "$2"
}
# Its command has no list of projects: renaming to the name it has says so.
second=''
second_has() { grep -q 'already named' <<<"$(run /opt/second-ui/t3 project rename "$2" "$1" 2>&1)"; }
has() { paseo_has "$1" "$2" && { [ -z "$second" ] || second_has "$1" "$2"; }; }

docker volume create "$name-list" >/dev/null
folder='{"id":"p000000000001","attempt":1,"kind":"folder","name":"My Things & more","folder":"my-things-more"}'
clone='{"id":"p000000000002","attempt":1,"kind":"clone","name":"shop","folder":"shop","url":"https://localhost:8443/shop.git","branch":"dev"}'
docker run --rm --name "$name" --user 0 -v "$name-list:/l" --mount "type=volume,src=$name-home,dst=/h,volume-nocopy" \
  --mount "type=volume,src=$name-work,dst=/w,volume-nocopy" -e "LIST=[$folder]" --entrypoint sh "$image" \
  -c 'printf %s "$LIST" >/l/projects.json && chown -R 1000:1000 /l /h /w'
docker run -d --name "$name" --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges --memory "${KAW_TEST_MEMORY:-6g}" \
  -e HTTPS_PROXY=http://127.0.0.1:9 -e HTTP_PROXY=http://127.0.0.1:9 -e 'NO_PROXY=localhost,127.0.0.1,0.0.0.0,::1,[::1]' \
  -e PASEO_SERVER_ID=srv_projects -e GIT_SSL_CAINFO=/home/paseo/git/ca.pem -v "$name-list:/etc/kaw/projects" \
  --mount "type=volume,src=$name-home,dst=/home/paseo,volume-nocopy" --mount "type=volume,src=$name-work,dst=/workspace,volume-nocopy" \
  "$image" >/dev/null
if run test -x /opt/second-ui/add-project; then second=1; fi

within 150 "the project asked for at the start isn't there" said '"state":"done"'
has 'My Things & more' /workspace/my-things-more || fail "a server doesn't have it"
ok "a project asked for before the start is in every server"

# A Git server over TLS, which isn't there yet: as the proxy of a sandbox that has just started.
docker exec -i "$name" sh -eu <<'SH'
mkdir -p ~/git/www && cd ~/git
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj /CN=localhost \
  -addext subjectAltName=DNS:localhost -keyout key.pem -out ca.pem 2>/dev/null
git init -q -b main src && cd src
git commit -q --allow-empty -m one && git branch dev
git clone -q --bare . ../www/shop.git && git -C ../www/shop.git update-server-info
cat >~/git/serve.py <<'PY'
import http.server, ssl
class H(http.server.SimpleHTTPRequestHandler):
    def do_GET(self):
        for name, code in (("/private", 401), ("/closed", 403)):
            if self.path.startswith(name):
                return self.send_error(code)
        super().do_GET()
s = http.server.ThreadingHTTPServer(("127.0.0.1", 8443), H)
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
c.load_cert_chain("/home/paseo/git/ca.pem", "/home/paseo/git/key.pem")
s.socket = c.wrap_socket(s.socket, server_side=True)
s.serve_forever()
PY
SH
list "[$folder,$clone]"
within 20 "the clone isn't begun" said '"state":"working"'
docker restart -t 5 "$name" >/dev/null
within 60 "after a restart it isn't gone on with" said '"state":"working"'
state | grep -q '"p000000000001","attempt":1,"state":"done"' || fail "what was done is forgotten"
docker exec -d -w /home/paseo/git/www "$name" python3 /home/paseo/git/serve.py
within 60 "the clone isn't made once its server is there" said '"p000000000002","attempt":1,"state":"done"'
has shop /workspace/shop || fail "a server doesn't have the clone"
[ "$(run git -C /workspace/shop branch --show-current)" = dev ] || fail "not the branch asked for"
[ -z "$(run sh -c 'ls -d /workspace/.clone-* 2>/dev/null')" ] || fail "something is left of the clone"
ok "a clone waits for its server, goes on after a restart and is on its branch"

entry() { printf '{"id":"p%012d","attempt":%s,"kind":"%s","name":"%s","folder":"%s","url":"https://localhost:8443/%s","branch":"%s"}' "$@"; }
list "[$folder,$clone,$(entry 3 1 clone gone gone gone.git ''),$(entry 4 1 clone private private private.git ''),$(entry 5 1 clone closed closed closed.git ''),$(entry 6 1 clone shop2 shop shop.git ''),$(entry 7 1 clone shop3 shop3 shop.git/../shop.git nobranch)]"
within 90 "the last one isn't through" said '"p000000000007","attempt":1,"state":"done","noBranch":true'
for want in '"p000000000003","attempt":1,"state":"failed","code":"notfound"' '"p000000000004","attempt":1,"state":"failed","code":"signin"' \
  '"p000000000005","attempt":1,"state":"failed","code":"blocked"' '"p000000000006","attempt":1,"state":"failed","code":"exists"'; do
  said "$want" || fail "misses $want"
done
ok "each failure has its reason, and the next project goes on"

list "[$folder,$clone,$(entry 6 2 existing shop2 shop shop.git '')]"
within 60 "a retry with the folder that is there" said '"p000000000006","attempt":2,"state":"done"'
ok "a retry takes the folder that is there"

# Removed by the user: it stays away, also after a restart.
id=$(run paseo project ls --json | docker exec -i "$name" node -e 'console.log(JSON.parse(require("fs").readFileSync(0)).find((p) => p.path === "/workspace/my-things-more").projectId)')
run paseo project delete "$id" --force >/dev/null
docker restart -t 5 "$name" >/dev/null
within 60 "no state after a restart" said '"p000000000001","attempt":1,"state":"done"'
sleep 5
! paseo_has 'My Things & more' /workspace/my-things-more || fail "a removed project comes back"
ok "a removed project stays away"

# Taken off the list while it is copied; the project that is done stays.
list "[$clone,$(entry 8 1 clone late late late.git '' | sed 's/8443/8444/')]"
within 20 "the late clone isn't begun" said '"p000000000008","attempt":1,"state":"working"'
list '[]'
ended() { ! run pgrep -f /etc/kaw/projects.js; }
within 20 "the helper runs on without a list" ended
[ -z "$(run sh -c 'ls -d /workspace/.clone-* 2>/dev/null')" ] || fail "something is left of the stopped clone"
paseo_has shop2 /workspace/shop || fail "a project went with the list"
ok "without a list nothing runs, and the projects stay"
