"""Synthetic loopback origins and their fixed-route proxy."""
import base64
import collections
import contextlib
import hashlib
import http.client
import http.server
import json
import secrets
import select
import shutil
import socket
import ssl
import subprocess
import threading
from pathlib import Path
from urllib.parse import urlsplit


POPUP_PAGE = """<!doctype html>
<style>
@keyframes pulse { from { background: red } to { background: blue } }
#motion { width: 320px; height: 40px; animation: pulse 1s linear infinite alternate }
</style>
<button style="width:240px;height:100px" id="popup"
    onclick="if (event.isTrusted && navigator.userActivation.isActive) {
        window.popupClicks = (window.popupClicks || 0) + 1;
        window.open('/clicked-popup', '_blank');
    }">Open popup</button>
<div id="motion"></div>
<label>Input <input></label>
<label>File <input id="upload" type="file"></label>
<a id="download" href="/download" download>Download</a>
<form action="/form-result"><input name="value" value="invented"><button>Submit</button></form>
<script>
window.open('/automatic-popup', '_blank');
window.addEventListener('pageshow', event => window.restored = event.persisted);
window.actionButton = action => {
    const button = Object.assign(document.createElement('button'), {id: 'action', textContent: 'Run'});
    button.onclick = () => {
        window.actionResult = 'pending';
        Promise.resolve().then(action).then(
            value => window.actionResult = value, error => window.actionResult = error.name);
    };
    document.querySelector('#action')?.remove();
    document.body.prepend(button);
};
</script>
"""

SW = """
self.addEventListener('activate', event => event.waitUntil(self.clients.claim()));
self.addEventListener('fetch', event => {
    const url = new URL(event.request.url);
    if (event.request.mode === 'navigate' && url.pathname === '/worker-page') {
        event.respondWith(new Response('<title>Worker document</title>', {
            headers: {'Content-Type': 'text/html'}
        }));
    } else if (url.pathname === '/worker-asset') {
        event.respondWith(new Response('worker-asset'));
    }
});
self.addEventListener('message', event => {
    event.waitUntil((async () => {
        try {
            const result = event.data === 'notification'
                ? await self.registration.showNotification('Synthetic notification')
                : Boolean(self.registration[event.data]);
            event.ports[0].postMessage(result ?? 'shown');
        } catch (error) {
            event.ports[0].postMessage(error.name);
        }
    })());
});
"""


class Fixture(http.server.BaseHTTPRequestHandler):
    hits = collections.Counter()

    def do_GET(self):
        self.hits[self.path] += 1
        path = urlsplit(self.path).path
        if path == "/hmr":
            send_hmr_update(self)
            return
        content_type, body = self.response(path)
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("X-Content-Type-Options", "nosniff")
        if path == "/download":
            self.send_header("Content-Disposition", 'attachment; filename="helmyard-fixture.txt"')
        if self.path in ("/worker-page?cached", "/worker-page?http-cache"):
            self.send_header("Cache-Control", "public, max-age=600")
        if path == "/pip":
            self.send_header("Permissions-Policy", "picture-in-picture=*, fullscreen=()")
        if path != "/worker-page" and self.path != "/pdf?embedded":
            self.send_header("X-Frame-Options", "DENY")
            self.send_header("Content-Security-Policy", "frame-ancestors 'none'")
        self.end_headers()
        self.wfile.write(body)

    def response(self, path):
        localhost = f"http://localhost:{self.server.server_port}"
        primary = f"http://127.0.0.1:{self.server.server_port}"
        html = "text/html; charset=utf-8"
        fixed = {
            "/service-worker.js": ("application/javascript", SW.encode()),
            "/worker-asset": ("text/plain", b"network-asset"),
            "/download": ("application/octet-stream", b"made-up download fixture"),
            "/exchange": ("application/signed-exchange;v=b3", b"sxg1-b3\x00synthetic MIME fixture"),
            "/pdf": ("application/pdf", pdf_fixture()),
            "/embed": (html, b'<iframe src="/pdf?embedded" onload="window.embeddedDone = true"></iframe>'),
            "/linked": (html, b"<title>Second origin</title>"),
            "/frame-linked": (html, b"<title>Frame destination</title>"),
            "/form-result": (html, b'<p id="submitted">Form submitted</p>'),
        }
        if path in fixed:
            return fixed[path]
        body = POPUP_PAGE
        if path in ("/", "/next"):
            body += f'<a id="link" href="{localhost}/linked" target="_blank">Second origin</a>'
        if path == "/parent":
            body += f'<iframe id="child" src="{localhost}/worker-page?frame" width="440" height="410"></iframe>'
            local = "<script>window.localRan = true; window.open('/local-child-popup', '_blank')</script>"
            body += f'<iframe id="local" srcdoc="{local}"></iframe>'
        if path == "/worker-page":
            body = f'<a id="link" href="{primary}/frame-linked" target="_blank">Open in primary</a>' + body
        if path == "/pip":
            body = body.replace("window.open('/automatic-popup', '_blank');", "")
        return html, body.encode()

    def log_message(self, *_):
        pass


def pdf_fixture():
    data = b"%PDF-1.4\n"
    offsets = []
    for number, value in enumerate((
        b"<< /Type /Catalog /Pages 2 0 R >>",
        b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] >>",
    ), start=1):
        offsets.append(len(data))
        data += f"{number} 0 obj\n".encode() + value + b"\nendobj\n"
    xref = len(data)
    data += b"xref\n0 4\n0000000000 65535 f \n"
    data += b"".join(f"{offset:010d} 00000 n \n".encode() for offset in offsets)
    return data + f"trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n{xref}\n%%EOF\n".encode()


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
                if name.lower() in {"cache-control", "content-disposition", "content-type",
                                     "content-security-policy", "permissions-policy", "x-content-type-options",
                                     "x-frame-options"}:
                    self.send_header(name, value)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        finally:
            upstream.close()

    def do_CONNECT(self):
        if not self.authorized():
            return
        destinations = {f"127.0.0.1:{port}": port for port in
                        (self.server.tls_port, self.server.allowed_port)}
        port = destinations.get(self.path)
        if port is None:
            self.send_error(403)
            return
        self.server.tunneled_authorities.append(self.path)
        with socket.create_connection(("127.0.0.1", port), timeout=4) as upstream:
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


def send_hmr_update(fixture):
    key = fixture.headers.get("Sec-WebSocket-Key")
    if fixture.headers.get("Upgrade", "").lower() != "websocket" or not key:
        fixture.send_error(400)
        return
    # RFC 6455 requires this fixed SHA-1 handshake digest. No credential uses it.
    accept = hashlib.sha1((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()
    fixture.send_response(101)
    fixture.send_header("Upgrade", "websocket")
    fixture.send_header("Connection", "Upgrade")
    fixture.send_header("Sec-WebSocket-Accept", base64.b64encode(accept).decode())
    fixture.end_headers()
    update = b'{"type":"update"}'
    fixture.wfile.write(bytes((0x81, len(update))) + update + b"\x88\x00")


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


@contextlib.contextmanager
def running(server):
    with server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield server
        finally:
            server.shutdown()
            thread.join()


def stage_policy(profile, proxy, with_rules=True):
    source = Path(__file__).resolve().parent / "policy"
    extension = profile / "policy"
    extension.mkdir()
    preferences = profile / "Default" / "Preferences"
    preferences.parent.mkdir()
    preferences.write_text(json.dumps({
        "web_package": {"signed_exchange": {"enabled": False}},
        "download": {"default_directory": str(profile / "downloads")},
    }))
    shutil.copyfile(source / "manifest.json", extension / "manifest.json")
    if with_rules:
        shutil.copyfile(source / "rules.json", extension / "rules.json")
    else:
        (extension / "rules.json").write_text("[]")
    switches = [f"--disable-extensions-except={extension}", f"--load-extension={extension}",
                "--site-per-process", "--disable-blink-features="
                "PaymentApp,BackgroundFetch,DocumentPictureInPictureAPI,FileSystemAccessLocal"]
    return switches + (proxy.chromium_options(extension) if proxy else [])
