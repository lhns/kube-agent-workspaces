"""LiteLLM with the chart's filter, and the vendors behind it, in one stand-in for check.sh.

The filter is the real one; every request it refuses is written down. The answers make each
harness go through what changes its requests: tool calls and their results, thoughts sent back,
a subagent, tools found by search, a web search, a summary of the conversation.
"""
import collections
import json
import pathlib
import sys
import threading
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

sys.path[:0] = [str(pathlib.Path(__file__).parent), str(pathlib.Path(__file__).parents[1] / "litellm")]
import filter_alone

CLAUDE = ["claude-opus-5-6", "claude-sonnet-5-6", "claude-fable-5-2", "claude-haiku-5-5"]
# The account's models as the controller registers them; "shared" and "gpt-6.2-sol" are others.
KAW_FILTER = filter_alone.load({m: "u/x/a1/" + m for m in CLAUDE}, {"u/x/a1/" + m: {"model": "anthropic/" + m, "api_key": "sk-ant-oat01-made-up"} for m in CLAUDE},
                               path=sys.argv[1])
LOCK = threading.Lock()
SEEN = collections.Counter()
REFUSED = []
# What passed, for test/litellm/unchanged.sh.
RECORD = pathlib.Path(sys.argv[2])

SHELL = "echo kaw > /tmp/kaw-made && rm /tmp/kaw-made"
READ = [("ToolSearch", {"query": "select:WebFetch,WebSearch", "max_results": 5}),
        ("Agent", {"description": "sub", "prompt": "kaw-sub", "subagent_type": "general-purpose"}),
        ("Read", {"file_path": "/etc/hostname"})]
CLAUDE_STEPS = {"kaw-read": READ, "kaw-all": [("Bash", {"command": SHELL, "description": "x"}), *READ, ("WebSearch", {"query": "kaw"})]}
# The shells of the other harnesses.
SHELLS = {"bash": {"command": SHELL, "description": "x"}, "exec_command": {"cmd": SHELL, "sandbox_permissions": "require_escalated", "justification": "x"}, "shell_command": {"command": SHELL},
          "shell": {"command": SHELL}}
USAGE = {"input_tokens": 1000, "output_tokens": 10, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0}


def new_id(prefix):
    return prefix + uuid.uuid4().hex[:20]


def features(path, body):
    """What of the requests this check is there for."""
    yield "requests"
    if path.endswith("count_tokens"):
        yield "count_tokens"
    if "safeguards" in body:
        yield "safeguards"
    if any(m.get("output_config") for m in body.get("messages", [])):
        yield "effort of a message"
    text = json.dumps(body)
    for name, sign in (("web search", '"web_search_2'),
                       ("found tools", '"tool_reference"'), ("deferred tools", '"defer_loading"'), ("thoughts", '"signature"'),
                       ("tool results", '"tool_result"'), ("tool results", '_call_output"'), ("tool results", '"role": "tool"'),
                       ("image", '"image/png"'), ("summary", "CRITICAL: Respond with TEXT ONLY")):
        if sign in text:
            yield name


def claude_step(body, subagent):
    """The next tool call of the script the task names, or None."""
    if not body.get("tools"):
        return None
    messages = [m["content"] for m in body["messages"] if isinstance(m["content"], list)]
    done = sum(b.get("type") == "tool_use" for m in messages for b in m)
    told = json.dumps([m for m in body["messages"] if m["role"] == "user"])
    script = next((s for name, s in CLAUDE_STEPS.items() if name in told), [])
    if subagent:
        script = [("Read", {"file_path": "/etc/hostname"})]
    # After a summary the task is only quoted.
    if "This session is being continued" in told:
        script = []
    return script[done] if done < len(script) else None


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def reply(self, status, data, kind="application/json"):
        data = data if isinstance(data, bytes) else json.dumps(data).encode()
        self.send_response(status)
        self.send_header("content-type", kind)
        self.send_header("content-length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def events(self, events, named=True):
        lines = [("event: %s\n" % e["type"] if named else "") + "data: " + json.dumps(e) + "\n\n" for e in events]
        self.reply(200, "".join(lines + ([] if named else ["data: [DONE]\n\n"])).encode(), "text/event-stream")

    def do_GET(self):
        if self.path == "/_seen":
            with LOCK:
                return self.reply(200, {"seen": SEEN, "refused": REFUSED})
        self.reply(200, {"object": "list", "data": []})

    def do_HEAD(self):
        self.reply(200, b"")

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("content-length") or 0))
        path, _, query = self.path.partition("?")
        harness = (self.headers.get("user-agent") or "?").split("/")[0].split()[0]
        why = filter_alone.refusal(KAW_FILTER, path, raw, query=query, headers=self.headers.items())
        body = json.loads(raw or b"{}")
        with LOCK:
            if why:
                REFUSED.append({"harness": harness, "path": path, "model": body.get("model"), "why": why})
            else:
                SEEN.update({"%s: %s" % (harness, f) for f in features(path, body)})
                headers = {k.lower(): v for k, v in self.headers.items() if k.lower().startswith(("anthropic-", "x-", "user-agent"))}
                with RECORD.open("a") as f:
                    f.write(json.dumps({"path": self.path, "headers": headers, "body": body}) + "\n")
        if why:
            return self.reply(400, {"type": "error", "error": {"type": "bad_request_error", "message": why}})
        if path.endswith("/count_tokens"):
            return self.reply(200, {"input_tokens": 1000})
        {"messages": self.anthropic, "responses": self.openai, "completions": self.chat}[path.rsplit("/", 1)[1]](body)

    def anthropic(self, body):
        usage, stop = dict(USAGE), "end_turn"
        blocks = [{"type": "thinking", "thinking": "hm", "signature": "c2ln"}]
        if any(t.get("name") == "web_search" for t in body.get("tools") or []):
            call = new_id("srvtoolu_")
            blocks = [{"type": "server_tool_use", "id": call, "name": "web_search", "input": {"query": "kaw"}},
                      {"type": "web_search_tool_result", "tool_use_id": call, "content": [
                          {"type": "web_search_result", "title": "T", "url": "https://example.com", "encrypted_content": "x", "page_age": None}]},
                      {"type": "text", "text": "found"}]
            usage["server_tool_use"] = {"web_search_requests": 1}
        elif step := claude_step(body, self.headers.get("x-claude-code-agent-id")):
            blocks.append({"type": "tool_use", "id": new_id("toolu_"), "name": step[0], "input": step[1]})
            stop = "tool_use"
        else:
            blocks.append({"type": "text", "text": "<summary>done</summary>"})
        extra = {}
        if body.get("safeguards"):
            verdicts = {b["id"]: {"type": "evaluated", "outcome": "not_flagged"} for b in blocks if b["type"] == "tool_use"}
            extra = {"safeguard_results": [{"type": "dangerous_tool_use", "status": {"type": "available", "tool_uses": verdicts}}]}
        message = {"id": new_id("msg_"), "type": "message", "role": "assistant", "model": body["model"], "stop_sequence": None}
        if not body.get("stream"):
            return self.reply(200, {**message, "content": blocks, "stop_reason": stop, "usage": usage, **extra})
        events = [{"type": "message_start", "message": {**message, "content": [], "stop_reason": None, "usage": usage}}]
        for i, block in enumerate(blocks):
            start, deltas = block, []
            if block["type"] == "text":
                start, deltas = {**block, "text": ""}, [{"type": "text_delta", "text": block["text"]}]
            elif block["type"] == "thinking":
                start = {**block, "thinking": "", "signature": ""}
                deltas = [{"type": "thinking_delta", "thinking": "hm"}, {"type": "signature_delta", "signature": block["signature"]}]
            elif "input" in block:
                start, deltas = {**block, "input": {}}, [{"type": "input_json_delta", "partial_json": json.dumps(block["input"])}]
            events.append({"type": "content_block_start", "index": i, "content_block": start})
            events += [{"type": "content_block_delta", "index": i, "delta": d} for d in deltas]
            events.append({"type": "content_block_stop", "index": i})
        self.events(events + [{"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None, **extra}, "usage": usage},
                              {"type": "message_stop"}])

    def openai(self, body):
        items = body["input"] if isinstance(body["input"], list) else []
        added = [t for i in items if i.get("type") == "additional_tools" for t in i["tools"]]
        tools = [t for g in (body.get("tools") or []) + added for t in (g.get("tools") or [g])]
        name = next((t["name"] for t in tools if t.get("name") in SHELLS), None)
        output = [{"type": "reasoning", "id": new_id("rs_"), "summary": [], "encrypted_content": "eA=="}]
        if any(str(i.get("type")).endswith("_call_output") for i in items) or not tools:
            output.append({"type": "message", "id": new_id("msg_"), "role": "assistant", "status": "completed",
                           "content": [{"type": "output_text", "text": "done", "annotations": []}]})
        elif any(t.get("type") == "custom" and t.get("name") == "exec" for t in tools):
            # Codex with its own newest models: one tool, which runs JavaScript.
            output.append({"type": "custom_tool_call", "id": new_id("ctc_"), "call_id": new_id("call_"), "name": "exec", "status": "completed",
                           "input": "await tools.exec_command(%s);" % json.dumps(SHELLS["exec_command"])})
        else:
            output.append({"type": "function_call", "id": new_id("fc_"), "call_id": new_id("call_"), "name": name, "status": "completed",
                           "arguments": json.dumps(SHELLS.get(name, {}))})
        answer = {"id": new_id("resp_"), "object": "response", "model": body["model"], "status": "completed", "output": output,
                  "usage": {"input_tokens": 1000, "output_tokens": 10, "total_tokens": 1010}}
        if not body.get("stream"):
            return self.reply(200, answer)
        self.events([{"type": "response.created", "response": {**answer, "status": "in_progress", "output": []}},
                     *({"type": "response.output_item.done", "output_index": i, "item": item} for i, item in enumerate(output)),
                     {"type": "response.completed", "response": answer}])

    def chat(self, body):
        names = [t["function"]["name"] for t in body.get("tools") or [] if t.get("type") == "function"]
        name = next((n for n in names if n in SHELLS), None)
        call = name and not any(m["role"] == "tool" for m in body["messages"])
        message = {"role": "assistant", "content": None if call else "done", "reasoning_content": "hm"}
        if call:
            message["tool_calls"] = [{"index": 0, "id": new_id("call_"), "type": "function",
                                      "function": {"name": name, "arguments": json.dumps(SHELLS[name])}}]
        answer = {"id": new_id("chatcmpl-"), "created": 1, "model": body["model"]}
        usage = {"prompt_tokens": 1000, "completion_tokens": 10, "total_tokens": 1010}
        finish = "tool_calls" if call else "stop"
        if not body.get("stream"):
            return self.reply(200, {**answer, "object": "chat.completion", "usage": usage,
                                    "choices": [{"index": 0, "message": message, "finish_reason": finish}]})
        chunk = {**answer, "object": "chat.completion.chunk"}
        self.events([{**chunk, "choices": [{"index": 0, "delta": message, "finish_reason": None}]},
                     {**chunk, "choices": [{"index": 0, "delta": {}, "finish_reason": finish}]},
                     {**chunk, "choices": [], "usage": usage}], named=False)


ThreadingHTTPServer(("127.0.0.1", 8999), Handler).serve_forever()
