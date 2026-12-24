"""Question 10e: a setup-token (made up) as an anthropic/ deployment's key. Needs
q10-anthropic.py listening as kaw-llm-anthropic."""
import time

from lib import *

TOKEN = "sk-ant-oat01-" + "made-up-" * 8
FAKE = "kaw-llm-anthropic"
name = "u/x/acc/claude-%d" % time.time()
status, body = api("POST", "/model/new", {"model_name": name, "litellm_params": {
    "model": "anthropic/claude-opus-5-5", "api_base": "http://%s:8000" % FAKE, "api_key": TOKEN}})
print("model/new", status, "" if status == 200 else body)
key = new_key(models=[name], allowed_routes=["/v1/messages", "/v1/chat/completions", "/v1/responses"])
BETA = "claude-code-20250219,interleaved-thinking-2025-05-14,effort-2025-11-24,context-management-2025-06-27"
sent = {
    "model": name, "max_tokens": 64, "stream": False,
    "system": [{"type": "text", "text": "be brief", "cache_control": {"type": "ephemeral", "ttl": "1h"}}],
    "messages": [{"role": "user", "content": [{"type": "text", "text": "hi", "cache_control": {"type": "ephemeral"}}]}],
    "tools": [{"name": "add", "description": "adds", "input_schema": {"type": "object", "properties": {}}}],
    "thinking": {"type": "adaptive"}, "output_config": {"effort": "high"},
    "context_management": {"edits": [{"type": "clear_thinking_20251015", "keep": "all"}]},
    "metadata": {"user_id": "q10"},
}


def fake_log():
    return mock_log(FAKE)


def ask(marker, path="/v1/messages?beta=true", body=sent):
    mock_reset(FAKE)
    if marker:
        body = {**body, "messages": [{"role": "user", "content": marker}]}
    status, headers, text = request("POST", path, key, body, headers={"anthropic-beta": BETA,
                                                                      "anthropic-version": "2023-06-01"})
    return status, headers, text


status, _, text = ask(None)
print("answer", status, text[:200])
got = fake_log()[0]
h, b = got["headers"], got["body"]
print("path", got["path"])
print("authorization is the token as bearer:", h.get("authorization") == "Bearer " + TOKEN, "| x-api-key:", "x-api-key" in h)
print("anthropic-beta:", h.get("anthropic-beta"))
for field in ("system", "tools", "thinking", "output_config", "context_management", "metadata", "messages"):
    print("%-20s %s" % (field, "same" if b.get(field) == sent[field] else "CHANGED: " + json.dumps(b.get(field))[:300]))
print("added:", sorted(set(b) - set(sent)), "dropped:", sorted(set(sent) - set(b)))
for path, body in (("/v1/chat/completions", {"model": name, "messages": [{"role": "user", "content": "hi"}]}),
                   ("/v1/responses", {"model": name, "input": "hi"})):
    status, _, text = ask(None, path, body)
    print(path, status, [(e["path"], e["headers"].get("authorization") == "Bearer " + TOKEN) for e in fake_log()],
          "" if status == 200 else text[:200])
for marker in ("[429]", "[401]"):
    for attempt in (1, 2):
        status, headers, text = ask(marker)
        print(marker, "attempt", attempt, "->", status, "retry-after=%s" % headers.get("retry-after"),
              "calls at provider:", len(fake_log()), text[:300])
    status, _, text = ask(None)
    print("a good call right after", marker, "->", status, "" if status == 200 else text[:200])
