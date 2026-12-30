"""Fixed, synthetic destinations and authenticated proxy for the native gate."""
import contextlib
import http.client
import http.server
import json
from pathlib import Path
import socket
import socketserver
import sys
from urllib.parse import urlsplit

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from proxy import FixedProxy, Fixture, Handler, running, untrusted_tls_fixture

from relay import start_relay

COOKIE = "probeCookie=synthetic-cookie-value"
DOWNLOAD = b"made-up download fixture"
PAGE = """<!doctype html><meta name="viewport" content="width=device-width">
<title>{title}</title><link rel="stylesheet" href="/style.css">
<h1 id="sample">{heading}</h1>
<input id="legacy" type="file"><input id="directory" type="file" webkitdirectory>
<button id="api">Run picker</button><a id="download" href="/download?link" download>Download</a>
<a id="blob-download" download="cef-policy-blob.txt">Blob download</a>
<iframe src="/frame" title="Owned child frame"></iframe>
<script src="/policy.js"></script><script src="/target.js"></script>"""
SCRIPT = b"""
const sample = document.querySelector('#sample');
const results = window.results = {};
for (const id of ['legacy', 'directory', 'download', 'blob-download', 'api']) {
    const node = document.getElementById(id);
    node.addEventListener('click', event => {
        results[id + 'Trusted'] = event.isTrusted && navigator.userActivation.isActive;
    });
    node.addEventListener('cancel', () => {
        results[id + 'Canceled'] = node.files.length === 0;
    });
}
document.getElementById('blob-download').href = URL.createObjectURL(
    new Blob(['made-up blob fixture'], {type: 'text/plain'}));
window.pick = name => document.getElementById('api').onclick = async () => {
    try {
        const value = await window[name]();
        results[name] = value ? 'unexpected handle' : 'no handle';
    } catch (error) {
        results[name] = error.name;
    }
};
"""

TARGET_SCRIPT = b"""
const inspected = document.querySelector('#sample');
localStorage.setItem('probe-storage', 'synthetic-storage-value');
console.log(location.pathname === '/next' ? 'synthetic console log: second document' : 'synthetic console log: initial document');
window.runFixture = function runFixture() {
  const message = 'synthetic-source-breakpoint';
  inspected.dataset.breakpoint = message;
};
window.requestFixture = () => fetch('/response').then(response => response.text());
window.startFixtureWorker = () => {
  const worker = new Worker('/worker.js');
  worker.onmessage = event => inspected.dataset.worker = event.data;
};
"""

ASSETS = {
    '/policy.js': ('text/javascript', SCRIPT),
    '/target.js': ('text/javascript', TARGET_SCRIPT),
    '/style.css': ('text/css', b'#sample { color: rgb(12, 34, 56); }'),
    '/response': ('text/plain', b'synthetic-network-response'),
    '/frame': ('text/html', b'<!doctype html><p>Synthetic owned iframe</p>'),
    '/worker.js': ('text/javascript', b"postMessage('synthetic-worker-result');"),
}


class Target(Fixture):
    def do_GET(self):
        self.hits[self.path] += 1
        if urlsplit(self.path).path == "/hmr":
            # Stock helper also counts hits, so give it the one count.
            self.hits[self.path] -= 1
            return super().do_GET()
        path = urlsplit(self.path).path
        if path in ("/", "/next"):
            title = "Policy destination" if path == "/" else "Second policy document"
            body = PAGE.format(title=title, heading=title).encode()
            headers = {
                "Content-Type": "text/html; charset=utf-8",
                "Set-Cookie": f"{COOKIE}; HttpOnly; SameSite=Strict; Path=/",
                "Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'; "
                f"connect-src 'self' ws://127.0.0.1:{self.server.server_port}",
            }
        elif path in ASSETS:
            content_type, body = ASSETS[path]
            headers = {"Content-Type": content_type}
        elif path == "/download":
            body = DOWNLOAD
            headers = {"Content-Type": "application/octet-stream",
                       "Content-Disposition": 'attachment; filename="helmyard-fixture.txt"'}
        elif path == "/cookie-check":
            have_cookie = COOKIE in self.headers.get("Cookie", "").split("; ")
            return self.reply(204 if have_cookie else 409)
        elif path == "/origin-auth":
            return self.reply(401, headers={"WWW-Authenticate": 'Basic realm="Fixture origin"'})
        else:
            return self.reply(200, b"owned synthetic control")
        self.reply(200, body, headers)

    def reply(self, status, body=b"", headers=None):
        self.send_response(status)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        for name, value in (headers or {}).items():
            self.send_header(name, value)
        self.end_headers()
        self.wfile.write(body)


class PolicyProxyHandler(Handler):
    def do_GET(self):
        if not self.authorized():
            self.server.challenges += 1
            return
        target = urlsplit(self.path)
        if target.scheme != "http" or target.netloc not in self.server.allowed:
            self.server.denied_paths.append(target.path)
            return self.send_error(403)
        request_path = target.path or "/"
        if target.query:
            request_path += "?" + target.query
        self.server.forwarded_paths.append(request_path)
        with contextlib.closing(http.client.HTTPConnection("127.0.0.1", self.server.allowed_port,
                                                           timeout=4)) as upstream:
            # Only the dedicated fixture cookie is useful to this route. In
            # particular, never forward proxy auth or origin auth upstream.
            headers = {"Host": target.netloc}
            if self.headers.get("Cookie") == COOKIE:
                headers["Cookie"] = COOKIE
            upstream.request("GET", request_path, headers=headers)
            response = upstream.getresponse()
            body = response.read(1024 * 1024)
            self.send_response(response.status)
            for name, value in response.getheaders():
                if name.lower() in {"content-type", "content-disposition", "set-cookie", "www-authenticate",
                                    "cache-control", "x-content-type-options", "content-security-policy"}:
                    self.send_header(name, value)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)


class PolicyProxy(FixedProxy):
    def __init__(self, allowed_port, tls_port):
        super().__init__(allowed_port, tls_port)
        self.RequestHandlerClass = PolicyProxyHandler
        self.allowed = {f"{host}:{allowed_port}" for host in ("127.0.0.1", "localhost")}
        self.challenges = 0


def check_direct_listener(port, path, expected):
    with contextlib.closing(http.client.HTTPConnection("127.0.0.1", port, timeout=4)) as client:
        client.request("GET", path)
        assert client.getresponse().status == expected


def serve(scratch):
    with contextlib.ExitStack() as fixtures:
        origin = fixtures.enter_context(running(http.server.ThreadingHTTPServer(("127.0.0.1", 0), Target)))
        denied = fixtures.enter_context(running(http.server.ThreadingHTTPServer(("127.0.0.1", 0), Target)))
        tls = fixtures.enter_context(running(untrusted_tls_fixture(Target, scratch)))
        proxy = fixtures.enter_context(running(PolicyProxy(origin.server_port, tls.server_port)))
        channel = scratch / "proxy.sock"

        def parent_proxy():
            return socket.create_connection(("127.0.0.1", proxy.server_port), timeout=3)

        with running(start_relay(socketserver.ThreadingUnixStreamServer, str(channel), parent_proxy)):
            config = scratch / "proxy-auth"
            with config.open("x") as output:
                output.write(f"{proxy.server_port}\nprobe\n{proxy.password}\n")
            assert config.stat().st_mode & 0o777 == 0o600
            check_direct_listener(origin.server_port, "/live-origin-control", 200)
            check_direct_listener(denied.server_port, "/live-denied-control", 200)
            check_direct_listener(proxy.server_port, f"http://127.0.0.1:{origin.server_port}/no-auth", 407)
            print(json.dumps({"origin": origin.server_port, "denied": denied.server_port, "tls": tls.server_port,
                              "proxy": proxy.server_port, "channel": str(channel), "config": str(config)}), flush=True)
            for command in sys.stdin:
                if command == "snapshot\n":
                    print(json.dumps({"forwarded": list(proxy.forwarded_paths), "denied": list(proxy.denied_paths),
                                      "tunneled": list(proxy.tunneled_authorities), "hits": dict(Target.hits),
                                      "challenges": proxy.challenges}), flush=True)
                elif command == "drop\n":
                    proxy.shutdown()
                    proxy.server_close()
                    print(json.dumps({"dropped": True}), flush=True)
                else:
                    raise RuntimeError("Unexpected command to fixture process")


if __name__ == "__main__":
    serve(Path(sys.argv[1]))
