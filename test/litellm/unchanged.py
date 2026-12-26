"""Does LiteLLM pass the harnesses' requests on as they are, and the vendor's answers back?
Run by unchanged.sh in the client container, where this is the vendor too. Reads the requests that
test/harness-requests/check.sh recorded."""
import collections
import sys
import threading
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from lib import *

ROUTES = ["/chat/completions", "/v1/chat/completions", "/models", "/v1/models",
          "/v1/messages", "/v1/messages/count_tokens", "/v1/responses"]
CLAUDE = {  # with the prices the controller sends for those LiteLLM's list lacks
    "claude-opus-5-6": (4, 20, 5, 8, 0.2), "claude-sonnet-5-6": (2, 10, 2.5, 4, 0.1), "claude-fable-5-2": None, "claude-haiku-5-5": None}
ARRIVED = []
SENT = []
USAGE = {"input_tokens": 1000, "output_tokens": 10}


class Vendor(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["content-length"])))
        ARRIVED.append({"path": self.path, "beta": self.headers.get("anthropic-beta") or "", "body": body})
        kind, answer = "application/json", self.answer(body)
        if body.get("stream") and isinstance(answer, list):
            kind = "text/event-stream"
            data = "".join("event: %s\ndata: %s\n\n" % (e["type"], json.dumps(e)) if "type" in e else "data: %s\n\n" % json.dumps(e) for e in answer)
            data += "" if "type" in answer[0] else "data: [DONE]\n\n"
        else:
            data = json.dumps(answer)
        SENT.append(data)
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(data.encode())))
        self.end_headers()
        self.wfile.write(data.encode())

    def answer(self, body):
        if self.path.split("?")[0].endswith("/count_tokens"):
            return {"input_tokens": 1000}
        name = uuid.uuid4().hex
        if self.path.split("?")[0].endswith("/responses"):
            answer = {"id": "resp_" + name, "object": "response", "created_at": 1, "status": "completed", "model": body["model"], "output": [],
                      "usage": {**USAGE, "total_tokens": 1010}}
            return [{"type": "response.completed", "response": answer}] if body.get("stream") else answer
        if self.path.endswith("/chat/completions"):
            usage = {"prompt_tokens": 1000, "completion_tokens": 10, "total_tokens": 1010}
            answer = {"id": name, "created": 1, "model": body["model"]}
            if not body.get("stream"):
                return {**answer, "object": "chat.completion", "usage": usage,
                        "choices": [{"index": 0, "message": {"role": "assistant", "content": "a"}, "finish_reason": "stop"}]}
            answer["object"] = "chat.completion.chunk"
            return [{**answer, "choices": [{"index": 0, "delta": {"role": "assistant", "content": "a"}, "finish_reason": "stop"}]},
                    {**answer, "choices": [], "usage": usage}]
        # A tool call and its verdict, as in auto mode, or a search.
        searches = any(str(t.get("type")).startswith("web_search") for t in body.get("tools") or [])
        call = {"type": "tool_use", "id": "toolu_" + name, "name": "Bash", "input": {}}
        if searches:
            call = {"type": "server_tool_use", "id": "srvtoolu_" + name, "name": "web_search", "input": {}}
        verdict = {"safeguard_results": [{"type": "dangerous_tool_use", "status": {"type": "available", "tool_uses": {
            call["id"]: {"type": "evaluated", "outcome": "flagged", "explanation": "x"}}}}]} if "safeguards" in body else {}
        usage = {**USAGE, **({"server_tool_use": {"web_search_requests": 2}} if searches else {})}
        message = {"id": "msg_" + name, "type": "message", "role": "assistant", "model": body["model"], "stop_sequence": None}
        if not body.get("stream"):
            return {**message, "content": [call], "stop_reason": "tool_use", "usage": usage, **verdict}
        return [{"type": "message_start", "message": {**message, "content": [], "stop_reason": None, "usage": usage}},
                {"type": "content_block_start", "index": 0, "content_block": call},
                {"type": "content_block_stop", "index": 0},
                {"type": "message_delta", "delta": {"stop_reason": "tool_use", "stop_sequence": None, **verdict}, "usage": usage},
                {"type": "message_stop"}]


def differences(sent, arrived, at=""):
    if isinstance(sent, dict) and isinstance(arrived, dict):
        return [d for k in sorted({*sent, *arrived}) for d in (
            differences(sent[k], arrived[k], at + "." + k) if k in sent and k in arrived else
            [at + "." + k + (" lost" if k in sent else " added")])]
    if isinstance(sent, list) and isinstance(arrived, list) and len(sent) == len(arrived):
        return [d for a, b in zip(sent, arrived) for d in differences(a, b, at + "[]")]
    return [] if sent == arrived else ["%s changed: %s -> %s" % (at, str(sent)[:60], str(arrived)[:60])]


def deploy(name, model, base, prices=None, **extra):
    params = {"model": model, "api_base": "http://kaw-llm-mock:9000" + base, "api_key": "sk-made-up", "num_retries": 0, "cooldown_time": 0} | extra
    if prices:
        params.update(zip(("input_cost_per_token", "output_cost_per_token", "cache_creation_input_token_cost",
                           "cache_creation_input_token_cost_above_1hr", "cache_read_input_token_cost"), (p / 1e6 for p in prices)))
        params["search_context_cost_per_query"] = {"search_context_size_" + s: 0.01 for s in ("low", "medium", "high")}
    status, body = api("POST", "/model/new", {"model_name": name, "model_info": {"id": name.replace("/", "_")}, "litellm_params": params})
    assert status == 200, body


def key(**models):
    return new_key(user_id="x.own", models=list(models.values()), aliases=models, allowed_routes=ROUTES)


failed = False


def check(ok, what):
    global failed
    failed |= not ok
    print("ok  " if ok else "FAIL", what, flush=True)


threading.Thread(target=ThreadingHTTPServer(("0.0.0.0", 9000), Vendor).serve_forever, daemon=True).start()
api("POST", "/user/new", {"user_id": "x.own", "user_role": "internal_user", "auto_create_key": False})
for name, prices in CLAUDE.items():
    deploy("u/x/a1/" + name, "anthropic/" + name, "", prices)
deploy("u/x/a2/gpt-6.2-sol", "openai/gpt-6.2-sol", "/v1")
deploy("shared", "custom_openai/shared", "/v1", (1, 1, 1, 1, 1))
deploy("shared-claude", "anthropic/claude-opus-5-6", "", CLAUDE["claude-opus-5-6"])
KEYS = {**dict.fromkeys(CLAUDE, key(**{m: "u/x/a1/" + m for m in CLAUDE})), "gpt-6.2-sol": key(**{"gpt-6.2-sol": "u/x/a2/gpt-6.2-sol"}),
        "shared": new_key(user_id="x.own", models=["shared", "shared-claude"], allowed_routes=ROUTES)}

found, counts = collections.Counter(), collections.Counter()
for line in open("/tmp/requests.jsonl"):
    r = json.loads(line)
    model, path = r["body"].get("model"), r["path"].split("?")[0]
    if model not in KEYS:
        continue
    kind = "%s with %s" % (path, model if model in ("shared", "gpt-6.2-sol") else "a Claude account")
    before = len(ARRIVED)
    status, _, text = request("POST", r["path"], KEYS[model], r["body"], headers=r["headers"])
    counts[kind] += 1
    if status != 200:
        found[kind, "%s %s" % (status, text[:200])] += 1
    elif len(ARRIVED) > before:
        arrived = ARRIVED[-1]
        if model in CLAUDE or path != "/v1/messages":
            found.update((kind, d) for d in set(differences(r["body"], arrived["body"])))
        else:  # translated to another format, which must not get what is Anthropic's alone
            found.update((kind, "arrived: " + f) for f in ("safeguards", "output_config") if '"%s"' % f in json.dumps(arrived["body"]))
        if path == "/v1/messages" and model in CLAUDE:
            for beta in set((r["headers"].get("anthropic-beta") or "").split(",")) - set(arrived["beta"].split(",")):
                found[kind, "beta lost: " + beta] += 1
            if [json.loads(l[6:]) for l in text.splitlines() if l.startswith("data: ")] != [
                    json.loads(l[6:]) for l in SENT[-1].splitlines() if l.startswith("data: ")] if r["body"].get("stream") else (
                    differences(json.loads(SENT[-1]), json.loads(text))):
                found[kind, "the answer changed: %s" % text[-300:]] += 1
for kind, n in counts.items():
    mine = {d: k for (of, d), k in found.items() if of == kind}
    # OpenAI's formats go through LiteLLM's own models of them; what that does is only shown.
    check(not mine or "messages" not in kind and not any(d[:3].isdigit() for d in mine), "%d requests to %s: %s" % (n, kind, mine or "nothing lost or changed" if "Claude" in kind or "messages" not in kind else mine or "translated"))
check(counts["/v1/messages with a Claude account"] > 20, "enough requests")

search = {"max_tokens": 9, "messages": [{"role": "user", "content": "a"}], "tools": [{"type": "web_search_20250305", "name": "web_search", "max_uses": 8}]}
spent = {}
for model in CLAUDE:
    for stream in (False, True):
        k = key(**{model: "u/x/a1/" + model})
        plain = key(**{model: "u/x/a1/" + model})
        status = [request("POST", "/v1/messages", a, {**search, "model": model, "stream": stream, **b})[0] for a, b in ((k, {}), (plain, {"tools": []}))]
        spent[model, stream] = k, plain, status
for (model, stream), (k, plain, status) in spent.items():
    cost = settled_spend(k, quiet=12) - settled_spend(plain, quiet=1)
    check(status == [200, 200] and abs(cost - 0.02) < 1e-9, "two searches with %s, stream %s: %s, $%s" % (model, stream, status, round(cost, 6)))
# Covered by a subscription, whatever LiteLLM's list says; with a key only where a search has a price.
for name, model, secret, wanted in (("plan", "claude-haiku-4-5", "sk-ant-oat01-made-up", 200), ("no-price", "claude-haiku-4-5", "sk-made-up", 400),
                                    ("free", "claude-never-heard-of", "sk-made-up", 400)):
    deploy("u/x/a3/" + name, "anthropic/" + model, "", **{"api_key": secret, **({"input_cost_per_token": 0, "output_cost_per_token": 0} if name == "free" else {})})
    status = request("POST", "/v1/messages", key(**{name: "u/x/a3/" + name}), {**search, "model": name})[0]
    check(status == wanted, "a search with %s, %s: %s" % (model, name, status))
# LiteLLM has a list of beta names; the next Claude Code sends one that isn't on it.
request("POST", "/v1/messages", KEYS["claude-opus-5-6"], {**search, "tools": [], "model": "claude-opus-5-6"}, headers={"anthropic-beta": "kaw-unheard-2030-01-01"})
check("kaw-unheard-2030-01-01" in ARRIVED[-1]["beta"], "an unknown beta name arrives: " + ARRIVED[-1]["beta"])
for model in ("shared", "shared-claude"):
    before = len(ARRIVED)
    status, _, text = request("POST", "/v1/messages", KEYS["shared"], {**search, "model": model})
    check(status == 400 and "web search with this model" in text and len(ARRIVED) == before, "a search with %s: %s" % (model, status))
status, _, text = request("POST", "/v1/messages", KEYS["shared"], {**search, "model": "u/x/a1/claude-opus-5-6"})
check(status in (401, 403), "a search with another's model: %s" % status)
sys.exit(failed)
