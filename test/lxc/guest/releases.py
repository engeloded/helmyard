"""The releases page of GitHub on 127.0.0.1:8000, from /opt/test/releases. The file "latest" names the newest."""
import http.server
import os

ROOT = "/opt/test/releases"


class Page(http.server.BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def go(self, to):
        self.send_response(302)
        self.send_header("Location", to)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        with open(f"{ROOT}/latest", encoding="utf-8") as file:
            latest = file.read().strip()
        if self.path == "/releases/latest":
            return self.go(f"/releases/tag/v{latest}")
        if self.path.startswith("/releases/latest/download/"):
            return self.go(f"/releases/download/v{latest}/{os.path.basename(self.path)}")
        parts = self.path.split("/")
        path = f"{ROOT}/{parts[-2].removeprefix('v')}/{parts[-1]}" if self.path.startswith("/releases/download/v") else ""
        if ".." in parts or not os.path.isfile(path):
            return self.send_error(404)
        with open(path, "rb") as file:
            raw = file.read()
        self.send_response(200)
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)
        return None


http.server.ThreadingHTTPServer(("127.0.0.1", 8000), Page).serve_forever()
