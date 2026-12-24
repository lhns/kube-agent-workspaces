#!/usr/bin/env bash
# The Sandboxes plugin in a browser: a home server from <image> with a volume that already has
# settings, two more Paseos as sandboxes, and a fake of the user API (test/plugin-ui.py).
# Usage: test/plugin-ui.sh <image with the plugin> [directory for screenshots]
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
shots=${2:-plugin-screenshots}
stock=ghcr.io/getpaseo/paseo:0.22.2
browser=mcr.microsoft.com/playwright/python:v1.55.0-noble
net=kaw-ui
here=$(cd "$(dirname "$0")/.." && pwd)

follow=
clean() {
  [ -z "$follow" ] || kill "$follow" 2>/dev/null || true
  docker rm -f kaw-ui-home kaw-ui-notes kaw-ui-shop kaw-ui-vault kaw-ui-browser >/dev/null 2>&1 || true
  docker volume rm kaw-ui-home >/dev/null 2>&1 || true
  docker network rm $net >/dev/null 2>&1 || true
}
finish() {
  status=$?
  mkdir -p "$shots"
  docker cp kaw-ui-browser:/tmp/shots/. "$shots" >/dev/null 2>&1 || true
  if [ "$status" -ne 0 ]; then
    docker exec -u paseo kaw-ui-home paseo plugin ls || true
    timeout 20 docker exec -u paseo kaw-ui-home paseo plugin logs kube-agent-workspaces || true  # it may follow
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
  ready "$name"
}
ready() { # NAME
  local name=$1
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
# Our Paseo build (hack/paseo-base.sh) doesn't ask before it runs our plugin; stock Paseo does.
patched=$(docker image inspect -f '{{index .Config.Labels "dev.kube-agent-workspaces.patched"}}' "$image")
ui() { docker exec -e "PATCHED=$patched" kaw-ui-browser python3 /tmp/plugin-ui.py "$1" "$notes" "$shop" "$vault" "$home_id"; }

docker run -d --name kaw-ui-browser --network $net --memory 3g $browser sleep 3600 >/dev/null
docker exec kaw-ui-browser pip install -q --break-system-packages playwright==1.55.0 2>&1 | grep -v -i warn || true
docker exec kaw-ui-browser mkdir /tmp/shots
docker cp "$here/test/plugin-ui.py" kaw-ui-browser:/tmp/plugin-ui.py

# Stand-ins for the harnesses, which this image doesn't have: each prints a link, as the real
# sign-in does (image/test.sh), and waits. "ok" lets it succeed.
harness() { # SERVER NAME ARGUMENTS PRINTF-LINE [ON-SUCCESS]
  docker exec -i -u root "kaw-ui-$1" sh -c "cat > /usr/local/bin/$2 && chmod 755 /usr/local/bin/$2" <<SH
#!/bin/sh
[ "\$*" = "$3" ] || exit 64
printf '$4\\n'
read -r answer && [ "\$answer" = ok ] && ${5:-true}
SH
}
# What the image's script does with the repository: into the folder that is there, .git last.
clone='cd /workspace && git init -q -b main .clone && cd .clone && echo "# Private app" >README.md &&
  git remote add origin https://github.com/someone/private-app.git && git add . &&
  git -c user.name=t -c user.email=t@example.com commit -qm start &&
  mv README.md ../private-app/ && mv .git ../private-app/ && cd .. && rmdir .clone'
# A sandbox: Paseo's own config from its first start, then what our image adds to it at a later
# one (image/entrypoint.sh).
sandbox() { # NAME
  server "$1" $stock
  docker cp "$here/image/paseo-setup.js" "kaw-ui-$1:/tmp/paseo-setup.js"
  docker exec -u paseo "kaw-ui-$1" node /tmp/paseo-setup.js
  docker restart "kaw-ui-$1" >/dev/null
  ready "$1"
  # Claude prints its link as an OSC 8 hyperlink, codex as coloured text.
  local link=https://example.com/claude-login
  harness "$1" claude "auth login" "Open \\033]8;;$link\\007$link\\033]8;;\\007 to sign in"
  harness "$1" codex "login --device-auth" "Open \\033[94mhttps://example.com/codex-device\\033[0m to sign in"
  # The image's own command, which clones the repository after signing in (image/test.sh).
  harness "$1" kaw-github-login "" "Open https://example.com/github-device to sign in" "$clone"
}
serverid() { docker exec -u paseo "kaw-ui-$1" cat /home/paseo/.paseo/server-id; }

# Started together: each takes a while.
pids=()
for name in notes shop vault; do sandbox $name & pids+=($!); done
for pid in "${pids[@]}"; do wait "$pid"; done
# Without a repository: the folder of the sandbox's name, as its init container makes it
# (internal/render).
docker exec -u paseo kaw-ui-notes mkdir /workspace/notes
# With one: what the clone leaves, as far as Paseo looks.
docker exec -u paseo kaw-ui-shop sh -c 'cd /workspace && git init -q -b main online-shop && cd online-shop &&
  git remote add origin https://github.com/someone/online-shop.git &&
  echo "# Online shop" > README.md && git add . && git -c user.name=t -c user.email=t@example.com commit -qm start'
# With one that couldn't be cloned at the start: its folder, empty.
docker exec -u paseo kaw-ui-vault mkdir /workspace/private-app
notes=$(serverid notes)
shop=$(serverid shop)
vault=$(serverid vault)

# A volume from before the plugin, with a setting of the user's.
server home $stock -v kaw-ui-home:/home/paseo
docker exec -u paseo kaw-ui-home node -e 'const fs=require("fs"),f=process.env.HOME+"/.paseo/config.json",c=JSON.parse(fs.readFileSync(f));c.agents={providers:{omp:{enabled:true}}};fs.writeFileSync(f,JSON.stringify(c))'
docker rm -f kaw-ui-home >/dev/null
# What the home server's init container does.
docker run --rm --user 1000:1000 -v kaw-ui-home:/home/paseo -v "$here/internal/render/homeplugin.js:/sync/homeplugin.js:ro" \
  --entrypoint node "$image" /sync/homeplugin.js
config=$(docker run --rm -v kaw-ui-home:/home/paseo --entrypoint cat "$image" /home/paseo/.paseo/config.json)
echo "$config"
grep -q '"omp"' <<<"$config" && grep -q '"pluginsEnabled": true' <<<"$config" || { echo "FAIL: config"; exit 1; }

home "$image"
running
home_id=$(serverid home)

# The host sync, as the home server runs it, with the sandboxes the browser test asks for.
docker cp "$here/internal/render/hostsync.js" kaw-ui-home:/tmp/hostsync.js
docker exec -u paseo kaw-ui-home sh -c 'echo "{\"workspaces\":[]}" > /tmp/workspaces.json'
docker exec -d -u paseo kaw-ui-home node /tmp/hostsync.js /tmp/workspaces.json
while sleep 1; do
  docker exec kaw-ui-browser cat /tmp/wanted.json 2>/dev/null |
    docker exec -i -u paseo kaw-ui-home sh -c 'cat > /tmp/next && [ -s /tmp/next ] && mv /tmp/next /tmp/workspaces.json' 2>/dev/null || true
done &
follow=$!

docker exec kaw-ui-home sh -c 'test -z "$(find /opt/kaw ! -user root -o -perm /022)"' || { echo "FAIL: the plugin can be changed"; exit 1; }
ui first
kill "$follow"
follow=

docker exec -u paseo kaw-ui-home paseo plugin disable kube-agent-workspaces
ui disabled
docker exec -u paseo kaw-ui-home paseo plugin enable kube-agent-workspaces
running

# Nothing is started on the home server, also not from outside the app (plugin/index.server.ts).
# Last: the command opens /tmp as a project before it asks for the terminal.
if out=$(docker exec -u paseo kaw-ui-home paseo terminal create --cwd /tmp 2>&1) || ! grep -q "Nothing runs on this server" <<<"$out"; then
  echo "$out"; echo "FAIL: a terminal on the home server wasn't refused"; exit 1
fi

# A new image brings a new version, here also under another name.
docker build -q -t kaw-ui:v2 - >/dev/null <<D
FROM $image
USER root
RUN sed -i 's/label="New sandbox"/label="New sandbox v2"/' /opt/kaw/plugin/client/screen.tsx && \\
    sed -i 's/"name": "Sandboxes"/"name": "Sandboxes v2"/' /opt/kaw/plugin/paseo-plugin.json && \\
    grep -q 'Sandboxes v2' /opt/kaw/plugin/paseo-plugin.json
D
docker rm -f kaw-ui-home >/dev/null
home kaw-ui:v2
running
ui upgrade
echo PASS
