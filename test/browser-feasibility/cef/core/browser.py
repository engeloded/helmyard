"""Native helper supervision and its inherited Chromium debugger pipe."""

import base64
import contextlib
import fcntl
import json
import os
from pathlib import Path
import queue
import struct
import subprocess
import sys
import threading
import time

SOURCE = Path(__file__).resolve().parent
PINS = json.loads(SOURCE.joinpath("pins.json").read_text())

# Reuse the workspace fixture's document trace and Linux seccomp checks.
sys.path.insert(0, str(SOURCE.parents[1] / "workspace"))
from renderer_sandbox import linux_status, require_sandbox

SWITCHES = [
    "--disable-background-networking",
    "--disable-component-update",
    "--disable-sync",
    "--disable-quic",
    "--no-default-browser-check",
    "--no-first-run",
    "--no-proxy-server",
    "--password-store=basic",
]


def lines(stream, output):
    try:
        for line in stream:
            line = line.rstrip("\n")
            print(line, flush=True)
            output.put(line)
    finally:
        output.put(None)


def descendants(pid):
    entries = {pid}
    pending = [pid]
    while pending:
        for tid in (Path(f"/proc/{pending.pop()}") / "task").glob("*/children"):
            try:
                children = tid.read_text().split()
            except (FileNotFoundError, ProcessLookupError):
                continue
            for child in map(int, children):
                if child not in entries:
                    pending.append(child)
                    entries.add(child)
    return entries


class CDP:
    def __init__(self, read, write, pid):
        self.browser_pid = pid
        self.sequence = 0
        self.output = queue.Queue()
        self.events = []
        self.pages = set()
        self.write = write

        def receive():
            pending = b""
            with os.fdopen(read, "rb", buffering=0) as source:
                while data := source.read(65536):
                    *complete, pending = (pending + data).split(b"\0")
                    for message in complete:
                        self.output.put(json.loads(message))
            self.output.put(None)

        self.reader = threading.Thread(target=receive, daemon=True)
        self.reader.start()

    def next(self, end):
        value = self.output.get(timeout=max(0, end - time.monotonic()))
        if value is None:
            raise RuntimeError("Chromium closed inherited CDP pipe")
        if value.get("method") == "Target.targetCreated":
            target = value["params"]["targetInfo"]
            if target["type"] == "page":
                self.pages.add(target["targetId"])
        return value

    def call(self, method, params=None, session=None):
        self.sequence += 1
        command = {"id": self.sequence, "method": method, "params": params or {}}
        if session:
            command["sessionId"] = session
        os.write(self.write, json.dumps(command).encode() + b"\0")
        end = time.monotonic() + 8
        try:
            while (item := self.next(end)).get("id") != self.sequence:
                self.events.append(item)
        except queue.Empty as error:
            raise RuntimeError(f"CDP timed out: {method}") from error
        if "error" in item:
            raise RuntimeError(f"{method}: {item['error']}")
        return item["result"]

    def event(self, method, session, match=lambda _: True):
        end = time.monotonic() + 8
        while True:
            for index, item in enumerate(self.events):
                if (item.get("method") == method and item.get("sessionId") == session
                        and match(item["params"])):
                    return self.events.pop(index)["params"]
            self.events.append(self.next(end))

    def evaluate(self, session, expression, await_promise=False):
        result = self.call("Runtime.evaluate", {"expression": expression,
                           "returnByValue": True, "awaitPromise": await_promise}, session)
        if "exceptionDetails" in result:
            raise RuntimeError(f"Evaluation failed: {result['exceptionDetails']['text']}")
        return result["result"].get("value")

    def close(self):
        os.close(self.write)
        self.reader.join(timeout=2)


class Browser:
    def __init__(self, helper, scratch, evidence, phase):
        self.phase = phase
        self.profile = scratch / "persistent"
        path = scratch / phase
        for folder in (path, self.profile, path / "xdg", path / "tmp"):
            folder.mkdir(exist_ok=True)
        env = {key: os.environ[key] for key in ("PATH", "HOME", "LANG", "XDG_CONFIG_HOME",
               "XDG_CACHE_HOME", "XDG_DATA_HOME")}
        env.update(TMPDIR=str(path / "tmp"), XDG_RUNTIME_DIR=str(path / "xdg"),
                   CEF_PROBE_PROFILE=str(self.profile))
        args = [*SWITCHES, "--disable-gpu", "--remote-debugging-pipe", "--site-per-process",
                "--headless"]
        with contextlib.ExitStack() as parent:
            read, self.send = os.pipe()
            received, write = os.pipe()
            forwarded = [fcntl.fcntl(fd, fcntl.F_DUPFD_CLOEXEC, 10) for fd in (read, write)]
            for fd in [read, write, *forwarded]:
                parent.callback(os.close, fd)
            err = parent.enter_context((evidence / f"{phase}.stderr").open("wb"))
            self.child = subprocess.Popen(
                ["/bin/bash", "-c", 'exec 3<&"$1" 4>&"$2"; shift 2; exec "$@"',
                 "cef-probe", *map(str, forwarded), str(helper), *args],
                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err,
                cwd=path, env=env, pass_fds=tuple(forwarded), text=True,
            )
            self.pipe = CDP(received, self.send, self.child.pid)
        self.messages = queue.Queue()
        self.history = []
        self.reader = threading.Thread(target=lines, args=(self.child.stdout, self.messages), daemon=True)
        self.reader.start()

    def command(self, data):
        self.child.stdin.write(data + "\n")
        self.child.stdin.flush()

    def wait(self, prefix):
        end = time.monotonic() + 8
        while True:
            message = self.messages.get(timeout=max(0, end - time.monotonic()))
            if message is None:
                raise RuntimeError(f"CEF exited before {prefix}")
            self.history.append(message)
            if message.startswith(prefix):
                return message

    def attach(self):
        assert self.wait("CREATE ").split() == ["CREATE", "1", "1", "0", "1", "2", "0"]
        self.version = self.pipe.call("Browser.getVersion")
        assert self.version["product"] == f"Chrome/{PINS['chromium']['version']}", self.version
        assert self.version["revision"] == "@" + PINS["chromium"]["revision"], self.version
        assert f"CEF {PINS['cef']['version']} Chromium {PINS['chromium']['version']}" in self.history
        print("browser version", self.version, flush=True)
        self.pipe.call("Target.setDiscoverTargets", {"discover": True})
        all_targets = self.pipe.call("Target.getTargets")["targetInfos"]
        pages = [target for target in all_targets if target["type"] == "page"]
        assert len(pages) == 1, all_targets
        self.target = pages[0]["targetId"]
        self.session = self.pipe.call("Target.attachToTarget", {"targetId": self.target, "flatten": True})["sessionId"]
        self.pipe.call("Page.enable", session=self.session)
        self.pipe.call("Network.enable", session=self.session)
        self.pipe.call("Target.setAutoAttach", {"autoAttach": True, "flatten": True, "waitForDebuggerOnStart": False},
                       self.session)
        self.command('cdp {"id":901,"method":"Target.getTargetInfo"}')
        cdp = json.loads(self.wait('CDP {"id":901')[4:])
        assert cdp["result"]["targetInfo"]["targetId"] == self.target, cdp
        print("same target on inherited Chrome pipe and CEF observer", self.target, flush=True)

    def evaluate(self, expr, promise=False):
        return self.pipe.evaluate(self.session, expr, promise)

    def until(self, expr, expected):
        end = time.monotonic() + 8
        observed = None
        while time.monotonic() < end:
            try:
                observed = self.evaluate(expr)
            except RuntimeError as error:
                if "context" not in str(error).lower():
                    raise
            if observed == expected:
                return
            time.sleep(0.045)
        raise AssertionError((expr, expected, observed))

    def load(self, url, title):
        self.command("load " + url)
        self.until("[location.href,document.title]", [url, title])

    def click(self, selector):
        x, y = self.evaluate(f"""(() => {{
            const r = document.querySelector({json.dumps(selector)}).getBoundingClientRect();
            return [Math.floor(r.x + r.width/2), Math.floor(r.y + r.height/2)];
        }})()""")
        self.command(f"click {x} {y}")

    def paint_count(self):
        self.command("paint")
        return int(self.wait("PAINT ").split()[1])

    def capture(self, points=((48, 32), (185, 36))):
        result = self.pipe.call("Page.captureScreenshot", {"format": "png", "fromSurface": True},
                                self.session)
        png = base64.b64decode(result["data"], validate=True)
        assert png[:8] == b"\x89PNG\r\n\x1a\n"
        width, height = struct.unpack(">II", png[16:24])
        assert (width, height) in {(640, 360), (720, 400)}, (width, height)
        raw = subprocess.run(
            ["/usr/bin/ffmpeg", "-v", "error", "-xerror", "-threads", "1", "-f", "image2pipe",
             "-i", "pipe:0", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "bgra", "pipe:1"],
            input=png, capture_output=True, timeout=5, check=True).stdout
        assert len(raw) == width * height * 4
        pixels = []
        for x, y in points:
            assert 0 <= x < width and 0 <= y < height, (x, y, width, height)
            start = (width * y + x) * 4
            pixels.append(tuple(raw[start:start + 4]))
        return (width, height), *pixels

    def sandbox(self, url):
        result = require_sandbox(self.pipe, self.session, url)
        pid = result["renderer"]
        assert pid in descendants(self.child.pid)
        namespaces = {}
        for name in ("user", "pid", "net"):
            host = Path(f"/proc/{self.child.pid}/ns/{name}").readlink()
            renderer = Path(f"/proc/{pid}/ns/{name}").readlink()
            assert host != renderer, (name, host, renderer)
            namespaces[name] = (str(host), str(renderer))
        print("Page renderer uses distinct namespaces", namespaces, flush=True)
        print("Attributed renderer", url, pid, flush=True)
        return {**result, "browser": self.child.pid, "browser_status": linux_status(self.child.pid),
                "renderer_status": linux_status(pid), "namespaces": namespaces}

    def expect_single_page(self):
        page_ids = [target["targetId"] for target in self.pipe.call("Target.getTargets")["targetInfos"]
                    if target["type"] == "page"]
        assert page_ids == [self.target] and self.pipe.pages == {self.target}, (page_ids, self.pipe.pages)
        self.paint_count()  # Native stdout barrier after the browser and CDP actions.
        assert [line for line in self.history if line.startswith("CREATE ")] == ["CREATE 1 1 0 1 2 0"]

    def listener_check(self, ports):
        listeners = set()
        for table in ("tcp", "tcp6"):
            for line in Path(f"/proc/net/{table}").read_text().splitlines()[1:]:
                fields = line.split()
                if fields[3] == "0A":
                    listeners.add((table, fields[1]))
        expected = {("tcp", f"0100007F:{port:04X}") for port in ports}
        assert listeners == expected, (listeners, expected)
        for table in ("udp", "udp6"):
            sockets = Path(f"/proc/net/{table}").read_text().splitlines()[1:]
            assert not sockets, (table, sockets)
        print("Only the two fixture TCP listeners; zero UDP sockets", sorted(listeners), flush=True)
        return {"fixture_tcp_listeners": len(listeners), "unexpected_tcp_listeners": 0, "udp_sockets": 0}

    def close(self):
        pids = descendants(self.child.pid) - {self.child.pid}
        try:
            if self.child.poll() is None:
                self.command("close")
                self.wait("CLOSE ")
                self.child.wait(timeout=8)
        except (BrokenPipeError, queue.Empty, RuntimeError, subprocess.TimeoutExpired):
            self.child.terminate()
            try:
                self.child.wait(timeout=3)
            except subprocess.TimeoutExpired:
                self.child.kill()
                self.child.wait(timeout=3)
        finally:
            self.pipe.close()
            self.reader.join(timeout=2)
        print(self.phase, "helper exit", self.child.returncode, flush=True)
        assert self.child.returncode == 0
        while not self.messages.empty():
            if (message := self.messages.get_nowait()) is not None:
                self.history.append(message)
        assert [line for line in self.history if line.startswith("CLOSE ")] == ["CLOSE 1"]
        assert [line for line in self.history if line.startswith("CREATE ")] == ["CREATE 1 1 0 1 2 0"]
        for _ in range(25):
            live = {pid for pid in pids if (Path(f"/proc/{pid}") / "cmdline").exists()
                    and (Path(f"/proc/{pid}") / "cmdline").read_bytes()}
            if not live:
                break
            time.sleep(0.05)
        assert not live, live
