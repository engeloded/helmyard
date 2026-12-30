"""Attribute each fixture document to a renderer before checking its OS sandbox."""
import base64
import ctypes
import json
from pathlib import Path
import platform
import sys
import uuid


def trace_marker(pipe, session, marker, url):
    pipe.call("Tracing.start", {
        "transferMode": "ReturnAsStream",
        "traceConfig": {"includedCategories": ["devtools.timeline"]},
    })
    try:
        in_document = pipe.evaluate(session, f"""(() => {{
            if (window !== window.top || location.href !== {json.dumps(url)}) return false;
            console.timeStamp({json.dumps(marker)});
            return true;
        }})()""")
    finally:
        pipe.call("Tracing.end")
    trace = pipe.event("Tracing.tracingComplete", None)
    stream = trace["stream"]
    content = bytearray()
    try:
        if not in_document or trace["dataLossOccurred"]:
            raise RuntimeError(f"Failed to trace the committed top-level document at {url}")
        for _ in range(16):
            part = pipe.call("IO.read", {"handle": stream, "size": 65536})
            data = part["data"]
            content.extend(base64.b64decode(data) if part.get("base64Encoded") else data.encode())
            if part["eof"]:
                return json.loads(content)["traceEvents"]
        raise RuntimeError("The sandbox attribution trace exceeded 1 MiB")
    finally:
        pipe.call("IO.close", {"handle": stream})


def darwin_status(pid):
    # Chromium's Seatbelt::IsSandboxed uses this status-only query with no operation.
    sandbox_check = ctypes.CDLL("/usr/lib/system/libsystem_sandbox.dylib", use_errno=True).sandbox_check
    sandbox_check.argtypes = (ctypes.c_int, ctypes.c_char_p, ctypes.c_int)
    sandbox_check.restype = ctypes.c_int
    ctypes.set_errno(0)
    result = sandbox_check(pid, None, 0)
    if result not in (0, 1):
        error = ctypes.get_errno()
        raise RuntimeError(f"Seatbelt status query failed for PID {pid}: result={result}, errno={error}")
    return result


def linux_status(pid):
    return {
        key: int(value.strip())
        for key, _, value in (line.partition(":") for line in Path(f"/proc/{pid}/status").read_text().splitlines())
        if key in ("NoNewPrivs", "Seccomp", "Seccomp_filters")
    }


def require_sandbox(pipe, session, url):
    marker = f"helmyard-split-{uuid.uuid4().hex}"
    events = trace_marker(pipe, session, marker, url)
    matches = [
        event["pid"] for event in events
        if event.get("name") == "TimeStamp" and event.get("args", {}).get("data", {}).get("name") == marker
    ]
    if len(matches) != 1:
        raise RuntimeError(f"Expected one sandbox attribution trace marker at {url}, found {len(matches)}")
    renderer = matches[0]
    browser = pipe.browser_pid
    processes = {item["id"]: item["type"] for item in pipe.call("SystemInfo.getProcessInfo")["processInfo"]}
    if processes.get(renderer) != "renderer" or processes.get(browser) != "browser":
        raise RuntimeError(f"The trace PID {renderer} is not a live renderer of owned browser PID {browser}")

    if platform.system() == "Darwin":
        control, result = darwin_status(browser), darwin_status(renderer)
        if (control, result) != (0, 1):
            raise RuntimeError(f"Unexpected Seatbelt status at {url}: browser {browser}={control}, renderer {renderer}={result}")
    elif platform.system() == "Linux":
        control, result = linux_status(browser), linux_status(renderer)
        browser_filters = control.get("Seccomp_filters")
        renderer_filters = result.get("Seccomp_filters")
        if (
            (result.get("NoNewPrivs"), result.get("Seccomp")) != (1, 2)
            or browser_filters is None or renderer_filters is None
            or renderer_filters <= browser_filters
        ):
            raise RuntimeError(
                f"Linux renderer sandbox check failed at {url}: "
                f"browser PID {browser} {control}, renderer PID {renderer} {result}"
            )
    else:
        raise RuntimeError("This fixture checks the renderer sandbox only on Linux and Darwin")

    print(f"Native sandbox at {url}: browser PID {browser} {control}, renderer PID {renderer} {result}",
          file=sys.stderr, flush=True)
    return {"url": url, "renderer": renderer}
