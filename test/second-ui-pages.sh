#!/usr/bin/env bash
# The pages of our own in the second interface (Sandboxes, removing a project, Accounts), clicked
# through on a computer and a phone, with no account, one and several: our web app behind the
# gateway's own handler (test/safety/second/front, with its stand-ins), and two sandboxes with the
# real server.
# Usage: test/second-ui-pages.sh <web image> <sandbox image> <front, built for linux> [directory for screenshots]
# KAW_TEST_NAME names containers and network; KAW_TEST_KEEP=1 leaves them.
set -euo pipefail
export MSYS_NO_PATHCONV=1
web=${1:?web image}
box=${2:?sandbox image}
front=${3:?front binary}
shots=${4:-second-ui-screenshots}
browser=mcr.microsoft.com/playwright/python:v1.55.0-noble
name=${KAW_TEST_NAME:-kaw-second-pages}
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })

containers="$name-ui $name-web $name-a $name-b $name-model"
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
    docker logs --tail 30 "$name-a" 2>&1 | cut -c1-300 || true
    docker exec "$name-ui" sh -c 'tail -30 /tmp/front.log' || true
  fi
  [ "${KAW_TEST_KEEP:-}" = 1 ] || clean
  exit "$status"
}
trap finish EXIT
clean
docker network create "$name" >/dev/null

docker run -d --name "$name-ui" --network "$name" --memory 2g $browser sleep 7200 >/dev/null
docker exec "$name-ui" pip install -q --break-system-packages playwright==1.55.0 2>&1 | grep -v -i warn || true
docker exec "$name-ui" sh -c 'mkdir /tmp/shots && echo "127.0.0.1 app.site.test boxes.site.test" >>/etc/hosts'
docker cp "$front" "$name-ui:/tmp/front"
docker cp "$here/test/second-ui-pages.py" "$name-ui:/tmp/pages.py"
docker cp "$here/test/second_ui_setup.py" "$name-ui:/tmp/second_ui_setup.py"
docker exec "$name-ui" chmod 755 /tmp/front
id() { docker exec "$name-ui" /tmp/front -id "$1"; }
docker run -d --name "$name-web" --network "$name" --network-alias web --read-only --tmpfs /tmp "$web" >/dev/null

docker create --name "$name-model" --network "$name" --network-alias model --memory 256m --entrypoint node "$box" /tmp/model.js >/dev/null
docker cp "$here/test/safety/second/model.js" "$name-model:/tmp/model.js"
docker start "$name-model" >/dev/null

# Two sandboxes, each with its server as the image runs it; their accounts are a file of the test's.
sandbox() { # NAME
  docker run -d --name "$name-$1" --hostname "box-$1" --network "$name" --network-alias "$1" --user 1000:1000 --cap-drop ALL \
    --security-opt no-new-privileges --memory 2g -e HOME=/home/paseo -e "PASEO_SERVER_ID=$(id "$1")" \
    -e LITELLM_BASE_URL=http://model:4000/v1 -e KAW_ACCOUNTS_FILE=/tmp/accounts.json -e 'KAW_ACCOUNTS=[]' \
    --entrypoint /usr/bin/tini "$box" -- /opt/second-ui/run >/dev/null
  for _ in $(seq 60); do
    docker exec "$name-$1" curl -fsS http://127.0.0.1:3773/.well-known/t3/environment >/dev/null 2>&1 && break
    sleep 2
  done
}
project() { # BOX FOLDER TITLE
  docker exec "$name-$1" sh -c "mkdir -p ~/$2 && cd ~/$2 && git init -q && git -c user.name=a -c user.email=a@b commit -qm x --allow-empty"
  docker exec -e HOME=/home/paseo "$name-$1" timeout 90 /opt/second-ui/t3 project add "/home/paseo/$2" --title "$3"
}
accounts() { # BOX JSON
  docker exec "$name-$1" sh -c 'printf %s "$1" >/tmp/accounts.json' sh "$2"
}
account='{"id":"a000000000001","label":"Claude","harnesses":["claude"],"atAnthropic":true,"key":"placeholder_a000000000001",'
account+='"models":[{"name":"claude-sonnet-5-6","contextWindow":1000000,"maxOutputTokens":128000}]}'

run() { # DEVICE SCENARIO BOXES [SANDBOXES FROM BEFORE THE SECOND INTERFACE]
  docker exec "$name-ui" sh -c 'pkill -x front; sleep 1' >/dev/null 2>&1 || true
  docker exec -d "$name-ui" sh -c "exec /tmp/front -accounts -boxes '$3' -old '${4:-}' >/tmp/front.log 2>&1"
  sleep 2
  docker exec "$name-ui" python3 /tmp/pages.py "$1" "$2"
}

for device in ${KAW_DEVICES:-computer phone}; do
  # Fresh sandboxes: a run removes their projects.
  docker rm -f "$name-a" "$name-b" >/dev/null 2>&1 || true
  sandbox a
  sandbox b
  run "$device" empty ""
  run "$device" outdated "old=http://127.0.0.1:1,silent=http://127.0.0.1:1" old
  # The sandboxes' helper is the front's stand-in: no server is needed in them.
  run "$device" setup "notes=http://127.0.0.1:1,shop=http://127.0.0.1:1,vault=http://127.0.0.1:1"
  project a web-shop "Web shop"
  project a notes "Notes"
  run "$device" nobody "a=http://a:3773,off"
  accounts a "[$account]"
  accounts b "[$account]"
  # The page asks for a project, and waits for it to be in the sandbox.
  docker exec "$name-ui" rm -f /tmp/shots/.asked
  run "$device" projects "a=http://a:3773,off" &
  pages=$!
  until docker exec "$name-ui" test -f /tmp/shots/.asked; do
    kill -0 $pages 2>/dev/null || break
    sleep 3
  done
  docker exec "$name-a" sh -c 'mkdir -p /workspace/extra'
  docker exec -e HOME=/home/paseo "$name-a" timeout 90 /opt/second-ui/t3 project add /workspace/extra --title Extra
  wait $pages
  run "$device" one "a=http://a:3773,off"
  # Removing a project leaves its files.
  docker exec "$name-a" test -d /home/paseo/notes
  project a shop "Web shop"
  project b recipes "Recipes"
  project b garden "Garden planner"
  run "$device" several "a=http://a:3773,b=http://b:3773,off"
done
echo PASS
