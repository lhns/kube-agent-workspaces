#!/usr/bin/env bash
# The Sandboxes plugin in a browser: a home server from <image> with a volume that already has
# settings, two more Paseos as sandboxes, and a fake of the user API (test/plugin-ui.py).
# Usage: test/plugin-ui.sh <image with the plugin> [directory for screenshots] [screens|projects|phone|signins|states|setup]
# "screens": what the plugin shows, for sandboxes with projects already. "projects": creating and
# removing projects (test/plugin_ui_projects.py), for empty ones, and "phone" some of that at a
# phone's size. "signins": what the model selector and the chat say about signing in
# (test/plugin_ui_signins.py). "states": whether what is shown is so, of a stopped sandbox, a chat's
# account and the chats to import (test/plugin_ui_states.py). "setup": "My setup"
# (test/plugin_ui_setup.py), which needs the home server only. Without any, all six; to run them at
# the same time, give each its own
# KAW_UI_PREFIX.
# KAW_UI_CPUS, KAW_UI_MEMORY (per Paseo) and KAW_UI_BROWSER_MEMORY limit the containers.
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
shots=${2:-plugin-screenshots}
part=${3:-}
if [ -z "$part" ]; then
  bash "$0" "$image" "$shots" screens
  bash "$0" "$image" "$shots" projects
  bash "$0" "$image" "$shots" signins
  bash "$0" "$image" "$shots" states
  bash "$0" "$image" "$shots" setup
  exec bash "$0" "$image" "$shots" phone
fi
stock=ghcr.io/getpaseo/paseo:0.22.2
browser=mcr.microsoft.com/playwright/python:v1.55.0-noble
# Names of everything it creates start with this.
prefix=${KAW_UI_PREFIX:-kaw-ui}
net=$prefix
# (pwd -W: a path Docker on Windows takes.)
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })

follow=
clean() {
  [ -z "$follow" ] || kill "$follow" 2>/dev/null || true
  docker rm -f -v $prefix-home $prefix-notes $prefix-shop $prefix-vault $prefix-browser >/dev/null 2>&1 || true
  docker volume rm $prefix-home >/dev/null 2>&1 || true
  docker rmi $prefix:v2 >/dev/null 2>&1 || true
  docker network rm $net >/dev/null 2>&1 || true
}
finish() {
  status=$?
  mkdir -p "$shots"
  docker cp $prefix-browser:/tmp/shots/. "$shots" >/dev/null 2>&1 || true
  if [ "$status" -ne 0 ]; then
    docker exec -u paseo $prefix-home paseo plugin ls || true
    timeout 20 docker exec -u paseo $prefix-home paseo plugin logs kube-agent-workspaces || true  # it may follow
    docker logs --tail 40 $prefix-home 2>&1 | cut -c1-400 || true
  fi
  clean
  exit "$status"
}
trap finish EXIT
clean
docker network create $net >/dev/null

server() { # NAME IMAGE [docker options]
  local name=$1 img=$2
  shift 2
  docker run -d --name "$prefix-$name" --network $net --network-alias "$name" -e PASEO_HOSTNAMES=true -e PASEO_DICTATION_ENABLED=false -e PASEO_VOICE_MODE_ENABLED=false \
    --cpus "${KAW_UI_CPUS:-2}" --memory "${KAW_UI_MEMORY:-2g}" "$@" "$img" >/dev/null
  ready "$name"
}
ready() { # NAME
  local name=$1
  for _ in $(seq 60); do
    docker exec -u paseo "$prefix-$name" paseo provider ls >/dev/null 2>&1 && return
    sleep 2
  done
  echo "$name didn't start"; docker logs "$prefix-$name"; exit 1
}
home() { server home "$1" --user 1000:1000 -v $prefix-home:/home/paseo; }
running() {
  local list
  for _ in $(seq 30); do
    list=$(docker exec -u paseo $prefix-home paseo plugin ls 2>&1) && grep -q 'kube-agent-workspaces.*running' <<<"$list" && return
    sleep 2
  done
  echo "$list"; echo "FAIL: the plugin doesn't run"; exit 1
}
# Our Paseo build (hack/paseo-base.sh) doesn't ask before it runs our plugin; stock Paseo does.
patched=$(docker image inspect -f '{{index .Config.Labels "dev.kube-agent-workspaces.patched"}}' "$image")
ui() { docker exec -e "PATCHED=$patched" $prefix-browser python3 /tmp/plugin-ui.py "$1" "$notes" "$shop" "$vault" "$home_id"; }

docker run -d --name $prefix-browser --network $net --cpus "${KAW_UI_CPUS:-2}" --memory "${KAW_UI_BROWSER_MEMORY:-3g}" $browser sleep 3600 >/dev/null
docker exec $prefix-browser pip install -q --break-system-packages playwright==1.55.0 2>&1 | grep -v -i warn || true
docker exec $prefix-browser mkdir /tmp/shots
for script in plugin-ui.py plugin_ui_projects.py plugin_ui_signins.py plugin_ui_states.py plugin_ui_setup.py; do docker cp "$here/test/$script" $prefix-browser:/tmp/$script; done
docker cp "$here/internal/gateway/setup-example.md" $prefix-browser:/tmp/setup-example.md

# Stand-ins for the harnesses, which this image doesn't have: each prints what the real command
# does (plugin/client/signin/fixtures) and waits, Claude for a code with a "#" in it, "good#..."
# being the right one, Codex for the test to approve. Then each says it is signed in.
standin() { # SERVER NAME
  docker exec -i -u root "$prefix-$1" sh -c "cat > /usr/local/bin/$2 && chmod 755 /usr/local/bin/$2"
}
standins() { # SERVER
  standin "$1" claude <<'SH'
#!/bin/sh
case "$*" in
  --version) echo "2.1.354 (Claude Code)" ;;
  "auth status")
    if [ -e "$HOME/.claude/.credentials.json" ]; then echo '{"loggedIn": true}'; else echo '{"loggedIn": false}'; exit 1; fi ;;
  "auth login")
    link='https://claude.ai/oauth/authorize?test=1'
    printf 'If the browser did not open, visit:\n\033]8;;%s\007\033[94m%s\033[39m\033]8;;\007\n' "$link" "$link"
    while :; do
      printf 'Paste code here if prompted > '
      read -r code || exit 1
      case "$code" in
        good#*) mkdir -p "$HOME/.claude" && echo '{}' >"$HOME/.claude/.credentials.json"; exit 0 ;;
        *#*) echo "Could not log in: that code was not accepted."; exit 1 ;;
        *) echo "That is not the full code." ;;
      esac
    done ;;
  *stream-json*) exec node /usr/local/lib/claude-standin.js ;;
  *) exit 64 ;;
esac
SH
  docker cp "$here/test/claude-standin.js" "$prefix-$1:/usr/local/lib/claude-standin.js"
  standin "$1" codex <<'SH'
#!/bin/sh
case "$*" in
  "login status") [ -e "$CODEX_HOME/auth.json" ] ;;
  "login --device-auth")
    if [ -e /tmp/broken ]; then echo "Something else entirely."; sleep 600; fi
    printf '1. Open this link\n   \033[94mhttps://auth.openai.com/codex/device\033[0m\n2. Enter this code\n   \033[94mABCD-12345\033[0m\n'
    while [ ! -e /tmp/approve ]; do sleep 1; done
    rm /tmp/approve; mkdir -p "$CODEX_HOME" && echo '{}' >"$CODEX_HOME/auth.json" ;;
  *) exit 64 ;;
esac
SH
}
# A sandbox: Paseo's own config from its first start, then what our image adds to it at a later
# one (image/entrypoint.sh).
sandbox() { # NAME
  server "$1" $stock
  docker cp "$here/image/paseo-setup.js" "$prefix-$1:/tmp/paseo-setup.js"
  docker cp "$here/image/paseo-config.json" "$prefix-$1:/tmp/paseo-config.json"
  docker exec -u paseo -e KAW_PASEO_SEED=/tmp/paseo-config.json "$prefix-$1" node /tmp/paseo-setup.js
  # Before the restart: Paseo looks for the harnesses when it starts.
  standins "$1"
  # git: the repositories the test clones are local ones. "private-app" asks for a login until the
  # sandbox has an account (/tmp/signed-github), "slow" waits for /tmp/go.
  standin "$1" git <<'SH'
#!/bin/sh
real=/usr/bin/git
url=
for arg; do case "$arg" in https://*/someone/*) url=$arg ;; esac; done
# A server that was opened, as behind the proxy: refused until then, and twice more after, as
# the sandbox's new proxy takes a moment.
opened() {
  if [ -e "/tmp/opened-$1" ]; then
    n=$(cat "/tmp/tries-$1" 2>/dev/null || echo 0)
    echo $((n + 1)) >"/tmp/tries-$1"
    [ "$n" -lt 2 ] || return 0
  fi
  echo "fatal: unable to access '$url/': CONNECT tunnel failed, response 403" >&2
  exit 128
}
case " $* " in *" clone "*) ;; *) exec $real "$@" ;; esac
case $url in
  */online-shop.git) name=online-shop ;;
  */private-app.git)
    [ -e /tmp/signed-github ] || { echo "fatal: could not read Username for 'https://github.com': terminal prompts disabled" >&2; exit 128; }
    name=private-app ;;
  */slow.git) while [ ! -e /tmp/go ]; do sleep 1; done; name=slow ;;
  https://codeberg.org/*/tools.git) opened codeberg.org; name=tools ;;
  https://git.example.net/*/library.git) opened git.example.net; name=library ;;
  https://git.example.org/*/secret.git)
    [ -e /tmp/signed-forgejo ] || { echo "fatal: could not read Username for 'https://git.example.org': terminal prompts disabled" >&2; exit 128; }
    name=library ;;
  https://down.example.org/*) echo "fatal: unable to access '$url/': The requested URL returned error: 502" >&2; exit 128 ;;
  *) exec $real "$@" ;;
esac
for dest; do :; done
n=$#
for arg; do [ "$arg" = "$url" ] && arg=/tmp/repos/$name; set -- "$@" "$arg"; done
shift $n
$real "$@" && $real -C "$dest" remote set-url origin "$url"
SH
  docker exec -u paseo "$prefix-$1" sh -c 'for name in online-shop private-app slow tools library; do
    mkdir -p /tmp/repos/$name && cd /tmp/repos/$name && git init -q -b main && echo "# $name" >README.md &&
    git add . && git -c user.name=t -c user.email=t@example.com commit -qm start && git branch next || exit 1
  done'
  # An agent that answers, for a chat that is to outlive its sandbox.
  if [ "$part" != screens ]; then
    docker cp "$here/test/safety/agent.js" "$prefix-$1:/tmp/agent.js"
    docker exec -u paseo "$prefix-$1" node -e 'const fs=require("fs"),home=process.env.HOME,f=home+"/.paseo/config.json",c=JSON.parse(fs.readFileSync(f));
      fs.copyFileSync("/tmp/agent.js",home+"/agent.js");
      c.agents={...c.agents,providers:{...c.agents?.providers,stub:{extends:"acp",label:"Stub",command:["node",home+"/agent.js"]}}};
      fs.writeFileSync(f,JSON.stringify(c))'
  fi
  docker restart "$prefix-$1" >/dev/null
  ready "$1"
}
# A task with that agent in the folder "docs".
chat() { # SERVER
  local out workspace
  docker exec -u paseo "$prefix-$1" mkdir -p /workspace/docs
  out=$(docker exec -u paseo "$prefix-$1" paseo workspace create --isolation local --path /workspace/docs --title "kept chat" --json) || return
  workspace=$(docker exec -i "$prefix-$1" node -e 'const d=JSON.parse(require("fs").readFileSync(0));console.log((Array.isArray(d)?d[0]:d).workspaceId)' <<<"$out")
  docker exec -u paseo "$prefix-$1" timeout 90 paseo run --workspace "$workspace" --provider stub "say it" >/dev/null
}
past_chats() { # SERVER
  docker exec -i -u paseo "$prefix-$1" node <<'JS'
const fs = require("fs"), dir = `${process.env.HOME}/.claude/projects/-workspace-notes`;
fs.mkdirSync(dir, { recursive: true });
const chat = (id, content) => fs.writeFileSync(`${dir}/${id}.jsonl`, JSON.stringify(
  { type: "user", sessionId: id, uuid: id, cwd: "/workspace/notes", timestamp: new Date().toISOString(), message: { role: "user", content } }) + "\n");
chat("11111111-1111-4111-8111-111111111111", "Fix the login page");
chat("22222222-2222-4222-8222-222222222222", "<chat-history-summary>\nChat history from this Paseo conversation before switching from claude to kaw-claude-a000000000001.\n</chat-history-summary>");
JS
}
# The server ID a sandbox made anew on the same volume would have.
new_id() { # SERVER ID
  docker exec -u paseo "$prefix-$1" sh -c "printf %s '$2' > \$HOME/.paseo/server-id"
  docker restart "$prefix-$1" >/dev/null
  ready "$1"
}
# What image/litellm-setup.js adds for a model the administrator offers and for the user's
# accounts, whose ids it takes. Paseo reads it at its next start.
account() { # ID LABEL
  echo "{\"id\":\"$1\",\"label\":\"$2\",\"key\":\"made-up\",\"harnesses\":[\"claude\"],\"models\":[{\"name\":\"claude-opus-5-6\",\"contextWindow\":200000,\"maxOutputTokens\":8192},{\"name\":\"claude-haiku-5-5\",\"contextWindow\":200000,\"maxOutputTokens\":8192}]}"
}
give_accounts() { # SERVER ACCOUNT...
  write_accounts "$@"
  docker restart "$prefix-$1" >/dev/null
  ready "$1"
}
# As image/accounts-live.js does it while the sandbox runs.
follow_accounts() { # SERVER ACCOUNT...
  write_accounts "$@"
  docker exec -u paseo "$prefix-$1" paseo daemon reload >/dev/null
}
write_accounts() { # SERVER ACCOUNT...
  local at=$1 list
  shift
  list=$(IFS=,; echo "[$*]")
  docker cp "$here/image/." "$prefix-$at:/tmp/image"
  docker exec -u paseo -e LITELLM_BASE_URL=http://litellm.invalid/v1 -e LITELLM_API_KEY=made-up \
    -e 'KAW_LLM_MODELS=[{"name":"deepseek-chat","harnesses":["claude"],"maxOutputTokens":8192,"contextWindow":128000}]' \
    -e "KAW_ACCOUNTS=$list" "$prefix-$at" node /tmp/image/litellm-setup.js
}
serverid() { docker exec -u paseo "$prefix-$1" cat /home/paseo/.paseo/server-id; }

# Started together: each takes a while.
pids=()
[ "$part" = setup ] || for name in notes shop vault; do sandbox $name & pids+=($!); done
for pid in ${pids[@]+"${pids[@]}"}; do wait "$pid"; done
# The sandboxes of "screens" have a project already; those of "projects" none.
if [ "$part" = screens ] || [ "$part" = signins ] || [ "$part" = states ]; then
  add_project() { docker exec -u paseo "$prefix-$1" paseo workspace create --isolation local --path "/workspace/$2" >/dev/null; }
  docker exec -u paseo $prefix-notes mkdir /workspace/notes
  add_project notes notes
  # What a clone leaves, as far as Paseo looks.
  docker exec -u paseo $prefix-shop sh -c 'cd /workspace && git init -q -b main online-shop && cd online-shop &&
    git remote add origin https://github.com/someone/online-shop.git &&
    echo "# Online shop" > README.md && git add . && git -c user.name=t -c user.email=t@example.com commit -qm start'
  add_project shop online-shop
  # With one that couldn't be cloned at the start: its folder, empty.
  docker exec -u paseo $prefix-vault mkdir /workspace/private-app
fi
if [ "$part" = setup ]; then
  notes=srv_notes shop=srv_shop vault=srv_vault
else
  notes=$(serverid notes)
  shop=$(serverid shop)
  vault=$(serverid vault)
fi

# A volume from before the plugin, with a setting of the user's.
server home $stock -v $prefix-home:/home/paseo
docker exec -u paseo $prefix-home node -e 'const fs=require("fs"),f=process.env.HOME+"/.paseo/config.json",c=JSON.parse(fs.readFileSync(f));c.agents={providers:{omp:{enabled:true}}};fs.writeFileSync(f,JSON.stringify(c))'
docker rm -f -v $prefix-home >/dev/null
# What the home server's init container does.
docker run --rm --user 1000:1000 -v $prefix-home:/home/paseo -v "$here/internal/render/homeplugin.js:/sync/homeplugin.js:ro" \
  --entrypoint node "$image" /sync/homeplugin.js
config=$(docker run --rm -v $prefix-home:/home/paseo --entrypoint cat "$image" /home/paseo/.paseo/config.json)
echo "$config"
grep -q '"omp"' <<<"$config" && grep -q '"pluginsEnabled": true' <<<"$config" || { echo "FAIL: config"; exit 1; }

home "$image"
running
home_id=$(serverid home)

# The host sync, as the home server runs it, with the sandboxes the browser test asks for.
docker cp "$here/internal/render/hostsync.js" $prefix-home:/tmp/hostsync.js
docker exec -u paseo $prefix-home sh -c 'echo "{\"workspaces\":[]}" > /tmp/workspaces.json'
docker exec -d -u paseo $prefix-home node /tmp/hostsync.js /tmp/workspaces.json
while sleep 1; do
  # The test leaves "SANDBOX WHAT" here (touch() in plugin-ui.py), and waits until it is gone:
  # what was asked for is done then.
  read -r at file <<<"$(docker exec $prefix-browser cat /tmp/touch 2>/dev/null)" || true
  case ${file:-} in
    "") ;;
    # A stopped sandbox doesn't answer.
    pause | unpause) docker $file "$prefix-$at" >/dev/null || true ;;
    # The restart the user asked for after adding an account.
    restart) give_accounts "$at" "$(account a000000000001 Work)" "$(account a000000000003 Claude)" ;;
    # Another account while the sandbox runs, by its label, or none.
    live=*)
      also=()
      [ -z "${file#live=}" ] || also=("$(account a000000000004 "${file#live=}")")
      follow_accounts "$at" "$(account a000000000001 Work)" "$(account a000000000003 Claude)" ${also[@]+"${also[@]}"} ;;
    accounts=none) follow_accounts "$at" ;;
    accounts=one) follow_accounts "$at" "$(account a000000000001 Claude)" ;;
    accounts=two) follow_accounts "$at" "$(account a000000000001 Claude)" "$(account a000000000002 Work)" ;;
    # The sandbox's own login of Claude Code, and whether the vendor takes an account's token.
    login-claude) docker exec -u paseo "$prefix-$at" sh -c 'mkdir -p ~/.claude && echo "{}" >~/.claude/.credentials.json' ;;
    logout-claude) docker exec -u paseo "$prefix-$at" sh -c 'rm ~/.claude/.credentials.json' ;;
    accepted) docker exec -u paseo "$prefix-$at" rm /tmp/refused ;;
    chat) chat "$at" || echo "FAIL: no chat in $at" ;;
    # A sandbox that is stopped, and started again.
    stop) docker stop "$prefix-$at" >/dev/null ;;
    start) docker start "$prefix-$at" >/dev/null && ready "$at" ;;
    # Chats that Claude Code has of the project "notes": one, and one that only holds the history
    # another chat was given when it switched.
    history) past_chats "$at" || echo "FAIL: no history in $at" ;;
    # A workspace in a project's folder, for a row in the sidebar.
    workspace=*) docker exec -u paseo "$prefix-$at" sh -c 'paseo workspace create --isolation local --path "/workspace/$1" -q >>/tmp/made' sh "${file#workspace=}" || echo "FAIL: no workspace in $at" ;;
    # Those are gone again; their projects stay.
    unworkspace) docker exec -u paseo "$prefix-$at" sh -c 'while read -r id; do paseo workspace archive "$id" >/dev/null || exit 1; done </tmp/made; rm /tmp/made' || echo "FAIL: not archived in $at" ;;
    id=*) new_id "$at" "${file#id=}" ;;
    *) docker exec -u paseo "$prefix-$at" touch "/tmp/$file" || true ;;
  esac
  [ -z "${file:-}" ] || docker exec $prefix-browser rm /tmp/touch
  docker exec $prefix-browser cat /tmp/wanted.json 2>/dev/null |
    docker exec -i -u paseo $prefix-home sh -c 'cat > /tmp/next && [ -s /tmp/next ] && mv /tmp/next /tmp/workspaces.json' 2>/dev/null || true
done &
follow=$!

docker exec $prefix-home sh -c 'test -z "$(find /opt/kaw ! -user root -o -perm /022)"' || { echo "FAIL: the plugin can be changed"; exit 1; }
if [ "$part" = setup ]; then
  ui setup
  exit 0
fi
if [ "$part" = signins ] || [ "$part" = states ]; then
  if [ "$patched" != true ]; then echo "SKIP: stock Paseo says nothing of sign-ins"; exit 0; fi
  ui "$part"
  echo PASS
  exit 0
fi
if [ "$part" != screens ]; then
  if [ "$patched" != true ]; then echo "SKIP: stock Paseo has no sheet to create projects with"; exit 0; fi
  ui "$part"
  echo PASS
  exit 0
fi
ui first
# Our Paseo's picker (patches/paseo/0013) is what there is to see.
if [ "$patched" = true ]; then
  give_accounts notes "$(account a000000000001 Work)"
  ui accounts
fi
kill "$follow"
follow=

docker exec -u paseo $prefix-home paseo plugin disable kube-agent-workspaces
ui disabled
docker exec -u paseo $prefix-home paseo plugin enable kube-agent-workspaces
running

# Nothing is started on the home server, also not from outside the app (plugin/index.server.ts).
# Last: the command opens /tmp as a project before it asks for the terminal.
if out=$(docker exec -u paseo $prefix-home paseo terminal create --cwd /tmp 2>&1) || ! grep -q "Nothing runs on this server" <<<"$out"; then
  echo "$out"; echo "FAIL: a terminal on the home server wasn't refused"; exit 1
fi

# A new image brings a new version, here also under another name.
docker build -q -t $prefix:v2 - >/dev/null <<D
FROM $image
USER root
RUN sed -i 's/label="New sandbox"/label="New sandbox v2"/' /opt/kaw/plugin/client/screen.tsx && \\
    sed -i 's/"name": "Sandboxes"/"name": "Sandboxes v2"/' /opt/kaw/plugin/paseo-plugin.json && \\
    grep -q 'Sandboxes v2' /opt/kaw/plugin/paseo-plugin.json
D
docker rm -f -v $prefix-home >/dev/null
home $prefix:v2
running
ui upgrade
echo PASS
