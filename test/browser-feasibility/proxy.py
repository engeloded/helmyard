"""Fixed-route loopback proxy for the native Chromium proof."""
import base64
import http.client
import http.server
import json
import secrets
import select
import socket
import ssl
import subprocess
from urllib.parse import urlsplit


class FixedProxy(http.server.ThreadingHTTPServer):
    def __init__(self, allowed_port, tls_port):
        super().__init__(("127.0.0.1", 0), Handler)
        self.allowed_port = allowed_port
        self.tls_port = tls_port
        self.password = secrets.token_urlsafe()
        self.authorization = "Basic " + base64.b64encode(f"probe:{self.password}".encode()).decode()
        self.forwarded_paths = []
        self.denied_paths = []
        self.tunneled_authorities = []

    def chromium_options(self, extension):
        manifest_path = extension / "manifest.json"
        manifest = json.loads(manifest_path.read_text())
        manifest["permissions"] += ["webRequest", "webRequestAuthProvider"]
        manifest["background"] = {"service_worker": "proxy-auth.js"}
        manifest_path.write_text(json.dumps(manifest))
        (extension / "proxy-auth.js").write_text(f"""
            chrome.webRequest.onAuthRequired.addListener((details, respond) => {{
                if (!details.isProxy || details.challenger.host !== '127.0.0.1' ||
                    details.challenger.port !== {self.server_port}) {{
                    respond({{}});
                    return;
                }}
                respond({{authCredentials: {{username: 'probe', password: {json.dumps(self.password)}}}}});
            }}, {{urls: ['<all_urls>']}}, ['asyncBlocking']);
        """)
        return [f"--proxy-server=http://127.0.0.1:{self.server_port}", "--proxy-bypass-list=<-loopback>",
                "--disable-quic", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp"]


class Handler(http.server.BaseHTTPRequestHandler):
    def authorized(self):
        if not secrets.compare_digest(self.headers.get("Proxy-Authorization", ""), self.server.authorization):
            self.send_response(407)
            self.send_header("Proxy-Authenticate", 'Basic realm="Helmyard fixture"')
            self.end_headers()
            return False
        return True

    def do_GET(self):
        if not self.authorized():
            return
        target = urlsplit(self.path)
        allowed_authorities = {f"{host}:{self.server.allowed_port}" for host in ("127.0.0.1", "localhost")}
        if target.scheme != "http" or target.netloc not in allowed_authorities:
            self.server.denied_paths.append(target.path)
            self.send_error(403)
            return
        request_path = target.path or "/"
        if target.query:
            request_path += "?" + target.query
        self.server.forwarded_paths.append(request_path)
        upstream = http.client.HTTPConnection("127.0.0.1", self.server.allowed_port, timeout=4)
        try:
            upstream.request("GET", request_path, headers={"Host": target.netloc})
            response = upstream.getresponse()
            body = response.read(1024 * 1024)
            self.send_response(response.status)
            for name, value in response.getheaders():
                if name.lower() in {"content-type", "content-security-policy", "x-frame-options"}:
                    self.send_header(name, value)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        finally:
            upstream.close()

    def do_CONNECT(self):
        if not self.authorized():
            return
        if self.path != f"127.0.0.1:{self.server.tls_port}":
            self.send_error(403)
            return
        self.server.tunneled_authorities.append(self.path)
        with socket.create_connection(("127.0.0.1", self.server.tls_port), timeout=4) as upstream:
            self.send_response(200)
            self.end_headers()
            peers = {self.connection: upstream, upstream: self.connection}
            try:
                while readable := select.select(list(peers), [], [], 4)[0]:
                    for peer in readable:
                        chunk = peer.recv(65536)
                        if not chunk:
                            return
                        peers[peer].sendall(chunk)
            except (ConnectionError, TimeoutError):
                return

    def log_message(self, *_):
        pass


def untrusted_tls_fixture(fixture, path):
    cert = path / "fixture.pem"
    key = path / "fixture-key.pem"
    subprocess.run(
        ["openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256",
         "-nodes", "-keyout", str(key), "-out", str(cert), "-days", "1",
         "-subj", "/CN=Helmyard isolated TLS fixture", "-addext", "subjectAltName=IP:127.0.0.1"],
        check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    )
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(cert, key)
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), fixture)
    server.socket = context.wrap_socket(server.socket, server_side=True)
    return server
