#!/usr/bin/env python3
"""Probe the full Chromium binary over inherited private pipes."""
import argparse
import collections
import http.server
import json
import os
from pathlib import Path
import queue
import subprocess
import tempfile
import time
import threading


POPUP_PAGE = """<!doctype html>
<button style="width:240px;height:100px" id="popup"
    onclick="window.clicked = true; window.open('/clicked-popup', '_blank')">Open popup</button>
<script>window.open('/automatic-popup', '_blank')</script>
"""


class Fixture(http.server.BaseHTTPRequestHandler):
    hits = collections.Counter()

    def do_GET(self):
        self.hits[self.path] += 1
        self.send_response(200)
        if self.path == "/service-worker.js":
            self.send_header("Content-Type", "application/javascript")
        else:
            self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("X-Frame-Options", "DENY")
        self.send_header("Content-Security-Policy", "frame-ancestors 'none'")
        self.end_headers()
        if self.path == "/service-worker.js":
            self.wfile.write(f"""
                self.addEventListener('activate', event => event.waitUntil(self.clients.claim()));
                self.addEventListener('fetch', event => {{
                    if (event.request.mode === 'navigate') {{
                        event.respondWith(new Response({json.dumps(POPUP_PAGE)}, {{
                            headers: {{'Content-Type': 'text/html'}}
                        }}));
                    }}
                }});
            """.encode())
        elif self.path in ("/", "/next"):
            self.wfile.write(POPUP_PAGE.encode())

    def log_message(self, *_):
        pass


class Pipe:
    def __init__(self, browser, path, switches, stderr):
        input_read, self.input_write = os.pipe()
        self.output_read, output_write = os.pipe()
        self.child = subprocess.Popen(
            ["/bin/sh", "-c", 'exec 3<&"$1" 4>&"$2"; shift 2; exec "$@"', "browser",
             str(input_read), str(output_write), browser, "--headless",
             "--remote-debugging-pipe", "--user-data-dir=" + path,
             "--disable-background-networking", "--no-first-run",
             "--no-default-browser-check", *switches, "about:blank"],
            pass_fds=(input_read, output_write),
            env={"HOME": path, "PATH": "/usr/bin:/bin", "TMPDIR": path},
            stdout=stderr, stderr=stderr,
        )
        os.close(input_read)
        os.close(output_write)
        self.messages = queue.Queue()
        self.ident = 0
        self.reader = threading.Thread(target=self.read_messages, daemon=True)
        self.reader.start()

    def read_messages(self):
        pending = b""
        try:
            while chunk := os.read(self.output_read, 65536):
                messages = (pending + chunk).split(b"\0")
                pending = messages.pop()
                for message in messages:
                    self.messages.put(json.loads(message))
        finally:
            self.messages.put(None)

    def receive(self):
        result = self.messages.get(timeout=10)
        if result is None:
            raise RuntimeError("Chromium closed the debugger pipe")
        return result

    def call(self, method, params=None, session=None):
        self.ident += 1
        request = {"id": self.ident, "method": method, "params": params or {}}
        if session:
            request["sessionId"] = session
        os.write(self.input_write, json.dumps(request).encode() + b"\0")
        while (response := self.receive()).get("id") != self.ident:
            pass
        if "error" in response:
            raise RuntimeError(f"{method}: {response['error']}")
        return response["result"]

    def evaluate(self, session, expression, await_promise=False):
        result = self.call("Runtime.evaluate", {
            "expression": expression, "returnByValue": True, "awaitPromise": await_promise,
        }, session)
        if "exceptionDetails" in result:
            raise RuntimeError(f"Fixture script failed: {result['exceptionDetails']['text']}")
        return result["result"].get("value")

    def close(self):
        os.close(self.input_write)
        try:
            self.child.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.child.terminate()
            try:
                self.child.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.child.kill()
                self.child.wait(timeout=5)
        self.reader.join(timeout=2)
        os.close(self.output_read)


def page_targets(pipe):
    return [target for target in pipe.call("Target.getTargets")["targetInfos"]
            if target["type"] == "page"]


def wait_for_button(pipe, session):
    for _ in range(50):
        time.sleep(0.06)
        if pipe.evaluate(session, "Boolean(document.querySelector('#popup'))"):
            return
    raise RuntimeError("Popup fixture did not load")


def navigate(pipe, session, url):
    response = pipe.call("Page.navigate", {"url": url}, session)
    if "errorText" in response:
        raise RuntimeError(response["errorText"])


def check_popups(pipe, session, url):
    navigate(pipe, session, url)
    wait_for_button(pipe, session)
    for action in ("mousePressed", "mouseReleased"):
        pipe.call("Input.dispatchMouseEvent",
                  {"type": action, "x": 75, "y": 45, "button": "left", "clickCount": 1}, session)
    time.sleep(1)
    if not pipe.evaluate(session, "window.clicked === true"):
        raise RuntimeError("Chromium did not dispatch a click to the fixture")
    targets = page_targets(pipe)
    observed = {path: count for path, count in Fixture.hits.items() if path.endswith("-popup")}
    print("Popup fixture requests", observed, "page targets", len(targets), flush=True)
    if len(targets) != 1 or observed:
        raise RuntimeError("Native Chromium permitted popup creation")


def probe(pipe, port, document_policy):
    version = pipe.call("Browser.getVersion")
    print("Browser version", version["product"], "engine revision", version["revision"], flush=True)
    target, = page_targets(pipe)
    session = pipe.call("Target.attachToTarget", {"targetId": target["targetId"], "flatten": True})["sessionId"]
    if document_policy:
        pipe.call("Network.enable", session=session)
        pipe.call("Network.setBypassServiceWorker", {"bypass": True}, session)
    url = f"http://127.0.0.1:{port}"
    check_popups(pipe, session, f"{url}/")
    if document_policy:
        pipe.evaluate(session, """(async () => {
            await navigator.serviceWorker.register('/service-worker.js');
            await navigator.serviceWorker.ready;
        })()""", await_promise=True)
        check_popups(pipe, session, f"{url}/next")
        if Fixture.hits["/next"] != 1:
            raise RuntimeError("Main-frame navigation escaped the browser response policy via a service worker")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("browser", type=lambda path: str(Path(path).resolve()))
    parser.add_argument("--scratch", required=True)
    parser.add_argument("--document-policy", action="store_true")
    args = parser.parse_args()
    fixture = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
    threading.Thread(target=fixture.serve_forever, daemon=True).start()
    with tempfile.TemporaryDirectory(prefix="profile-", dir=args.scratch) as profile:
        diagnostics = Path(profile) / "chromium.log"
        with diagnostics.open("wb") as stderr:
            switches = ["--block-new-web-contents"]
            if args.document_policy:
                extension = Path(__file__).resolve().parent / "policy"
                switches = [f"--disable-extensions-except={extension}", f"--load-extension={extension}"]
            pipe = Pipe(args.browser, profile, switches, stderr)
            try:
                probe(pipe, fixture.server_port, args.document_policy)
            except Exception:
                print(diagnostics.read_text(errors="replace")[-3000:], flush=True)
                raise
            finally:
                pipe.close()
                fixture.shutdown()


if __name__ == "__main__":
    main()
