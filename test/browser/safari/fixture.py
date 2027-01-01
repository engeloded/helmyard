"""Loopback fixture sites and processes used by the Safari smoke."""

import base64
import http.client
import json
import os
import shutil
import socket
import struct
import subprocess
import threading
import time
import zlib
from contextlib import closing, contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def until(label, check, seconds=35):
    deadline = time.monotonic() + seconds
    while True:
        result = check()
        if result:
            return result
        if time.monotonic() >= deadline:
            raise RuntimeError(f"Timed out waiting for {label} ({seconds}s)")
        time.sleep(0.2)


def free_port():
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return listener.getsockname()[1]


@contextmanager
def process(argv, root, name, env=None, shutdown_timeout=15):
    # Own the PID from spawn through wait. Never locate a process by name.
    with (root / f"{name}.log").open("wb") as log:
        child = subprocess.Popen(
            argv, cwd=root, env=env, stdin=subprocess.DEVNULL, stdout=log, stderr=log
        )
        try:
            yield child
        finally:
            if child.poll() is None:
                child.terminate()
                try:
                    child.wait(timeout=shutdown_timeout)
                except subprocess.TimeoutExpired:
                    child.kill()
                    child.wait(timeout=5)


def wait_for_listener(child, check, label):
    def ready():
        if child.poll() is not None:
            raise RuntimeError(f"{label} exited with status {child.returncode}")
        try:
            return check()
        except (OSError, http.client.HTTPException):
            return False

    return until(label, ready, seconds=20)


@contextmanager
def daemon(binary, root):
    port = free_port()
    # Safari need not resolve SessionBay's generated *.localhost alias.
    origin = f"http://localhost:{port}"
    config = root / "config.yaml"
    config.write_text(
        f'allowed_origins: ["{origin}"]\n'
        "agents:\n"
        "  shell: { harness: claude, command: [/usr/bin/false] }\n"
        "default_agent: shell\n",
        encoding="utf-8",
    )
    for name in ("home", "data", "tmux"):
        (root / name).mkdir(mode=0o700)
    tmux = shutil.which("tmux")
    if not tmux:
        raise RuntimeError("Install tmux on the hosted runner")
    env = {
        "HOME": str(root / "home"),
        "PATH": f"{os.path.dirname(tmux)}:/usr/local/bin:/usr/bin:/bin",
        "SHELL": "/bin/bash",
        "TERM": "xterm-256color",
        "TMPDIR": str(root),
        "SESSIONBAY_DATA_DIR": str(root / "data"),
        "SESSIONBAY_CONFIG": str(config),
        "SESSIONBAY_TMUX_DIR": str(root / "tmux"),
    }

    # Let the installer detach its private disk image if the run is interrupted.
    argv = [binary, "serve", "--addr", f"127.0.0.1:{port}"]
    with process(argv, root, "daemon", env, shutdown_timeout=75) as child:
        def ready():
            info_file = root / "data" / "daemon.json"
            if not info_file.is_file():
                return False
            info = json.loads(info_file.read_bytes())
            if info["pid"] != child.pid or info["address"] != f"127.0.0.1:{port}":
                raise RuntimeError("The private daemon record did not match the spawned listener")
            with closing(http.client.HTTPConnection("127.0.0.1", port, timeout=2)) as conn:
                conn.request("GET", "/api/healthz")
                return conn.getresponse().status == 200

        wait_for_listener(child, ready, "private SessionBay daemon")
        made = subprocess.run(
            [binary, "login", "--json"], cwd=root, env=env, check=True,
            capture_output=True, timeout=15,
        )
        yield origin, json.loads(made.stdout)["code"]


def page(marker, color, link=""):
    return f"""<!doctype html>
<html lang="en" data-safari-smoke="{marker}">
<meta charset="utf-8"><title>Safari fixture</title>
<style>
html, body {{ height: 100%; margin: 0; background: {color}; }}
a {{ display: block; height: 100%; color: white; }}
</style>
{link}
</html>"""


@contextmanager
def site(marker):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            if self.path == "/framing":
                document = """<!doctype html><title>Framing control</title>
<script>window.frameLoads = {};</script>
<iframe id="allowed" src="/allowed" onload="frameLoads.allowed = true"></iframe>
<iframe id="blocked" src="/blocked" onload="frameLoads.blocked = true"></iframe>"""
            elif self.path == "/allowed":
                document = page(marker, "#111111")
            elif self.path == "/blocked":
                document = page(marker, "#b51d83", '<a href="/after">Follow the fixture link</a>')
            elif self.path == "/after":
                document = page(marker + "-after", "#168551")
            else:
                self.send_error(404)
                return
            self.send_response(200)
            if self.path == "/blocked":
                self.send_header("X-Frame-Options", "DENY")
                self.send_header("Content-Security-Policy", "frame-ancestors 'none'")
            self.send_header("Cache-Control", "no-store")
            self.send_header("Content-Type", "text/html; charset=utf-8")
            body = document.encode()
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield f"http://127.0.0.1:{server.server_port}"
        finally:
            server.shutdown()
            thread.join(timeout=5)


def screenshot_rgb(data, horizontal, vertical):
    raw = base64.b64decode(data)
    if raw[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("Safari did not return a PNG screenshot")
    width, height, bits, color, _, _, interlace = struct.unpack(">IIBBBBB", raw[16:29])
    if bits != 8 or color not in (2, 6) or interlace or not (0 < width <= 8192 and 0 < height <= 8192):
        raise ValueError("Unexpected Safari screenshot format")
    channels = 4 if color == 6 else 3
    stride = width * channels
    compressed = bytearray()
    offset = 8
    while offset + 12 <= len(raw):
        size = struct.unpack_from(">I", raw, offset)[0]
        if raw[offset + 4:offset + 8] == b"IDAT":
            compressed.extend(raw[offset + 8:offset + 8 + size])
        offset += size + 12
    frame = zlib.decompress(compressed)
    x = min(width - 1, max(0, int(horizontal * width))) * channels
    y = min(height - 1, max(0, int(vertical * height)))
    previous = bytearray(stride)
    for row in range(y + 1):
        start = row * (stride + 1)
        kind = frame[start]
        pixels = bytearray(frame[start + 1:start + 1 + stride])
        if kind:
            unfilter(pixels, previous, channels, kind)
        previous = pixels
    return tuple(previous[x:x + 3])


def unfilter(pixels, previous, channels, kind):
    for index, value in enumerate(pixels):
        left = pixels[index - channels] if index >= channels else 0
        above = previous[index]
        corner = previous[index - channels] if index >= channels else 0
        if kind == 1:
            predictor = left
        elif kind == 2:
            predictor = above
        elif kind == 3:
            predictor = (left + above) // 2
        elif kind == 4:
            mean = left + above - corner
            a, b, c = abs(mean - left), abs(mean - above), abs(mean - corner)
            predictor = left if a <= b and a <= c else above if b <= c else corner
        else:
            raise ValueError("Unexpected Safari PNG row filter")
        pixels[index] = (value + predictor) & 255
