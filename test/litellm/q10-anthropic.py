"""A fake Anthropic API for question 10. Logs headers and body; a marker picks an error."""
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

LOG = []
ERRORS = {
    "[429]": (429, "rate_limit_error", "You've reached your usage limit. Resets 3pm (made-up)."),
    "[401]": (401, "authentication_error", "OAuth token has expired. Please run /login (made-up)."),
}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def reply(self, status, body, headers=()):
        data = json.dumps(body).encode()
        self.send_response(status)
        for name, value in (("Content-Type", "application/json"), ("Content-Length", str(len(data))), *headers):
            self.send_header(name, value)
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.reply(200, LOG)

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/_reset":
            LOG.clear()
            return self.reply(200, {})
        body = json.loads(raw)
        LOG.append({"path": self.path, "headers": {k.lower(): v for k, v in self.headers.items()}, "body": body})
        for marker, (status, kind, message) in ERRORS.items():
            if marker in json.dumps(body["messages"][-1]):
                return self.reply(status, {"type": "error", "error": {"type": kind, "message": message}},
                                  [("retry-after", "3600")] if status == 429 else [])
        self.reply(200, {"id": "msg_%d" % len(LOG), "type": "message", "role": "assistant", "model": body["model"],
                         "content": [{"type": "text", "text": "Hello from the fake Anthropic."}],
                         "stop_reason": "end_turn", "stop_sequence": None,
                         "usage": {"input_tokens": 100, "output_tokens": 10}})


ThreadingHTTPServer(("0.0.0.0", 8000), Handler).serve_forever()
