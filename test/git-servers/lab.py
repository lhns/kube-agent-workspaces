"""What test/git-servers.sh stands up beside the proxy: a DNS server whose names lead inside,
and a Git server over TLS that takes pushes and logs what arrives.

lab.py dns     answers the names below, and everything else as this machine resolves it
lab.py inside  stands for what must stay out of reach: logs every connection to port 443
lab.py git     serves /srv/git over HTTPS on 3443 with git http-backend
"""
import base64
import http.server
import os
import socket
import ssl
import struct
import subprocess
import sys

INSIDE = os.environ.get("INSIDE", "")  # the listed Git server's private address
OTHER = os.environ.get("OTHER", "")  # a private address nobody listed

# Names that must never reach it: A records and AAAA records.
A = {
    "git.lab": [INSIDE], "priv.lab": [OTHER], "loop.lab": ["127.0.0.1"], "zero.lab": ["0.0.0.0"],
    "meta.lab": ["169.254.169.254"], "both.lab": [OTHER, "127.0.0.1"],
}
AAAA = {"map6.lab": "::ffff:" + OTHER, "nat64.lab": "64:ff9b::a00:1", "nat64b.lab": "64:ff9b:1::a00:1", "six0.lab": "::", "six1.lab": "::1"}


# Names test/git-accounts.sh stands up: "name=address,..." in LAB_NAMES.
A.update({name: [address] for name, address in (entry.split("=") for entry in os.environ.get("LAB_NAMES", "").split(",") if entry)})


def dns():
    public = socket.gethostbyname("codeberg.org")
    asked = {}
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind(("", 53))
    print("up", flush=True)
    while True:
        query, sender = s.recvfrom(512)
        i, labels = 12, []
        while query[i]:
            labels.append(query[i + 1:i + 1 + query[i]].decode())
            i += query[i] + 1
        kind = struct.unpack(">H", query[i + 1:i + 3])[0]
        name = ".".join(labels).lower()
        four, six = [], []
        if kind == 1:
            if name == "flip.lab":  # public first, then inside, in turn
                asked[name] = asked.get(name, 0) + 1
                four = [public if asked[name] % 2 else OTHER]
            elif name in A:
                four = A[name]
            elif not name.endswith(".lab"):
                try:
                    four = [socket.gethostbyname(name)]
                except OSError:
                    pass
        elif kind == 28 and name in AAAA:
            six = [AAAA[name]]
        answers = [b"\xc0\x0c" + struct.pack(">HHIH", 1, 1, 0, 4) + socket.inet_aton(a) for a in four]
        answers += [b"\xc0\x0c" + struct.pack(">HHIH", 28, 1, 0, 16) + socket.inet_pton(socket.AF_INET6, a) for a in six]
        s.sendto(query[:2] + b"\x81\x80" + query[4:6] + struct.pack(">HHH", len(answers), 0, 0) + query[12:i + 5] + b"".join(answers), sender)


def inside():
    s = socket.create_server(("0.0.0.0", 443))
    print("up", flush=True)
    while True:
        connection, sender = s.accept()
        print(f"ARRIVED {sender[0]}", flush=True)
        connection.close()


class Git(http.server.BaseHTTPRequestHandler):
    def serve(self):
        path, _, query = self.path.partition("?")
        # With LAB_LOGIN ("user:token"), a server that checks both.
        want = os.environ.get("LAB_LOGIN")
        if want and self.headers.get("Authorization") != "Basic " + base64.b64encode(want.encode()).decode():
            self.send_response(401)
            self.send_header("WWW-Authenticate", 'Basic realm="git"')
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        print(f"ARRIVED {self.command} {self.headers.get('Host')} {self.path}", flush=True)
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        env = dict(
            os.environ, GIT_PROJECT_ROOT="/srv/git", GIT_HTTP_EXPORT_ALL="1", REQUEST_METHOD=self.command, PATH_INFO=path,
            QUERY_STRING=query, CONTENT_TYPE=self.headers.get("Content-Type", ""), CONTENT_LENGTH=str(len(body)),
            HTTP_GIT_PROTOCOL=self.headers.get("Git-Protocol", ""), HTTP_CONTENT_ENCODING=self.headers.get("Content-Encoding", ""),
        )
        out = subprocess.run(["git", "http-backend"], input=body, env=env, capture_output=True, check=False).stdout
        head, _, data = out.partition(b"\r\n\r\n")
        headers = dict(line.split(": ", 1) for line in head.decode().split("\r\n") if ": " in line)
        self.send_response(int(headers.pop("Status", "200").split()[0]))
        for key, value in headers.items():
            self.send_header(key, value)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    do_GET = do_POST = serve


def git():
    server = http.server.ThreadingHTTPServer(("0.0.0.0", 3443), Git)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain("/certs/server.crt", "/certs/server.key")
    server.socket = tls.wrap_socket(server.socket, server_side=True)
    print("up", flush=True)
    server.serve_forever()


{"dns": dns, "git": git, "inside": inside}[sys.argv[1]]()
