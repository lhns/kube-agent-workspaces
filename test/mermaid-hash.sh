#!/usr/bin/env bash
# The gateway's policy allows the script of Paseo's Mermaid frame by its hash. Checks that the
# pinned release still has that script. Needs COMMIT, as in .github/workflows/paseo.yaml.
set -euo pipefail
cd "$(dirname "$0")/.."
file=packages/app/src/components/markdown/fence/mermaid/runtime/html.gen.ts
want=$(sed -n "s/.*mermaidFrameScript = \"'sha256-\(.*\)'\"$/\1/p" internal/gateway/policy.go)
got=$(curl -fsSL --retry 5 --retry-all-errors "https://raw.githubusercontent.com/getpaseo/paseo/${COMMIT:?}/$file" | python3 -c '
import base64, hashlib, json, re, sys
source = sys.stdin.buffer.read().decode("utf-8")
start = source.index("mermaidRuntimeHtml = ") + len("mermaidRuntimeHtml = ")
page = json.loads(source[start:source.rindex(";")])
print(" ".join(base64.b64encode(hashlib.sha256(s.encode()).digest()).decode() for s in re.findall(r"<script>([\s\S]*?)</script>", page)))
')
[ -n "$want" ] && [ "$got" = "$want" ] || {
  echo "FAIL: mermaidFrameScript in internal/gateway/policy.go is '$want', Paseo's frame has '$got'"
  exit 1
}
echo PASS
