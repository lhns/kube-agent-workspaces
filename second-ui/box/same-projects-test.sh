#!/usr/bin/env bash
# Projects are in both servers of a sandbox, wherever they were made (same-projects.js), tried with
# both real servers. second-ui/box/test.sh calls it.
# Usage: second-ui/box/same-projects-test.sh IMAGE
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
name=${KAW_TEST_NAME:-kaw-second-box}-same

cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$name-home" "$name-work" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup
fail() {
  echo "FAIL: $*" >&2
  echo "Paseo: $(in_paseo)" >&2 || true
  echo "second: $(in_second)" >&2 || true
  docker logs "$name" 2>&1 | grep '^second-ui' | tail -20 | cut -c1-300 >&2 || true
  exit 1
}
ok() { echo "ok: $*"; }
run() { docker exec "$name" "$@"; }
within() { # SECONDS WHAT COMMAND...
  local end=$((SECONDS + $1)) what=$2
  shift 2
  until "$@" >/dev/null 2>&1; do
    [ $SECONDS -lt $end ] || fail "$what"
    sleep 1
  done
}
start() { # [docker run options]
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker run -d --name "$name" --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges --memory "${KAW_TEST_MEMORY:-6g}" \
    -e HTTPS_PROXY=http://127.0.0.1:9 -e HTTP_PROXY=http://127.0.0.1:9 -e 'NO_PROXY=localhost,127.0.0.1,0.0.0.0,::1,[::1]' \
    -e PASEO_SERVER_ID=srv_same --mount "type=volume,src=$name-home,dst=/home/paseo,volume-nocopy" \
    --mount "type=volume,src=$name-work,dst=/workspace,volume-nocopy" "$@" "$image" >/dev/null
  within 120 "Paseo doesn't answer" run curl -fsS http://127.0.0.1:6767/api/health
}
second() { run curl -fsS -m 3 http://127.0.0.1:3773/.well-known/t3/environment; }
t3() { docker exec -w /workspace "$name" /opt/second-ui/t3 project "$@"; }
# Both print "NAME PATH" lines.
in_paseo() { run paseo project ls --json | docker exec -i "$name" node -e 'for (const p of JSON.parse(require("fs").readFileSync(0))) console.log(p.name, p.path)'; }
in_second() {
  run sh -c 'token=$(curl -fsS http://127.0.0.1:3773/oauth/token -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \
      -d subject_token=kaw-gateway -d subject_token_type=urn:t3:params:oauth:token-type:environment-bootstrap \
      -d requested_token_type=urn:ietf:params:oauth:token-type:access_token | sed "s/.*\"access_token\":\"\([^\"]*\)\".*/\1/")
    curl -fsS -H "Authorization: Bearer $token" http://127.0.0.1:3773/api/projects' |
    docker exec -i "$name" node -e 'for (const p of JSON.parse(require("fs").readFileSync(0)).projects) if (!p.deletedAt) console.log(p.title, p.workspaceRoot)'
}
has() { local l; l=$("$1") && grep -qxF -- "$2" <<<"$l"; }
lacks() { local l; l=$("$1") && ! grep -qF -- "$2" <<<"$l"; }
paseo_add() { run paseo project create --json -- "$1" | sed -n 's/.*"projectId": *"\([^"]*\)".*/\1/p'; }
paseo_remove() { run paseo project delete "$(run paseo project ls --json | docker exec -i "$name" node -e 'console.log(JSON.parse(require("fs").readFileSync(0)).find((p) => p.path === process.argv[1]).projectId)' "$1")" --force; }

docker run --rm --name "$name" --user 0 --mount "type=volume,src=$name-home,dst=/h,volume-nocopy" \
  --mount "type=volume,src=$name-work,dst=/w,volume-nocopy" --entrypoint chown "$image" 1000:1000 /h /w
# As a sandbox from before the second interface: only Paseo.
start --tmpfs /opt/second-ui
run mkdir /workspace/early /workspace/ours /workspace/theirs /workspace/gone
id=$(paseo_add /workspace/early)
run paseo project rename "$id" "Early & named" >/dev/null
paseo_add /workspace/gone >/dev/null
run rmdir /workspace/gone
start
within 120 "the second server doesn't answer" second
within 30 "a project from before isn't in the second interface" has in_second "Early & named /workspace/early"
lacks in_second /workspace/gone || fail "a folder that isn't there became a project"
ok "projects from before are in the second interface, with their names"

began=$SECONDS
paseo_add /workspace/ours >/dev/null
within 20 "Paseo's project isn't in the second interface" has in_second "ours /workspace/ours"
echo "to the second interface: $((SECONDS - began)) s"
began=$SECONDS
t3 add /workspace/theirs --title="Their's" >/dev/null
within 20 "the second interface's project isn't in Paseo" has in_paseo "Their's /workspace/theirs"
echo "to Paseo: $((SECONDS - began)) s"
run mkdir -p /home/paseo/.t3/worktrees/x
t3 add /home/paseo/.t3/worktrees/x >/dev/null
ok "a new project is in the other server, both ways"

# Removed in one: it stays away there, and stays in the other, also after a restart.
paseo_remove /workspace/ours >/dev/null
t3 remove /workspace/theirs --force >/dev/null
stays() {
  lacks in_paseo /workspace/ours || fail "a project removed in Paseo came back"
  lacks in_second /workspace/theirs || fail "a project removed in the second interface came back"
  has in_second "ours /workspace/ours" || fail "a project removed in Paseo went in the second interface"
  has in_paseo "Their's /workspace/theirs" || fail "a project removed in the second interface went in Paseo"
}
sleep 12
stays
docker restart -t 5 "$name" >/dev/null
within 120 "Paseo doesn't answer" run curl -fsS http://127.0.0.1:6767/api/health
within 120 "the second server doesn't answer" second
sleep 15
stays
lacks in_paseo worktrees || fail "a worktree became a project"
ok "what is removed in one stays away there and stays in the other, also after a restart"

t3 remove /workspace/ours --force >/dev/null
sleep 5
paseo_add /workspace/ours >/dev/null
within 20 "a project made again isn't in the other server" has in_second "ours /workspace/ours"
ok "a project removed in both and made again is new"

# What looking costs while nothing happens: this process's time in 1/100 s, over 30 s.
used() { run sh -c 'awk "{print \$14 + \$15 + \$16 + \$17}" /proc/$(pgrep -f "[s]etup.js --follow")/stat'; }
sleep 10
before=$(used)
sleep 30
spent=$(($(used) - before))
echo "idle: $spent/100 s of CPU in 30 s, $(run sh -c 'awk "/VmRSS/{print \$2}" /proc/$(pgrep -f "[s]etup.js --follow")/status') kB"
[ "$spent" -lt 60 ] || fail "looking costs too much"
ok "looking costs little"
