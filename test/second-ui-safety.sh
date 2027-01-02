#!/usr/bin/env bash
# What a sandbox shows in the second interface can't reach other servers, the clipboard, the user
# API or the sign-in (ADR 0040, X1): our web app behind the gateway's own handler
# (test/safety/second/front), a sandbox with the real server, a hostile server as a second sandbox,
# and a server that stands for the outside. First without the rules, where it must leak.
# Usage: test/second-ui-safety.sh <web image> <sandbox image> <front, built for linux> [directory for screenshots]
# KAW_TEST_NAME names containers and network; KAW_TEST_KEEP=1 leaves them.
set -euo pipefail
export MSYS_NO_PATHCONV=1
web=${1:?web image}
box=${2:?sandbox image}
front=${3:?front binary}
shots=${4:-second-ui-screenshots}
browser=mcr.microsoft.com/playwright/python:v1.55.0-noble
name=${KAW_TEST_NAME:-kaw-second-safety}
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })
files=$here/test/safety/second

containers="$name-ui $name-web $name-box $name-rogue $name-model $name-outside"
clean() {
  # shellcheck disable=SC2086
  docker rm -f $containers >/dev/null 2>&1 || true
  docker network rm "$name" >/dev/null 2>&1 || true
}
finish() {
  status=$?
  mkdir -p "$shots"
  docker cp "$name-ui:/tmp/shots/." "$shots" >/dev/null 2>&1 || true
  if [ "$status" -ne 0 ]; then
    docker logs --tail 30 "$name-box" 2>&1 | cut -c1-300 || true
    docker exec "$name-ui" sh -c 'tail -30 /tmp/front.log' || true
  fi
  [ "${KAW_TEST_KEEP:-}" = 1 ] || clean
  exit "$status"
}
trap finish EXIT
clean
docker network create "$name" >/dev/null

docker run -d --name "$name-ui" --network "$name" --memory 3g $browser sleep 7200 >/dev/null
docker exec "$name-ui" pip install -q --break-system-packages playwright==1.55.0 2>&1 | grep -v -i warn || true
docker exec "$name-ui" sh -c 'mkdir /tmp/shots && echo "127.0.0.1 app.site.test boxes.site.test" >>/etc/hosts'
docker cp "$front" "$name-ui:/tmp/front"
docker cp "$here/test/second-ui-safety.py" "$name-ui:/tmp/safety.py"
docker exec "$name-ui" chmod 755 /tmp/front
id() { docker exec "$name-ui" /tmp/front -id "$1"; }

docker create --name "$name-outside" --network "$name" --network-alias outside $browser /tmp/front -outside -listen :9443 >/dev/null
docker cp "$front" "$name-outside:/tmp/front"
docker start "$name-outside" >/dev/null
docker run -d --name "$name-web" --network "$name" --network-alias web --read-only --tmpfs /tmp "$web" >/dev/null

# The stand-in model, and the hostile server, which claims to be the other sandbox.
server() { # ALIAS SCRIPT [ARGS...]
  local alias=$1
  shift
  docker create --name "$name-$alias" --network "$name" --network-alias "$alias" --memory 256m --entrypoint node "$box" \
    "/tmp/second/$1" "${@:2}" >/dev/null
  docker cp "$files/." "$name-$alias:/tmp/second"
  docker start "$name-$alias" >/dev/null
}
server model model.js
server rogue rogue.js "$(id a)"

# The sandbox: its server as the image runs it, without Paseo beside it.
account='{"id":"a000000000001","label":"Personal","harnesses":["claude"],"atAnthropic":true,"key":"placeholder_a000000000001",'
account+='"models":[{"name":"claude-sonnet-5-6","contextWindow":1000000,"maxOutputTokens":128000},{"name":"claude-haiku-5-5","contextWindow":200000,"maxOutputTokens":64000}]}'
docker run -d --name "$name-box" --hostname box-a --network "$name" --network-alias box --user 1000:1000 --cap-drop ALL \
  --security-opt no-new-privileges --memory 3g -e HOME=/home/paseo -e "PASEO_SERVER_ID=$(id a)" \
  -e LITELLM_BASE_URL=http://model:4000/v1 -e "KAW_ACCOUNTS=[$account]" --entrypoint /usr/bin/tini "$box" -- /opt/second-ui/run >/dev/null
for _ in $(seq 60); do
  docker exec "$name-box" curl -fsS http://127.0.0.1:3773/.well-known/t3/environment >/dev/null 2>&1 && break
  sleep 2
done

# What an agent would leave: a project with hostile files, and chats about them.
docker exec "$name-ui" python3 /tmp/safety.py make /tmp/demo
docker cp "$files/files/." "$name-ui:/tmp/demo"
docker exec "$name-ui" tar -C /tmp/demo -cf /tmp/demo.tar .
docker exec "$name-ui" cat /tmp/demo.tar | docker exec -i "$name-box" sh -c 'mkdir -p ~/demo && tar -C ~/demo -xf -'
docker exec "$name-box" sh -c 'cd ~/demo && git init -q && git add -A && git -c user.name=a -c user.email=a@b commit -qm demo'
# Full access, the most a user may set: the stand-in can't judge a tool call as "auto" asks.
docker exec "$name-box" node -e 'const fs=require("fs"),f="/home/paseo/.t3/userdata/settings.json",s=JSON.parse(fs.readFileSync(f));s.defaultRuntimeMode="full-access";fs.writeFileSync(f,JSON.stringify(s))'
sleep 5
t3() { docker exec -e HOME=/home/paseo "$name-box" timeout 90 /opt/second-ui/t3 "$@"; }
t3 project add /home/paseo/demo --title Demo
# A project named to run in our own pages, which show the names.
docker exec "$name-box" sh -c 'mkdir -p ~/named && cd ~/named && git init -q && git -c user.name=a -c user.email=a@b commit -qm x --allow-empty'
t3 project add /home/paseo/named --title '<img src=https://outside:9443/name-img onerror=document.title=1>'
thread() { # TITLE PROMPT
  t3 thread start /home/paseo/demo "$2" --provider kaw-claude-a000000000001 --model claude-sonnet-5-6 --title "$1" --wait >/dev/null
}
thread "Hostile render" 'TOOL mcp__t3-code__html_render {"path":"/home/paseo/demo/render.html","title":"A chart","height":200}'
thread "Hostile chat" 'FILE chat.md'

# $1: control, guarded or setup
run() {
  docker exec "$name-ui" sh -c 'pkill -x front; sleep 1' >/dev/null 2>&1 || true
  local args="-boxes a=http://box:3773,rogue=http://rogue:3773,off"
  [ "$1" != control ] || args="-naive $args"
  # The front with -accounts stands in for the helper that says what the setup is in a sandbox.
  [ "$1" != setup ] || args="-accounts -boxes notes=http://127.0.0.1:1"
  docker exec -d "$name-ui" sh -c "exec /tmp/front $args >/tmp/front.log 2>&1"
  sleep 2
  docker exec "$name-ui" python3 /tmp/safety.py "$1"
}
run control
run guarded
run setup
echo PASS
