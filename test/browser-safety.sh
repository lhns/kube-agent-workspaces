#!/usr/bin/env bash
# What a sandbox shows in the browser can't reach other servers or the clipboard (ADR 0025):
# our Paseo build as home server behind the gateway's own handler (test/safety/front), a stock
# Paseo as sandbox, and a server that stands for the outside.
# Usage: test/browser-safety.sh <image with the plugin> <front, built for linux> [directory for screenshots]
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
front=${2:?front binary}
shots=${3:-safety-screenshots}
stock=ghcr.io/getpaseo/paseo:0.22.2
browser=mcr.microsoft.com/playwright/python:v1.55.0-noble
net=kaw-safety
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })

clean() {
  docker rm -f kaw-safety-home kaw-safety-box kaw-safety-ui kaw-safety-outside >/dev/null 2>&1 || true
  docker volume rm kaw-safety-home >/dev/null 2>&1 || true
  docker network rm $net >/dev/null 2>&1 || true
}
finish() {
  status=$?
  mkdir -p "$shots"
  docker cp kaw-safety-ui:/tmp/shots/. "$shots" >/dev/null 2>&1 || true
  if [ "$status" -ne 0 ]; then
    docker logs --tail 40 kaw-safety-home 2>&1 | cut -c1-400 || true
    docker logs --tail 40 kaw-safety-box 2>&1 | cut -c1-400 || true
    docker exec kaw-safety-ui cat /tmp/front.log || true
  fi
  clean
  exit "$status"
}
trap finish EXIT
clean
docker network create $net >/dev/null

ready() { # NAME
  for _ in $(seq 60); do
    docker exec -u paseo "kaw-safety-$1" paseo provider ls >/dev/null 2>&1 && return
    sleep 2
  done
  echo "$1 didn't start"; docker logs "kaw-safety-$1"; exit 1
}
server() { # NAME IMAGE [docker options]
  local name=$1 img=$2
  shift 2
  docker run -d --name "kaw-safety-$name" --network $net --network-alias "$name" -e PASEO_HOSTNAMES=true \
    --cpus 2 --memory 2g "$@" "$img" >/dev/null
  ready "$name"
}

docker create --name kaw-safety-outside --network $net --network-alias outside $browser python3 /tmp/listener.py >/dev/null
docker cp "$here/test/safety/listener.py" kaw-safety-outside:/tmp/listener.py
docker start kaw-safety-outside >/dev/null

# The sandbox, with an agent of its own.
# Its server ID is names.ServerID("box"), as the controller gives a sandbox its own.
box_id=srv_JvhWfyVpGCKU
server box $stock -e PASEO_SERVER_ID=$box_id
docker cp "$here/test/safety/agent.js" kaw-safety-box:/tmp/agent.js
docker cp "$here/test/safety/sandbox.sh" kaw-safety-box:/tmp/sandbox.sh
docker exec -u paseo kaw-safety-box sh -c 'cp /tmp/agent.js ~/agent.js && bash /tmp/sandbox.sh'
docker exec -u paseo kaw-safety-box node -e 'const fs=require("fs"),f=process.env.HOME+"/.paseo/config.json",c=JSON.parse(fs.readFileSync(f));c.agents={...c.agents,providers:{stub:{extends:"acp",label:"Stub",command:["node","/home/paseo/agent.js"]}}};fs.writeFileSync(f,JSON.stringify(c))'
# Stands for the image's kaw-github-login, which this image doesn't have.
docker exec -u root kaw-safety-box sh -c 'printf "#!/bin/sh\necho github-stand-in\n" >/usr/local/bin/kaw-github-login && chmod 755 /usr/local/bin/kaw-github-login'
docker restart kaw-safety-box >/dev/null
ready box
json() { python3 -c "import json,sys; d=json.load(sys.stdin); print((d[0] if isinstance(d,list) else d)['$1'])"; }
out=$(docker exec -u paseo kaw-safety-box paseo workspace create --isolation local --path /home/paseo/w --json)
echo "$out"
workspace=$(json workspaceId <<<"$out")
out=$(docker exec -u paseo kaw-safety-box timeout 90 paseo run --workspace "$workspace" --provider stub --json "say it")
echo "$out"
agent=$(json agentId <<<"$out")

# The home server, as test/plugin-ui.sh makes it: a volume with settings, then our plugin.
server home $stock -v kaw-safety-home:/home/paseo
docker rm -f kaw-safety-home >/dev/null
docker run --rm --user 1000:1000 -v kaw-safety-home:/home/paseo -v "$here/internal/render/homeplugin.js:/sync/homeplugin.js:ro" \
  --entrypoint node "$image" /sync/homeplugin.js
server home "$image" --user 1000:1000 -v kaw-safety-home:/home/paseo
docker exec -u paseo kaw-safety-home paseo host add box:6767 --label box

docker run -d --name kaw-safety-ui --network $net --memory 3g $browser sleep 3600 >/dev/null
docker exec kaw-safety-ui pip install -q --break-system-packages playwright==1.55.0 2>&1 | grep -v -i warn || true
docker exec kaw-safety-ui mkdir /tmp/shots
docker cp "$here/test/browser-safety.py" kaw-safety-ui:/tmp/browser-safety.py
docker cp "$front" kaw-safety-ui:/tmp/front
# Beside the browser: localhost is a secure context, which the clipboard needs.
docker exec -d kaw-safety-ui sh -c "chmod 755 /tmp/front && exec /tmp/front > /tmp/front.log 2>&1"

docker exec kaw-safety-ui python3 /tmp/browser-safety.py "$box_id" "$workspace" "$agent"
echo PASS
