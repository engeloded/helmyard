"""The agents of the chat tests: claude or codex, as the first argument says. They name their
conversation as the real programs do and write nothing into it by themselves. With "asks" as the
second argument one asks first whether to trust the folder, and keeps the answer in
~/start-answers. A line typed in makes it do something:

<uuid>, <file>.jsonl      goes on in that conversation, as after /clear: Claude names it in the file
                          of its process, Codex holds its transcript open.
dialog <asked> <answered> shows one of Claude's dialogs: see fake-dialog.py.
rewind <asked>            shows a message box that can go back: see fake-rewind.py.
model <file>.jsonl        shows a message box with menus and commands: see fake-model.py.
runs <script>             leaves the commands of a script running.
box                       draws an input box like the agent's, and takes messages in it from then on. F12
                          puts Claude's question about a held message in its place, until Enter. What was
                          chosen is added to ~/held-answers.
Asked something, as the daemon asks for models and commands, one answers like fake-model.py.
"""
import datetime
import json
import os
import re
import signal
import subprocess
import sys
import tty
import uuid

RULE = "─" * 60
KEYS = re.compile(r"\x1b\[200~(.*?)\x1b\[201~|(\x1b\[[0-9;]*[A-Za-z~]|.)", re.S)
QUESTIONS = {
    "claude": f"{RULE}\n Trust this folder?\n\n {os.getcwd()}\n\n Files here can run code without asking. Learn more\n\n@\n\n enter to confirm · esc to cancel\n",
    "codex": f" Folder access\n {os.getcwd()}\n\n Trust this folder? Codex can read, edit, and run files here.\n\n@\n\n enter continue · esc back\n",
}


HELD = f"""{RULE}
 Held message from another session

 Another Claude session sent a message: from
 uds:/run/sock [verified pid 1] (peer claims name: helper)

 Message body (this is what will be delivered):
{RULE.replace("─", "╌")}
 hello
{RULE.replace("─", "╌")}
@

 esc to cancel
"""


HELD_LINES = ["Deny — drop it and tell the sender it was declined", "Deliver this message to Claude"]


def now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


class Claude:
    marker = "❯"

    def __init__(self, args):
        named = [args[n + 1] for n, arg in enumerate(args[:-1]) if arg in ("--session-id", "--resume")]
        self.name(named[0] if named else str(uuid.uuid4()))

    def name(self, conversation):
        self.conversation = conversation
        home = os.path.expanduser("~/.claude")
        os.makedirs(f"{home}/sessions", exist_ok=True)
        with open("/proc/self/stat") as stat:
            start = stat.read().rsplit(")", 1)[1].split()[19]
        with open(f"{home}/sessions/{os.getpid()}.json", "w") as file:
            json.dump({"pid": os.getpid(), "sessionId": conversation, "procStart": start}, file)
        folder = re.sub(r"[^a-zA-Z0-9]", "-", os.getcwd())
        self.path = f"{home}/projects/{folder}/{conversation}.jsonl"

    def clear(self):
        self.name(str(uuid.uuid4()))

    def turn(self, text, photos, reply):
        os.makedirs(os.path.dirname(self.path), exist_ok=True)
        content = [{"type": "text", "text": text}] + [{"type": "image", "source": {}} for _ in photos]
        with open(self.path, "a") as file:
            for role, more in (("user", {"content": content if photos else text}), ("assistant", {"content": [{"type": "text", "text": reply}], "stop_reason": "end_turn"})):
                file.write(json.dumps({"type": role, "uuid": str(uuid.uuid4()), "timestamp": now(), "cwd": os.getcwd(), "message": {"role": role, **more}}) + "\n")


class Codex:
    marker = "›"

    def __init__(self, _args):
        self.file = None

    def name(self, path):
        if self.file:
            self.file.close()
        self.file = open(path, "a", buffering=1)

    def clear(self):
        self.cleared = True

    cleared = True

    def turn(self, text, _photos, reply):
        if self.cleared:
            conversation, today = str(uuid.uuid4()), datetime.datetime.now()
            folder = os.path.expanduser(f"~/.codex/sessions/{today:%Y/%m/%d}")
            os.makedirs(folder, exist_ok=True)
            self.name(f"{folder}/rollout-{today:%Y-%m-%dT%H-%M-%S}-{conversation}.jsonl")
            self.line("session_meta", {"id": conversation, "cwd": os.getcwd(), "originator": "codex-tui", "source": "cli", "thread_source": "user"})
            self.cleared = False
        self.line("event_msg", {"type": "task_started"})
        self.line("response_item", {"type": "message", "role": "user", "content": [{"type": "input_text", "text": text}]})
        self.line("event_msg", {"type": "item_completed", "item": {"type": "UserMessage", "id": str(uuid.uuid4()), "content": [{"type": "text", "text": text}]}})
        self.line("event_msg", {"type": "item_completed", "item": {"type": "AgentMessage", "id": str(uuid.uuid4()), "content": [{"type": "Text", "text": reply}]}})
        self.line("event_msg", {"type": "task_complete", "last_agent_message": reply})

    def line(self, kind, payload):
        self.file.write(json.dumps({"timestamp": now(), "type": kind, "payload": payload}) + "\n")


def box(agent, reject_photo=False):
    error = ""
    text, photos, held = "", [], None  # held: the line under the cursor

    def draw(*_):
        if held is not None:
            lines = "\n".join(f" {'❯' if n == held else ' '} {line}" for n, line in enumerate(HELD_LINES))
            os.write(1, ("\x1b[H\x1b[2J" + HELD.replace("@", lines).replace("\n", "\r\n")).encode())
            return
        shown = "".join(f"[Image #{n}] " for n, _ in enumerate(photos, 1)) + text
        rows = shown.split("\n")
        rule = "─" * os.get_terminal_size(1).columns
        lines = [error or "● ready", "", rule, f"{agent.marker} {rows[0]}", *("  " + row for row in rows[1:]), rule, "  ? for shortcuts"]
        os.write(1, ("\x1b[H\x1b[2J" + "\r\n".join(lines) + f"\x1b[{3 + len(rows)};{3 + len(rows[-1])}H").encode())

    tty.setraw(0)
    os.write(1, b"\x1b[?2004h")
    # As the real ones do. A phone makes the pane narrower, and what is wrapped there is no box.
    signal.signal(signal.SIGWINCH, draw)
    while True:
        draw()
        for pasted, key in KEYS.findall(os.read(0, 65536).decode("utf-8", "replace")):
            pasted = pasted.replace("\r", "\n")
            if held is not None:
                if key in ("\x1b[A", "\x1b[B"):
                    held = int(key == "\x1b[B")
                elif key == "\r":
                    with open(os.path.expanduser("~/held-answers"), "a") as file:
                        file.write(f"{agent.conversation} {HELD_LINES[held]}\n")
                    held = None
                continue
            if pasted.startswith("/") and os.path.isfile(pasted):
                if reject_photo:
                    error = ("■ Could not accept the attachment" if isinstance(agent, Codex)
                             else "  ⎿  Error: Could not accept the attachment")
                    reject_photo = False
                else:
                    photos.append(pasted)
            elif pasted:
                text += pasted
            elif key == "\r" and text.strip() == "/clear":
                agent.clear()
                text = ""
            elif key == "\r" and (text or photos):
                text = text.strip()
                marks = "".join(f"[Image #{n}] " for n, _ in enumerate(photos, 1))
                agent.turn(marks + text, photos, f"You wrote {len(text)} characters and {len(photos)} photos")
                text, photos = "", []
            elif key == "\x15":
                text = ""
            elif key == "\x1b[24~":
                held = 0
            elif key.isprintable():
                text += key


def beside(script, *args):
    return [sys.executable, os.path.join(os.path.dirname(os.path.abspath(__file__)), script), *args]


def asks(kind, variant):
    """The question of a start, answered with the keys that the real ones take. Returns the line
    that was chosen."""
    lines = ["No, exit", "Yes, I trust this folder"] if kind == "claude" else ["Trust and continue", "Back"]
    question = QUESTIONS[kind]
    if variant == "repository":
        question = question.removeprefix(RULE + "\n ").replace("this folder", "this repository")
        lines[1] = "Yes, I trust this repository"
    elif variant == "limit":
        question = "Usage paused\n Try again later or change how this run continues.\n\n@\n\n ↑/↓ to navigate · enter to select\n esc back\n"
        lines = ["Keep waiting", "Go back"]
    elif variant in ("framed", "short-caption"):
        question = "\n❯ Check the report\n  The report is long…\n\n"
        caption = " Continue using the current setti… ▔" if variant == "short-caption" else "▔▔▔ Continue using the current settings ▔"
        question += f"{caption}\n  What should happen next?\n\n@\n\n  enter to confirm · esc to cancel\n"
        lines = ["Wait", "Return to the report", "Change settings"]
    elif variant == "inline":
        question = "\n❯ Read the report\n  Earlier output was shortened…\n\n#\n  What should happen next?\n\n@\n\n  enter to confirm · esc to cancel\nA helper is still working in the background\n"
        lines = ["Wait", "Return to the report", "Change settings"]
    elif variant == "account-switch":
        question = "#\n  This session belongs to another account\n\n  Started as an environment key.\n  Using an account helper.\n\n@\n\n  enter to confirm · esc to exit\n"
        lines = ["Exit the agent", "Copy to another account and continue"]
    elif variant == "unframed":
        question = "\n  What should happen next?\n\n@\n\n  enter to confirm\n"
        lines = ["Wait", "Return to the report", "Change settings"]
    at, typed = 0, ""

    def draw(*_):
        marker = "❯" if kind == "claude" else "›"
        rows = [f" {marker if n == at else ' '} {line if kind == 'claude' and variant not in ('framed', 'short-caption', 'inline') else f'{n + 1}. {line}'}" for n, line in enumerate(lines)]
        if variant == "limit":
            rows.insert(1, "      until the current limit resets")
        if variant == "unframed":
            rows = [f"  {marker if n == at else ' '} {line}" for n, line in enumerate(lines)]
            rows[at] = "\x1b[7m" + rows[at] + "\x1b[27m"
        screen = question.replace("@", "\n".join(rows))
        hide_cursor = "\x1b[?25l" if variant else ""
        position = ""
        if variant in ("inline", "account-switch"):
            screen = screen.replace("#", "─" * os.get_terminal_size(1).columns)
        if variant == "inline":
            screen = screen.replace("background", f"background ({at})")
            position = f"\x1b[{8 + at};3H"
        os.write(1, (hide_cursor + "\x1b[H\x1b[2J" + screen.replace("\n", "\r\n") + position).encode())

    tty.setraw(0)
    signal.signal(signal.SIGWINCH, draw)
    while True:
        draw()
        for _, key in KEYS.findall(os.read(0, 65536).decode("utf-8", "replace")):
            if key == "\x1b[A":
                at = max(0, at - 1)
            elif key == "\x1b[B":
                at = min(len(lines) - 1, at + 1)
            elif kind == "codex" and key in ("1", "2"):
                return lines[int(key) - 1]
            elif key == "\r":
                # What a person types in the terminal, or the line under the cursor.
                return typed or lines[at]
            elif key.isprintable():
                typed += key


def main():
    kind, args = sys.argv[1], sys.argv[2:]
    if args[-1:] == ["--version"]:
        print("2.1.358 (Claude Code)" if kind == "claude" else "codex-cli 0.180.0")
        return
    if args[-3:] == ["plugin", "list", "--json"]:
        return  # it can load the app's plugin
    if "-p" in args or args[-1:] == ["app-server"]:
        os.execv(sys.executable, beside("fake-model.py", "ask", kind))
    if args[:1] == ["asks"]:
        answers = os.path.expanduser("~/start-answers")
        answer = asks(kind, args[1] if args[1:2] in (["repository"], ["limit"], ["framed"], ["inline"], ["account-switch"]) else "")
        os.write(1, b"\x1b[?25h")
        with open(answers, "a") as file:
            file.write(f"{kind} {answer}\n")
        box({"claude": Claude, "codex": Codex}[kind](args))
    agent = {"claude": Claude, "codex": Codex}[kind](args)
    print("talk-ready", flush=True)
    while line := sys.stdin.readline().split():
        if line[0] == "dialog":
            subprocess.run(beside("fake-dialog.py", *line[1:]))
        elif line[0] == "choice":
            answer = asks(kind, line[2])
            os.write(1, b"\x1b[?25h")
            with open(line[1], "w") as file:
                file.write(answer)
            box(agent)
        elif line[0] == "rewind":
            subprocess.run(beside("fake-rewind.py", *line[1:]))
        elif line[0] == "model":
            subprocess.run(beside("fake-model.py", kind, *line[1:]))
        elif line[0] == "runs":
            running = subprocess.Popen(["bash", *line[1:]])  # kept, since it goes on
        elif line[0] == "box":
            box(agent, reject_photo="reject-photo" in line[1:])
        else:
            agent.name(line[0])


main()
