# The server a sandbox would send data to (test/browser-safety.sh): it remembers what it was
# asked for, and /hits says what.
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

hits = []


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/hits":
            kind, body = "application/json", json.dumps(hits)
        else:
            hits.append(self.path)
            kind, body = "image/svg+xml", '<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"/>'
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.end_headers()
        self.wfile.write(body.encode())


ThreadingHTTPServer(("0.0.0.0", 9000), Handler).serve_forever()
