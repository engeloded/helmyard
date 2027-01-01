"""The agents of the browser tests. The first argument says which one this is.

claude, codex  name their conversation as the real programs do, keep a small transcript and wait.
shell          names a conversation, writes nothing in it, so its page opens as a terminal, and becomes
               a plain shell.
The three above keep the arguments they got in ~/argv, one file each, for the specs to read.
screen         a stand-in for a full-screen agent: the alternate screen, mouse tracking, and a last
               row that tells the size it was drawn for. It scrolls a line for each wheel report. It
               logs every size it is given and all it reads to the JSON-lines file named next. With
               "repaint" after that it also scrolls a line ten times a second, as if it worked.
"""
import datetime
import glob
import json
import os
import re
import select
import signal
import sys
import tty
import uuid

WHEEL_UP, WHEEL_DOWN = 64, 65
MOUSE_REPORT = re.compile(r"\x1b\[<(\d+);\d+;\d+[Mm]")
WIDE = "wide 日本語 😀 end"


def now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


def after(args, *names):
    for name in names:
        if name in args[:-1]:
            return args[args.index(name) + 1]
    return None


def write(path, *lines, mode="a"):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, mode) as file:
        file.writelines(json.dumps(line) + "\n" for line in lines)


def claude_conversation(args, begun=True):
    home = os.environ.get("CLAUDE_CONFIG_DIR") or os.path.expanduser("~/.claude")
    conversation = after(args, "--resume", "--session-id") or str(uuid.uuid4())
    # The start of this process, field 22 of its stat: with the pid it tells it apart.
    with open("/proc/self/stat") as stat:
        start = stat.read().rsplit(")", 1)[1].split()[19]
    write(os.path.join(home, "sessions", f"{os.getpid()}.json"), {"sessionId": conversation, "procStart": start}, mode="w")
    if not begun:
        return
    write(
        os.path.join(home, "projects", "e2e", f"{conversation}.jsonl"),
        {"type": "user", "timestamp": now(), "message": {"role": "user", "content": "e2e"}},
    )


def codex_conversation(args):
    """Returns the rollout file, which Codex keeps open while the conversation is its own."""
    home = os.environ.get("CODEX_HOME") or os.path.expanduser("~/.codex")
    today = datetime.datetime.now()
    folder = os.path.join(home, "sessions", f"{today:%Y}", f"{today:%m}", f"{today:%d}")
    resumed = after(args, "resume")
    if resumed:
        # Codex goes on in the file that the conversation has.
        begun = glob.glob(os.path.join(home, "sessions", "*", "*", "*", f"rollout-*-{resumed}.jsonl"))
        if begun:
            return open(max(begun), "a")
    conversation = resumed or str(uuid.uuid4())
    path = os.path.join(folder, f"rollout-{today:%Y-%m-%dT%H-%M-%S}-{conversation}.jsonl")
    payload = {"id": conversation, "cwd": os.getcwd(), "originator": "codex-tui", "source": "cli", "thread_source": "user"}
    write(path, {"timestamp": now(), "type": "session_meta", "payload": payload})
    return open(path, "a")


def keep_arguments(args):
    write(os.path.expanduser(f"~/argv/{os.getpid()}-{uuid.uuid4().hex}.json"), args, mode="w")


def wait(name):
    print(f"fake {name} is ready", flush=True)
    for line in sys.stdin:
        print(f"fake {name} read {len(line.strip())} characters", flush=True)


def screen(log_path, repaint):
    log = open(log_path, "a", buffering=1)
    repaint_seconds = 0.1 if repaint else None
    offset = 0

    def draw():
        cols, rows = os.get_terminal_size()
        lines = [f"FIRST-ROW offset={offset}"]
        lines += [f"line {n + offset}" for n in range(2, rows)]
        if rows > 3:
            lines[2] = WIDE
        lines.append(f"LAST-ROW {cols}x{rows}")
        body = "".join(f"\x1b[{n};1H{line[:cols]}\x1b[K" for n, line in enumerate(lines, 1))
        os.write(1, f"\x1b[?2026h{body}\x1b[?2026l".encode())

    # A resize only wakes the loop: drawing in the handler could nest inside another draw and
    # leave the older size on screen.
    resized, wake = os.pipe()
    os.set_blocking(wake, False)
    signal.set_wakeup_fd(wake)
    signal.signal(signal.SIGWINCH, lambda *_: None)
    tty.setraw(0)
    os.write(1, b"\x1b[?1049h\x1b[?1003h\x1b[?1006h\x1b[?2004h")
    draw()
    while True:
        ready, _, _ = select.select([0, resized], [], [], repaint_seconds)
        if not ready:
            offset += 1
        if resized in ready:
            os.read(resized, 4096)
            cols, rows = os.get_terminal_size()
            log.write(json.dumps({"size": f"{cols}x{rows}"}) + "\n")
        if 0 in ready:
            data = os.read(0, 65536).decode("utf-8", "replace")
            if not data:
                break
            buttons = [int(button) for button in MOUSE_REPORT.findall(data)]
            offset += buttons.count(WHEEL_DOWN) - buttons.count(WHEEL_UP)
            log.write(json.dumps({"buttons": buttons, "keys": MOUSE_REPORT.sub("", data)}) + "\n")
        draw()


def main():
    mode, args = sys.argv[1], sys.argv[2:]
    if args == ["--version"]:
        if mode == "claude":
            print("2.1.358 (Claude Code)")
        elif mode == "codex":
            print("codex-cli 0.180.0")
        return
    if args[-3:] == ["plugin", "list", "--json"]:
        return  # it can load the app's plugin
    if mode in ("claude", "codex") and ("-p" in args or args[-1:] == ["app-server"]):
        # The daemon asks for models and commands. That is no session.
        os.execv(sys.executable, [sys.executable, os.path.join(os.path.dirname(os.path.abspath(__file__)), "fake-model.py"), "ask", mode])
    if mode != "screen":
        keep_arguments(args)
    if mode == "screen":
        screen(args[0], args[1:] == ["repaint"])
    elif mode == "codex":
        rollout = codex_conversation(args)
        wait(mode)
        rollout.close()
    elif mode == "claude":
        claude_conversation(args)
        wait(mode)
    elif mode == "shell":
        claude_conversation(args, begun=False)
        # The same process goes on, so the conversation stays its own.
        os.execvp("bash", ["bash", "--norc", "-i"])
    else:
        sys.exit(f"unknown mode: {mode}")


main()
