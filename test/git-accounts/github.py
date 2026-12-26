"""Stands for github.com and api.github.com in test/git-accounts.sh: git over TLS with the token
it is given, a few API answers, a redirect to another host, and LFS answers that repeat the login.
It logs every request with the login it got to /tmp/requests."""
import base64
import http.server
import json
import os
import ssl
import subprocess

TOKEN = os.environ["TOKEN"]


class H(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def answer(self, status, body=b"", **headers):
        if not isinstance(body, bytes):
            body = json.dumps(body).encode()
            headers.setdefault("Content_Type", "application/json")
        self.send_response(status)
        for key, value in headers.items():
            self.send_header(key.replace("_", "-"), value)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def serve(self):
        host = self.headers["Host"].split(":")[0]
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        login = self.headers.get("Authorization", "")
        shown = login
        if login.startswith("Basic "):
            shown = base64.b64decode(login[6:]).decode()
        with open("/tmp/requests", "a") as log:
            log.write(f"{host} {self.command} {self.path} auth={shown}\n")
        ok = TOKEN in shown
        path, _, query = self.path.partition("?")
        if path == "/redirect":
            return self.answer(302, Location="https://foreign.lab/landed")
        if host == "api.github.com":
            if not ok:
                return self.answer(401, {"message": "Bad credentials"})
            return self.answer(200, {"login": "octo", "id": 7}, X_OAuth_Scopes="repo")
        if "/info/lfs/" in path:
            # As a server that puts the login it got into the links it answers with.
            return self.answer(200 if ok else 401, {"header": {"Authorization": login}})
        if not ok:
            return self.answer(401, b"no", WWW_Authenticate='Basic realm="GitHub"')
        env = dict(
            os.environ, GIT_PROJECT_ROOT="/srv/git", GIT_HTTP_EXPORT_ALL="1", PATH_INFO=path, QUERY_STRING=query, REMOTE_USER="u",
            REQUEST_METHOD=self.command, CONTENT_TYPE=self.headers.get("Content-Type", ""), CONTENT_LENGTH=str(len(body)),
            HTTP_GIT_PROTOCOL=self.headers.get("Git-Protocol", ""), HTTP_CONTENT_ENCODING=self.headers.get("Content-Encoding", ""),
        )
        out = subprocess.run(["git", "http-backend"], input=body, env=env, capture_output=True, check=False).stdout
        head, _, data = out.partition(b"\r\n\r\n")
        headers = dict(line.split(": ", 1) for line in head.decode().split("\r\n") if ": " in line)
        status = int(headers.pop("Status", "200").split()[0])
        self.answer(status, data, **{key.replace("-", "_"): value for key, value in headers.items()})

    do_GET = do_POST = do_PUT = do_HEAD = serve


server = http.server.ThreadingHTTPServer(("0.0.0.0", 443), H)
tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
tls.load_cert_chain("/certs/server.crt", "/certs/server.key")
server.socket = tls.wrap_socket(server.socket, server_side=True)
server.serve_forever()
