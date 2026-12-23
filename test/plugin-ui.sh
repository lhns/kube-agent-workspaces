#!/usr/bin/env bash
# The Workspaces plugin in a browser: a home server from <image> with a volume that already has
# settings, a second Paseo as a sandbox, and a fake of the user API (test/plugin-ui.py).
# Usage: test/plugin-ui.sh <image with the plugin> [directory for screenshots]
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
shots=${2:-plugin-screenshots}
stock=ghcr.io/getpaseo/paseo:0.22.2
browser=mcr.microsoft.com/playwright/python:v1.55.0-noble
net=kaw-ui
here=$(cd "$(dirname "$0")/.." && pwd)

clean() {
  docker rm -f kaw-ui-home kaw-ui-ws kaw-ui-browser >/dev/null 2>&1 || true
  docker volume rm kaw-ui-home >/dev/null 2>&1 || true
  docker network rm $net >/dev/null 2>&1 || true
}
finish() {
  status=$?
  mkdir -p "$shots"
  docker cp kaw-ui-browser:/tmp/shots/. "$shots" >/dev/null 2>&1 || true
  if [ "$status" -ne 0 ]; then
    docker exec -u paseo kaw-ui-home paseo plugin ls || true
    docker exec -u paseo kaw-ui-home paseo plugin logs kube-agent-workspaces || true
    docker logs --tail 40 kaw-ui-home 2>&1 | cut -c1-400 || true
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
  docker run -d --name "kaw-ui-$name" --network $net --network-alias "$name" -e PASEO_HOSTNAMES=true \
    --cpus 2 --memory 2g "$@" "$img" >/dev/null
  for _ in $(seq 60); do
    docker exec -u paseo "kaw-ui-$name" paseo provider ls >/dev/null 2>&1 && return
    sleep 2
  done
  echo "$name didn't start"; docker logs "kaw-ui-$name"; exit 1
}
home() { server home "$1" --user 1000:1000 -v kaw-ui-home:/home/paseo; }
running() {
  local list
  for _ in $(seq 30); do
    list=$(docker exec -u paseo kaw-ui-home paseo plugin ls 2>&1) && grep -q 'kube-agent-workspaces.*running' <<<"$list" && return
    sleep 2
  done
  echo "$list"; echo "FAIL: the plugin doesn't run"; exit 1
}
ui() { docker exec kaw-ui-browser python3 /tmp/plugin-ui.py "$1" "$id"; }

docker run -d --name kaw-ui-browser --network $net --memory 3g $browser sleep 3600 >/dev/null
docker exec kaw-ui-browser pip install -q --break-system-packages playwright==1.55.0 2>&1 | grep -v -i warn || true
docker exec kaw-ui-browser mkdir /tmp/shots
docker cp "$here/test/plugin-ui.py" kaw-ui-browser:/tmp/plugin-ui.py

server ws $stock
# As if the repository had been cloned there.
docker exec -u paseo kaw-ui-ws mkdir /workspace/project
# Stand-ins for the harnesses, which this image doesn't have: each prints a link, as the real
# sign-in does (image/test.sh), and waits. "ok" lets it succeed.
harness() { # NAME ARGUMENTS PRINTF-LINE
  docker exec -i -u root kaw-ui-ws sh -c "cat > /usr/local/bin/$1 && chmod 755 /usr/local/bin/$1" <<SH
#!/bin/sh
[ "\$*" = "$2" ] || exit 64
printf '$3\\n'
read -r answer && [ "\$answer" = ok ]
SH
}
# Claude prints its link as an OSC 8 hyperlink, codex as coloured text.
link=https://example.com/claude-login
harness claude "auth login" "Open \\033]8;;$link\\007$link\\033]8;;\\007 to sign in"
harness codex "login --device-auth" "Open \\033[94mhttps://example.com/codex-device\\033[0m to sign in"
id=$(docker exec -u paseo kaw-ui-ws cat /home/paseo/.paseo/server-id)

# A volume from before the plugin, with a setting of the user's.
server home $stock -v kaw-ui-home:/home/paseo
docker exec -u paseo kaw-ui-home node -e 'const fs=require("fs"),f=process.env.HOME+"/.paseo/config.json",c=JSON.parse(fs.readFileSync(f));c.agents={providers:{omp:{enabled:true}}};fs.writeFileSync(f,JSON.stringify(c))'
docker exec -u paseo kaw-ui-home paseo host add ws:6767 --label demo
docker rm -f kaw-ui-home >/dev/null
# What the home server's init container does.
docker run --rm --user 1000:1000 -v kaw-ui-home:/home/paseo -v "$here/internal/render/homeplugin.js:/sync/homeplugin.js:ro" \
  --entrypoint node "$image" /sync/homeplugin.js
config=$(docker run --rm -v kaw-ui-home:/home/paseo --entrypoint cat "$image" /home/paseo/.paseo/config.json)
echo "$config"
grep -q '"omp"' <<<"$config" && grep -q '"pluginsEnabled": true' <<<"$config" || { echo "FAIL: config"; exit 1; }

home "$image"
running
docker exec kaw-ui-home sh -c 'test -z "$(find /opt/kaw ! -user root -o -perm /022)"' || { echo "FAIL: the plugin can be changed"; exit 1; }
ui first

# A new image brings a new version.
docker build -q -t kaw-ui:v2 - >/dev/null <<D
FROM $image
USER root
RUN sed -i 's/label="New workspace"/label="New workspace v2"/' /opt/kaw/plugin/client/screen.tsx
D
docker rm -f kaw-ui-home >/dev/null
home kaw-ui:v2
running
ui upgrade
echo PASS
