"""Qualify the pinned displayless CEF mechanism against two synthetic origins."""

import json
import math
import os
from pathlib import Path
import platform
import statistics
import sys
import time
from urllib.parse import urlsplit

from browser import Browser, PINS
from fixtures import DENIED, Fixtures


CAPTURE_SECONDS = 6.0
FRAME_PERIOD = 0.1
MAX_FRAME_GAP = 1.25
MIN_FRAMES_PER_SECOND = 4


def popup(browser, path, *, main):
    message = browser.wait("CANCEL ")
    # Default Chromium popup policy can suppress automatic scripts before CEF.
    while message.endswith("/automatic-popup"):
        message = browser.wait("CANCEL ")
    _, page, _, gesture, _, source, url = message.split()
    assert (page, gesture, source, urlsplit(url).path) == ("1", "1", str(int(main)), path), message


def activated_popup(browser):
    attempt = browser.evaluate("window.clicked[0]")
    browser.click("#popup")
    browser.until("window.clicked", [attempt + 1, True, True, "returned"])
    popup(browser, "/clicked-popup", main=True)


def worker_document(browser, fixtures, primary, query):
    url = f"{primary}/worker-page?{query}"
    host = urlsplit(primary).netloc
    baseline = fixtures.snapshot()
    browser.load(url, "Worker document")
    browser.until("!!navigator.serviceWorker.controller", True)
    assert browser.evaluate("fetch('/worker-asset').then(r=>r.text())", True) == "worker-asset"
    event = browser.pipe.event("Network.responseReceived", browser.session,
                               lambda event: event["response"]["url"] == url and event["type"] == "Document")
    assert event["response"]["fromServiceWorker"], event
    hits = fixtures.snapshot() - baseline
    documents, assets = hits[host, f"/worker-page?{query}"], hits[host, "/worker-asset"]
    assert assets == 0 and documents <= int(query == "reopened"), (query, documents, assets)
    if query != "warm":
        assert hits[host, "/seed"] == hits[host, "/service-worker.js"] == 0
    observation = {"phase": query, "url": url, "from_service_worker": True,
                   "document_network_requests": documents, "asset_network_requests": assets}
    print("Worker response", observation, flush=True)
    return observation


def sample_frames(browser, width, height):
    started = time.monotonic()
    ends = []
    delays = []
    motion = []
    clicked = None
    feedback_ms = None
    while time.monotonic() < started + CAPTURE_SECONDS:
        if clicked is None and time.monotonic() >= started + CAPTURE_SECONDS / 2:
            clicked = time.monotonic()
            browser.command("click 185 36")
        frame_start = time.monotonic()
        dimensions, color, feedback = browser.capture()
        now = time.monotonic()
        assert dimensions == (width, height), dimensions
        assert color[1] == 0 and color[3] == 255 and color[0] + color[2] > 100, color
        if clicked is None:
            assert feedback == (60, 45, 30, 255), feedback
        elif feedback_ms is None and feedback == (55, 160, 15, 255):
            feedback_ms = round((now - clicked) * 1000, 1)
        ends.append(now)
        delays.append(now - frame_start)
        motion.append(color)
        # One in-flight capture. Skip elapsed slots so a slow capture cannot cause a burst.
        next_slot = started + FRAME_PERIOD * (1 + math.floor((now - started) / FRAME_PERIOD))
        time.sleep(max(0, min(next_slot, started + CAPTURE_SECONDS) - now))

    ended = time.monotonic()
    gaps = [later - earlier for earlier, later in zip([started, *ends], [*ends, ended])]
    elapsed = ended - started
    changes = sum(a != b for a, b in zip(motion, motion[1:]))
    fps = len(ends) / elapsed
    assert fps >= MIN_FRAMES_PER_SECOND and max(gaps) <= MAX_FRAME_GAP, (fps, max(gaps))
    assert len(set(motion)) >= 8 and changes >= len(motion) / 2, (len(set(motion)), changes)
    assert feedback_ms is not None and feedback_ms <= 1000, feedback_ms
    browser.until("window.feedback", [True, True])
    metrics = {
        "dimensions": [width, height], "sample_seconds": CAPTURE_SECONDS,
        "elapsed_seconds": round(elapsed, 3), "frames": len(ends), "decode_errors": 0,
        "frames_per_second": round(fps, 2), "changed_samples": changes,
        "distinct_motion_colors": len(set(motion)), "max_gap_ms": round(max(gaps) * 1000, 1),
        "capture_decode_p50_ms": round(statistics.median(delays) * 1000, 1),
        "capture_decode_p95_ms": round(sorted(delays)[math.ceil(len(delays) * 0.95) - 1] * 1000, 1),
        "pointer_to_decoded_feedback_ms": feedback_ms,
    }
    print("Displayless decoded PNG", metrics, flush=True)
    return metrics


def capture_and_input(browser):
    initial_dimensions, _, _ = browser.capture()
    assert initial_dimensions == (640, 360), initial_dimensions
    browser.command("resize 720 400")
    for _ in range(30):
        dimensions, _, _ = browser.capture()
        if dimensions == (720, 400):
            break
    assert dimensions == (720, 400), dimensions
    capture = sample_frames(browser, *dimensions)
    browser.click("#entry")
    browser.until("document.activeElement.id", "entry")
    browser.command("text ok")
    browser.until("[document.querySelector('#entry').value, inputTrusted]", ["ok", [True, True]])
    capture["on_paint_callbacks"] = browser.paint_count()
    return capture


def linked_page(browser, fixtures, secondary):
    destination = secondary + "/linked"
    key = urlsplit(secondary).netloc, "/linked"
    before = fixtures.snapshot()[key]
    link_script = f"""window.addEventListener('click', event => {{
      const anchor = event.target.closest('a#link[target=_blank]');
      if (!anchor || anchor.href !== {json.dumps(destination)}) return;
      event.preventDefault();
      const trusted = event.isTrusted && navigator.userActivation.isActive;
      anchor.dataset.fixtureTrusted = String(trusted);
      if (trusted) location.assign(anchor.href);
    }}, true)"""
    browser.pipe.call("Page.addScriptToEvaluateOnNewDocument",
                      {"source": link_script, "worldName": "fixture-owned-links", "runImmediately": True},
                      browser.session)
    # Show that an ordinary script click is seen by the fixture but never qualifies as trusted.
    url = browser.evaluate("location.href")
    click_result = browser.evaluate("""(() => {
      const anchor = document.querySelector('#link');
      anchor.click();
      return [anchor.dataset.fixtureTrusted, location.href];
    })()""")
    assert click_result == ["false", url] and fixtures.snapshot()[key] == before
    browser.click("#link")
    browser.until("[location.href, document.title]", [destination, "Second origin"])
    assert fixtures.snapshot()[key] == before + 1
    assert browser.pipe.call("Target.getTargetInfo", session=browser.session)["targetInfo"]["targetId"] == browser.target
    browser.expect_single_page()
    return browser.sandbox(destination)


def frame_popups(browser, primary, secondary):
    results = []
    for index, origin in enumerate((primary, secondary)):
        url = f"{origin}/frame?case={index}"
        browser.evaluate(f"""(() => {{
          document.querySelector('#child')?.remove();
          const child = Object.assign(document.createElement('iframe'), {{id: 'child', src: {json.dumps(url)}}});
          child.style.cssText = 'position:absolute;left:320px;top:100px;width:260px;height:140px;border:0';
          document.body.append(child);
        }})()""")
        if index == 0:
            browser.until("document.querySelector('#child').contentDocument?.title", "Owned child frame")
            read_attempt = lambda: browser.evaluate("document.querySelector('#child').contentWindow.attempt")
        else:
            iframe = browser.pipe.event("Target.attachedToTarget", browser.session,
                                        lambda event: event["targetInfo"]["type"] == "iframe")
            child = iframe["sessionId"]
            for _ in range(40):
                if browser.pipe.evaluate(child, "[location.href,document.title]") == [url, "Owned child frame"]:
                    break
                time.sleep(0.05)
            else:
                raise AssertionError("Cross-site iframe did not commit its fixture document")
            read_attempt = lambda: browser.pipe.evaluate(child, "window.attempt")
        browser.command("click 414 145")
        popup(browser, "/frame-popup", main=False)
        assert read_attempt() == [True, True, "returned"]
        browser.expect_single_page()
        results.append({"kind": "same-origin" if index == 0 else "cross-site-oopif",
                        "trusted_event": True, "native_veto": True})
    return results


def dedicated_worker(browser, primary):
    assert browser.evaluate("""new Promise(resolve => {
      const worker = window.ownedWorker = new Worker('/dedicated.js');
      worker.onmessage = event => resolve(event.data);
    })""", True) == "owned-dedicated-worker"
    worker = browser.pipe.event("Target.attachedToTarget", browser.session,
                                lambda event: event["targetInfo"]["type"] == "worker")
    assert browser.pipe.evaluate(worker["sessionId"], "self.location.href") == primary + "/dedicated.js"


def exercise(browser, fixtures, primary, secondary, ports):
    browser.attach()
    browser.listener_check(ports)
    if browser.phase == "warm":
        for origin in (primary, secondary):
            for path in DENIED:
                control = path + "?request-control"
                browser.load(origin + control, "Popup destination control")
                assert fixtures.snapshot()[urlsplit(origin).netloc, control] == 1
        browser.load(primary + "/seed", "Synthetic seed")
        assert browser.evaluate("fetch('/worker-asset').then(r=>r.text())", True) == "network-asset"
        assert browser.evaluate("""(async () => {
          await navigator.serviceWorker.register('/service-worker.js');
          return !!(await navigator.serviceWorker.ready).active;
        })()""", True)
        browser.until("!!navigator.serviceWorker.controller", True)

    first = worker_document(browser, fixtures, primary, browser.phase)
    worker_documents = [first]
    sandbox = [browser.sandbox(first["url"])]
    if browser.phase == "reopened":
        next_document = worker_document(browser, fixtures, primary, "reopened-warm")
        worker_documents.append(next_document)
        sandbox.append(browser.sandbox(next_document["url"]))
    worker_url = worker_documents[-1]["url"]
    browser.until("window.autoAttempt", ["before", "returned"])
    activated_popup(browser)
    capture = capture_and_input(browser)
    dedicated_worker(browser, primary)
    sandbox.append(linked_page(browser, fixtures, secondary))
    assert sandbox[0]["renderer"] != sandbox[-1]["renderer"]
    browser.command("back")
    browser.until("[location.href, document.title]", [worker_url, "Worker document"])
    restored = browser.evaluate("window.wasRestored")
    activated_popup(browser)
    frames = frame_popups(browser, primary, secondary)
    sockets = browser.listener_check(ports)
    hits = fixtures.snapshot()
    assert all(hits[urlsplit(origin).netloc, path] == 0
               for origin in (primary, secondary) for path in DENIED)
    browser.expect_single_page()
    automatic_callbacks = sum(line.startswith("CANCEL ") and line.endswith("/automatic-popup")
                              for line in browser.history)
    return {"phase": browser.phase, "browser_version": browser.version, "target_id": browser.target,
            "capture": capture, "trusted_keyboard": True, "main_vetoes": 2,
            "automatic_script_ran": True, "automatic_veto_callbacks": automatic_callbacks,
            "popup_destination_requests": 0, "extra_page_targets": 0,
            "trusted_link_same_page": True, "worker_attached": True, "sockets": sockets,
            "back_pageshow_persisted": restored, "frame_popups": frames,
            "worker_documents": worker_documents, "renderer_sandbox": sandbox}


def main(helper, scratch, evidence):
    if os.getpid() != 1 or os.getuid() == 0:
        raise SystemExit("Run this fixture via run.sh as an unprivileged Linux user")
    fixtures = Fixtures()
    phases = []
    with fixtures.server() as first, fixtures.server() as second:
        primary = f"http://127.0.0.1:{first}"
        secondary = fixtures.secondary = f"http://localhost:{second}"
        for name in ("warm", "reopened"):
            browser = Browser(helper, scratch, evidence, name)
            try:
                phase = exercise(browser, fixtures, primary, secondary, {first, second})
            finally:
                browser.close()
            phases.append({**phase, "helper_exit": browser.child.returncode, "known_live_descendants": 0})
        print("Fixture origin request counts", sorted(fixtures.snapshot().items()), flush=True)
    host = {"machine": platform.machine(), "kernel": platform.release(),
            "os": platform.freedesktop_os_release().get("PRETTY_NAME", "Linux")}
    pin = PINS["linux"][host["machine"]]
    result = {"status": "pass", "scope": PINS["purpose"], "host": host,
              "sdk_sha256": pin["sha256"], "pins": {key: PINS[key] for key in ("cef", "chromium", "devtools_frontend")},
              "phases": phases}
    evidence.joinpath("result.json").write_text(json.dumps(result, indent=2) + "\n")
    print("PASS pinned displayless CEF core fixture", flush=True)


if __name__ == "__main__":
    main(*(Path(arg) for arg in sys.argv[1:]))
