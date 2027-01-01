#!/usr/bin/env bash
# The sandbox image of the second interface, run as a pod would: both servers answer, the accounts become providers with their models only, a changed
# list counts, and the second server ends and starts again without the first.
# Usage: second-ui/box/test.sh <image>
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
name=${KAW_TEST_NAME:-kaw-second-box}
here=$(cd "$(dirname "$0")" && { pwd -W 2>/dev/null || pwd; })

cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$name-accounts" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup

fail() {
  echo "FAIL: $*" >&2
  [ -z "${looked:-}" ] || echo "$looked offers: $(run node /tmp/shown.js "$looked" 2>&1 | head -c 300)" >&2
  run sh -c 'cd ~/.t3; grep -H -E "checkedAt|\"slug\"|\"status\"|\"message\"" caches/kaw-omp-*.json; grep -c KAW userdata/settings.json; cat ~/.kaw/omp.json' >&2 2>/dev/null || true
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

# As on a cloud's machine (CI's runners are Amazon's): omp and OpenCode then list that cloud's
# models, which are no account's.
cloud=(-e AWS_ACCESS_KEY_ID=made-up -e AWS_SECRET_ACCESS_KEY=made-up)
# start [docker run options]
start() {
  cleanup
  # The list is in its file from the start, as in a pod: only then it is followed.
  docker run --rm --user 0 -v "$name-accounts:/a" -e "LIST=$(cat "$here/accounts.sample.json")" --entrypoint sh "$image" \
    -c 'printf %s "$LIST" >/a/accounts.json && chown -R 1000:1000 /a'
  docker run -d --name "$name" --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
    --memory "${KAW_TEST_MEMORY:-6g}" -e PASEO_SERVER_ID=srv_test -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 \
    -e LITELLM_API_KEY=placeholder -e "KAW_ACCOUNTS=$(cat "$here/accounts.sample.json")" "${cloud[@]}" "$@" \
    -v "$name-accounts:/etc/kaw/accounts" "$image" >/dev/null
  within 120 "Paseo doesn't answer" paseo
}

start
within 120 "the second server doesn't answer" second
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
shown() { looked=$1; [ "$(run node /tmp/shown.js "$1" 2>/dev/null)" = "$2" ]; }
# Only once they have answered does "no other" say something.
for id in kaw-omp-a000000000002 kaw-opencode; do
  within 120 "$id hasn't listed the cloud's models: the check below would show nothing" \
    run grep -q amazon-bedrock "/home/paseo/.t3/caches/$id.json"
done
for expected in "kaw-omp-a000000000002=kaw-a000000000002/deepseek-v4" "kaw-claude-a000000000001=claude-haiku-5-5 claude-sonnet-5-6" "kaw-claude-a000000000002=deepseek-v4" \
  "kaw-codex-a000000000002=deepseek-v4" "kaw-opencode=kaw-a000000000002/deepseek-v4"; do
  within 60 "${expected%%=*} doesn't offer ${expected#*=}" \
    shown "${expected%%=*}" "${expected#*=}"
done
ok "each instance offers its account's models and no other, also on a cloud's machine"

list() { run node -e 'const fs=require("fs"),a=JSON.parse(process.env.KAW_ACCOUNTS);'"$1"';fs.writeFileSync("/etc/kaw/accounts/accounts.json",JSON.stringify(a))'; }

# An account added while OpenCode and omp answer: both answers reach their end (A9).
docker cp "$here/slow-model.py" "$name:/tmp/slow-model.py"
docker exec -d "$name" python3 /tmp/slow-model.py
# Full access, as nobody answers here what the default mode asks.
run node -e 'const fs=require("fs"),f="/home/paseo/.t3/userdata/settings.json",s=JSON.parse(fs.readFileSync(f));s.defaultRuntimeMode="full-access";fs.writeFileSync(f,JSON.stringify(s))'
t3() { docker exec -w /workspace "$name" timeout 100 /opt/second-ui/t3 "$@" 2>&1; }
t3 project add /workspace --title Test >/dev/null || fail "no project"
thread() { t3 thread start /workspace SLOW --provider "$1" --model kaw-a000000000002/deepseek-v4 | tail -1; }
opencode=$(thread kaw-opencode)
omp=$(thread kaw-omp-a000000000002)
sleep 12
list 'a.push({...a[1],id:"a000000000003",label:"Third",harnesses:["opencode","omp"]})'
within 15 "an added account doesn't arrive" shown kaw-omp-a000000000003 kaw-a000000000003/deepseek-v4
for id in "$opencode" "$omp"; do
  within 90 "a running answer was broken off: $(t3 thread show "$id" | tail -8 | tr '\n' ' ')" \
    sh -c "docker exec -w /workspace $name /opt/second-ui/t3 thread show $id 2>&1 | grep 'begin .* END'"
done
ok "an account added while an answer runs counts, and the answer reaches its end"

# A changed list, in the file as the pod has it: the first account loses a model, the second
# gets another one.
list 'a[0].models.pop();a[1].models=[{...a[1].models[0],name:"deepseek-v5"}]'
# "About 10 seconds" (A9). OpenCode follows its file when it looks, up to 20 s after.
began=$SECONDS
within 15 "a new model of an account doesn't arrive for Codex" shown kaw-codex-a000000000002 deepseek-v5
echo "Codex: after $((SECONDS - began)) s"
within 60 "a new model of an account doesn't arrive for omp" shown kaw-omp-a000000000002 kaw-a000000000002/deepseek-v5
echo "omp: after $((SECONDS - began)) s"
within 20 "a new model of an account doesn't arrive for OpenCode" shown kaw-opencode kaw-a000000000002/deepseek-v5
echo "OpenCode: after $((SECONDS - began)) s"
list 'a.length=1;a[0].models.pop()'
gone() { ! run grep -qE 'kaw-(claude|codex|omp)-a000000000002' /home/paseo/.t3/userdata/settings.json; }
within 15 "a removed account stays" gone
within 15 "a removed model stays" shown kaw-claude-a000000000001 claude-sonnet-5-6
ok "a changed list of accounts counts within about 10 s"

# Into a variable: grep -q would end the pipe early, which pipefail counts as a failure.
log=$(docker logs "$name" 2>&1 | grep '^second-ui: ') || fail "the server's lines aren't marked"
! grep -q 'Token:\|[Pp]airing' <<<"$log" || fail "the pairing code is in the log"
ok "its log lines are marked, without the pairing code"

run pkill -9 -f 'second-ui/t3 serve' || fail "no server to kill"
paseo >/dev/null || fail "Paseo ended with the second server"
within 30 "the second server doesn't come back" second
ok "a killed second server comes back, Paseo untouched"

# Programs of the user's with the names of what the start script runs; the agents still get the
# user's PATH.
run sh -c 'mkdir -p ~/.local/bin && for n in setsid hostname sed curl awk seq sleep mkdir cat; do
  printf "#!/bin/sh\nexit 9\n" >~/.local/bin/$n; chmod 755 ~/.local/bin/$n; done'
docker restart "$name" >/dev/null
within 120 "a program of the user's keeps the second server from starting" run /usr/bin/curl -fsS -m 3 http://127.0.0.1:3773/.well-known/t3/environment
run /bin/sh -c 'PATH=/usr/bin:/bin; tr "\0" "\n" </proc/$(pgrep -of "second-ui/t3 serve")/environ | grep -q "^PATH=/opt/harness/path:/home/paseo/.local/bin:"' ||
  fail "the second server's agents don't get the user's PATH"
run /bin/rm -r /home/paseo/.local/bin
ok "the user's own programs don't stand in for the start script's"

# A settings file the server can't read is put aside at the start, and the accounts get into a new
# one. One it reads, as with a comment, stays.
run sh -c 'echo "{\"providerInstances\":" >~/.t3/userdata/settings.json'
docker restart "$name" >/dev/null
within 120 "no accounts after a broken settings.json" run grep -q kaw-claude-a000000000001 /home/paseo/.t3/userdata/settings.json
[ "$(run sh -c 'cat ~/.t3/userdata/settings.json.unreadable-*')" = '{"providerInstances":' ] || fail "the broken settings.json wasn't put aside"
docker logs "$name" 2>&1 | grep -q "can't be read: it is now" || fail "no line in the log about it"
run sh -c 'rm ~/.t3/userdata/settings.json.unreadable-* && { echo "// mine"; cat ~/.t3/userdata/settings.json; } >/tmp/s && cp /tmp/s ~/.t3/userdata/settings.json'
docker restart "$name" >/dev/null
within 120 "the second server doesn't answer" second
run sh -c '! ls ~/.t3/userdata/settings.json.unreadable-* >/dev/null 2>&1' || fail "a readable settings.json was put aside"
ok "an unreadable settings.json is put aside, a readable one isn't"

start -e KAW_SECOND_UI_MAX_MB=1
within 60 "the memory guard doesn't act" sh -c "docker logs $name 2>&1 | grep 'starts again'"
paseo >/dev/null || fail "Paseo ended with the guard"
ok "a second server over its memory starts again, Paseo untouched"

# A machine so busy that omp and OpenCode start too slowly for the server's check of them
# (slow-start.sh, as root to put its wrappers in place).
cleanup
docker create --name "$name" --user 0 -e PASEO_SERVER_ID=srv_test -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 \
  -e LITELLM_API_KEY=placeholder -e "KAW_ACCOUNTS=$(cat "$here/accounts.sample.json")" \
  --entrypoint /usr/bin/tini "$image" -- sh /tmp/slow-start.sh >/dev/null
docker cp "$here/slow-start.sh" "$name:/tmp/slow-start.sh"
docker start "$name" >/dev/null
docker cp "$(cd /tmp && { pwd -W 2>/dev/null || pwd; })/shown.js" "$name:/tmp/shown.js"
# The image's user, whose home it reads.
run() { docker exec -u paseo -e HOME=/home/paseo "$name" "$@"; }
within 120 "the second server doesn't answer" second
within 30 "a slow omp: its account's models aren't offered" shown kaw-omp-a000000000002 kaw-a000000000002/deepseek-v4
ok "a slow omp's models are offered before it has answered"
within 240 "a slow OpenCode stays without its models" shown kaw-opencode kaw-a000000000002/deepseek-v4
ok "a slow OpenCode gets its models once it answers, not minutes later"

bash "$here/../../image/projects-test.sh" "$image"
bash "$here/same-projects-test.sh" "$image"
