#!/usr/bin/env bash
# The owner's setup in a sandbox (setup.js, ADR 0046) in a built image: its files and its script
# (test/setup/), and the start of a sandbox that has one.
# Usage: image/setup-test.sh IMAGE [files|killed|script|start]...   (several run side by side)
# KAW_TEST_NAME names the containers and volumes, KAW_TEST_MEMORY limits the sandbox of "start",
# KAW_TEST_OOM=0 leaves out the script that takes all memory.
set -euo pipefail
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")" && { pwd -W 2>/dev/null || pwd; })
image=${1:?image}
shift
[ $# -gt 0 ] || set -- files killed script start
base=${KAW_TEST_NAME:-kaw-image-test}-setup

if [ $# -gt 1 ]; then
  logs=$(mktemp -d)
  pids=()
  for part; do
    bash "$0" "$image" "$part" >"$logs/$part" 2>&1 &
    pids+=($!)
  done
  failed=0 i=0
  for part; do
    wait "${pids[$i]}" || failed=1
    cat "$logs/$part"
    i=$((i + 1))
  done
  rm -rf "$logs"
  exit $failed
fi

part=$1
name=$base-$part
cleanup() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker volume rm "$name-home" "$name-work" "$name-setup" >/dev/null 2>&1 || true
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

# A container to run the trials in, with a file system of 1 MB at /small.
tools() {
  docker run -d --name "$name" --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges --network none \
    --memory "$1" --memory-swap "$1" --tmpfs /small:size=1m,mode=1777 --entrypoint sleep "$image" 3600 >/dev/null
  docker cp "$here/../test/setup" "$name:/tmp/setup"
}

if [ "$part" = files ]; then
  tools 512m
  for cases in table full; do run bash /tmp/setup/cases.sh "$cases" || fail "the cases of the record: $cases"; done
  for seed in 1 2 3; do run node /tmp/setup/random.js "$seed" 40 || fail "random setups, seed $seed"; done
  ok "the setup's files: every case, a full disk, random setups"
  exit 0
fi
if [ "$part" = killed ]; then
  tools 512m
  run bash /tmp/setup/cases.sh killed || fail "a kill at every step"
  ok "the setup's files: a kill at every step of each change"
  exit 0
fi
if [ "$part" = script ]; then
  tools 384m
  docker exec -e KAW_TEST_OOM="${KAW_TEST_OOM:-1}" "$name" node /tmp/setup/serve.js || fail "the helper and the script"
  ok "the helper and the script"
  exit 0
fi

# The start, as a pod has it. The setup is in a volume that the test writes, as the kubelet does.
for vol in home work setup; do docker volume create "$name-$vol" >/dev/null; done
docker run --rm --name "$name" --user 0 --entrypoint chown \
  --mount "type=volume,src=$name-home,dst=/h,volume-nocopy" --mount "type=volume,src=$name-work,dst=/w,volume-nocopy" \
  -v "$name-setup:/s" "$image" 1000:1000 /h /w /s
options=(--user 1000:1000 --cap-drop ALL --security-opt no-new-privileges --memory "${KAW_TEST_MEMORY:-4g}"
  -e DEEPSEEK_API_KEY=placeholder
  --mount "type=volume,src=$name-home,dst=/home/paseo,volume-nocopy"
  --mount "type=volume,src=$name-work,dst=/workspace,volume-nocopy"
  -v "$name-setup:/etc/kaw/setup")
healthy() { run curl -fsS -m 2 http://127.0.0.1:6767/api/health >/dev/null 2>&1; }
# Starts the sandbox and leaves the milliseconds until Paseo answers in $took.
started() {
  local began
  began=$(date +%s%3N)
  docker start "$name" >/dev/null
  for _ in $(seq 600); do
    healthy && took=$(($(date +%s%3N) - began)) && return
    sleep 0.2
  done
  fail "/api/health doesn't answer"
}
create() {
  docker rm -f "$name" >/dev/null 2>&1 || true
  docker create --name "$name" "${options[@]}" "$@" "$image" >/dev/null
}
# setup.json from a node expression, into the volume.
setup() {
  docker run --rm -i --network none --user 1000:1000 -v "$name-setup:/s" --entrypoint /usr/local/bin/node "$image" -e '
    const fs = require("fs");
    const body = eval(`(${process.argv[1]})`);
    const version = require("crypto").createHash("md5").update(JSON.stringify(body)).digest("hex");
    fs.writeFileSync("/s/new", JSON.stringify({ version, ...body }));
    fs.renameSync("/s/new", "/s/setup.json");' "$1"
}
helper() { run pgrep -f /etc/kaw/projects.js >/dev/null 2>&1; }
within() { # SECONDS WHAT COMMAND...
  local end=$((SECONDS + $1)) what=$2
  shift 2
  until "$@" >/dev/null 2>&1; do
    [ $SECONDS -lt $end ] || fail "$what"
    sleep 0.5
  done
}

create
started
sleep 3
! helper || fail "a helper runs without a setup"
echo "start without setup.json: $took ms"
setup '{files: {}}'
create
started
sleep 3
! helper || fail "a helper runs for a setup that is off"
run test ! -e /home/paseo/.kaw/setup || fail "something was done for a setup that is off"
ok "without a setup nothing of it runs (start: $took ms)"

many='Object.fromEntries(Array.from({length: 200}, (_, i) => [`.many/${i % 20}/${i}`, {content: "x".repeat(4000)}]))'
setup "{files: $many, script: 'echo \"\$PATH|\$HTTPS_PROXY|\$PIP_CERT|\$PWD\" >script-ran; echo secret-out'}"
create -e HTTPS_PROXY=http://127.0.0.1:6767 -e SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
started
[ "$(run sh -c 'find /home/paseo/.many -type f | wc -l')" = 200 ] || fail "not all files are there when Paseo answers"
echo "start with 200 files: $took ms"
within 20 "the script didn't run" run test -s /home/paseo/script-ran
said=$(run cat /home/paseo/script-ran)
case $said in /opt/harness/path:*"/.local/bin:"*"|http://127.0.0.1:6767|/etc/ssl/certs/ca-certificates.crt|/home/paseo") ;; *) fail "the script's environment: $said" ;; esac
! grep -q secret-out <<<"$(docker logs "$name" 2>&1)" || fail "the script's output is in the log"
ok "200 files are there before Paseo, and the script has the agents' PATH and the proxy's variables"

setup '{files: {later: {content: "l"}}}'
within 15 "a change doesn't arrive" run sh -c '[ "$(cat /home/paseo/later)" = l ] && [ ! -e /home/paseo/.many ]'
ok "a change arrives while the sandbox runs"

# Nothing in a setup or the record keeps it from starting.
run sh -c 'echo "{broken" >/etc/kaw/setup/setup.json; echo broken >/home/paseo/.kaw/setup/record.json'
docker stop -t 3 "$name" >/dev/null
started
[ "$(run cat /home/paseo/later)" = l ] || fail "a file went with a broken setup"
ok "a broken setup and record don't keep it from starting, and remove nothing"

# How long the start takes, without a setup and with 200 files that aren't there yet, in turns.
clear() {
  docker run --rm --network none --user 1000:1000 --entrypoint sh \
    --mount "type=volume,src=$name-home,dst=/h,volume-nocopy" -v "$name-setup:/s" "$image" -c 'rm -rf /h/.many /h/later /h/.kaw/setup /s/setup.json'
}
without=() with=()
for _ in 1 2 3 4 5; do
  clear
  create
  started
  without+=("$took")
  clear
  setup "{files: $many}"
  create
  started
  with+=("$took")
done
echo "start until Paseo answers, ms, without a setup: ${without[*]}"
echo "start until Paseo answers, ms, with 200 files:  ${with[*]}"
within 20 "no helper with a setup" helper
sleep 5
echo "the helper's memory in the sandbox, KB: $(run sh -c 'grep VmRSS /proc/$(pgrep -f "^/usr/local/bin/node /etc/kaw/projects")/status')"
run /usr/local/bin/node /etc/kaw/setup.js once
echo "laying out 200 files that are there: $(run sh -c 's=$(date +%s%3N); /usr/local/bin/node /etc/kaw/setup.js once; echo $(($(date +%s%3N) - s))') ms"
run sh -c 'rm -rf /home/paseo/.many /home/paseo/.kaw/setup'
echo "laying out 200 new files: $(run sh -c 's=$(date +%s%3N); /usr/local/bin/node /etc/kaw/setup.js once; echo $(($(date +%s%3N) - s))') ms"

# Files that take too long are left to the helper.
setup '{files: {}}'
create
hang=$(mktemp -d)
echo 'for (;;);' >"$hang/setup.js"
docker cp "$hang/setup.js" "$name:/etc/kaw/setup.js"
rm -rf "$hang"
setup '{files: {a: {content: "a"}}}'
started
grep -q "not all laid out" <<<"$(docker logs "$name" 2>&1)" || fail "the limit of the start isn't said"
[ "$took" -lt 60000 ] || fail "the start waits for the files: $took ms"
ok "the start waits at most 10 s for the files ($took ms)"
