#!/usr/bin/env bash
# C5: can a plugin installed in a sandbox run in the user's browser?
# 1. Stock Paseo as home server: approve both test plugins, so the browser remembers the approval.
# 2. Our build as home server, same data and same browser: only the home server's plugin may run.
# Usage: test/c5-plugins.sh <patched image>
set -euo pipefail
export MSYS_NO_PATHCONV=1
patched=${1:?patched image}
stock=ghcr.io/getpaseo/paseo:0.22.2
browser=mcr.microsoft.com/playwright/python:v1.55.0-noble
net=kaw-c5

clean() {
  docker rm -f kaw-c5-home kaw-c5-ws kaw-c5-ui >/dev/null 2>&1 || true
  docker volume rm kaw-c5-home >/dev/null 2>&1 || true
  docker network rm $net >/dev/null 2>&1 || true
}
trap clean EXIT
clean
docker network create $net >/dev/null

server() { # NAME IMAGE [docker options]
  local name=$1 image=$2
  shift 2
  docker run -d --name "kaw-c5-$name" --network $net --network-alias "$name" -e PASEO_HOSTNAMES=true \
    --cpus 2 --memory 2g "$@" "$image" >/dev/null
  for _ in $(seq 60); do
    docker exec -u paseo "kaw-c5-$name" paseo provider ls >/dev/null 2>&1 && return
    sleep 2
  done
  echo "$name didn't start"; exit 1
}
plugin() { # NAME: installs a plugin that only leaves a mark in the page
  docker exec -i -u paseo "kaw-c5-$1" bash -s "$1" <<'S'
set -e
mkdir -p ~/probe && cd ~/probe
echo "{\"id\":\"probe-$1\",\"name\":\"probe-$1\",\"requirements\":{\"paseo\":\">=0.20.0\"}}" > paseo-plugin.json
echo "(globalThis as any).__ran_$1 = true; export default function contribute(client: any) { return () => {}; }" > index.client.tsx
echo "export default function contribute() { return () => {}; }" > index.server.ts
paseo plugin add ~/probe >/dev/null
node -e 'const f=process.env.HOME+"/.paseo/config.json",fs=require("fs"),c=JSON.parse(fs.readFileSync(f));c.pluginsEnabled=true;fs.writeFileSync(f,JSON.stringify(c,null,2))'
S
  docker restart "kaw-c5-$1" >/dev/null
  for _ in $(seq 60); do docker exec -u paseo "kaw-c5-$1" paseo plugin ls 2>/dev/null | grep "probe-$1" && return; sleep 2; done
  echo "plugin on $1 isn't listed"; exit 1
}
ui() { docker exec -i kaw-c5-ui python3 - "$1" "$id"; }

docker run -d --name kaw-c5-ui --network $net --memory 3g $browser sleep 3600 >/dev/null
docker exec kaw-c5-ui pip install -q --break-system-packages playwright==1.55.0 2>&1 | grep -v -i warn || true
script=$(cat <<'P'
import sys, time
from playwright.sync_api import TimeoutError, sync_playwright
with sync_playwright() as p:
    c = p.chromium.launch_persistent_context("/tmp/profile", headless=True, viewport={"width": 1300, "height": 850},
        args=["--unsafely-treat-insecure-origin-as-secure=http://home:6767"])
    pg = c.pages[0] if c.pages else c.new_page()
    pg.goto("http://home:6767/", wait_until="domcontentloaded")
    allow = pg.get_by_test_id("plugin-execution-approval-allow").first
    # Paseo's welcome dialog comes before, after or on top of the approval. Whichever is covered
    # can't be clicked and gets its turn later.
    skip = pg.get_by_test_id("onboarding-modal").get_by_text("Skip setup").first
    asked, end = [], time.time() + 45
    while time.time() < end:
        for button in (skip, allow):
            if not button.is_visible():
                continue
            if button is allow:
                plugin = pg.get_by_test_id("plugin-execution-approval-plugin").first.inner_text().replace("\n", " ")
            try:
                button.click(timeout=2000)
            except TimeoutError:
                continue
            if button is allow:
                asked.append(plugin)
        pg.wait_for_timeout(500)
    ran = pg.evaluate("Object.keys(globalThis).filter(k => k.startsWith('__ran_')).sort().join(' ')")
    pg.screenshot(path=f"/tmp/{sys.argv[1]}.png")
    # Without a connection to the sandbox, its plugin not running would prove nothing.
    pg.goto(f"http://home:6767/settings/hosts/{sys.argv[2]}/daemon", wait_until="domcontentloaded")
    badge = pg.get_by_test_id("host-page-identity").first
    try:
        badge.filter(has_text="Online").wait_for(timeout=30000)
        online = True
    except Exception:
        online = False
    print(f"{sys.argv[1]}: asked for {asked}; ran: {ran}")
    print("  approvals stored:", (pg.evaluate("localStorage.getItem('@paseo:plugin-execution-approvals')") or "")[:300])
    print("  workspace host online:", online, badge.inner_text().replace("\n", " ") if badge.count() else "(no badge)")
    c.close()
P
)

server ws $stock & server home $stock -v kaw-c5-home:/home/paseo & wait
plugin ws & plugin home & wait
docker exec -u paseo kaw-c5-home paseo host add ws:6767 --label sandbox-c5
id=$(docker exec -u paseo kaw-c5-ws cat /home/paseo/.paseo/server-id)
one=$(ui stock <<<"$script"); echo "$one"
grep -q "workspace host online: True" <<<"$one" || { echo "FAIL: the browser didn't reach the sandbox"; exit 1; }
grep -q "ran: __ran_home __ran_ws" <<<"$one" || { echo "FAIL: the control didn't run both plugins"; exit 1; }

docker rm -f kaw-c5-home >/dev/null
server home "$patched" -v kaw-c5-home:/home/paseo
docker exec -u paseo kaw-c5-home sh -c 'for i in $(seq 30); do paseo host ls | grep sandbox-c5 | grep online && exit; sleep 2; done; exit 1'
two=$(ui patched <<<"$script"); echo "$two"
grep -q "workspace host online: True" <<<"$two" || { echo "FAIL: the browser didn't reach the sandbox"; exit 1; }
grep -qE "ran: __ran_home$" <<<"$two" || { echo "FAIL: expected only the home server's plugin"; exit 1; }
echo PASS
