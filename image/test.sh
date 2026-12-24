#!/usr/bin/env bash
# Checks a built image the way a pod runs it: empty volumes, uid 1000, no capabilities.
# Usage: image/test.sh [image]    (without an argument it builds kaw-image-test:dev)
# Codex's sandbox itself isn't tried: Docker's seccomp profile forbids it, gVisor is the target.
set -euo pipefail
export MSYS_NO_PATHCONV=1

here=$(cd "$(dirname "$0")" && { pwd -W 2>/dev/null || pwd; })
image=${1:-}
if [ -z "$image" ]; then
  image=kaw-image-test:dev
  (cd "$here" && docker build -t "$image" .)
fi

name=kaw-image-test
home_vol=kaw-image-test-home
work_vol=kaw-image-test-workspace

cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$home_vol" "$work_vol" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup

fail() {
  echo "FAIL: $*" >&2
  docker logs --tail 30 "$name" 2>&1 | cut -c1-300 >&2 || true
  exit 1
}
ok() { echo "ok: $*"; }
run() { docker exec "$name" "$@"; }

# start [docker run options]
start() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  # volume-nocopy: a PVC starts empty, without the image's files.
  # The placeholder key is for omp, which exits at startup without any model credential.
  docker run -d --name "$name" --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
    -e DEEPSEEK_API_KEY=placeholder \
    --mount "type=volume,src=$home_vol,dst=/home/paseo,volume-nocopy" \
    --mount "type=volume,src=$work_vol,dst=/workspace,volume-nocopy" \
    "$@" "$image" >/dev/null
  for _ in $(seq 60); do
    run curl -fsS http://127.0.0.1:6767/api/health >/dev/null 2>&1 && return
    sleep 2
  done
  fail "/api/health doesn't answer"
}

foreign=$(docker run --rm --name "$name" --user 0 --entrypoint find "$image" /home/paseo ! -user paseo)
[ -z "$foreign" ] || fail "the image's /home/paseo holds files of another user: $foreign"
ok "image home is clean"

# What the kubelet's fsGroup does for a new volume.
for vol in "$home_vol" "$work_vol"; do
  docker run --rm --name "$name" --user 0 --entrypoint chown \
    --mount "type=volume,src=$vol,dst=/v,volume-nocopy" "$image" 1000:1000 /v
done

start
ok "/api/health answers"

version() { sed -n "s/^ARG $1=//p" "$here/Dockerfile"; }
check_version() {
  local out
  out=$(run "$1" --version) || fail "$1 --version"
  grep -qE "(^|[^0-9.])${2//./\\.}([^0-9.]|$)" <<<"$out" || fail "$1 is '$out', expected $2"
  ok "$1 $2"
}
check_version claude "$(version CLAUDE_CODE_VERSION)"
check_version codex "$(version CODEX_VERSION)"
check_version opencode "$(version OPENCODE_VERSION)"
check_version omp "$(version OMP_VERSION)"
check_version gh "$(version GH_VERSION)"

helper=$(run git config --get credential.https://github.com.helper) || fail "git has no credential helper"
[ "$helper" = '!/usr/local/bin/gh auth git-credential' ] || fail "credential helper is '$helper'"
ok "git asks gh for github.com"
# Not signed in, git fails at once rather than asking.
out=$(run sh -c 'GIT_TERMINAL_PROMPT=0 timeout 30 git ls-remote https://github.com/lhns/no-such-repository-kaw 2>&1') &&
  fail "a repository that doesn't exist was read"
grep -q 'terminal prompts disabled' <<<"$out" || fail "git didn't give up on the sign-in: $out"
ok "git without a login fails without asking"

writable=$(run sh -c 'find /opt/harness /etc/codex /etc/kaw /usr/local/bin ! -type l -writable') ||
  fail "can't search the harness paths"
[ -z "$writable" ] || fail "writable by uid 1000: $writable"
run sh -c '! touch /opt/harness/bin/omp 2>/dev/null' || fail "omp binary can be touched"
ok "harness and system config aren't writable"

# /api/health answers before the daemon takes CLI requests (it first loads its plugins),
# and providers show "loading" for a while after that.
list_providers() {
  for _ in $(seq 90); do
    if providers=$(run paseo provider ls 2>&1) &&
      ! grep -E '^(claude|codex|opencode|omp) ' <<<"$providers" | grep -q loading; then
      return
    fi
    sleep 2
  done
}
list_providers
# A cold first start (empty home) can exceed Paseo's fixed 30 s limit, and the error stays
# until the provider is probed again, which the app's refresh and `diagnostic` do.
for p in claude codex opencode omp; do
  if grep -qE "^$p .* error " <<<"$providers"; then
    echo "note: $p failed its first probe, probing again"
    run paseo provider diagnostic "$p" >/dev/null
    list_providers
  fi
done
echo "$providers"
for p in claude codex opencode omp; do
  grep -qE "^$p .* available +Enabled " <<<"$providers" || fail "provider $p isn't available"
done
ok "providers claude, codex, opencode, omp available"
for p in copilot pi antigravity mistral-vibe muse; do
  ! grep -qE "^$p .* +Enabled " <<<"$providers" || fail "provider $p is offered, and the image doesn't have it"
done
ok "no providers the image doesn't have"

# The daemon's own view, not the environment variable. The CLI gives the daemon 1.5 s to
# answer and leaves the details out if it doesn't, so ask until they are there.
relay=
for _ in $(seq 30); do
  relay=$(run paseo daemon status --json | grep -A1 '"relay": {') && break
  sleep 2
done
grep -q '"enabled": false' <<<"$relay" || fail "relay isn't reported as off: $relay"
ok "relay off"

# The sign-in commands the plugin runs, in a terminal as wide as there. Nobody can sign in here:
# they must print their link and wait. The piped sleep keeps the terminal's input open.
# What the plugin then reads from it (plugin/client/signin) is checked with the plugin's own code.
docker cp "$here/../plugin/client/signin/signin.ts" "$name:/tmp/signin.ts"
reads() { # ACCOUNT
  docker exec -i "$name" sh -c 'cat >/tmp/read.mjs && node /tmp/read.mjs "$1"' sh "$1" <<'JS'
import { readFileSync } from "node:fs";
import { accounts, readSignIn } from "./signin.ts";
const account = accounts.find((a) => a.id === process.argv[2]);
const text = readFileSync("/tmp/login", "utf8").replace(/\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b\[[0-9;?]*[A-Za-z]|\x1b\\/g, "");
const got = readSignIn(text.split("\n").map((line) => line.replace(/\r/g, "").trimEnd()), account);
console.log(got);
process.exit(got.link && (account.id === "claude" || got.code) ? 0 : 1);
JS
}
waits_with_link() { # COMMAND ACCOUNT
  docker exec -d "$name" sh -c "rm -f /tmp/login /tmp/login-ended; sleep 120 | script -qfec 'stty cols 1000 rows 50; timeout --foreground 100 $1' /tmp/login >/dev/null; touch /tmp/login-ended"
  local link=
  for _ in $(seq 60); do
    link=$(run sh -c "grep -ao 'https://[[:alnum:]./?&=_%+:~#-]*' /tmp/login | head -1" 2>/dev/null) && [ -n "$link" ] && break
    sleep 1
  done
  sleep 10
  run cat -v /tmp/login || true
  [ -n "$link" ] || fail "$1 printed no link"
  run test ! -e /tmp/login-ended || fail "$1 didn't wait"
  reads "$2" || fail "the plugin can't read what $1 prints"
  run sh -c "pkill -f '$1' || true" 2>/dev/null || true
  ok "$1 prints $link and waits"
}
# What follows a sign-in, with a stand-in for a gh that is signed in.
run mkdir /tmp/gh
fake_gh() { # WHAT-API-DOES
  run sh -c 'printf "#!/bin/sh\n[ \"\$1\" != api ] || { %s; }\n" "$1" >/tmp/gh/gh && chmod 755 /tmp/gh/gh' sh "$1"
}
login() { run sh -c 'PATH=/tmp/gh:$PATH kaw-github-login'; }
run git config --global user.name Mine
fake_gh 'printf "7\\noctocat\\nThe Octocat\\n"'
login || fail "kaw-github-login with a login"
[ "$(run git config --global user.name)" = Mine ] || fail "a set user.name was changed"
[ "$(run git config --global user.email)" = 7+octocat@users.noreply.github.com ] || fail "user.email isn't the noreply address"
run git config --global --unset user.name
run git config --global --unset user.email
fake_gh 'printf "7\\noctocat\\n"'
login || fail "kaw-github-login for an account without a name"
[ "$(run git config --global user.name)" = octocat ] || fail "no login as the name"
run git config --global --unset user.name
run git config --global --unset user.email
for broken in 'exit 1' 'echo 7'; do
  fake_gh "$broken"
  login || fail "an account that can't be read fails the sign-in"
  ! run git config --global user.name && ! run git config --global user.email || fail "an identity out of nowhere"
done
ok "kaw-github-login sets git's identity where unset"
waits_with_link "claude auth login" claude
waits_with_link "codex login --device-auth" codex
waits_with_link "kaw-github-login" github
! run grep -q 'Press Enter' /tmp/login || fail "kaw-github-login asks a question"
ok "kaw-github-login asks nothing"
# Started again, so that nothing of them is left.
start

# The request Paseo sends to `codex app-server` to learn the configured defaults.
codex_sandbox() { # [docker exec options]
  docker exec -i "$@" "$name" node - <<'JS'
const child = require("child_process").spawn("codex", ["app-server"], { stdio: ["pipe", "pipe", "inherit"] });
const send = (msg) => child.stdin.write(JSON.stringify(msg) + "\n");
const timer = setTimeout(() => { child.kill(); process.exit(1); }, 30000);
require("readline").createInterface({ input: child.stdout }).on("line", (line) => {
  const msg = JSON.parse(line);
  if (msg.id === 1) {
    send({ method: "initialized" });
    send({ id: 2, method: "config/read", params: {} });
  }
  if (msg.id === 2) {
    console.log(msg.result.config.sandbox_mode);
    clearTimeout(timer);
    child.kill();
  }
});
send({ id: 1, method: "initialize", params: { clientInfo: { name: "test", version: "0" } } });
JS
}
mode=$(codex_sandbox) || fail "codex app-server config/read"
[ "$mode" = workspace-write ] || fail "codex sandbox_mode is '$mode'"
ok "codex reports workspace-write"
run sh -c 'mkdir /tmp/codex && echo "sandbox_mode = \"read-only\"" > /tmp/codex/config.toml'
mode=$(codex_sandbox -e CODEX_HOME=/tmp/codex) || fail "codex app-server config/read with a user config"
[ "$mode" = read-only ] || fail "a user's config.toml doesn't override the default ('$mode')"
ok "a user's config.toml overrides it"

[ "$(run omp config get startup.checkUpdate)" = false ] || fail "omp update check is on"
ok "omp update check off"

# Without the switch, the dictation model download starts about 30 s after start.
uptime=$(run sh -c 'echo $(( $(date +%s) - $(stat -c %Y /home/paseo/.paseo/server-id) ))')
[ "$uptime" -ge 60 ] || sleep $((60 - uptime))
run test ! -e /home/paseo/.paseo/models || fail "speech models directory exists"
logs=$(docker logs "$name" 2>&1)
! grep -q "model download" <<<"$logs" || fail "a model download started"
ok "no speech model download"

config=/home/paseo/.paseo/config.json
[ "$(run stat -c '%u %a' "$config")" = "1000 600" ] || fail "seeded config has the wrong owner or mode"
# A valid change by the user, which the next start must keep.
run sed -i 's/"enabled": true/"enabled": false/' "$config"
before=$(run cat "$config")
grep -q '"omp"' <<<"$before" && ! grep -q '"enabled": true' <<<"$before" || fail "couldn't edit the config"
start
[ "$(run cat "$config")" = "$before" ] || fail "the second start changed an existing config.json"
ok "second start keeps the existing config.json"

# A volume from before the terminal profiles were switched off, and one with the user's own.
setting() { run node -p "JSON.stringify(require('$config').daemon.terminalProfiles)"; }
edit() { run node -e "const fs=require('fs'),c=require('$config');$1;fs.writeFileSync('$config',JSON.stringify(c))"; }
[ "$(setting)" = '[]' ] || fail "new config has terminal profiles: $(setting)"
edit 'delete c.daemon.terminalProfiles'
start
[ "$(setting)" = '[]' ] || fail "an older config didn't get the setting: $(setting)"
[ "$(run stat -c '%u %a' "$config")" = "1000 600" ] || fail "changed config has the wrong owner or mode"
own='[{"id":"mine","name":"Mine","command":"sh"}]'
edit "c.daemon.terminalProfiles=$own"
start
[ "$(setting)" = "$own" ] || fail "the user's terminal profiles changed: $(setting)"
ok "terminal profiles: off unless the user has their own"

# The same for the providers the image doesn't have.
switches() { run node -p "const p=require('$config').agents.providers;[p.pi?.enabled,p.muse?.enabled].join()"; }
edit 'delete c.agents.providers.pi;c.agents.providers.muse={enabled:true}'
start
[ "$(switches)" = false,true ] || fail "providers in an older config: $(switches)"
ok "absent providers: off unless the user switched them"

# The LiteLLM provider from the variables the controller sets.
ours='/home/paseo/.kaw/opencode.json /home/paseo/.omp/agent/extensions/kaw-litellm.js'
has() { run sh -c "test -e $1"; }
for file in $ours; do ! has "$file" || fail "$file without LiteLLM"; done
run sh -c 'mkdir -p /home/paseo/.config/opencode && echo "{\"autoupdate\":false}" > /home/paseo/.config/opencode/opencode.json'
llm=(-e LITELLM_BASE_URL=http://litellm.invalid:4000/v1 -e LITELLM_API_KEY=placeholder-litellm)
start "${llm[@]}" -e 'KAW_LLM_MODELS=[{"name":"vendor/first","maxOutputTokens":1000}]'
for file in $ours; do has "$file" || fail "no $file"; done
models=$(run opencode models) || fail "opencode models"
grep -q '^litellm/vendor/first' <<<"$models" || fail "OpenCode doesn't list the model: $models"
models=$(run omp models litellm 2>&1) || fail "omp models: $models"
grep -q 'vendor/first' <<<"$models" || fail "omp doesn't list the model: $models"
ok "OpenCode and omp have the provider LiteLLM"
start "${llm[@]}" -e 'KAW_LLM_MODELS=[{"name":"vendor/second","maxOutputTokens":1000}]'
models=$(run opencode models) || fail "opencode models"
grep -q '^litellm/vendor/second' <<<"$models" && ! grep -q 'vendor/first' <<<"$models" || fail "not refreshed: $models"
[ "$(run cat /home/paseo/.config/opencode/opencode.json)" = '{"autoupdate":false}' ] || fail "the user's OpenCode config changed"
ok "a later start takes the new models and leaves the user's config"
start
for file in $ours; do ! has "$file" || fail "$file stayed"; done
ok "removed without LiteLLM"

# Docker's default: start as root on a new volume, and Paseo drops to its user.
cleanup
docker run -d --name "$name" --mount "type=volume,src=$home_vol,dst=/home/paseo,volume-nocopy" \
  "$image" >/dev/null
for _ in $(seq 60); do
  run curl -fsS http://127.0.0.1:6767/api/health >/dev/null 2>&1 && break
  sleep 2
done
[ "$(run stat -c '%u %a' "$config")" = "1000 600" ] || fail "root start: config isn't paseo's"
ok "root start on an empty volume"

echo PASS
