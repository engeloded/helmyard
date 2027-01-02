"""Exercise SessionBay Browser in standard Safari on an opted-in hosted Mac."""

import base64
import http.client
import json
import os
import secrets
import signal
import struct
import subprocess
import sys
from contextlib import closing, contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit

from fixture import daemon, free_port, process, site, until, wait_for_listener, screenshot_rgb


SAFARIDRIVER = "/usr/bin/safaridriver"
ELEMENT = "element-6066-11e4-a52e-4f735466cecf"
IMAGE = 'img[data-browser-frame][src^="blob:"]'


class Safari:
    """The small subset of W3C WebDriver used by this smoke."""

    def __init__(self, port):
        self.port = port
        self.session = ""

    def request(self, method, path, payload=None):
        with closing(http.client.HTTPConnection("127.0.0.1", self.port, timeout=40)) as conn:
            body = None if payload is None else json.dumps(payload)
            conn.request(method, path, body, {"Content-Type": "application/json"})
            reply = conn.getresponse()
            result = json.load(reply)["value"]
            if reply.status >= 400:
                raise RuntimeError(
                    f"Safari WebDriver {method} {path}: {result['error']}: {result['message']}"
                )
            return result

    def command(self, method, path, payload=None):
        return self.request(method, f"/session/{self.session}{path}", payload)

    def open(self, url):
        self.command("POST", "/url", {"url": url})

    def script(self, script, *args):
        return self.command("POST", "/execute/sync", {"script": script, "args": args})

    def api(self, path, body=None):
        return self.command("POST", "/execute/async", {
            "script": """
                const [url, body, done] = arguments;
                const options = body === null ? {} : {
                    method: "POST",
                    headers: {"Content-Type": "application/json"},
                    body: JSON.stringify(body)
                };
                fetch(url, options).then(async response => {
                    const data = await response.json().catch(() => null);
                    done({status: response.status, data});
                }, error => done({error: String(error)}));
            """,
            "args": [path, body],
        })

    def find(self, selector, label=None):
        return until(label or selector, lambda: self.script("""
            const [selector, text] = arguments;
            return [...document.querySelectorAll(selector)].find(element =>
                (text === null || element.textContent.trim() === text) &&
                !element.matches(':disabled, [readonly]') &&
                element.getBoundingClientRect().width > 0
            ) || null;
        """, selector, label))

    def click(self, element):
        self.command("POST", f"/element/{element[ELEMENT]}/click", {})

    def type(self, element, message):
        self.command("POST", f"/element/{element[ELEMENT]}/value", {"text": message})


@contextmanager
def safari(root):
    port = free_port()
    driver = Safari(port)
    with process([SAFARIDRIVER, "-p", str(port)], root, "safaridriver") as child:
        wait_for_listener(child, lambda: driver.request("GET", "/status")["ready"], "safaridriver")
        try:
            session = driver.request("POST", "/session", {
                "capabilities": {"alwaysMatch": {"browserName": "safari"}},
            })
        except RuntimeError:
            session_diagnostics()
            raise
        driver.session = session["sessionId"]
        try:
            caps = session["capabilities"]
            require(caps["browserName"].lower() == "safari", "Expected standard Safari")
            print(f"Safari {caps['browserVersion']}", flush=True)
            driver.command("POST", "/timeouts", {"pageLoad": 20_000, "script": 10_000})
            yield driver
        finally:
            driver.command("DELETE", "")


def session_diagnostics():
    """Now and then safaridriver waits 30 s for a Safari that has started. Only the system's log tells why."""
    programs = '{"safaridriver", "webinspectord", "Safari"}'
    try:
        shown = subprocess.run(
            ["/usr/bin/log", "show", "--last", "1m", "--style", "compact", "--predicate", f"process IN {programs}"],
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, errors="replace", timeout=60, check=False,
        ).stdout.splitlines()
    except (OSError, subprocess.SubprocessError) as error:
        shown = [f"no system log: {error}"]
    print("System log of the Safari start", *shown[:150], sep="\n", flush=True)
    if len(shown) > 150:
        print(f"... {len(shown)} lines, the last:", *shown[150:][-150:], sep="\n", flush=True)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def check_framing(driver, origin, marker):
    driver.open(origin + "/framing")
    until("both Safari fixture iframe load events", lambda: driver.script(
        "return window.frameLoads?.allowed && window.frameLoads?.blocked;"
    ))
    allowed, blocked = driver.script("""
        return ['allowed', 'blocked'].map(id =>
            document.getElementById(id).contentDocument?.documentElement?.dataset.safariSmoke ?? null
        );
    """)
    require(allowed == marker, "Safari did not render the permitted iframe control")
    require(blocked is None, "Safari framed the target that sent X-Frame-Options and frame-ancestors")
    print("Safari refused the target iframe and rendered the allowed control", flush=True)


def install_runtime(driver):
    endpoint = "/api/browser/runtime"
    status = driver.api(endpoint)
    require(status.get("status") == 200, "Safari CLI-code login did not authenticate")
    start = status["data"]
    require(start["supported"] and not start["installed"], "Expected a fresh supported Chromium installation")
    version = start["offered"]
    print(f"Installing checkout-pinned Chromium {version} through Settings", flush=True)
    accepted = driver.api(endpoint + "/install", {"version": version})
    require(accepted.get("status") == 202, f"Settings rejected the Chromium install: {accepted}")

    def installed():
        reply = driver.api(endpoint)
        require(reply.get("status") == 200, "Could not read the Chromium installation status")
        status = reply["data"]
        if status["job"]["running"]:
            return False
        require(not status["job"].get("error"), f"Chromium install failed: {status['job'].get('error')}")
        require(
            status["installed"] and status["usable"] and status["version"] == version,
            f"Settings did not activate the offered Chromium: {status}",
        )
        return True

    until("native Chromium download, verification and activation", installed, seconds=620)


def wait_for_pixels(driver, expected):
    last = None
    sample = None

    def matches():
        nonlocal last, sample
        point = driver.script("""
            const image = document.querySelector(arguments[0]);
            if (!image?.complete || !image.naturalWidth || !image.naturalHeight) return null;
            const rect = image.getBoundingClientRect();
            if (!rect.width || !rect.height) return null;
            return [(rect.left + rect.width / 2) / innerWidth, (rect.top + rect.height / 2) / innerHeight];
        """, IMAGE)
        if point is None:
            return False
        screenshot = driver.command("GET", "/screenshot")
        last = screenshot_rgb(screenshot, *point)
        sample = (point, screenshot[:32])  # Keep only the PNG header for failure diagnostics.
        return all(abs(channel - want) <= 24 for channel, want in zip(last, expected))

    try:
        until(f"live Browser pixels with fixture RGB {expected}", matches)
    except RuntimeError:
        print(f"Last sampled Safari viewer RGB: {last}", flush=True)
        pixel_diagnostics(driver, sample)
        raise


def pixel_diagnostics(driver, sample):
    diagnostics = {}
    if sample is not None:
        point, header = sample
        width, height = struct.unpack(">II", base64.b64decode(header)[16:24])
        x, y = point
        diagnostics["screenshot"] = {
            "size": [width, height],
            "normalizedPoint": point,
            "pixel": [min(width - 1, max(0, int(x * width))), min(height - 1, max(0, int(y * height)))],
        }
    try:
        diagnostics["pageAtFailure"] = driver.script("""
            const [selector, lastPoint] = arguments;
            const frame = document.querySelector(selector) ?? document.querySelector('canvas[aria-hidden="true"]');
            const rect = frame?.getBoundingClientRect();
            const viewport = visualViewport;
            const hitAt = (x, y) => {
                const element = document.elementFromPoint(x, y);
                return element && {tag: element.localName, frame: element === frame};
            };
            const width = frame instanceof HTMLImageElement ? frame.naturalWidth : frame?.width;
            const height = frame instanceof HTMLImageElement ? frame.naturalHeight : frame?.height;
            let backingCenter = null;
            if (width && height) {
                try {
                    const sample = document.createElement('canvas');
                    sample.width = sample.height = 1;
                    const context = sample.getContext('2d');
                    if (context) {
                        context.drawImage(frame, width >> 1, height >> 1, 1, 1, 0, 0, 1, 1);
                        backingCenter = Array.from(context.getImageData(0, 0, 1, 1).data);
                    }
                } catch {
                    backingCenter = 'unreadable';
                }
            }
            return {
                innerViewport: [innerWidth, innerHeight],
                visualViewport: viewport && [viewport.offsetLeft, viewport.offsetTop, viewport.width, viewport.height, viewport.scale],
                devicePixelRatio,
                frame: rect && {
                    tag: frame.localName,
                    raster: [width, height],
                    rect: [rect.left, rect.top, rect.width, rect.height],
                    backingCenter,
                    centerHit: hitAt(rect.left + rect.width / 2, rect.top + rect.height / 2),
                },
                lastPointHit: lastPoint && hitAt(lastPoint[0] * innerWidth, lastPoint[1] * innerHeight),
            };
        """, IMAGE, sample[0] if sample is not None else None)
    except (RuntimeError, OSError, http.client.HTTPException, ValueError, KeyError):
        diagnostics["pageAtFailure"] = "unavailable"
    print("Safari viewer pixel diagnostics " + json.dumps(diagnostics, sort_keys=True), flush=True)


def check_inspector(driver, base, marker):
    driver.click(driver.find('button[aria-label="DevTools"]'))
    frame = 'iframe[title="Chromium DevTools"]'
    driver.find(frame)
    url = urlsplit(driver.script("return document.querySelector(arguments[0]).src;", frame))
    require(
        f"{url.scheme}://{url.netloc}" == base and
        url.path.startswith("/api/browser/devtools/"),
        "Expected the real hosted DevTools frontend iframe",
    )
    # The Elements tree shows this value only after receiving the target DOM over inspector CDP.
    until("hosted DevTools Elements tree with the current target's DOM", lambda: driver.script("""
        const [selector, marker] = arguments;
        const doc = document.querySelector(selector)?.contentDocument;
        function hasTarget(root) {
            return [...root.querySelectorAll('.webkit-html-tag')].some(tag =>
                tag.getClientRects().length && tag.textContent.includes('data-safari-smoke') &&
                tag.textContent.includes(marker)
            ) || [...root.querySelectorAll('*')].some(element =>
                element.shadowRoot && hasTarget(element.shadowRoot)
            );
        }
        return doc && hasTarget(doc);
    """, frame, marker + "-after"))
    print("Hosted DevTools displayed the live Chromium DOM inside Safari", flush=True)


def check_browser(driver, base, origin, marker):
    driver.open(base + "/browser")
    address = 'input[aria-label="URL"]'
    driver.type(driver.find(address), urlsplit(origin).netloc + "/blocked")
    driver.click(driver.find("button[type=submit]", "Go"))
    driver.click(driver.find("button", "Allow and open"))
    try:
        until("normalized private fixture URL", lambda: driver.script(
            "return document.querySelector(arguments[0])?.value === arguments[1];", address, origin + "/blocked"
        ))
    except RuntimeError:
        try:
            says = driver.script(
                "return [document.querySelector(arguments[0])?.value, location.href,"
                " ...[...document.querySelectorAll('[role=alert], [role=status]')].map(e => e.textContent)];", address
            )
        except (RuntimeError, OSError, http.client.HTTPException, ValueError, KeyError):
            says = "nothing: unavailable"
        print("The page says", says, flush=True)
        raise
    wait_for_pixels(driver, (181, 29, 131))

    driver.click(driver.find(IMAGE))
    until("Chromium navigation after Safari clicked the pixel viewer", lambda: driver.script(
        "return document.querySelector(arguments[0])?.value === arguments[1];", address, origin + "/after"
    ))
    wait_for_pixels(driver, (22, 133, 81))
    print("Bare local URL and a click in the Safari viewer drove Chromium and changed the streamed pixels", flush=True)
    check_inspector(driver, base, marker)


def main():
    # --enable changes the runner's Safari setting, so there is deliberately no local mode.
    hosted = {
        "SESSIONBAY_SAFARI_HOSTED": "1",
        "GITHUB_ACTIONS": "true",
        "RUNNER_ENVIRONMENT": "github-hosted",
        "RUNNER_OS": "macOS",
    }
    require(sys.platform == "darwin" and all(os.getenv(k) == v for k, v in hosted.items()),
            "Safari smoke requires SESSIONBAY_SAFARI_HOSTED=1 on a GitHub-hosted macOS runner")
    binary = Path(__file__).resolve().parents[3] / "bin" / "sessionbay"
    require(os.access(binary, os.X_OK), "Run make build in this checkout first")
    subprocess.run(["/usr/bin/sudo", "-n", SAFARIDRIVER, "--enable"], check=True, timeout=30)
    marker = "fixture-" + secrets.token_hex(6)
    # Short path for private Unix sockets, including tmux and Chromium.
    with TemporaryDirectory(prefix="hy-safari-", dir="/tmp") as scratch:
        root = Path(scratch)
        with site(marker) as target, daemon(binary, root) as (base, code), safari(root) as driver:
            check_framing(driver, target, marker)
            driver.open(base + "/login")
            driver.type(driver.find("#login-code"), code)
            driver.click(driver.find("button[type=submit]", "Log in"))
            until("Safari login redirect", lambda: driver.script("return location.pathname !== '/login';"))
            install_runtime(driver)
            check_browser(driver, base, target, marker)


def terminate(_signal, _frame):
    raise SystemExit("Safari smoke interrupted")


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, terminate)
    try:
        main()
    except (RuntimeError, OSError, ValueError, subprocess.SubprocessError) as error:
        raise SystemExit(f"Safari smoke failed: {error}") from None
