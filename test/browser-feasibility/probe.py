#!/usr/bin/env python3
"""Probe the full Chromium binary over inherited private pipes."""
import argparse
import base64
import collections
import contextlib
import fcntl
import http.client
import http.server
import json
import os
from pathlib import Path
import platform
import queue
import shutil
import subprocess
import tempfile
import time

from proxy import FixedProxy, untrusted_tls_fixture
import threading


POPUP_PAGE = """<!doctype html>
<style>
@keyframes pulse { from { background: red } to { background: blue } }
#motion { width: 320px; height: 40px; animation: pulse 1s linear infinite alternate }
</style>
<button style="width:240px;height:100px" id="popup"
    onclick="window.clicked = true; window.open('/clicked-popup', '_blank')">Open popup</button>
<div id="motion"></div>
<label>Input <input></label>
<label>File <input id="upload" type="file"></label>
<a id="download" href="/download" download>Download</a>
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
            anchor = f'<a href="http://localhost:{self.server.server_port}/linked" target="_blank">Second origin</a>'
            self.wfile.write((POPUP_PAGE + anchor).encode())
        elif self.path == "/linked":
            self.wfile.write(b"<title>Second origin</title>")
        elif self.path == "/download":
            self.wfile.write(b"made-up download fixture")

    def log_message(self, *_):
        pass


class Pipe:
    def __init__(self, browser, path, switches, stderr):
        input_read, self.input_write = os.pipe()
        self.output_read, output_write = os.pipe()
        # Keep the sources distinct from Chromium's destination descriptors 3 and 4.
        with contextlib.ExitStack() as inherited:
            for fd in (input_read, output_write):
                inherited.callback(os.close, fd)
            child_read = fcntl.fcntl(input_read, fcntl.F_DUPFD_CLOEXEC, 10)
            inherited.callback(os.close, child_read)
            child_write = fcntl.fcntl(output_write, fcntl.F_DUPFD_CLOEXEC, 10)
            inherited.callback(os.close, child_write)
            self.child = subprocess.Popen(
                ["/bin/bash", "-c", 'exec 3<&"$1" 4>&"$2"; shift 2; exec "$@"', "browser",
                 str(child_read), str(child_write), browser, "--headless",
                 "--remote-debugging-pipe", "--user-data-dir=" + path,
                 "--disable-background-networking", "--no-first-run", "--no-default-browser-check",
                 "--use-mock-keychain", *switches, "about:blank"],
                pass_fds=(child_read, child_write),
                env={"HOME": path, "PATH": "/usr/bin:/bin", "TMPDIR": path},
                stdout=stderr, stderr=stderr,
            )
        self.messages = queue.Queue()
        self.events = collections.deque(maxlen=64)
        self.discovered_pages = set()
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
                    event = json.loads(message)
                    if event.get("method") == "Target.targetCreated":
                        target = event["params"]["targetInfo"]
                        if target["type"] == "page":
                            self.discovered_pages.add(target["targetId"])
                    self.messages.put(event)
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
            if "method" in response:
                self.events.append(response)
        if "error" in response:
            raise RuntimeError(f"{method}: {response['error']}")
        return response["result"]

    def event(self, method, session):
        deadline = time.monotonic() + 6
        while time.monotonic() < deadline:
            event = self.events.popleft() if self.events else self.receive()
            if event.get("method") == method and event.get("sessionId") == session:
                return event["params"]
        raise RuntimeError(f"Missing Chromium event {method}")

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


def wait_for_fixture(pipe, session, url, selector):
    for _ in range(50):
        time.sleep(0.06)
        ready = f"location.href === {json.dumps(url)} && Boolean(document.querySelector({json.dumps(selector)}))"
        if pipe.evaluate(session, ready):
            return
    raise RuntimeError(f"Fixture did not load {selector} at {url}")


def navigate(pipe, session, url):
    response = pipe.call("Page.navigate", {"url": url}, session)
    if "errorText" in response:
        raise RuntimeError(response["errorText"])


def check_popups(pipe, session, url):
    navigate(pipe, session, url)
    wait_for_fixture(pipe, session, url, "#popup")
    click(pipe, session, 75, 45)
    time.sleep(1)
    if not pipe.evaluate(session, "window.clicked === true"):
        raise RuntimeError("Chromium did not dispatch a click to the fixture")
    targets = page_targets(pipe)
    observed = {path: count for path, count in Fixture.hits.items() if path.endswith("-popup")}
    print("Popup fixture requests", observed, "live page targets", len(targets),
          "observed page targets", len(pipe.discovered_pages), flush=True)
    if len(targets) != 1 or len(pipe.discovered_pages) != 1 or observed:
        raise RuntimeError("Native Chromium permitted popup creation")


def click(pipe, session, x, y):
    for action in ("mousePressed", "mouseReleased"):
        pipe.call("Input.dispatchMouseEvent",
                  {"type": action, "x": x, "y": y, "button": "left", "clickCount": 1}, session)


def click_element(pipe, session, selector):
    x, y = pipe.evaluate(session, f"""(() => {{
        const r = document.querySelector({json.dumps(selector)}).getBoundingClientRect();
        return [r.x + r.width / 2, r.y + r.height / 2];
    }})()""")
    click(pipe, session, x, y)


def check_stream(pipe, session):
    pipe.call("Page.startScreencast", {"format": "jpeg", "maxWidth": 640, "maxHeight": 480}, session)
    try:
        frames = []
        for _ in range(3):
            frame = pipe.event("Page.screencastFrame", session)
            frames.append(base64.b64decode(frame["data"], validate=True))
            pipe.call("Page.screencastFrameAck", {"sessionId": frame["sessionId"]}, session)
        if not all(frame.startswith(b"\xff\xd8") for frame in frames) or len(set(frames)) < 2:
            raise RuntimeError("Chromium did not stream moving JPEG frames")
    finally:
        pipe.call("Page.stopScreencast", session=session)
    click_element(pipe, session, 'input:not([type="file"])')
    pipe.call("Input.insertText", {"text": "made-up browser probe"}, session)
    if pipe.evaluate(session, "document.querySelector('input').value") != "made-up browser probe":
        raise RuntimeError("Chromium did not enter the fixture text")
    print("Moving JPEG stream and input verified", flush=True)


def install_link_handler(pipe, session, destination):
    pipe.call("Page.addScriptToEvaluateOnNewDocument", {
        "worldName": "helmyard-feasibility",
        "source": f"""addEventListener('click', event => {{
            const link = event.target instanceof Element && event.target.closest('a[target="_blank"]');
            if (!event.isTrusted || event.defaultPrevented || !link ||
                link.href !== {json.dumps(destination)}) return;
            event.preventDefault();
            location.assign(link.href);
        }})""",
    }, session)


def check_sandbox(pipe):
    processes = pipe.call("SystemInfo.getProcessInfo")["processInfo"]
    renderers = [process["id"] for process in processes if process["type"] == "renderer"]
    if not renderers:
        raise RuntimeError("Chromium did not create a renderer process")
    if platform.system() == "Linux":
        status = Path(f"/proc/{renderers[0]}/status").read_text().splitlines()
        required = ("NoNewPrivs:\t1", "Seccomp:\t2")
        if not all(field in status for field in required):
            raise RuntimeError("Linux Chromium renderer did not activate its seccomp sandbox")
        print("Linux renderer is running with NoNewPrivs and seccomp filters", flush=True)


def check_file_controls(pipe, session):
    pipe.call("Page.setInterceptFileChooserDialog", {"enabled": True}, session)
    pipe.call("Browser.setDownloadBehavior", {"behavior": "deny", "eventsEnabled": True})
    click_element(pipe, session, "#upload")
    pipe.event("Page.fileChooserOpened", session)
    if pipe.evaluate(session, "document.querySelector('#upload').files.length") != 0:
        raise RuntimeError("Fixture received a file from the intercepted chooser")
    click_element(pipe, session, "#download")
    # The document sandbox may deny the download before the browser dispatches a
    # download event. In either case, the current document and page must survive.
    if not pipe.evaluate(session, "Boolean(document.querySelector('#download'))"):
        raise RuntimeError("Download attempt replaced the browsing page")
    print("Chromium intercepted the native file chooser with an empty selection", flush=True)


def probe(pipe, port, document_policy):
    version = pipe.call("Browser.getVersion")
    print("Browser version", version["product"], "engine revision", version["revision"], flush=True)
    if version["product"] != "Chrome/159.0.8154.112" or version["revision"] != "@320e043c27115e490236803d38a3bac84239eff5":
        raise RuntimeError("The launched Chromium failed the pinned engine identity check")
    target, = page_targets(pipe)
    pipe.call("Target.setDiscoverTargets", {"discover": True})
    session = pipe.call("Target.attachToTarget", {"targetId": target["targetId"], "flatten": True})["sessionId"]
    pipe.call("Page.enable", session=session)
    linked = f"http://localhost:{port}/linked"
    if document_policy:
        pipe.call("Network.enable", session=session)
        pipe.call("Network.setBypassServiceWorker", {"bypass": True}, session)
        install_link_handler(pipe, session, linked)
    url = f"http://127.0.0.1:{port}"
    check_popups(pipe, session, f"{url}/")
    if document_policy:
        check_sandbox(pipe)
        check_stream(pipe, session)
        check_file_controls(pipe, session)
        pipe.evaluate(session, """(async () => {
            await navigator.serviceWorker.register('/service-worker.js');
            await navigator.serviceWorker.ready;
        })()""", await_promise=True)
        check_popups(pipe, session, f"{url}/next")
        if Fixture.hits["/next"] != 1:
            raise RuntimeError("Main-frame navigation escaped the browser response policy via a service worker")
        click_element(pipe, session, 'a[target="_blank"]')
        wait_for_fixture(pipe, session, linked, "title")
        if [page["targetId"] for page in page_targets(pipe)] != [target["targetId"]]:
            raise RuntimeError("Trusted anchor changed the primary page target")
        print("Trusted anchor stayed in one page across origins with framing denied", flush=True)


def test_proxy(pipe, primary_port, proxy, denied_port):
    origin = f"http://127.0.0.1:{primary_port}"
    if "/" not in proxy.forwarded_paths or "/linked" not in proxy.forwarded_paths:
        raise RuntimeError("Chromium did not send both authorized origins through the authenticated proxy")
    target, = page_targets(pipe)
    session = pipe.call("Target.attachToTarget", {"targetId": target["targetId"], "flatten": True})["sessionId"]
    result = pipe.call("Page.navigate", {"url": f"http://127.0.0.1:{denied_port}/blocked"}, session)
    if Fixture.hits["/blocked"] or "/blocked" not in proxy.denied_paths:
        raise RuntimeError("Chromium did not route the denied loopback origin through the proxy")
    if "errorText" in result:
        print("Denied Chromium navigation", result["errorText"], flush=True)
    tls_origin = f"127.0.0.1:{proxy.tls_port}"
    result = pipe.call("Page.navigate", {"url": f"https://{tls_origin}/untrusted"}, session)
    if result.get("errorText") != "net::ERR_CERT_AUTHORITY_INVALID":
        raise RuntimeError("Chromium did not reject the untrusted certificate through the proxy")
    if tls_origin not in proxy.tunneled_authorities or Fixture.hits["/untrusted"]:
        raise RuntimeError("Chromium did not enforce TLS through the authenticated CONNECT tunnel")
    print("Authenticated CONNECT used Chromium's native certificate validation", flush=True)
    connection = http.client.HTTPConnection("127.0.0.1", proxy.server_port, timeout=4)
    try:
        connection.request("GET", f"{origin}/unauthenticated")
        if connection.getresponse().status != 407 or Fixture.hits["/unauthenticated"]:
            raise RuntimeError("Unauthenticated request passed the private proxy")
    finally:
        connection.close()
    print("Chromium used the authenticated proxy and did not bypass it for loopback", flush=True)


def wait_for_proxy_extension(pipe):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        targets = pipe.call("Target.getTargets")["targetInfos"]
        for target in targets:
            if target["type"] != "service_worker" or not target["url"].endswith("/proxy-auth.js"):
                continue
            session = pipe.call("Target.attachToTarget", {
                "targetId": target["targetId"], "flatten": True,
            })["sessionId"]
            try:
                if pipe.evaluate(session, "globalThis.chrome?.webRequest?.onAuthRequired?.hasListeners() ?? false"):
                    return
            finally:
                pipe.call("Target.detachFromTarget", {"sessionId": session})
        time.sleep(0.2)
    raise RuntimeError("Chromium did not register the test proxy's authentication handler")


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


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("browser", type=lambda path: str(Path(path).resolve()))
    parser.add_argument("--scratch", required=True)
    parser.add_argument("--document-policy", action="store_true")
    parser.add_argument("--private-proxy", action="store_true")
    args = parser.parse_args()
    if args.private_proxy and not args.document_policy:
        parser.error("--private-proxy requires --document-policy")
    with contextlib.ExitStack() as resources:
        fixture = resources.enter_context(running(http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture)))
        profile = resources.enter_context(tempfile.TemporaryDirectory(prefix="profile-", dir=args.scratch))
        proxy = None
        if args.private_proxy:
            tls = resources.enter_context(running(untrusted_tls_fixture(Fixture, Path(profile))))
            proxy = resources.enter_context(running(FixedProxy(fixture.server_port, tls.server_port)))
            denied = resources.enter_context(running(http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture)))
        diagnostics = Path(profile) / "chromium.log"
        with diagnostics.open("wb") as stderr:
            switches = ["--block-new-web-contents"]
            if args.document_policy:
                source = Path(__file__).resolve().parent / "policy"
                extension = Path(profile) / "policy"
                extension.mkdir()
                for filename in ("manifest.json", "rules.json"):
                    shutil.copyfile(source / filename, extension / filename)
                switches = [f"--disable-extensions-except={extension}", f"--load-extension={extension}"]
                if proxy:
                    switches += proxy.chromium_options(extension)
            if platform.system() == "Darwin":
                switches += ["--disable-gpu", "--disable-gpu-vsync"]
            pipe = Pipe(args.browser, profile, switches, stderr)
            try:
                if proxy:
                    wait_for_proxy_extension(pipe)
                probe(pipe, fixture.server_port, args.document_policy)
                if proxy:
                    test_proxy(pipe, fixture.server_port, proxy, denied.server_port)
            except Exception:
                print(diagnostics.read_text(errors="replace")[-3000:], flush=True)
                raise
            finally:
                pipe.close()


if __name__ == "__main__":
    main()
