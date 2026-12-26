#!/usr/bin/env bash
# Runs the image's own Claude Code, Codex, OpenCode and omp against the chart's request filter
# (kaw_filter.py) and fails when it refuses a request: a new version of a harness may send
# something new. No network, no LiteLLM, no account: standin.py plays them.
# Usage: test/harness-requests/check.sh <workspace image> [file for the requests that passed]
# KAW_TEST_NAME names the container.
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=$1
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })
name=${KAW_TEST_NAME:-kaw-harness-requests}
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
run() { docker exec -w /workspace "$name" "$@"; }

# As the controller starts a sandbox whose owner has a Claude and an OpenAI account.
model() { printf '{"name":"%s","contextWindow":1000000,"maxOutputTokens":128000}' "$1"; }
accounts='[{"id":"a1","label":"Claude","atAnthropic":true,"harnesses":["claude"],"key":"sk-a1","models":['
accounts+="$(model claude-opus-5-6),$(model claude-sonnet-5-6),$(model claude-fable-5-2),$(model claude-haiku-5-5)]},"
accounts+='{"id":"a2","label":"OpenAI","harnesses":["codex","opencode"],"key":"sk-a2","models":['"$(model gpt-6.2-sol)]}]"
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --network none --cpus 2 --memory 3g --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
  -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 -e LITELLM_API_KEY=sk-shared -e "KAW_ACCOUNTS=$accounts" \
  -e 'KAW_LLM_MODELS=[{"name":"shared","contextWindow":200000,"maxOutputTokens":32000,"harnesses":["claude","codex"]}]' "$image" >/dev/null
run mkdir -p /tmp/kaw/harness-requests /tmp/kaw/litellm
docker cp "$here/harness-requests/standin.py" "$name:/tmp/kaw/harness-requests/standin.py"
docker cp "$here/litellm/filter_alone.py" "$name:/tmp/kaw/litellm/filter_alone.py"
docker cp "$here/../charts/kube-agent-workspaces/files/kaw_filter.py" "$name:/tmp/kaw/kaw_filter.py"
docker exec -d "$name" sh -c 'python3 /tmp/kaw/harness-requests/standin.py /tmp/kaw/kaw_filter.py /tmp/kaw/requests.jsonl 2>/tmp/kaw/standin.log'
run sh -c 'git init -q . && echo iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg== | base64 -d > /tmp/x.png'
for _ in $(seq 60); do run paseo provider ls >/dev/null 2>&1 && break; sleep 1; done

# agent PROVIDER MODE TASK [LATER MESSAGE...]: a run in Paseo as a user's, then more messages.
agent() {
  local provider=$1 mode=$2 task=$3 out message
  shift 3
  out=$(run timeout 100 paseo run -q --provider "$provider" --mode "$mode" "$task" 2>&1) || { echo "FAIL: $provider in $mode: $out"; return 1; }
  for message; do
    run timeout 100 paseo send -q ${message:+$([ "$message" != look ] || echo --image /tmp/x.png)} "$(tail -1 <<<"$out")" "$message" >/dev/null 2>&1 ||
      { echo "FAIL: $provider in $mode: no answer to $message"; return 1; }
  done
}

# Everything Claude Code does runs without questions in these two modes; the others get what needs none.
opus=kaw-claude-a1/claude-opus-5-6
jobs=(
  "$opus|auto|kaw-all|look|/compact|again" "$opus|bypassPermissions|kaw-all" "$opus|default|kaw-read" "$opus|acceptEdits|kaw-read" "$opus|plan|kaw-read"
  "kaw-claude-a1/claude-sonnet-5-6|auto|kaw-all" "kaw-claude-a1/claude-fable-5-2|auto|kaw-all" "kaw-claude-a1/claude-haiku-5-5|auto|kaw-all"
  "kaw-claude-shared/shared|auto|kaw-all"
  "kaw-codex-shared/shared|full-access|go|again" "kaw-codex-a2/gpt-6.2-sol|auto-review|go|look|again"
  "opencode/litellm/shared|build|go|again" "opencode/kaw-a2/gpt-6.2-sol|build|go|again" "omp/litellm/shared|full|go|again"
)
export -f agent run
export name
printf '%s\n' "${jobs[@]}" | xargs -P 4 -d '\n' -I{} bash -c 'IFS="|" read -ra job <<<"$1"; agent "${job[@]}"' _ {} || failed=1

seen=$(run curl -fsS http://127.0.0.1:8999/_seen) || fail "the stand-in is gone: $(run tail -5 /tmp/kaw/standin.log)"
node() { docker exec -i "$name" node "$@"; }
node -e '
const { seen, refused } = JSON.parse(process.argv[1]);
const problems = new Set(refused.map((r) => `refused ${r.harness} on ${r.path} (${r.model}): ${r.why}`));
// What each has to have sent, or the check checks nothing.
const expected = {
  "claude-cli": ["safeguards", "effort of a message", "web search", "deferred tools", "found tools", "thoughts", "tool results", "image", "summary"],
  codex_cli_rs: ["tool results"], opencode: ["tool results"], omp: ["tool results"],
};
for (const [harness, features] of Object.entries(expected))
  for (const f of ["requests", ...features]) if (!seen[`${harness}: ${f}`]) problems.add(`${harness} sent no ${f}`);
console.log(JSON.stringify(seen));
for (const p of problems) console.log("FAIL: " + p);
process.exit(problems.size ? 1 : 0);' "$seen" || failed=1
[ -z "${2:-}" ] || docker cp "$name:/tmp/kaw/requests.jsonl" "$2"
[ -z "${failed:-}" ] || exit 1
echo "ok: the filter lets through what the harnesses send"
