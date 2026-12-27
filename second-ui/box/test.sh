#!/usr/bin/env bash
# The sandbox image of the second interface, run as a pod would, with the line image/entrypoint.sh
# is to get: both servers answer, the accounts become providers with their models only, a changed
# list counts, and the second server ends and starts again without the first.
# Usage: second-ui/box/test.sh <image>
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
name=${KAW_TEST_NAME:-kaw-second-box}
here=$(cd "$(dirname "$0")" && { pwd -W 2>/dev/null || pwd; })

cleanup() { docker rm -f "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
cleanup

fail() {
  echo "FAIL: $*" >&2
  docker logs --tail 40 "$name" 2>&1 | cut -c1-300 >&2 || true
  exit 1
}
ok() { echo "ok: $*"; }
run() { docker exec "$name" "$@"; }
# within SECONDS WHAT COMMAND...
within() {
  local end=$((SECONDS + $1)) what=$2
  shift 2
  until "$@" >/dev/null 2>&1; do
    [ $SECONDS -lt $end ] || fail "$what"
    sleep 1
  done
}
paseo() { run curl -fsS http://127.0.0.1:6767/api/health; }
second() { run curl -fsS -m 3 http://127.0.0.1:3773/.well-known/t3/environment; }

# start [docker run options]
start() {
  cleanup
  docker run -d --name "$name" --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
    --memory "${KAW_TEST_MEMORY:-6g}" -e PASEO_SERVER_ID=srv_test -e LITELLM_BASE_URL=http://litellm.invalid:4000/v1 \
    -e LITELLM_API_KEY=placeholder -e KAW_ACCOUNTS_FILE=/tmp/accounts.json -e "KAW_ACCOUNTS=$(cat "$here/accounts.sample.json")" "$@" \
    --entrypoint /usr/bin/tini "$image" -- sh -c '
      printf %s "$KAW_ACCOUNTS" >"$KAW_ACCOUNTS_FILE"
      sed "s|^exec /usr/local/bin/paseo-docker-entrypoint|/opt/second-ui/run \&\n&|" /usr/local/bin/kaw-entrypoint >/tmp/entrypoint
      grep -q "^/opt/second-ui/run &" /tmp/entrypoint && exec sh /tmp/entrypoint' >/dev/null
  within 120 "Paseo doesn't answer" paseo
  within 120 "the second server doesn't answer" second
}

start
second | grep -q '"environmentId":"srv_test"' || fail "the second server has another ID: $(second | head -c 200)"
ok "both servers answer, and the second knows the sandbox's ID"
run test ! -e /opt/second-ui/client || fail "the server's web app is in the image"
for n in 1 2; do
  run curl -fsS http://127.0.0.1:3773/oauth/token -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \
    -d subject_token=kaw-gateway -d subject_token_type=urn:t3:params:oauth:token-type:environment-bootstrap \
    -d requested_token_type=urn:ietf:params:oauth:token-type:access_token | grep -q '"access_token"' || fail "sign-in $n"
done
ok "the gateway's sign-in works, more than once"

# What a picker shows of an instance: the server's list without what is hidden.
cat >/tmp/shown.js <<'JS'
const fs = require("fs"), base = process.env.HOME + "/.t3/";
const id = process.argv[2];
const hidden = JSON.parse(fs.readFileSync(base + "userdata/settings.json")).providerModelPreferences?.[id]?.hiddenModels ?? [];
const { models } = JSON.parse(fs.readFileSync(`${base}caches/${id}.json`));
console.log(models.map((m) => m.slug).filter((m) => !hidden.includes(m)).sort().join(" "));
JS
docker cp "$(cd /tmp && { pwd -W 2>/dev/null || pwd; })/shown.js" "$name:/tmp/shown.js"
shown() { [ "$(run node /tmp/shown.js "$1" 2>/dev/null)" = "$2" ]; }
for expected in "kaw-claude-a000000000001=claude-haiku-5-5 claude-sonnet-5-6" "kaw-claude-a000000000002=deepseek-v4" \
  "kaw-codex-a000000000002=deepseek-v4" "kaw-opencode=kaw-a000000000002/deepseek-v4"; do
  within 60 "${expected%%=*} offers $(run node /tmp/shown.js "${expected%%=*}" 2>&1 | head -c 300), not ${expected#*=}" \
    shown "${expected%%=*}" "${expected#*=}"
done
ok "each instance offers its account's models and no other"

# A changed list: the first account loses a model, the second goes.
run node -e 'const fs=require("fs"),f=process.env.KAW_ACCOUNTS_FILE,a=JSON.parse(fs.readFileSync(f)).slice(0,1);a[0].models.pop();fs.writeFileSync(f,JSON.stringify(a))'
gone() { ! run grep -q kaw-claude-a000000000002 /home/paseo/.t3/userdata/settings.json; }
within 10 "a removed account stays" gone
within 10 "a removed model stays" shown kaw-claude-a000000000001 claude-sonnet-5-6
ok "a changed list of accounts counts within 10 s"

docker logs "$name" 2>&1 | grep -q '^second-ui: ' || fail "the server's lines aren't marked"
! docker logs "$name" 2>&1 | grep '^second-ui: ' | grep -q 'Token:\|[Pp]airing' || fail "the pairing code is in the log"
ok "its log lines are marked, without the pairing code"

run pkill -9 -f 'second-ui/t3 serve' || fail "no server to kill"
paseo >/dev/null || fail "Paseo ended with the second server"
within 30 "the second server doesn't come back" second
ok "a killed second server comes back, Paseo untouched"

start -e KAW_SECOND_UI_MAX_MB=1
within 60 "the memory guard doesn't act" sh -c "docker logs $name 2>&1 | grep -q 'starts again'"
paseo >/dev/null || fail "Paseo ended with the guard"
ok "a second server over its memory starts again, Paseo untouched"
