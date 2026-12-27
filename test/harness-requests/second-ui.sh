#!/usr/bin/env bash
# As check.sh, with the harnesses started by the second interface's server (second-ui/box),
# which sends its own prompts, tools and settings: what they send must pass the chart's filter.
# No network, no LiteLLM, no account: standin.py plays them.
# Usage: test/harness-requests/second-ui.sh <sandbox image of the second interface>
# KAW_TEST_NAME names the container. KAW_TEST_RECORD: a file for the requests that passed.
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })
name=${KAW_TEST_NAME:-kaw-second-requests}
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
fail() { echo "FAIL: $*" >&2; docker logs --tail 20 "$name" 2>&1 | grep '^second-ui' | cut -c1-300 >&2 || true; exit 1; }
run() { docker exec -w /workspace "$name" "$@"; }

model() { printf '{"name":"%s","contextWindow":1000000,"maxOutputTokens":128000}' "$1"; }
accounts='[{"id":"a1","label":"Claude","atAnthropic":true,"harnesses":["claude"],"key":"sk-a1","models":['
accounts+="$(model claude-opus-5-6),$(model claude-sonnet-5-6),$(model claude-fable-5-2),$(model claude-haiku-5-5)]},"
accounts+='{"id":"a2","label":"OpenAI","harnesses":["claude","codex","opencode","omp"],"key":"sk-a2","models":['"$(model gpt-6.2-sol)]}]"
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --network none --cpus 2 --memory 4g --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
  -e PASEO_SERVER_ID=srv_test -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 -e LITELLM_API_KEY=sk-shared -e "KAW_ACCOUNTS=$accounts" \
  "$image" >/dev/null
run mkdir -p /tmp/kaw/harness-requests /tmp/kaw/litellm
docker cp "$here/harness-requests/standin.py" "$name:/tmp/kaw/harness-requests/standin.py"
docker cp "$here/litellm/filter_alone.py" "$name:/tmp/kaw/litellm/filter_alone.py"
docker cp "$here/../charts/kube-agent-workspaces/files/kaw_filter.py" "$name:/tmp/kaw/kaw_filter.py"
docker exec -d "$name" sh -c 'python3 /tmp/kaw/harness-requests/standin.py /tmp/kaw/kaw_filter.py /tmp/kaw/requests.jsonl 2>/tmp/kaw/standin.log'
for _ in $(seq 90); do run curl -fsS -m 3 http://127.0.0.1:3773/.well-known/t3/environment >/dev/null 2>&1 && break; sleep 2; done
run sh -c 'git init -q . && git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m t'
t3() { run timeout 150 /opt/second-ui/t3 "$@"; }
t3 project add /workspace --title Check >/dev/null || fail "no project"

# thread INSTANCE MODEL TASK [LATER MESSAGE...]: a chat as a user's, then more messages.
thread() {
  local instance=$1 model=$2 task=$3 id message
  shift 3
  id=$(t3 thread start /workspace "$task" --provider "$instance" --model "$model" 2>&1 | tail -1)
  t3 thread show "$id" >/dev/null || { echo "FAIL: $instance didn't start: $id"; return 1; }
  # Until it is done, or waits for an answer.
  for message in "" "$@"; do
    [ -z "$message" ] || t3 thread send "$id" "$message" >/dev/null 2>&1 || true
    sleep 45
  done
  echo "$instance $model: $(t3 thread show "$id" 2>&1 | head -5 | tr '\n' ' ' | cut -c1-200)"
}

# The default mode, "auto" (policy.json): Claude Code's own checks, Codex's reviewer; omp has
# none and runs without asking. a2 is no account at Anthropic.
thread kaw-claude-a1 claude-opus-5-6 kaw-all again &
thread kaw-claude-a1 claude-sonnet-5-6 kaw-all &
thread kaw-claude-a1 claude-haiku-5-5 kaw-all &
thread kaw-claude-a2 gpt-6.2-sol kaw-all &
thread kaw-codex-a2 gpt-6.2-sol go again &
thread kaw-omp-a2 kaw-a2/gpt-6.2-sol go &
wait
# OpenCode asks the user in that mode, which nobody answers here: full access, as a user may set.
run node -e 'const fs=require("fs"),f=process.env.HOME+"/.t3/userdata/settings.json",s=JSON.parse(fs.readFileSync(f));s.defaultRuntimeMode="full-access";fs.writeFileSync(f,JSON.stringify(s))'
sleep 10
thread kaw-opencode kaw-a2/gpt-6.2-sol go again

seen=$(run curl -fsS http://127.0.0.1:8999/_seen) || fail "the stand-in is gone: $(run tail -5 /tmp/kaw/standin.log)"
[ -z "${KAW_TEST_RECORD:-}" ] || docker cp "$name:/tmp/kaw/requests.jsonl" "$KAW_TEST_RECORD"
docker exec -i "$name" node -e '
const { seen, refused } = JSON.parse(process.argv[1]);
console.log(JSON.stringify(seen));
const problems = new Set(refused.map((r) => `refused ${r.harness} on ${r.path} (${r.model}): ${r.why}`));
// What each has to have sent, or the check checks nothing. The names are the harnesses'\'' own:
// Codex calls itself after whoever started it, here "T3".
const sent = (harness, f) => Object.keys(seen).some((k) => k.endsWith(`: ${f}`) && harness.test(k));
const expected = [[/^claude-cli:/, "tool results"], [/^T3:/, "tool results"], [/^opencode/, "tool results"], [/^omp/, "tool results"]];
for (const [harness, f] of expected) if (!sent(harness, f)) problems.add(`${harness} sent no ${f}`);
for (const p of problems) console.log("FAIL: " + p);
process.exit(problems.size ? 1 : 0);' "$seen" || fail "see above"
echo "ok: the filter lets through what the harnesses send"
