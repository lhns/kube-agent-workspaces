#!/usr/bin/env bash
# Does the setup's example of instructions reach Claude Code, Codex, OpenCode and omp, started by
# Paseo and by the second interface's server, and does a change reach the next chat (ADR 0046)?
# The setup is laid out by the image's own helper; standin.py plays the models and writes down what
# each agent sends. No network, no LiteLLM, no account. Runs before a new version of an agent is
# published, as check.sh and second-ui.sh do.
# Usage: test/harness-requests/my-setup.sh <sandbox image of the second interface>
# KAW_TEST_NAME names the container.
set -euo pipefail
export MSYS_NO_PATHCONV=1
image=${1:?image}
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })
name=${KAW_TEST_NAME:-kaw-my-setup}
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
fail() { echo "FAIL: $*" >&2; docker logs --tail 20 "$name" 2>&1 | cut -c1-300 >&2 || true; exit 1; }
run() { docker exec -w /workspace "$name" "$@"; }

model() { printf '{"name":"%s","contextWindow":1000000,"maxOutputTokens":128000}' "$1"; }
accounts='[{"id":"a1","label":"Claude","atAnthropic":true,"harnesses":["claude"],"key":"sk-a1","models":['"$(model claude-sonnet-5-6)]},"
accounts+='{"id":"a2","label":"OpenAI","harnesses":["codex","opencode","omp"],"key":"sk-a2","models":['"$(model gpt-6.2-sol)]}]"
docker rm -f "$name" >/dev/null 2>&1 || true
docker create --name "$name" --network none --cpus 2 --memory 4g --user 1000:1000 --cap-drop ALL --security-opt no-new-privileges \
  -e PASEO_SERVER_ID=srv_test -e LITELLM_BASE_URL=http://127.0.0.1:8999/v1 -e LITELLM_API_KEY=sk-shared -e "KAW_ACCOUNTS=$accounts" \
  -e KAW_SETUP_FILE=/tmp/setup.json "$image" >/dev/null

# The setup as the platform writes it: the example of the page with its three links, and a skill,
# each with a word to look for.
cat >"${TMPDIR:-/tmp}/$name.js" <<'JS'
const fs = require("fs");
const word = process.argv[2];
const example = fs.readFileSync("/tmp/example.md", "utf8");
const link = (to) => ({ link: to });
const files = {
  ".claude/CLAUDE.md": { content: `${example}- The word is ${word}-text.\n` },
  ".codex/AGENTS.md": link(".claude/CLAUDE.md"),
  ".omp/agent/AGENTS.md": link(".claude/CLAUDE.md"),
  ".agents/skills": link(".claude/skills"),
  ".claude/skills/kaw-word/SKILL.md": { content: `---\nname: kaw-word\ndescription: The word is ${word}-skill.\n---\nSay it.\n` },
};
const version = require("crypto").createHash("md5").update(word).digest("hex");
fs.writeFileSync("/tmp/setup.new", JSON.stringify({ version, files }));
fs.renameSync("/tmp/setup.new", "/tmp/setup.json");
JS
into=$(cd "${TMPDIR:-/tmp}" && { pwd -W 2>/dev/null || pwd; })
docker cp "$into/$name.js" "$name:/tmp/write-setup.js"
rm "${TMPDIR:-/tmp}/$name.js"
docker cp "$here/../internal/gateway/setup-example.md" "$name:/tmp/example.md"
docker start "$name" >/dev/null
run mkdir -p /tmp/kaw/harness-requests /tmp/kaw/litellm
docker cp "$here/harness-requests/standin.py" "$name:/tmp/kaw/harness-requests/standin.py"
docker cp "$here/litellm/filter_alone.py" "$name:/tmp/kaw/litellm/filter_alone.py"
docker cp "$here/../charts/kube-agent-workspaces/files/kaw_filter.py" "$name:/tmp/kaw/kaw_filter.py"
docker exec -d "$name" sh -c 'python3 /tmp/kaw/harness-requests/standin.py /tmp/kaw/kaw_filter.py /tmp/kaw/requests.jsonl 2>/tmp/kaw/standin.log'
within() { for _ in $(seq "$1"); do "${@:2}" >/dev/null 2>&1 && return 0; sleep 2; done; return 1; }
within 60 run paseo provider ls || fail "no Paseo"
within 90 run curl -fsS -m 3 http://127.0.0.1:3773/.well-known/t3/environment || fail "no second server"
run sh -c 'git init -q . && git -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m t'
t3() { run timeout 150 /opt/second-ui/t3 "$@"; }
t3 project add /workspace --title Check >/dev/null || fail "no project"

# The helper is there only once a setup is: as the platform's first one arrives in a running sandbox.
run node /tmp/write-setup.js first
# The start's loop looks every 2 s, the helper every second.
within 20 run sh -c 'grep -q first-text "$HOME/.codex/AGENTS.md"' || fail "the setup isn't laid out"

# chats WORD: a new chat of every agent in both interfaces, then each must have sent the
# instructions and the skill's description with that word.
chats() {
  local word=$1 agent
  run rm -f /tmp/kaw/requests.jsonl
  for agent in "kaw-claude-a1/claude-sonnet-5-6 auto" "kaw-codex-a2/gpt-6.2-sol full-access" "opencode/kaw-a2/gpt-6.2-sol build" "omp/kaw-a2/gpt-6.2-sol full"; do
    run timeout 120 paseo run -q --provider "${agent% *}" --mode "${agent#* }" go >/dev/null 2>&1 || echo "Paseo: ${agent% *} didn't finish"
  done
  sent "$word" Paseo
  run rm -f /tmp/kaw/requests.jsonl
  for agent in "kaw-claude-a1 claude-sonnet-5-6" "kaw-codex-a2 gpt-6.2-sol" "kaw-opencode kaw-a2/gpt-6.2-sol" "kaw-omp-a2 kaw-a2/gpt-6.2-sol"; do
    t3 thread start /workspace go --provider "${agent% *}" --model "${agent#* }" >/dev/null 2>&1 || echo "T3: ${agent% *} didn't start"
  done
  sent "$word" T3
}
# Which agent sent a request, by its user agent and path.
arrived='
const [word] = process.argv.slice(1);
const lines = require("fs").readFileSync("/tmp/kaw/requests.jsonl", "utf8").trim().split("\n").map(JSON.parse);
const got = {};
for (const { path, headers, body } of lines) {
  const by = headers["user-agent"] ?? headers["User-Agent"] ?? "";
  const agent = /^claude-cli/i.test(by) ? "claude" : /opencode/i.test(by) ? "opencode" : /^omp|oh-my-pi/i.test(by) ? "omp" : path.includes("/responses") ? "codex" : by;
  const text = JSON.stringify(body);
  for (const what of ["text", "skill"]) if (text.includes(`${word}-${what}`)) got[`${agent} ${what}`] = true;
}
const missing = ["claude", "codex", "opencode", "omp"].flatMap((a) => [`${a} text`, `${a} skill`]).filter((k) => !got[k]);
if (missing.length) {
  console.log(`not sent: ${missing.join(", ")}; senders: ${[...new Set(lines.map((l) => `${l.headers["user-agent"]} ${l.path}`))].join(" | ")}`);
  // Which skills Codex lists.
  for (const { path, headers, body } of lines) {
    if (!path.includes("/responses") || !Array.isArray(body.input)) continue;
    const texts = body.input.flatMap((i) => (Array.isArray(i.content) ? i.content.map((c) => `${i.role}: ${c.text}`) : []));
    const skills = texts.flatMap((t) => t.split("\n")).filter((l) => /\(file: |skills_instructions|Available skills|kaw-word|\/skills/.test(l));
    console.log(`${headers["user-agent"]}: ${skills.slice(0, 20).map((l) => l.slice(0, 200)).join("\n") || "no skill listed"}`);
  }
}
process.exit(missing.length ? 1 : 0);'
sent() {
  if within 60 run node -e "$arrived" "$1"; then
    echo "ok: $2: the instructions and the skill ($1) reached all four agents"
  else
    echo "FAIL: $2, $1: $(run node -e "$arrived" "$1" 2>&1 | head -c 6000)"
    run sh -c 'cd; ls -ld .agents .agents/skills .codex .codex/skills .claude/skills/*; ls .agents/skills/ .codex/skills/' || true
    failed=1
  fi
}

# OpenCode asks the user in the second server's default mode, which nobody answers here.
run node -e 'const fs=require("fs"),f=process.env.HOME+"/.t3/userdata/settings.json",s=JSON.parse(fs.readFileSync(f));s.defaultRuntimeMode="full-access";fs.writeFileSync(f,JSON.stringify(s))'
chats first
run node /tmp/write-setup.js changed
within 10 run sh -c 'grep -q changed-text "$HOME/.codex/AGENTS.md"' || fail "the change isn't laid out"
chats changed
if [ -n "${failed:-}" ]; then
  # Is it that a Codex which was running before the skill arrived doesn't see it?
  echo "a new codex process lists: $(run sh -c 'codex debug prompt-input go 2>&1 | grep -o "kaw-word[^\\]\{0,80\}" | head -3')"
  echo "after a restart of the sandbox:"
  docker restart -t 5 "$name" >/dev/null
  run node /tmp/write-setup.js changed
  docker exec -d "$name" sh -c 'python3 /tmp/kaw/harness-requests/standin.py /tmp/kaw/kaw_filter.py /tmp/kaw/requests.jsonl 2>/tmp/kaw/standin.log'
  within 60 run paseo provider ls
  within 90 run curl -fsS -m 3 http://127.0.0.1:3773/.well-known/t3/environment
  within 20 run sh -c 'grep -q changed-text "$HOME/.codex/AGENTS.md"'
  chats changed
  fail "see above"
fi
