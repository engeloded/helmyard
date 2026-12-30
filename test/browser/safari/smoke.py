"""Exercise Helmyard Browser in standard Safari on an opted-in hosted Mac."""

import http.client
import json
import os
import secrets
import signal
import subprocess
import sys
from contextlib import closing, contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit

from fixture import daemon, free_port, process, site, until, wait_for_listener


SAFARIDRIVER = "/usr/bin/safaridriver"
ELEMENT = "element-6066-11e4-a52e-4f735466cecf"
IMAGE = 'img[src^="blob:"]'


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
        session = driver.request("POST", "/session", {
            "capabilities": {"alwaysMatch": {"browserName": "safari"}},
        })
        driver.session = session["sessionId"]
        try:
            caps = session["capabilities"]
            require(caps["browserName"].lower() == "safari", "Expected standard Safari")
            print(f"Safari {caps['browserVersion']}", flush=True)
            driver.command("POST", "/timeouts", {"pageLoad": 20_000, "script": 10_000})
            yield driver
        finally:
            driver.command("DELETE", "")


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
    def pixel():
        return driver.command("POST", "/execute/async", {
            "script": """
                const [selector, done] = arguments;
                const image = document.querySelector(selector);
                if (!image?.complete || !image.naturalWidth || !image.naturalHeight ||
                    !image.getBoundingClientRect().width || !image.getBoundingClientRect().height) {
                    done(null);
                    return;
                }
                const source = image.currentSrc;
                image.decode().then(() => {
                    if (image.currentSrc !== source) { done(null); return; }
                    const canvas = document.createElement('canvas');
                    canvas.width = canvas.height = 1;
                    const context = canvas.getContext('2d');
                    try {
                        context.drawImage(image, image.naturalWidth >> 1, image.naturalHeight >> 1, 1, 1, 0, 0, 1, 1);
                        done(Array.from(context.getImageData(0, 0, 1, 1).data));
                    } catch (error) {
                        done(null);
                    }
                }, () => done(null));
            """,
            "args": [IMAGE],
        })

    def matches():
        actual = pixel()
        return actual and actual[3] == 255 and all(
            abs(channel - want) <= 18 for channel, want in zip(actual, expected)
        )

    until(f"live Browser pixels with fixture RGB {expected}", matches)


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
    until("normalized private fixture URL", lambda: driver.script(
        "return document.querySelector(arguments[0])?.value === arguments[1];", address, origin + "/blocked"
    ))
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
        "HELMYARD_SAFARI_HOSTED": "1",
        "GITHUB_ACTIONS": "true",
        "RUNNER_ENVIRONMENT": "github-hosted",
        "RUNNER_OS": "macOS",
    }
    require(sys.platform == "darwin" and all(os.getenv(k) == v for k, v in hosted.items()),
            "Safari smoke requires HELMYARD_SAFARI_HOSTED=1 on a GitHub-hosted macOS runner")
    binary = Path(__file__).resolve().parents[3] / "bin" / "helmyard"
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
