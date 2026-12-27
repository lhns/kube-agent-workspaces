"""Fake OpenAI-compatible provider. It never leaves the test network.

It offers chat completions only; other paths are logged and get 404.

A task marked [tool] with tools in the request is answered with a tool call, then with its result.
A marker in the last user message picks the behaviour of one request:
[nousage] no usage at all, [midfail] drop the connection halfway, [stall] stop sending halfway,
[slow] 20 chunks over about 5 s, [long] 480 over about 2 minutes, [fail] HTTP 500, [echo] HTTP 400 that quotes the message.
A key with "refused" in it gets 401, the model "gone" 404.
GET /_log returns what was received and sent, POST /_reset clears it.
"""
import json
import select
import ssl
import sys
import threading
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

# DeepSeek's usage shape: prompt_tokens includes the cache hits, completion_tokens the reasoning.
USAGE = {
    "prompt_tokens": 10000,
    "completion_tokens": 2000,
    "total_tokens": 12000,
    "prompt_cache_hit_tokens": 6000,
    "prompt_cache_miss_tokens": 4000,
    "prompt_tokens_details": {"cached_tokens": 6000},
    "completion_tokens_details": {"reasoning_tokens": 500},
}
LOG = []
LOCK = threading.Lock()


def text_of(message):
    content = message.get("content")
    if isinstance(content, list):
        return " ".join(p.get("text", "") for p in content if isinstance(p, dict))
    return content or ""


HELLO = "Hello from the mock."
# The shell of Claude Code and of Codex, and what each is asked to run.
# The shells of OpenCode and omp are both "bash".
SHELL = {"Bash": {"command": "echo kaw-tool-ran"}, "exec_command": {"cmd": "echo kaw-tool-ran"},
         "bash": {"command": "echo kaw-tool-ran", "description": "prints"}}
SHELL["shell"] = SHELL["bash"]


def tool_turn(tools, messages, users):
    """For a task marked [tool]: a call of a tool, and after its result a text quoting it."""
    if not tools or not any("[tool]" in u for u in users):
        return None, HELLO
    results = [text_of(m) for m in messages if m.get("role") == "tool"]
    if results:
        return None, "The tool said: " + results[-1][:200]
    names = [t.get("function", {}).get("name") for t in tools]
    name = next((n for n in names if n in SHELL), names[0])
    return {"id": "call_" + uuid.uuid4().hex[:24], "type": "function",
            "function": {"name": name, "arguments": json.dumps(SHELL.get(name, {"a": 1}))}}, HELLO


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def reply(self, status, body):
        data = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path == "/_log":
            with LOCK:
                return self.reply(200, LOG)
        self.reply(200, {"object": "list", "data": []})

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/_reset":
            with LOCK:
                LOG.clear()
            return self.reply(200, {})
        try:
            req = json.loads(raw or b"{}")
        except ValueError:
            req = {}
        messages = req.get("messages", [])
        users = [text_of(m) for m in messages if m.get("role") == "user"]
        marker = users[-1] if users else ""
        stream = bool(req.get("stream"))
        entry = {
            "time": time.time(), "path": self.path, "model": req.get("model"), "stream": stream,
            "stream_options": req.get("stream_options"), "max_tokens": req.get("max_tokens"),
            "max_completion_tokens": req.get("max_completion_tokens"), "tools": len(req.get("tools") or []), "auth": self.headers.get("Authorization"),
            "fields": sorted(req), "marker": marker[-80:], "chunks_sent": 0, "usage_sent": False, "peer_closed": False, "done": False,
        }
        with LOCK:
            LOG.append(entry)
        if "refused" in (self.headers.get("Authorization") or "") + (self.headers.get("x-api-key") or ""):
            return self.reply(401, {"error": {"message": "mock: bad key", "type": "authentication_error"}})
        if req.get("model") == "gone":
            return self.reply(404, {"error": {"message": "mock: no such model", "type": "not_found_error"}})
        # Only chat completions, as at many servers: LiteLLM must translate the other formats.
        if not self.path.endswith("/chat/completions"):
            return self.reply(404, {"error": {"message": "mock: no such path", "type": "invalid_request_error"}})
        # Unique, as at a real provider: LiteLLM names its spend log row after it.
        req["_id"] = "chatcmpl-" + uuid.uuid4().hex
        if "[fail]" in marker:
            return self.reply(500, {"error": {"message": "mock failure", "type": "server_error"}})
        if "[echo]" in marker:
            return self.reply(400, {"error": {"message": "cannot take: " + marker, "type": "invalid_request_error"}})
        usage = None if "[nousage]" in marker else USAGE
        call, text = tool_turn(req.get("tools") or [], messages, users)
        if not stream:
            if "[slow]" in marker:
                time.sleep(5)
            body = {
                "id": req["_id"], "object": "chat.completion", "created": int(time.time()), "model": req.get("model"),
                "choices": [{"index": 0, "finish_reason": "tool_calls" if call else "stop",
                             "message": {"role": "assistant", "content": None if call else text,
                                         **({"tool_calls": [call]} if call else {})}}],
            }
            if usage:
                body["usage"] = usage
            entry["usage_sent"], entry["done"] = bool(usage), True
            return self.reply(200, body)
        try:
            self.stream(req, marker, usage, entry, call, text)
        except OSError:
            entry["peer_closed"] = True
            self.close_connection = True

    def chunk(self, data):
        self.wfile.write(b"%x\r\n%s\r\n" % (len(data), data))
        self.wfile.flush()

    def event(self, req, choices, **extra):
        body = {"id": req["_id"], "object": "chat.completion.chunk", "created": int(time.time()),
                "model": req.get("model"), "choices": choices, **extra}
        self.chunk(b"data: " + json.dumps(body).encode() + b"\n\n")

    def pause(self, seconds):
        """Sleep, but notice the other side closing the connection."""
        if select.select([self.connection], [], [], seconds)[0] and not self.connection.recv(1, 2):  # MSG_PEEK
            raise ConnectionResetError

    def stream(self, req, marker, usage, entry, call, text):
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()
        count = 480 if "[long]" in marker else 20 if "[slow]" in marker else 4
        deltas = ["word%d " % i for i in range(count)] if text == HELLO else [text]
        deltas = [{"role": "assistant", "content": d} for d in deltas]
        if call:
            # With thoughts, so that the harness has them to send back.
            deltas = [{"role": "assistant", "reasoning_content": "thinking"},
                      {"role": "assistant", "tool_calls": [{"index": 0, **call}]}]
        for i, delta in enumerate(deltas):
            self.event(req, [{"index": 0, "delta": delta, "finish_reason": None}])
            entry["chunks_sent"] += 1
            if i == 1 and "[midfail]" in marker:
                self.close_connection = True  # no terminating chunk
                return
            if i == 1 and "[stall]" in marker:
                self.pause(600)
            if "[slow]" in marker or "[long]" in marker:
                self.pause(0.25)
        self.event(req, [{"index": 0, "delta": {}, "finish_reason": "tool_calls" if call else "stop"}])
        # Like the real APIs: usage only if asked for.
        if usage and (req.get("stream_options") or {}).get("include_usage"):
            self.event(req, [], usage=usage)
            entry["usage_sent"] = True
        self.chunk(b"data: [DONE]\n\n")
        self.wfile.write(b"0\r\n\r\n")
        entry["done"] = True


if __name__ == "__main__":
    ThreadingHTTPServer.request_queue_size = 100
    server = ThreadingHTTPServer(("0.0.0.0", int(sys.argv[1]) if len(sys.argv) > 1 else 8000), Handler)
    if len(sys.argv) > 3:  # PORT CERTIFICATE KEY
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.load_cert_chain(sys.argv[2], sys.argv[3])
        server.socket = tls.wrap_socket(server.socket, server_side=True)
    server.serve_forever()
