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
import subprocess
import tempfile
import threading
import time

from proxy import FixedProxy, Fixture, running, stage_policy, untrusted_tls_fixture


class PopupPolicyError(RuntimeError):
    pass


class Pipe:
    def __init__(self, browser, path, switches, stderr):
        self.fixture_hits = Fixture.hits.copy()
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
        self.replies = {}
        self.handlers = {}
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

    def receive(self, deadline):
        try:
            result = self.messages.get(timeout=max(0, deadline - time.monotonic()))
        except queue.Empty:
            raise TimeoutError("Timed out waiting for Chromium's private pipe") from None
        if result is None:
            raise RuntimeError("Chromium closed the debugger pipe")
        if "id" in result:
            self.replies[result["id"]] = result
        elif handler := self.handlers.get(result.get("method")):
            handler(result)
        else:
            self.events.append(result)

    def call(self, method, params=None, session=None):
        self.ident += 1
        ident = self.ident
        request = {"id": ident, "method": method, "params": params or {}}
        if session:
            request["sessionId"] = session
        os.write(self.input_write, json.dumps(request).encode() + b"\0")
        deadline = time.monotonic() + 10
        while ident not in self.replies:
            try:
                self.receive(deadline)
            except TimeoutError as error:
                raise RuntimeError(f"{method}: {error}") from error
        response = self.replies.pop(ident)
        if "error" in response:
            raise RuntimeError(f"{method}: {response['error']}")
        return response["result"]

    def event(self, method, session=None, match=lambda _: True):
        deadline = time.monotonic() + 6
        while time.monotonic() < deadline:
            for event in self.events:
                if (event.get("method") == method and event.get("sessionId") == session
                        and match(event["params"])):
                    self.events.remove(event)
                    return event["params"]
            try:
                self.receive(deadline)
            except TimeoutError:
                break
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
    ready = f"location.href === {json.dumps(url)} && Boolean(document.querySelector({json.dumps(selector)}))"
    wait_for_value(pipe, session, ready, True, f"fixture {selector} at {url}")


def wait_for_value(pipe, session, expression, expected, description, await_promise=False):
    deadline = time.monotonic() + 6
    while time.monotonic() < deadline:
        observed = pipe.evaluate(session, expression, await_promise)
        if observed == expected:
            return
        time.sleep(0.06)
    raise RuntimeError(f"Expected {description} = {expected!r}, observed {observed!r}")


def navigate(pipe, session, url):
    response = pipe.call("Page.navigate", {"url": url}, session)
    if "errorText" in response:
        raise RuntimeError(response["errorText"])


def check_popups(pipe, session, url):
    navigate(pipe, session, url)
    wait_for_fixture(pipe, session, url, "#popup")
    exercise_popup(pipe, session, 1)


def exercise_popup(pipe, session, expected_clicks):
    click_element(pipe, session, "#popup")
    wait_for_value(pipe, session, "window.popupClicks", expected_clicks, "fresh trusted popup attempt")
    time.sleep(0.5)
    check_single_page(pipe)


def check_single_page(pipe):
    targets = page_targets(pipe)
    hits = Fixture.hits.copy() - pipe.fixture_hits
    observed = {path: count for path, count in hits.items() if path.endswith("-popup")}
    print("Popup fixture requests", observed, "live page targets", len(targets),
          "observed page targets", len(pipe.discovered_pages), flush=True)
    if len(targets) != 1 or len(pipe.discovered_pages) != 1 or observed:
        raise PopupPolicyError("Native Chromium permitted popup creation")


def click(pipe, session, x, y):
    for action in ("mousePressed", "mouseReleased"):
        pipe.call("Input.dispatchMouseEvent",
                  {"type": action, "x": x, "y": y, "button": "left", "clickCount": 1}, session)


def element_center(pipe, session, selector):
    return pipe.evaluate(session, f"""(() => {{
        const r = document.querySelector({json.dumps(selector)}).getBoundingClientRect();
        return [r.x + r.width / 2, r.y + r.height / 2];
    }})()""")


def click_element(pipe, session, selector):
    click(pipe, session, *element_center(pipe, session, selector))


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


def install_link_handler(pipe, session, destinations):
    world = "helmyard-feasibility"
    pipe.call("Runtime.addBinding", {"name": "followFixtureLink", "executionContextName": world}, session)
    pipe.call("Page.addScriptToEvaluateOnNewDocument", {
        "worldName": world,
        "source": f"""addEventListener('click', event => {{
            const link = event.target instanceof Element && event.target.closest('a[target="_blank"]');
            if (!event.isTrusted || event.defaultPrevented || !link ||
                !{json.dumps(destinations)}.includes(link.href)) return;
            event.preventDefault();
            followFixtureLink(link.href);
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


def run_action(pipe, session, action):
    pipe.evaluate(session, f"actionButton(() => ({action}))")
    click_element(pipe, session, "#action")


def check_file_controls(pipe, session):
    pipe.evaluate(session, """document.querySelector('#upload').addEventListener('cancel',
        () => window.chooserCanceled = true, {once: true})""")
    click_element(pipe, session, "#upload")
    chooser = pipe.event("Page.fileChooserOpened", session)
    if chooser.get("mode") != "selectSingle" or "backendNodeId" not in chooser:
        raise RuntimeError(f"Unexpected legacy chooser event: {chooser}")
    wait_for_value(pipe, session, "document.querySelector('#upload').files.length", 0, "empty file selection")
    wait_for_value(pipe, session, "window.chooserCanceled", True, "file input cancellation event")
    if not pipe.evaluate(session, "isSecureContext"):
        raise RuntimeError("File System Access fixture must run in a secure context")
    for method in ("showOpenFilePicker", "showSaveFilePicker", "showDirectoryPicker"):
        wait_for_value(pipe, session, f"typeof window.{method}", "undefined", f"{method} exposure")
        run_action(pipe, session, f"window.{method}().then(() => 'unexpected file handle')")
        wait_for_value(pipe, session, "actionResult", "TypeError", method)


def check_download(pipe, session, origin, profile):
    click_element(pipe, session, "#download")
    if not pipe.evaluate(session, "Boolean(document.querySelector('#download'))"):
        raise RuntimeError("Download attempt replaced the browsing page")
    # A browser-initiated attachment tests the download deny control independently
    # of the document sandbox, which can prevent site downloads from reaching it.
    download = f"{origin}/download?browser"
    result = pipe.call("Page.navigate", {"url": download}, session)
    if not result.get("isDownload"):
        raise RuntimeError(f"Attachment did not reach browser download policy: {result}")
    began = pipe.event("Browser.downloadWillBegin", match=lambda event: event["url"] == download)
    pipe.event("Browser.downloadProgress", match=lambda event: event["guid"] == began["guid"]
               and event["state"] == "canceled")
    if any(profile.rglob("helmyard-fixture.txt*")):
        raise RuntimeError("Chromium persisted the synthetic attachment")
    print("Browser download started, canceled and left no fixture file", flush=True)


def check_dialogs(pipe, session, origin):
    seen = []

    def handle(event):
        if event["sessionId"] != session or event["params"]["url"] != origin + "/":
            raise RuntimeError("Unexpected JavaScript dialog source")
        kind = event["params"]["type"]
        seen.append(kind)
        pipe.call("Page.handleJavaScriptDialog", {"accept": kind == "beforeunload"}, session)

    pipe.handlers["Page.javascriptDialogOpening"] = handle
    try:
        for kind, action in (("alert", "(alert('synthetic'), 'resumed')"),
                             ("confirm", "confirm('synthetic') ? 'approved' : 'resumed'"),
                             ("prompt", "prompt('synthetic') === null ? 'resumed' : 'approved'")):
            run_action(pipe, session, action)
            pipe.event("Page.javascriptDialogClosed", session)
            wait_for_value(pipe, session, "actionResult", "resumed", f"{kind} continuation")
        pipe.evaluate(session, """addEventListener('beforeunload', event => {
            event.preventDefault();
            event.returnValue = 'fixture';
        })""")
        navigate(pipe, session, origin + "/next")
        pipe.event("Page.javascriptDialogClosed", session)
        wait_for_fixture(pipe, session, origin + "/next", "#popup")
        if seen != ["alert", "confirm", "prompt", "beforeunload"]:
            raise RuntimeError(f"Unexpected JavaScript dialog lifecycle: {seen}")
        print("JavaScript dialogs closed and browsing continued", flush=True)
    finally:
        del pipe.handlers["Page.javascriptDialogOpening"]


def configure_document(pipe, session, destinations):
    pipe.call("Page.enable", session=session)
    pipe.call("Runtime.enable", session=session)
    pipe.call("Network.enable", session=session)
    bypass_worker(pipe, session, True)
    pipe.call("Page.setInterceptFileChooserDialog", {"enabled": True, "cancel": True}, session)
    install_link_handler(pipe, session, destinations)
    pipe.call("Target.setAutoAttach", {"autoAttach": True, "flatten": True, "waitForDebuggerOnStart": True,
                                     "filter": [{"type": "iframe"}, {"exclude": True}]}, session)


def bypass_worker(pipe, session, bypass):
    pipe.call("Network.setBypassServiceWorker", {"bypass": bypass}, session)


def register_worker(pipe, session):
    pipe.evaluate(session, """(async () => {
        await navigator.serviceWorker.register('/service-worker.js');
        await navigator.serviceWorker.ready;
    })()""", await_promise=True)


def check_worker_control(pipe, session, origin):
    navigate(pipe, session, origin + "/")
    register_worker(pipe, session)
    bypass_worker(pipe, session, False)
    try:
        before = Fixture.hits["/worker-page?control"]
        navigate(pipe, session, origin + "/worker-page?control")
        wait_for_value(pipe, session, "document.title", "Worker document", "worker positive control")
        asset = pipe.evaluate(session, "fetch('/worker-asset').then(response => response.text())", True)
        if asset != "worker-asset" or Fixture.hits["/worker-page?control"] != before:
            raise RuntimeError("Positive control failed to serve document and asset from the worker")
    finally:
        bypass_worker(pipe, session, True)


def check_worker_bypass(pipe, session, origin):
    before = Fixture.hits["/worker-page?protected"]
    check_popups(pipe, session, origin + "/worker-page?protected")
    if Fixture.hits["/worker-page?protected"] != before + 1:
        raise RuntimeError("Protected document did not reach the network")
    print("Protected worker-route navigation used the network with popup policy", flush=True)


def check_worker_asset(pipe, session):
    asset = pipe.evaluate(session, "fetch('/worker-asset').then(response => response.text())", True)
    if asset != "worker-asset":
        raise RuntimeError(f"Navigation bypass also bypassed the worker asset: {asset!r}")


def check_worker_capabilities(pipe, session, origin):
    navigate(pipe, session, origin + "/")
    register_worker(pipe, session)
    values = pipe.evaluate(session, """(async () => {
        const worker = (await navigator.serviceWorker.ready).active;
        const query = name => new Promise(resolve => {
            const channel = new MessageChannel();
            channel.port1.onmessage = ({data}) => resolve(data);
            worker.postMessage(name, [channel.port2]);
        });
        return [Notification.permission, ...await Promise.all(
            ['notification', 'paymentManager', 'backgroundFetch'].map(query))];
    })()""", True)
    if values != ["denied", "TypeError", False, False]:
        raise RuntimeError(f"Unexpected worker UI capability state: {values}")


def check_pip(pipe, session, origin, allowed=False):
    navigate(pipe, session, origin + "/pip")
    wait_for_fixture(pipe, session, origin + "/pip", "#popup")
    effective_policy = pipe.evaluate(session, """[
        document.featurePolicy.allowsFeature('picture-in-picture'),
        document.featurePolicy.allowsFeature('fullscreen'),
        typeof window.documentPictureInPicture
    ]""")
    if effective_policy != [allowed, False, "undefined"]:
        raise RuntimeError(f"Unexpected effective PiP, fullscreen and document API policy: {effective_policy}")
    run_action(pipe, session, """(async () => {
        if (!navigator.userActivation.isActive) return 'video fixture had no activation';
        const canvas = document.createElement('canvas');
        const video = document.createElement('video');
        video.srcObject = canvas.captureStream();
        video.muted = true;
        document.body.append(video);
        canvas.getContext('2d').fillRect(0, 0, 20, 20);
        await video.play();
        await video.requestPictureInPicture();
        if (document.pictureInPictureElement !== video) return 'unexpected PiP element';
        await document.exitPictureInPicture();
        return 'entered and exited PiP';
    })()""")
    expected = "entered and exited PiP" if allowed else "SecurityError"
    wait_for_value(pipe, session, "actionResult", expected, "video PiP request result")
    check_single_page(pipe)


def check_document_types(pipe, session, origin):
    for route in ("/exchange", "/pdf"):
        result = pipe.call("Page.navigate", {"url": origin + route}, session)
        if result.get("errorText") != "net::ERR_BLOCKED_BY_CLIENT" or result.get("isDownload"):
            raise RuntimeError(f"Document MIME denial for {route} was not observed: {result}")
        frame = pipe.call("Page.getFrameTree", session=session)["frameTree"]["frame"]
        if frame["url"] == origin + route or frame.get("unreachableUrl", "") not in ("", origin + route):
            raise RuntimeError(f"Unexpected committed document after {route} MIME denial: {frame['url']}")
        check_single_page(pipe)
        print(f"Document MIME denied before commit: {route}", flush=True)
    embedded = origin + "/pdf?embedded"
    navigate(pipe, session, origin + "/embed")
    request = pipe.event("Network.requestWillBeSent", session, lambda event: event["request"]["url"] == embedded)
    failed = pipe.event("Network.loadingFailed", session, lambda event: event["requestId"] == request["requestId"])
    if failed["errorText"] != "net::ERR_BLOCKED_BY_CLIENT":
        raise RuntimeError(f"Unexpected embedded PDF disposition: {failed['errorText']}")
    wait_for_value(pipe, session, "window.embeddedDone", True, "blocked iframe load completion")
    print("Iframe PDF response denied by Chromium", flush=True)


def follow_link(pipe, session, source_session, destination):
    event = pipe.event("Runtime.bindingCalled", source_session)
    if event["name"] != "followFixtureLink" or event["payload"] != destination:
        raise RuntimeError(f"Unexpected trusted link event: {event}")
    navigate(pipe, session, destination)
    wait_for_fixture(pipe, session, destination, "title")
    check_single_page(pipe)


def check_subframe(pipe, session, children, primary, secondary):
    navigate(pipe, session, primary + "/parent")
    destination = secondary + "/worker-page?frame"
    wait_for_fixture(pipe, session, primary + "/parent", "#child")
    deadline = time.monotonic() + 6
    while not children and time.monotonic() < deadline:
        pipe.call("Target.getTargets")
        time.sleep(0.06)
    if len(children) != 1:
        raise RuntimeError(f"Expected one attached cross-origin iframe, observed {len(children)}")
    (frame_id, frame_session), = children.items()
    wait_for_fixture(pipe, frame_session, destination, "#popup")
    if Fixture.hits["/worker-page?frame"] != 1:
        raise RuntimeError("Cross-origin worker-controlled subframe did not reach the network")
    wait_for_value(pipe, session, "document.querySelector('#local').contentWindow.localRan", True,
                   "inherited srcdoc script")
    register_worker(pipe, frame_session)
    bypass_worker(pipe, session, False)
    bypass_worker(pipe, frame_session, False)
    try:
        pipe.evaluate(frame_session, "void (location.search = '?frame-control')")
        wait_for_value(pipe, frame_session, "document.title", "Worker document", "partitioned worker positive control")
        if Fixture.hits["/worker-page?frame-control"]:
            raise RuntimeError("Cross-origin positive control unexpectedly reached the network")
    finally:
        bypass_worker(pipe, frame_session, True)
        bypass_worker(pipe, session, True)
    pipe.evaluate(frame_session, "void (location.search = '?frame-protected')")
    wait_for_fixture(pipe, frame_session, secondary + "/worker-page?frame-protected", "#popup")
    if Fixture.hits["/worker-page?frame-protected"] != 1:
        raise RuntimeError("Protected cross-origin worker route did not reach the network")
    child_url = secondary + "/worker-page?frame-reopened"
    pipe.evaluate(session, f"""(() => {{
        const previous = document.querySelector('#child');
        const replacement = previous.cloneNode(false);
        replacement.src = {json.dumps(child_url)};
        previous.replaceWith(replacement);
    }})()""")
    deadline = time.monotonic() + 6
    while time.monotonic() < deadline:
        pipe.call("Target.getTargets")
        if len(children) == 1 and frame_id not in children:
            break
        time.sleep(0.06)
    else:
        raise RuntimeError("Replacement iframe did not acquire a fresh controlled target")
    (frame_id, frame_session), = children.items()
    frame = pipe.call("DOM.getFrameOwner", {"frameId": frame_id}, session)
    wait_for_fixture(pipe, frame_session, child_url, "#popup")
    if Fixture.hits["/worker-page?frame-reopened"] != 1:
        raise RuntimeError("Fresh cross-origin target bypassed the protected network path")
    # wait_for_fixture observes DOM readiness. The input hit-test also needs
    # the child renderer's surface to be presented in the parent.
    pipe.evaluate(frame_session, "new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done)))",
                  await_promise=True)
    pipe.call("Page.captureScreenshot", {"format": "jpeg", "quality": 40}, session)
    points = pipe.call("DOM.getBoxModel", {"backendNodeId": frame["backendNodeId"]}, session)["model"]["content"]
    x, y = element_center(pipe, frame_session, "#popup")
    mapped_x, mapped_y = points[0] + x, points[1] + y
    wait_for_value(pipe, session, f"document.elementFromPoint({mapped_x}, {mapped_y})?.id",
                   "child", "visible iframe at the trusted click coordinates")
    click(pipe, session, mapped_x, mapped_y)
    wait_for_value(pipe, frame_session, "window.popupClicks", 1, "trusted click inside cross-origin subframe")
    check_single_page(pipe)
    x, y = element_center(pipe, frame_session, "#link")
    click(pipe, session, points[0] + x, points[1] + y)
    follow_link(pipe, session, frame_session, primary + "/frame-linked")


def check_history(pipe, session, primary, secondary):
    cached = primary + "/worker-page?cached"
    linked = secondary + "/linked"
    check_popups(pipe, session, cached)
    pipe.evaluate(session, "window.fixtureWasWarm = true")
    before = Fixture.hits["/worker-page?cached"]
    navigate(pipe, session, linked)
    wait_for_fixture(pipe, session, linked, "title")
    history = pipe.call("Page.getNavigationHistory", session=session)
    index = history["currentIndex"]
    if index < 1:
        raise RuntimeError("Missing Back history entry")
    entry, forward = history["entries"][index - 1:index + 1]
    if (entry["url"], forward["url"]) != (cached, linked):
        raise RuntimeError(f"Wrong history entries: {entry['url']}, {forward['url']}")
    pipe.call("Page.navigateToHistoryEntry", {"entryId": entry["id"]}, session)
    wait_for_fixture(pipe, session, cached, "#popup")
    restored = pipe.evaluate(session, "window.restored === true && window.fixtureWasWarm === true")
    exercise_popup(pipe, session, 2)
    if not restored or Fixture.hits["/worker-page?cached"] != before:
        raise RuntimeError(f"History returned without observed BFCache restoration (restored={restored})")
    pipe.call("Page.navigateToHistoryEntry", {"entryId": forward["id"]}, session)
    wait_for_fixture(pipe, session, linked, "title")


def check_http_cache(pipe, session, primary, secondary):
    url = primary + "/worker-page?http-cache"
    check_popups(pipe, session, url)
    pipe.evaluate(session, "window.cacheFixtureFirstDocument = true")
    before = Fixture.hits["/worker-page?http-cache"]
    navigate(pipe, session, secondary + "/linked")
    wait_for_fixture(pipe, session, secondary + "/linked", "title")
    check_popups(pipe, session, url)
    new_document = pipe.evaluate(session, """!window.cacheFixtureFirstDocument && !window.restored
        && performance.getEntriesByType('navigation')[0].transferSize === 0""")
    if not new_document or Fixture.hits["/worker-page?http-cache"] != before:
        raise RuntimeError("Fresh navigation did not commit the cached HTTP response")


def check_development(pipe, session, origin):
    navigate(pipe, session, origin + "/")
    pipe.evaluate(session, "localStorage.setItem('helmyard-fixture', 'persisted')")
    run_action(pipe, session, """new Promise((resolve, reject) => {
        const socket = new WebSocket('ws://' + location.host + '/hmr');
        socket.onmessage = event => resolve(JSON.parse(event.data).type);
        socket.onerror = reject;
    })""")
    wait_for_value(pipe, session, "actionResult", "update", "synthetic WebSocket HMR update")
    click_element(pipe, session, "form button")
    wait_for_fixture(pipe, session, origin + "/form-result?value=invented", "#submitted")
    wait_for_value(pipe, session, "localStorage.getItem('helmyard-fixture')", "persisted",
                   "storage across trusted form submission")


def attach_primary(pipe):
    version = pipe.call("Browser.getVersion")
    print("Browser version", version["product"], "engine revision", version["revision"], flush=True)
    if version["product"] != "Chrome/159.0.8154.112" or version["revision"] != "@320e043c27115e490236803d38a3bac84239eff5":
        raise RuntimeError("The launched Chromium failed the pinned engine identity check")
    target, = page_targets(pipe)
    pipe.call("Target.setDiscoverTargets", {"discover": True})
    return pipe.call("Target.attachToTarget", {"targetId": target["targetId"], "flatten": True})["sessionId"]


def check_policy_readiness(pipe, session, origin):
    check_popups(pipe, session, origin + "/policy-ready")


def probe(pipe, port, document_policy, profile, failures, reused=False):
    session = attach_primary(pipe)
    primary = f"http://127.0.0.1:{port}"
    secondary = f"http://localhost:{port}"
    if not document_policy:
        pipe.call("Page.enable", session=session)
        check_popups(pipe, session, primary + "/")
        return
    destinations = [secondary + "/linked", primary + "/frame-linked"]
    children = {}

    def attach_child(event):
        if "sessionId" not in event:
            return
        child = event["params"]
        if child["targetInfo"]["type"] != "iframe" or not child["waitingForDebugger"]:
            raise RuntimeError(f"Renderer was not paused before policy: {child['targetInfo']['type']}")
        child_session = child["sessionId"]
        children[child["targetInfo"]["targetId"]] = child_session
        configure_document(pipe, child_session, destinations)
        pipe.call("Runtime.runIfWaitingForDebugger", session=child_session)

    def detach_child(event):
        child_session = event["params"]["sessionId"]
        for target_id, registered in tuple(children.items()):
            if child_session == registered:
                del children[target_id]
                break

    pipe.handlers["Target.attachedToTarget"] = attach_child
    pipe.handlers["Target.detachedFromTarget"] = detach_child
    configure_document(pipe, session, destinations)
    pipe.call("Browser.setDownloadBehavior", {"behavior": "deny", "eventsEnabled": True})
    pipe.call("Browser.setPermission", {"permission": {"name": "notifications"}, "setting": "denied"})
    check_policy_readiness(pipe, session, primary)
    check_sandbox(pipe)
    if reused:
        wait_for_value(pipe, session, "localStorage.getItem('helmyard-fixture')", "persisted", "reused profile storage")
        wait_for_value(pipe, session, "navigator.serviceWorker.getRegistration().then(r => Boolean(r?.active))",
                       True, "reused profile active registration", await_promise=True)
        run_case(failures, "reused profile worker navigation", check_worker_bypass, pipe, session, primary)
        run_case(failures, "reused profile worker assets", check_worker_asset, pipe, session)
        return
    check_stream(pipe, session)
    run_case(failures, "legacy file chooser and File System Access API denial", check_file_controls, pipe, session)
    run_case(failures, "browser download denial", check_download, pipe, session, primary, profile)
    navigate(pipe, session, primary + "/")
    run_case(failures, "JavaScript dialog lifecycle", check_dialogs, pipe, session, primary)
    run_case(failures, "committed document MIME gates", check_document_types, pipe, session, primary)
    run_case(failures, "development form, storage and WebSocket", check_development, pipe, session, primary)
    run_case(failures, "primary worker positive control", check_worker_control, pipe, session, primary)
    run_case(failures, "secondary worker positive control", check_worker_control, pipe, session, secondary)
    run_case(failures, "warm profile worker navigation", check_worker_bypass, pipe, session, primary)
    run_case(failures, "warm profile worker assets", check_worker_asset, pipe, session)
    run_case(failures, "worker UI capability denial", check_worker_capabilities, pipe, session, primary)
    run_case(failures, "video and document PiP denial", check_pip, pipe, session, primary)
    run_case(failures, "cross-origin subframe and trusted link", check_subframe, pipe, session, children,
             primary, secondary)
    run_case(failures, "BFCache history restoration", check_history, pipe, session, primary, secondary)
    run_case(failures, "fresh HTTP cache commit", check_http_cache, pipe, session, primary, secondary)
    navigate(pipe, session, primary + "/next")
    wait_for_fixture(pipe, session, primary + "/next", "#link")
    click_element(pipe, session, "#link")
    follow_link(pipe, session, session, destinations[0])


def run_case(failures, description, check, *args):
    try:
        check(*args)
    except RuntimeError as error:
        failures.append(description)
        print(f"FAIL {description}: {error}", flush=True)
    else:
        print(f"PASS {description}", flush=True)


def test_proxy(pipe, primary_port, proxy, denied_port):
    origin = f"http://127.0.0.1:{primary_port}"
    if "/" not in proxy.forwarded_paths or "/linked" not in proxy.forwarded_paths:
        raise RuntimeError("Chromium did not send both authorized origins through the authenticated proxy")
    if f"127.0.0.1:{primary_port}" not in proxy.tunneled_authorities:
        raise RuntimeError("Chromium did not tunnel the fixture WebSocket through the authenticated proxy")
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
def chromium(browser, profile, switches, proxy):
    if platform.system() == "Darwin":
        switches = [*switches, "--disable-gpu", "--disable-gpu-vsync"]
    diagnostics = Path(profile) / "chromium.log"
    with diagnostics.open("wb") as stderr:
        pipe = Pipe(browser, profile, switches, stderr)
        try:
            if proxy:
                wait_for_proxy_extension(pipe)
            yield pipe
            pipe.call("Browser.close")
        except PopupPolicyError:
            raise
        except Exception:
            print(diagnostics.read_text(errors="replace")[-3000:], flush=True)
            raise
        finally:
            pipe.close()


def check_unprotected_launch(browser, scratch, port, proxy, failures):
    origin = f"http://127.0.0.1:{port}"
    with tempfile.TemporaryDirectory(prefix="control-", dir=scratch) as profile:
        switches = stage_policy(Path(profile), proxy, with_rules=False)
        before = Fixture.hits.copy()
        try:
            with chromium(browser, profile, switches, proxy) as pipe:
                session = attach_primary(pipe)
                pipe.call("Page.enable", session=session)
                run_case(failures, "permissive video PiP control", check_pip, pipe, session, origin, True)
                check_policy_readiness(pipe, session, origin)
        except PopupPolicyError:
            if Fixture.hits["/clicked-popup"] <= before["/clicked-popup"]:
                raise RuntimeError("Missing-policy control lacked the expected real popup request") from None
        else:
            raise RuntimeError("Readiness accepted a native process with an empty rule set")
        if pipe.child.poll() is None or Fixture.hits["/"] != before["/"]:
            raise RuntimeError("Failed readiness did not stop the child before regular fixture navigation")
        print("PASS missing document rules caused readiness refusal and process exit", flush=True)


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
        failures = []
        if args.document_policy:
            run_case(failures, "unprotected controls", check_unprotected_launch, args.browser, args.scratch,
                     fixture.server_port, proxy, failures)
        switches = stage_policy(Path(profile), proxy) if args.document_policy else ["--block-new-web-contents"]
        for reused in (False, True) if args.document_policy else (False,):
            with chromium(args.browser, profile, switches, proxy) as pipe:
                probe(pipe, fixture.server_port, args.document_policy, Path(profile), failures, reused)
                if proxy and not reused:
                    run_case(failures, "authenticated proxy and strict TLS", test_proxy,
                             pipe, fixture.server_port, proxy, denied.server_port)
        if failures:
            raise RuntimeError("Native feasibility failed: " + ", ".join(failures))


if __name__ == "__main__":
    main()
