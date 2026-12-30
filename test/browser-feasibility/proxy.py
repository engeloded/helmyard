"""Fixed-route loopback proxy for the native Chromium proof."""
import base64
import http.client
import http.server
import json
import secrets
from urllib.parse import urlsplit


class FixedProxy(http.server.ThreadingHTTPServer):
    def __init__(self, allowed_port):
        super().__init__(("127.0.0.1", 0), Handler)
        self.allowed_port = allowed_port
        self.password = secrets.token_urlsafe()
        self.authorization = "Basic " + base64.b64encode(f"probe:{self.password}".encode()).decode()
        self.forwarded_paths = []
        self.denied_paths = []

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
    def do_GET(self):
        if not secrets.compare_digest(self.headers.get("Proxy-Authorization", ""), self.server.authorization):
            self.send_response(407)
            self.send_header("Proxy-Authenticate", 'Basic realm="Helmyard fixture"')
            self.end_headers()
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

    def log_message(self, *_):
        pass
