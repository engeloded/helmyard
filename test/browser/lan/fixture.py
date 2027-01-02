"""Synthetic HTTP page bound only to the veth in the fixture namespace."""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import sys
from threading import Thread

PAGE = b"""<!doctype html>
<title>SessionBay LAN fixture</title>
<style>html { background: rgb(24, 152, 89); color: white; }</style>
<h1>SessionBay LAN fixture</h1>
"""


class Fixture(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        status = 200 if self.path == "/lan-acceptance" else 404
        body = PAGE if status == 200 else b""
        print(json.dumps({
            "path": self.path,
            "source": self.client_address[0],
            "agent": self.headers.get("User-Agent", ""),
            "status": status,
        }), flush=True)
        self.send_response(status)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Frame-Options", "DENY")
        self.send_header("Content-Security-Policy", "frame-ancestors 'none'")
        self.end_headers()
        self.wfile.write(body)


with ThreadingHTTPServer((sys.argv[1], 38171), Fixture) as server:
    # Close the pipe to shut down this server even when the viewer fails.
    Thread(target=server.serve_forever, daemon=True).start()
    print("ready", flush=True)
    sys.stdin.buffer.read(1)
    server.shutdown()
