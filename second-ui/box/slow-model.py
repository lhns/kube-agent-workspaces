# A stand-in model for test.sh, on chat completions: an answer to a message with "SLOW" in it takes
# 40 s, long enough to change the accounts meanwhile.
import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("content-length") or 0)) or b"{}")
        self.send_response(200)
        self.send_header("content-type", "text/event-stream")
        self.end_headers()

        def send(delta, finish=None):
            chunk = {"id": "c", "object": "chat.completion.chunk", "created": 1, "model": body.get("model"),
                     "choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}
            self.wfile.write(("data: %s\n\n" % json.dumps(chunk)).encode())
            self.wfile.flush()

        send({"role": "assistant", "content": "begin "})
        # Only the chat itself, which has tools: not the title.
        if "SLOW" in json.dumps(body.get("messages", [])) and body.get("tools"):
            for _ in range(40):
                time.sleep(1)
                send({"content": "."})
        send({"content": " END"})
        send({}, "stop")
        self.wfile.write(b"data: [DONE]\n\n")


ThreadingHTTPServer(("127.0.0.1", 8999), Handler).serve_forever()
