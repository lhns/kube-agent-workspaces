#!/usr/bin/env bash
# Checks a built image the way a pod runs it: empty volumes, uid 1000, no capabilities.
# Usage: image/test.sh [image]    (without an argument it builds kaw-image-test:dev)
# KAW_TEST_NAME names the container and volumes, KAW_TEST_MEMORY limits the container.
# Codex's sandbox itself isn't tried: Docker's seccomp profile forbids it, gVisor is the target.
set -euo pipefail
export MSYS_NO_PATHCONV=1

here=$(cd "$(dirname "$0")" && { pwd -W 2>/dev/null || pwd; })
image=${1:-}
if [ -z "$image" ]; then
  image=kaw-image-test:dev
  (cd "$here" && docker build -t "$image" .)
fi

name=${KAW_TEST_NAME:-kaw-image-test}
home_vol=$name-home
work_vol=$name-workspace

# A stand-in model outside the sandbox, for the test that kills the sandbox.
model=$name-model
net=$name-net

cleanup() {
  docker rm -f "$name" "$model" >/dev/null 2>&1 || true
  docker network rm "$net" >/dev/null 2>&1 || true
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
    -e DEEPSEEK_API_KEY=placeholder --memory "${KAW_TEST_MEMORY:-6g}" \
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

check_version mise "$(version MISE_VERSION)"
for tool in "python3 -m venv /tmp/venv" "/tmp/venv/bin/pip --version" "gcc --version" "make --version" "jq --version" "unzip -v"; do
  run sh -c "$tool >/dev/null" || fail "no $tool"
done
ok "python with venv and pip, a C compiler, jq, unzip"
# Where mise and pip --user put things, also in a login shell, which sets PATH anew.
for shell in "sh -c" "bash -lc"; do
  path=$(run $shell 'echo $PATH') || fail "$shell"
  [[ $path == /opt/harness/path:/home/paseo/.local/bin:/home/paseo/.local/share/mise/shims:* ]] || fail "$shell has PATH $path"
done
ok "user-installed tools are on the PATH"
# Theirs don't replace the harnesses, and their Node doesn't run the server.
run sh -c 'mkdir -p ~/.local/bin && for n in claude codex opencode omp paseo gh mise node; do printf "#!/bin/sh\nexit 9\n" > ~/.local/bin/$n; chmod 755 ~/.local/bin/$n; done'
for n in claude codex opencode omp paseo gh mise; do
  run "$n" --version >/dev/null || fail "a user's $n replaces the image's"
done
start
run sh -c 'rm -r ~/.local/bin'
ok "the user's own tools don't replace the harnesses or the server's Node"
# A commit works out of the box, and the user's identity replaces the placeholder.
[ "$(run git config user.email)" = agent@sandbox.invalid ] || fail "no default git identity"
run sh -c 'git init -q /tmp/repo && git -C /tmp/repo commit -q --allow-empty -m x' || fail "can't commit"
ok "git commits with a placeholder author"

helper=$(run git config --get credential.https://github.com.helper) || fail "git has no credential helper"
[ "$helper" = '!/usr/local/bin/gh auth git-credential' ] || fail "credential helper is '$helper'"
ok "git asks gh for github.com"

# The login git gets for other servers: stand-ins, and only where the platform has Git accounts.
fill() { docker exec -i "$@" "$name" sh -c 'printf "protocol=https\nhost=git.example.org\n\n" | GIT_TERMINAL_PROMPT=0 git credential fill 2>&1'; }
got=$(fill -e KAW_GIT_ACCOUNTS=1) || fail "no login for another server: $got"
grep -q '^username=placeholder_user$' <<<"$got" && grep -q '^password=placeholder_git$' <<<"$got" || fail "not the stand-ins: $got"
! fill >/dev/null || fail "stand-ins without the platform's accounts"
got=$(docker exec -i -e KAW_GIT_ACCOUNTS=1 -e GH_TOKEN=placeholder_git "$name" sh -c 'printf "protocol=https\nhost=github.com\n\n" | git credential fill') || fail "no login for github.com"
grep -q '^password=placeholder_git$' <<<"$got" && ! grep -q placeholder_user <<<"$got" || fail "github.com doesn't get gh's: $got"
# A user's own login goes before the stand-ins with an empty helper line, as gh writes it.
run sh -c 'git config --global --add credential.https://git.example.org.helper "" && git config --global --add credential.https://git.example.org.helper "!f() { echo username=me; echo password=mine; }; f"'
got=$(fill -e KAW_GIT_ACCOUNTS=1) || fail "the user's own helper failed"
grep -q '^password=mine$' <<<"$got" || fail "the user's own login doesn't win: $got"
run git config --global --remove-section credential.https://git.example.org
ok "git gets stand-ins for other servers, and the user's own login wins"

# Names for commits of the chosen accounts come from a folder the platform mounts.
[ "$(run git config --get include.path)" = /etc/kaw/git/config ] || fail "no include for the accounts' names"
ok "git includes the accounts' names, if there"
for from in git@github.com:o/r ssh://git@github.com/o/r; do
  got=$(run git ls-remote --get-url "$from") || fail "git ls-remote --get-url"
  [ "$got" = https://github.com/o/r ] || fail "$from goes to $got"
done
ok "git uses https for GitHub's SSH addresses, as submodules name them"
# Not signed in, git fails at once rather than asking.
out=$(run sh -c 'GIT_TERMINAL_PROMPT=0 timeout 30 git ls-remote https://github.com/lhns/no-such-repository-kaw 2>&1') &&
  fail "a repository that doesn't exist was read"
grep -q 'terminal prompts disabled' <<<"$out" || fail "git didn't give up on the sign-in: $out"
ok "git without a login fails without asking"

writable=$(run sh -c 'find /etc/claude-code /etc/opencode /opt/harness /etc/codex /etc/kaw /usr/local/bin ! -type l -writable') ||
  fail "can't search the harness paths"
[ -z "$writable" ] || fail "writable by uid 1000: $writable"
run sh -c '! touch /opt/harness/bin/omp 2>/dev/null' || fail "omp binary can be touched"
ok "harness and system config aren't writable"

# /api/health answers before the daemon takes CLI requests (it first loads its plugins),
# and providers show "loading" for a while after that.
list_providers() {
  for _ in $(seq 90); do
    if providers=$(run paseo provider ls 2>&1) &&
      ! grep -qE '^(claude|codex|opencode|omp) .*loading' <<<"$providers"; then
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
waits_with_link "claude auth login" claude
waits_with_link "codex login --device-auth" codex
# Started again, so that nothing of them is left.
start

# A login made inside the sandbox before Git accounts is removed at the next start, with the
# name and address that came with it. GitHub can't be reached here, so it only leaves the disk.
run sh -c 'mkdir -p ~/.config/gh && printf "github.com:\n    users:\n        octocat:\n            oauth_token: gho_madeUp\n        second:\n            oauth_token: gho_madeUp2\n    git_protocol: https\n    oauth_token: gho_madeUp\n    user: octocat\nghe.example.org:\n    users:\n        other:\n            oauth_token: gho_kept\n    oauth_token: gho_kept\n    user: other\n" > ~/.config/gh/hosts.yml'
run git config --global user.name "The Octocat"
run git config --global user.email 7+octocat@users.noreply.github.com
start -e GH_TOKEN=placeholder_git -e HTTPS_PROXY=http://127.0.0.1:9
for _ in $(seq 60); do
  run sh -c '! grep -q gho_madeUp ~/.config/gh/hosts.yml' 2>/dev/null && break
  sleep 2
done
run sh -c '! grep -q gho_madeUp ~/.config/gh/hosts.yml' || fail "the old login stayed"
run grep -q gho_kept /home/paseo/.config/gh/hosts.yml || fail "a login to another host went too"
! run git config --global user.name && ! run git config --global user.email || fail "the old login's name stayed"
ok "an old login to github.com is removed, without GitHub too"
# The user's own name stays, and without the platform's stand-in nothing is touched.
run sh -c 'printf "github.com:\n    users:\n        octocat:\n            oauth_token: gho_madeUp\n    oauth_token: gho_madeUp\n    user: octocat\n" > ~/.config/gh/hosts.yml'
run git config --global user.name Mine
run git config --global user.email mine@example.org
start
sleep 5
run grep -q gho_madeUp /home/paseo/.config/gh/hosts.yml || fail "a login was removed without the stand-in"
start -e GH_TOKEN=placeholder_git -e HTTPS_PROXY=http://127.0.0.1:9
for _ in $(seq 60); do
  run sh -c '! grep -q gho_madeUp ~/.config/gh/hosts.yml 2>/dev/null' && break
  sleep 2
done
[ "$(run git config --global user.name)" = Mine ] && [ "$(run git config --global user.email)" = mine@example.org ] ||
  fail "the user's own name was removed"
run sh -c 'rm -rf ~/.config/gh ~/.gitconfig'
start
ok "the user's own name stays"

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
    const { sandbox_mode: mode, sandbox_workspace_write: write } = msg.result.config;
    console.log(mode, write?.network_access === true ? "network" : "no-network");
    clearTimeout(timer);
    child.kill();
  }
});
send({ id: 1, method: "initialize", params: { clientInfo: { name: "test", version: "0" } } });
JS
}
mode=$(codex_sandbox) || fail "codex app-server config/read"
[ "$mode" = "workspace-write network" ] || fail "codex sandbox is '$mode'"
ok "codex reports workspace-write with network"
run sh -c 'mkdir /tmp/codex && echo "sandbox_mode = \"read-only\"" > /tmp/codex/config.toml'
mode=$(codex_sandbox -e CODEX_HOME=/tmp/codex) || fail "codex app-server config/read with a user config"
[ "$mode" = "read-only network" ] || fail "a user's config.toml doesn't override the default ('$mode')"
run sh -c 'printf "[sandbox_workspace_write]\nexclude_slash_tmp = true\n" > /tmp/codex/config.toml'
mode=$(codex_sandbox -e CODEX_HOME=/tmp/codex) || fail "codex app-server config/read with a user table"
[ "$mode" = "workspace-write network" ] || fail "a user's other sandbox setting drops the network ('$mode')"
run sh -c 'printf "[sandbox_workspace_write]\nnetwork_access = false\n" > /tmp/codex/config.toml'
mode=$(codex_sandbox -e CODEX_HOME=/tmp/codex) || fail "codex app-server config/read with the network off"
[ "$mode" = "workspace-write no-network" ] || fail "a user can't switch the network off ('$mode')"
ok "a user's config.toml overrides it"

# Each harness sends the notes about the sandbox to its model, here a stand-in that records
# what it gets and refuses it.
start -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 -e LITELLM_API_KEY=placeholder \
  -e 'KAW_LLM_MODELS=[{"name":"m","maxOutputTokens":1000}]'
docker exec -i "$name" sh -c 'cat > /tmp/model.js' <<'JS'
const fs = require("fs");
require("http").createServer((req, res) => {
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    fs.appendFileSync("/tmp/requests", body + "\n");
    res.writeHead(400, { "content-type": "application/json" });
    res.end('{"type":"error","error":{"type":"invalid_request_error","message":"stand-in"}}');
  });
}).listen(8999);
JS
docker exec -d "$name" node /tmp/model.js
run sh -c 'git init -q /tmp/asked'
# told HARNESS COMMAND...
told() {
  local harness=$1
  shift
  run rm -f /tmp/requests
  docker exec -w /tmp/asked "$name" timeout 90 "$@" </dev/null >/dev/null 2>&1 || true
  run grep -q 'there is no sudo' /tmp/requests || fail "$harness doesn't get the notes about the sandbox"
  ok "$harness gets the notes about the sandbox"
}
told claude env ANTHROPIC_BASE_URL=http://127.0.0.1:8999 ANTHROPIC_API_KEY=placeholder claude -p hi
told codex codex exec --skip-git-repo-check -c model_provider=stand-in -c model_providers.stand-in.name=x \
  -c model_providers.stand-in.base_url=http://127.0.0.1:8999/v1 -c model_providers.stand-in.request_max_retries=0 hi
told opencode opencode run -m litellm/m hi
run sh -c 'echo "{\"instructions\":[\"/tmp/asked/own.md\"]}" > /home/paseo/.config/opencode/opencode.json && echo own-instructions > /tmp/asked/own.md'
told "opencode with the user's own instructions" opencode run -m litellm/m hi
run grep -q own-instructions /tmp/requests || fail "opencode lost the user's instructions"
run rm /home/paseo/.config/opencode/opencode.json
told omp omp -p --model litellm/m hi

# A command a harness runs has the platform's stand-ins: those of Git accounts (ADR 0035) and of a
# grant, which are named like secrets. A stand-in model asks each for one command (env-model.js).
start -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 -e LITELLM_API_KEY=placeholder -e 'KAW_LLM_MODELS=[{"name":"m","maxOutputTokens":1000}]' \
  -e GH_TOKEN=placeholder_git -e KAW_GIT_ACCOUNTS=1 -e DUMMY_TOKEN=placeholder-dummy
docker cp "$here/env-model.js" "$name:/tmp/env-model.js"
docker exec -d "$name" node /tmp/env-model.js
run sh -c 'git init -q /tmp/asked'
calls=0
# has HARNESS COMMAND...
has() {
  local harness=$1 var names
  shift
  calls=$((calls + 1))
  docker exec -w /tmp/asked "$name" timeout 90 "$@" </dev/null >/dev/null 2>&1 || true
  names=$(run cat "/tmp/env-names-$calls") || fail "$harness ran no command"
  for var in GH_TOKEN KAW_GIT_ACCOUNTS DUMMY_TOKEN LITELLM_API_KEY; do
    grep -qx "$var" <<<"$names" || fail "a command of $harness doesn't get $var"
  done
  ok "a command of $harness gets the stand-ins"
}
has claude env ANTHROPIC_BASE_URL=http://127.0.0.1:8999 ANTHROPIC_API_KEY=placeholder claude -p hi --allowedTools Bash
has codex codex exec --skip-git-repo-check -c 'sandbox_mode="danger-full-access"' -c model_provider=stand-in -c model_providers.stand-in.name=x \
  -c model_providers.stand-in.base_url=http://127.0.0.1:8999/v1 -c model_providers.stand-in.request_max_retries=0 hi
has opencode opencode run -m litellm/m hi
has omp omp -p --model litellm/m hi
start

[ "$(run omp config get startup.checkUpdate)" = false ] || fail "omp update check is on"
ok "omp update check off"

# Without the switch, the dictation model download starts about 30 s after start.
uptime=$(run ps -o etimes= -p 1 | tr -d ' ')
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

# A config.json Paseo can't read would end the container at every start: it is put aside.
aside() { run sh -c 'cat ~/.paseo/config.json.unreadable-* 2>/dev/null'; }
for broken in '{"agents":' '{"noSuchSetting":true}'; do
  run sh -c "rm -f ~/.paseo/config.json.unreadable-* && printf %s '$broken' >$config"
  start
  [ "$(aside)" = "$broken" ] || fail "a config.json of $broken wasn't put aside: $(aside)"
  run grep -q '"omp"' "$config" || fail "no new config.json after $broken"
  [ "$(docker logs "$name" 2>&1 | grep -c "can't read config.json")" = 1 ] || fail "no line in the log about $broken"
done
# One with a byte order mark Paseo reads, so it stays.
run sh -c "rm ~/.paseo/config.json.unreadable-* && printf '\\357\\273\\277%s' '$before' >$config"
start
[ -z "$(aside)" ] && run sh -c "head -c 3 $config | od -An -tx1 | grep -q 'ef bb bf'" || fail "a readable config.json was touched"
run sh -c "printf '%s\\n' '$before' >$config"
start
ok "an unreadable config.json is put aside, a readable one stays"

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

# Interrupted agents continue: on in a new volume, added to an older one, a user's choice kept.
resume() { run node -p "const a=require('$config').agents;[a.resumeOnStartup,a.resumePrompt?.slice(0,22)].join()"; }
[ "$(resume)" = 'true,The sandbox restarted ' ] || fail "new config doesn't resume: $(resume)"
edit 'delete c.agents.resumeOnStartup;delete c.agents.resumePrompt'
start
[ "$(resume)" = 'true,The sandbox restarted ' ] || fail "an older config didn't get the setting: $(resume)"
edit 'c.agents.resumeOnStartup=false'
start
[ "$(resume)" = 'false,The sandbox restarted ' ] || fail "the user's choice changed: $(resume)"
edit 'c.agents.resumeOnStartup=true'
ok "interrupted agents resume unless the user says no"

# Not for ever: the third crash within an hour leaves the agent stopped. A crash leaves it
# recorded as running without Paseo's flag; an orderly stop sets the flag.
record=/home/paseo/.paseo/agents/kaw-test/a.json
crash() { run sh -c "mkdir -p $(dirname $record) && echo '{\"lastStatus\":\"running\"${1:-}}' > $record && node /etc/kaw/paseo-setup.js"; }
status() { run node -p "require('$record').lastStatus"; }
for _ in 1 2; do
  crash ',"resumeOnStartup":true'
  [ "$(status)" = running ] || fail "a stopped agent is not resumed"
done
for _ in 1 2; do
  crash
  [ "$(status)" = running ] || fail "an agent is not resumed after a crash"
done
crash
[ "$(status)" = closed ] || fail "an agent that keeps crashing the sandbox is resumed"
run rm -r /home/paseo/.paseo/agents/kaw-test /home/paseo/.paseo/kaw-crashes.json
ok "three crashes within an hour end the resuming"

# The same with Paseo's own records: an agent at work, whose sandbox is killed, is resumed
# twice and then left alone. The stand-in takes each request and never finishes its answer.
docker network create "$net" >/dev/null
docker run -d --name "$model" --network "$net" --entrypoint node "$image" -e '
require("http").createServer((req, res) => {
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    console.log(body.includes("The sandbox restarted while") ? "resumed" : "asked");
    res.writeHead(200, { "content-type": "text/event-stream" });
    res.write(": working\n\n");
  });
}).listen(8999);' >/dev/null
llm=(--network "$net" -e "LITELLM_BASE_URL=http://$model:8999/v1" -e LITELLM_API_KEY=placeholder
  -e 'KAW_LLM_MODELS=[{"name":"m","maxOutputTokens":1000}]')
requests() { docker logs "$model" 2>&1 | grep -cE "^($1)$" || true; }
agent_status() { run sh -c 'cat /home/paseo/.paseo/agents/*/*.json | grep -o "\"lastStatus\": *\"[a-z]*\"" | grep -o "[a-z]*\"$" | tr -d "\""'; }
# at_work KIND COUNT: the model has that many such requests, and the agent is recorded so.
at_work() {
  for _ in $(seq 60); do
    [ "$(requests "$1")" -lt "$2" ] || [ "$(agent_status)" != running ] || return 0
    sleep 1
  done
  fail "no agent at work ($1 $(requests "$1") of $2, status $(agent_status))"
}
start "${llm[@]}"
list_providers
docker exec -w /workspace "$name" paseo run --no-wait --provider opencode/litellm/m "work" >/dev/null || fail "paseo run"
at_work "asked|resumed" 1
for crash in 1 2; do
  before=$(requests resumed)
  docker kill "$name" >/dev/null # SIGKILL, as for lack of memory
  start "${llm[@]}"
  at_work resumed $((before + 1))
  ok "resumed after crash $crash"
done
docker kill "$name" >/dev/null
before=$(requests "asked|resumed")
start "${llm[@]}"
sleep 20
[ "$(requests "asked|resumed")" = "$before" ] || fail "resumed after the third crash within an hour"
[ "$(agent_status)" = closed ] || fail "after the third crash the agent is $(agent_status)"
logs=$(docker logs "$name" 2>&1) # not piped: grep -q would end docker logs early
grep -q 'kaw: 3 crashes within an hour' <<<"$logs" || fail "the third crash isn't reported"
ok "a killed agent is resumed twice, not a third time"
docker rm -f "$model" "$name" >/dev/null
docker network rm "$net" >/dev/null
docker run --rm --user 1000:1000 --entrypoint sh --mount "type=volume,src=$home_vol,dst=/home/paseo" "$image" \
  -c 'rm -r /home/paseo/.paseo/agents /home/paseo/.paseo/kaw-crashes.json'
start

# Behind the sandbox's proxy, the package managers that need more get it from the entrypoint.
# NO_PROXY as the controller writes it (internal/render/sandbox.go).
start -e HTTPS_PROXY=http://proxy.invalid:8080 -e HTTP_PROXY=http://proxy.invalid:8080 \
  -e 'NO_PROXY=localhost,127.0.0.1,0.0.0.0,::1,[::1],api.anthropic.com' \
  -e SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
daemon_env=$(run sh -c 'tr "\0" "\n" < /proc/$(pgrep -of "Paseo Daemon")/environ')
for want in PIP_CERT=/etc/ssl/certs/ca-certificates.crt CARGO_HTTP_CAINFO= REQUESTS_CA_BUNDLE= \
  YARN_HTTPS_PROXY=http://proxy.invalid:8080 NODE_USE_ENV_PROXY=1 -Dhttps.proxyHost=proxy.invalid \
  '-Dhttp.nonProxyHosts=localhost|127.0.0.1|0.0.0.0|::1|[::1]|api.anthropic.com' -Djavax.net.ssl.trustStore=; do
  grep -qF -- "$want" <<<"$daemon_env" || fail "the daemon lacks $want"
done
run openssl version >/dev/null && run test -s /tmp/kaw-truststore.jks || fail "no truststore for Java"
ok "proxy and CA for pip, cargo, yarn, corepack and Java"
# What listens in the sandbox is reached directly, also through Node's own proxy support.
docker exec -d "$name" node -e 'for (const host of ["::1", "0.0.0.0"]) require("http").createServer((q, r) => r.end("direct")).listen(8999, host)'
sleep 2
for url in 'http://[::1]:8999/' 'http://0.0.0.0:8999/'; do
  [ "$(run curl -s -m 5 "$url")" = direct ] || fail "curl reaches $url through the proxy"
  [ "$(run env NODE_USE_ENV_PROXY=1 timeout 10 node -e "fetch('$url').then(r=>r.text()).then(console.log)" 2>/dev/null)" = direct ] ||
    fail "Node's fetch reaches $url through the proxy"
  [ "$(run env NODE_USE_ENV_PROXY=1 timeout 10 node -e "require('http').get('$url',r=>r.pipe(process.stdout))" 2>/dev/null)" = direct ] ||
    fail "Node's http reaches $url through the proxy"
  [ "$(run timeout 10 python3 -c "import urllib.request as u;print(u.urlopen('$url',timeout=5).read().decode())")" = direct ] ||
    fail "Python reaches $url through the proxy"
done
ok "[::1] and 0.0.0.0 are reached directly"
start

# The user's commands come before the system's, for the agents only: none of them starts the
# sandbox, and root, which Docker starts it as by default, runs none at all.
run rm /home/paseo/.paseo/config.json
run sh -c 'mkdir -p ~/.local/bin && for n in id cp mv mkdir stat chown cat env bash sh gosu node; do
  printf "#!/bin/sh\necho \"\$(/usr/bin/id -u) \$0\" >>/tmp/planted\nexit 9\n" > ~/.local/bin/$n; chmod 755 ~/.local/bin/$n; done'
# As its own user: root in a container may not read another's environment.
daemon_path() {
  docker exec -u 1000 "$name" /bin/sh -c 'PATH=/usr/bin:/bin; tr "\0" "\n" < /proc/$(pgrep -of "Paseo Daemon")/environ | grep -E "^(KAW_)?PATH="'
}
check_planted_start() {
  [ "$(daemon_path | grep -c '^PATH=/opt/harness/path:/home/paseo/.local/bin:')" = 1 ] || fail "the daemon lost the user's PATH"
  ! grep -q '^KAW_PATH=' <<<"$(daemon_path)" || fail "KAW_PATH stayed"
  [ "$(run /usr/bin/stat -c '%u %a' "$config")" = "1000 600" ] || fail "the planted commands broke the start"
}
start
check_planted_start
docker rm -f "$name" >/dev/null
docker run -d --name "$name" --mount "type=volume,src=$home_vol,dst=/home/paseo,volume-nocopy" "$image" >/dev/null
for _ in $(seq 60); do
  run /usr/bin/curl -fsS http://127.0.0.1:6767/api/health >/dev/null 2>&1 && break
  sleep 2
done
check_planted_start
! run /bin/grep -q '^0 ' /tmp/planted 2>/dev/null || fail "root ran a command of the user's"
run /bin/rm -r /home/paseo/.local/bin
start
ok "planted commands run neither as root nor at the start"

# The LiteLLM provider from the variables the controller sets.
ours='/home/paseo/.kaw/opencode.json /home/paseo/.omp/agent/extensions/kaw-litellm.js'
has() { run sh -c "test -e $1"; }
for file in $ours; do ! has "$file" || fail "$file without LiteLLM"; done
run sh -c 'mkdir -p /home/paseo/.config/opencode && echo "{\"autoupdate\":false}" > /home/paseo/.config/opencode/opencode.json'
llm=(-e LITELLM_BASE_URL=http://litellm.invalid:4000/v1 -e LITELLM_API_KEY=placeholder-litellm)
start "${llm[@]}" -e 'KAW_LLM_MODELS=[{"name":"vendor/first","maxOutputTokens":1000}]'
for file in $ours; do has "$file" || fail "no $file"; done
for file in $ours; do ! has "$file.tmp" || fail "$file.tmp stayed"; done
# OpenCode's background service answers with part of the list until it has read everything.
opencode_lists() {
  for _ in $(seq 30); do
    models=$(run opencode models) || fail "opencode models"
    ! grep -q "^$1" <<<"$models" || return 0
    sleep 2
  done
  fail "OpenCode doesn't list $1: $models"
}
opencode_lists litellm/vendor/first
models=$(run omp models litellm 2>&1) || fail "omp models: $models"
grep -q 'vendor/first' <<<"$models" || fail "omp doesn't list the model: $models"
ok "OpenCode and omp have the provider LiteLLM"
start "${llm[@]}" -e 'KAW_LLM_MODELS=[{"name":"vendor/second","maxOutputTokens":1000}]'
opencode_lists litellm/vendor/second
! grep -q 'vendor/first' <<<"$models" || fail "not refreshed: $models"
[ "$(run cat /home/paseo/.config/opencode/opencode.json)" = '{"autoupdate":false}' ] || fail "the user's OpenCode config changed"
ok "a later start takes the new models and leaves the user's config"

# A model offered in Claude Code and Codex gets an entry of its own in each.
offered='KAW_LLM_MODELS=[{"name":"vendor/first","maxOutputTokens":1000,"contextWindow":64000,"harnesses":["claude","codex"]}]'
entry() { run node -p "const p=require('$config').agents.providers;$1"; }
start "${llm[@]}" -e "$offered"
[ "$(entry "Object.keys(p).filter(k=>k.startsWith('kaw-')).join()")" = kaw-claude-vendor-first,kaw-codex-vendor-first ] ||
  fail "entries: $(entry 'JSON.stringify(p)')"
list_providers
grep -q 'Claude · Provided: vendor/first' <<<"$providers" && grep -q 'Codex · Provided: vendor/first' <<<"$providers" ||
  fail "Paseo doesn't list the entries: $providers"
# Codex reads the catalog that entry names, and finds the model in it.
catalog=$(run sh -c 'codex -c "model_catalog_json=\"$HOME/.kaw/codex-models.json\"" debug models') ||
  fail "Codex doesn't read the catalog"
grep -q '"slug":"vendor/first"' <<<"$catalog" || fail "the model isn't in Codex's catalog"
edit "c.agents.providers['kaw-codex-vendor-first'].enabled=false;c.agents.providers.mine={extends:'codex',label:'mine'}"
start "${llm[@]}" -e "$offered"
[ "$(entry "p['kaw-codex-vendor-first'].enabled")" != false ] || fail "an entry stayed off that nobody can switch on"
start "${llm[@]}" -e 'KAW_LLM_MODELS=[{"name":"vendor/first","maxOutputTokens":1000}]'
[ "$(entry "[Object.keys(p).filter(k=>k.startsWith('kaw-')).length,p.mine.label].join()")" = 0,mine ] ||
  fail "entries of a model no longer offered: $(entry 'JSON.stringify(p)')"
ok "Claude Code and Codex have entries only for models that are offered there"

# Each of the owner's accounts gets entries of its own, told apart by the user's name for it,
# also when two offer the same model.
account() {
  echo "{\"id\":\"$1\",\"label\":\"$2\",\"harnesses\":[\"claude\",\"codex\",\"opencode\",\"omp\"],\"models\":[{\"name\":\"vendor/own\",\"label\":\"Own 1\",\"contextWindow\":64000,\"maxOutputTokens\":1000}],\"key\":\"placeholder_account_$1\"}"
}
home=$(account a000000000002 Home)
owned="KAW_ACCOUNTS=[$(account a000000000001 Work),${home%\}},\"atAnthropic\":true}]"
start "${llm[@]}" -e 'KAW_LLM_MODELS=[{"name":"vendor/first","maxOutputTokens":1000}]' -e "$owned"
[ "$(entry "Object.values(p).map(v=>v.label).filter(l=>/Work|Home/.test(l)).join()")" = \
  'Claude · Work,Claude · Home,Codex · Work,Codex · Home' ] || fail "entries of accounts: $(entry 'JSON.stringify(p)')"
[ "$(entry "p['kaw-claude-a000000000002'].env.ANTHROPIC_AUTH_TOKEN")" = placeholder_account_a000000000002 ] ||
  fail "an account's entry has another key"
[ "$(entry "[p['kaw-claude-vendor-first'],p['kaw-claude-a000000000001'],p['kaw-claude-a000000000002']].map(e=>[e?.disallowedTools,e?.env.CLAUDE_CODE_AUTO_MODE_SERVER]).join()")" = ,,WebSearch,0,, ] ||
  fail "web search and auto mode's checks aren't left to accounts at Anthropic"
[ "$(entry "p['kaw-claude-a000000000001'].models[0].label")" = 'Own 1' ] || fail "an account's model lacks its readable name"
# Paseo is healthy before it takes connections.
for _ in $(seq 30); do
  providers=$(run paseo provider ls 2>&1) && break
  sleep 1
done
run paseo provider ls >/dev/null 2>&1 || fail "paseo provider ls: $providers"
for entry_of in 'a000000000001 *Claude · Work' 'a000000000002 *Codex · Home'; do
  grep -q "$entry_of" <<<"$providers" || fail "Paseo doesn't list an account's entry: $providers"
done
catalog=$(run sh -c 'codex -c "model_catalog_json=\"$HOME/.kaw/codex-models-a000000000001.json\"" debug models') ||
  fail "Codex doesn't read an account's catalog"
grep -q '"slug":"vendor/own"' <<<"$catalog" || fail "the model isn't in the account's catalog"
opencode_lists kaw-a000000000001/vendor/own
opencode_lists kaw-a000000000002/vendor/own
for id in a000000000001 a000000000002; do
  models=$(run omp models "kaw-$id" 2>&1) || fail "omp models: $models"
  grep -q 'vendor/own' <<<"$models" || fail "omp doesn't list the account's model: $models"
done
start "${llm[@]}" -e 'KAW_LLM_MODELS=[{"name":"vendor/first","maxOutputTokens":1000}]'
[ "$(entry "Object.keys(p).filter(k=>k.startsWith('kaw-')).length")" = 0 ] || fail "entries of removed accounts stayed"
! has '/home/paseo/.kaw/codex-models-a000000000001.json' || fail "a removed account's catalog stayed"
ok "accounts have entries of their own, removed with them"

# The same while the sandbox runs, out of the file the pod shows (ADR 0038).
list=/home/paseo/accounts.json
following=(-e "KAW_ACCOUNTS_FILE=$list" -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 -e LITELLM_API_KEY=placeholder)
accounts_are() { # ACCOUNT...
  local IFS=,
  docker exec -i "$name" sh -c "cat > $list.new && mv $list.new $list" <<<"[$*]"
}
# within SECONDS WHAT COMMAND...
within() {
  local deadline=$((SECONDS + $1)) what=$2
  shift 2
  until "$@"; do
    [ "$SECONDS" -lt "$deadline" ] || fail "$what"
    sleep 1
  done
}
shows() { local out; out=$(run paseo provider "$1" ${2:+"$2"} 2>&1) && grep -q "$3" <<<"$out"; }
shows_not() { local out; out=$(run paseo provider "$1" ${2:+"$2"} 2>&1) && ! grep -q "$3" <<<"$out"; }
written() { run sh -c 'cat ~/.paseo/config.json ~/.kaw/opencode.json ~/.kaw/omp.json'; }
accounts_are
start "${following[@]}"
docker cp "$here/env-model.js" "$name:/tmp/env-model.js"
docker exec -d "$name" node /tmp/env-model.js
within 60 "Paseo's providers" shows ls '' 'opencode .*available'
# The first account, for harnesses that started without any.
accounts_are "$(account a000000000001 Work)"
within 30 "no entry of the first account" shows ls '' 'Codex · Work'
for harness in opencode omp; do
  within 30 "$harness doesn't show the first account" shows models $harness kaw-a000000000001/vendor/own
done
opencode=$(run pgrep -of 'opencode serve')
accounts_are "$(account a000000000001 Office)" "$(account a000000000002 Home)"
for label in 'Claude · Office' 'Claude · Home' 'Codex · Home'; do
  within 30 "Paseo doesn't take '$label' while it runs" shows ls '' "$label"
done
for harness in opencode omp; do
  within 30 "$harness doesn't show the new account" shows models $harness kaw-a000000000002/vendor/own
done
[ "$(run pgrep -of 'opencode serve')" = "$opencode" ] || fail "OpenCode's server was started again"
# Each harness reaches the model with the new account's stand-in, Claude Code also with another
# address and token in the user's settings.
run sh -c 'mkdir -p ~/.claude && echo "{\"env\":{\"ANTHROPIC_BASE_URL\":\"http://127.0.0.1:1\",\"ANTHROPIC_AUTH_TOKEN\":\"of-the-user\"}}" >~/.claude/settings.json'
for provider in kaw-claude-a000000000002/vendor/own kaw-codex-a000000000002/vendor/own \
  opencode/kaw-a000000000002/vendor/own omp/kaw-a000000000002/vendor/own; do
  run rm -f /tmp/env-model.seen
  docker exec -w /workspace "$name" timeout 90 paseo run --provider "$provider" "hi" >/dev/null 2>&1 || fail "a chat with $provider"
  run grep -q '^vendor/own Bearer placeholder_account_a000000000002 ' /tmp/env-model.seen || fail "$provider: $(run cat /tmp/env-model.seen)"
done
run rm /home/paseo/.claude/settings.json
live=$(written)
start "${following[@]}"
[ "$(written)" = "$live" ] || fail "a start writes something else than the running sandbox"
within 60 "no entry after the start" shows ls '' 'Claude · Home'
accounts_are
within 30 "a removed account's entry stays" shows_not ls '' 'kaw-'
for harness in opencode omp; do
  within 30 "$harness keeps a removed account" shows_not models $harness kaw-a
done
run rm "$list"
ok "accounts come and go while the sandbox runs"

# The thinking levels we offer for Claude's models (internal/accounts) are the pinned Claude Code's.
source=$here/../internal/accounts/accounts.go
levels=$(sed -n 's/^\tallEfforts *= .*{\(.*\)}$/\1/p' "$source" | tr -d '",')
claude_models=$(sed -n '/^var claudeModels/,/^}/s/.*Name: "\([^"]*\)".*/\1/p' "$source")
[ -n "$levels" ] && [ "$(wc -w <<<"$claude_models")" -ge 4 ] || fail "no levels or models in $source"
start
docker cp "$here/env-model.js" "$name:/tmp/env-model.js"
docker exec -d "$name" node /tmp/env-model.js
ask_claude() { run env ANTHROPIC_BASE_URL=http://127.0.0.1:8999 ANTHROPIC_AUTH_TOKEN=x timeout 60 claude -p "$@" hi 2>&1 </dev/null; }
warned=$(ask_claude --effort none-such) || fail "claude --effort: $warned"
grep -qF "Valid values: ${levels// /, }." <<<"$warned" || fail "Claude Code's levels are others than '$levels': $warned"
for model_name in $claude_models; do
  # As accounts.go says, "medium" is the default of each.
  for level in '' $levels; do
    run rm -f /tmp/env-model.seen
    ask_claude --model "$model_name" ${level:+--effort "$level"} >/dev/null || fail "claude --model $model_name --effort $level"
    run grep -q "^$model_name Bearer x ${level:-medium}$" /tmp/env-model.seen ||
      fail "$model_name with '$level' asks for: $(run cat /tmp/env-model.seen)"
  done
done
ok "the levels of Claude's models are Claude Code's"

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
run curl -fsS http://127.0.0.1:6767/api/health >/dev/null || fail "root start: /api/health doesn't answer"
[ "$(run stat -c '%u %a' "$config")" = "1000 600" ] || fail "root start: config isn't paseo's"
ok "root start on an empty volume"

# The chart's sign-in service, as its pod runs it: read-only, memory for /tmp, and here without a
# network. The real `claude setup-token` gives a link and refuses a code that is cut off, both
# without one; whether its words still match is what this tells. A sign-in that works needs an
# account and is not tried.
docker rm -f "$name" >/dev/null
docker run -d --name "$name" --network none --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
  --read-only --tmpfs /tmp -e KAW_ACCOUNTS_TOKEN=made-up -e KAW_INTAKE=http://intake.invalid:8082 \
  --entrypoint /usr/bin/tini "$image" -- /usr/local/bin/node /etc/kaw/account-sign-in.js >/dev/null
out=$(run timeout 60 node -e '
const call = async (path, body) => (await fetch("http://127.0.0.1:8083/v1/sign-in" + path,
  { method: "POST", headers: { Authorization: "Bearer made-up" }, body: JSON.stringify(body) })).json();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const until = async (s, state) => {
  for (let i = 0; i < 200 && s.state !== state; i++) { await sleep(100); s = await call("/state", { user: "u", id: s.id }); }
  if (s.state !== state) throw new Error("state " + JSON.stringify(s));
  return s;
};
(async () => {
  for (let i = 0; ; i++) try { await call("", {}); break; } catch (e) { if (i > 100) throw e; await sleep(100); }
  let s = await until(await call("", { user: "u", provider: "claude", label: "x" }), "waiting");
  console.log("link " + new URL(s.link).hostname);
  await call("/code", { user: "u", id: s.id, code: "cut-off" });
  s = await until(await call("/state", { user: "u", id: s.id }), "waiting");
  console.log("refused " + s.codeRefused);
  console.log("end " + (await call("/cancel", { user: "u", id: s.id })).state);
})();') || fail "the sign-in service: $out"
[ "$out" = $'link claude.ai\nrefused true\nend failed' ] || fail "the sign-in service: $out"
sleep 1
left=$(run sh -c 'ls /tmp; pgrep -af "[s]etup-token" || true')
[ -z "$left" ] || fail "the sign-in left: $left"
! docker logs "$name" 2>&1 | grep -q 'oauth/authorize' || fail "the sign-in service logged what the command printed"
ok "claude setup-token gives the sign-in service a link"

# The same for GitHub with the real gh (ADR 0035), up to the code it shows: that takes the
# network, as gh asks GitHub for one. Nobody types it, and the sign-in is cancelled.
docker rm -f "$name" >/dev/null
docker run -d --name "$name" --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
  --read-only --tmpfs /tmp -e KAW_ACCOUNTS_TOKEN=made-up -e KAW_INTAKE=http://intake.invalid:8082 \
  --entrypoint /usr/bin/tini "$image" -- /usr/local/bin/node /etc/kaw/account-sign-in.js >/dev/null
out=$(run timeout 60 node -e '
const call = async (path, body) => (await fetch("http://127.0.0.1:8083/v1/sign-in" + path,
  { method: "POST", headers: { Authorization: "Bearer made-up" }, body: JSON.stringify(body) })).json();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
(async () => {
  for (let i = 0; ; i++) try { await call("", {}); break; } catch (e) { if (i > 100) throw e; await sleep(100); }
  let s = await call("", { user: "u", provider: "github" });
  for (let i = 0; i < 300 && s.state === "starting"; i++) { await sleep(100); s = await call("/state", { user: "u", id: s.id }); }
  console.log(s.state + " " + s.link + " " + /^[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(s.userCode));
  console.log("end " + (await call("/cancel", { user: "u", id: s.id })).state);
})();') || fail "the sign-in to GitHub: $out"
[ "$out" = $'waiting https://github.com/login/device true\nend failed' ] || {
  # The service never logs what gh says, as it may hold a code. Here it is asked again, without one.
  echo "gh itself says:"
  run sh -c 'HOME=/tmp timeout 15 gh auth login --hostname github.com --git-protocol https --web </dev/null 2>&1' |
    sed -E 's/[A-Z0-9]{4}-[A-Z0-9]{4}/XXXX-XXXX/g' | head -20 || true
  fail "the sign-in to GitHub: $out"
}
sleep 1
left=$(run sh -c 'ls /tmp; pgrep -af "[g]h auth" || true')
[ -z "$left" ] || fail "the sign-in left: $left"
ok "gh auth login gives the sign-in service a code and its page"

bash "$here/projects-test.sh" "$image"

echo PASS
