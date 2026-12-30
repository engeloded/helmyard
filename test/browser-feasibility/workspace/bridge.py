#!/usr/bin/env python3
"""Test-only frame and input bridge to the checkpoint's private Chromium pipe."""
import collections
import contextlib
import http.server
import json
import os
from pathlib import Path
import platform
import queue
import shutil
import sys
import threading

from probe import (
    Pipe, click, install_link_handler, navigate, page_targets,
    running, wait_for_fixture, wait_for_proxy_extension,
)
from proxy import FixedProxy
from renderer_sandbox import require_sandbox

WIDTH, HEIGHT = 480, 300
VERSION = {"product": "Chrome/159.0.8154.112", "revision": "@320e043c27115e490236803d38a3bac84239eff5"}
STYLE = """<style>
@keyframes pulse { from { background: red } to { background: blue } }
#motion { position: absolute; left: 16px; top: 16px; width: 200px; height: 40px;
          animation: pulse 1s linear infinite alternate; }
#sample { position: absolute; left: 256px; top: 16px; width: 40px; height: 40px; }
input, button, a { position: absolute; left: 16px; font: 18px sans-serif; }
input { top: 80px; width: 250px; } button { top: 132px; } a { top: 188px; }
</style><div id="motion"></div>"""


class FixturePipe(Pipe):
    """Reuse the checkpoint protocol with descriptors relayed by the owning worker."""

    def __init__(self, browser_pid):
        self.browser_pid = browser_pid
        self.output_read, self.input_write = 3, 4
        self.messages = queue.Queue()
        self.events = collections.deque(maxlen=64)
        self.discovered_pages = set()
        self.ident = 0
        threading.Thread(target=self.read_messages, daemon=True).start()

    def poll_frame(self, session):
        def is_frame(event):
            return event.get("method") == "Page.screencastFrame" and event.get("sessionId") == session

        # Calls may have already buffered frames. Leave other events for their consumers.
        for index, event in enumerate(self.events):
            if is_frame(event):
                del self.events[index]
                return event["params"]

        # A quiet surface has nothing to show. Never let it block this serial command pipe.
        for _ in range(self.events.maxlen):
            try:
                event = self.messages.get_nowait()
            except queue.Empty:
                return None
            if event is None:
                raise RuntimeError("Chromium closed the debugger pipe")
            if is_frame(event):
                return event["params"]
            self.events.append(event)
        return None


class Site(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path not in ("/", "/linked"):
            self.send_error(404)
            return
        port = self.server.server_port
        self.server.hits[self.headers["Host"], self.path] += 1
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Security-Policy", "frame-ancestors 'none'")
        self.send_header("X-Frame-Options", "DENY")
        self.end_headers()
        if self.path == "/":
            markup = f"""<title>First origin</title>
            <div id="sample"></div><input aria-label="Test text"><button>Turn blue</button>
            <a href="http://localhost:{port}/linked" target="_blank">Second origin</a>
            <script>
              window.inputs = []; window.clicks = [];
              document.querySelector('input').oninput = event => inputs.push(event.isTrusted);
              document.querySelector('button').onclick = event => {{
                clicks.push(event.isTrusted);
                document.querySelector('#sample').style.background = '#0060f0';
              }};
            </script>"""
        else:
            markup = ('<title>Second origin</title><style>#motion { animation: none }</style>'
                      '<div id="sample" style="background:#00c060"></div>')
        self.wfile.write(("<!doctype html>" + STYLE + markup).encode())

    def log_message(self, *_):
        pass


def send(value):
    # Only the controlled fixture protocol uses stdout. Native probe logs go to stderr.
    print(json.dumps(value), flush=True)


def respond(pipe, session, site, proxy, command):
    kind = command["kind"]
    if kind == "frame":
        frame = pipe.poll_frame(session)
        if frame is None:
            return {"jpeg": None}
        pipe.call("Page.screencastFrameAck", {"sessionId": frame["sessionId"]}, session)
        return {"jpeg": frame["data"]}
    if kind == "click":
        x, y = command["x"], command["y"]
        if not (0 <= x < WIDTH and 0 <= y < HEIGHT):
            raise ValueError("Click is outside the fixture viewport")
        click(pipe, session, x, y)
        return {}
    if kind == "key":
        key = command["key"]
        if len(key) != 1 or not 32 <= ord(key) <= 126:
            raise ValueError("The fixture only types printable ASCII")
        pipe.call("Input.dispatchKeyEvent", {"type": "keyDown", "key": key, "text": key}, session)
        pipe.call("Input.dispatchKeyEvent", {"type": "keyUp", "key": key}, session)
        return {}
    if kind == "linkedSandbox":
        return require_sandbox(pipe, session, f"http://localhost:{site.server_port}/linked")
    if kind == "status":
        frame = pipe.call("Page.getFrameTree", session=session)["frameTree"]["frame"]
        return {
            "url": frame["url"], "frameId": frame["id"], "targets": [target["targetId"] for target in page_targets(pipe)],
            "observedTargets": sorted(pipe.discovered_pages),
            "input": pipe.evaluate(session, "document.querySelector('input')?.value ?? ''"),
            "trustedInput": pipe.evaluate(session, "window.inputs ?? []"),
            "trustedClicks": pipe.evaluate(session, "window.clicks ?? []"),
            "hits": [[host, path, count] for (host, path), count in site.hits.copy().items()],
            "forwarded": proxy.forwarded_paths.copy(),
        }
    raise ValueError(f"Unknown bridge command: {kind}")


def run(profile):
    with contextlib.ExitStack() as stack:
        site = stack.enter_context(running(http.server.ThreadingHTTPServer(("127.0.0.1", 0), Site)))
        site.hits = collections.Counter()
        proxy = stack.enter_context(running(FixedProxy(site.server_port, 0)))
        extension = Path(profile) / "policy"
        checkpoint = Path(os.environ["PYTHONPATH"]) / "policy"
        shutil.copytree(checkpoint, extension)
        log = Path(profile) / "native.log"
        switches = [f"--disable-extensions-except={extension}", f"--load-extension={extension}"]
        switches += proxy.chromium_options(extension)
        if platform.system() == "Darwin":
            switches += ["--disable-gpu", "--disable-gpu-vsync"]
        send({"switches": switches})
        launch = sys.stdin.readline()
        if not launch:
            return
        pipe = FixturePipe(json.loads(launch)["browserPid"])
        try:
            serve(pipe, site, proxy)
        except Exception:
            print(log.read_text(errors="replace")[-3000:], file=sys.stderr)
            raise
        finally:
            os.close(pipe.input_write)


def serve(pipe, site, proxy):
    with contextlib.redirect_stdout(sys.stderr):
        version = pipe.call("Browser.getVersion")
        if any(version[key] != value for key, value in VERSION.items()):
            raise RuntimeError("The launched Chromium failed the pinned engine identity check")
        print(f"Native engine {version['product']} {version['revision']}", flush=True)
        wait_for_proxy_extension(pipe)
        target, = page_targets(pipe)
        target_id = target["targetId"]
        pipe.call("Target.setDiscoverTargets", {"discover": True})
        session = pipe.call("Target.attachToTarget", {"targetId": target_id, "flatten": True})["sessionId"]
        pipe.call("Page.enable", session=session)
        pipe.call("Network.enable", session=session)
        pipe.call("Network.setBypassServiceWorker", {"bypass": True}, session)
        pipe.call("Emulation.setDeviceMetricsOverride", {
            "width": WIDTH, "height": HEIGHT, "deviceScaleFactor": 1, "mobile": False,
        }, session)
        first = f"http://127.0.0.1:{site.server_port}/"
        second = f"http://localhost:{site.server_port}/linked"
        install_link_handler(pipe, session, second)
        navigate(pipe, session, first)
        wait_for_fixture(pipe, session, first, "input")
        sandbox = require_sandbox(pipe, session, first)
        pipe.call("Page.startScreencast", {"format": "jpeg", "maxWidth": WIDTH, "maxHeight": HEIGHT}, session)
    send({"first": first, "second": second, "target": target_id, "engine": VERSION, "sandbox": sandbox})
    for line in sys.stdin:
        send(respond(pipe, session, site, proxy, json.loads(line)))


if __name__ == "__main__":
    run(*sys.argv[1:])
