"""A stand-in for an agent at its message box that can go back to an earlier message, drawn and used as
Claude 2.1.358 and Codex 0.180.0 do. The first argument is a JSON file: {"file": "<transcript>", "messages":
[...]}, with "codex": true for Codex. It writes that conversation down, each message with an answer, and what
is sent to it later. As each agent does, Claude goes on in the same file and Codex in a new one."""
import json
import os
import re
import sys
import time
import tty
import uuid

asked = json.load(open(sys.argv[1]))
codex = asked.get("codex", False)
KEYS = re.compile(r"\x1b\[200~(.*?)\x1b\[201~|\x1b[\[O]([ABCD])|(\x1b|.)", re.S)
CHOICES = ["Restore code and conversation", "Restore conversation", "Restore code", "Never mind"]

state, box, at, line = "", "", 0, 0
talk = []  # (text, parent or the place in the file before it)
parent = None
out = open(asked["file"], "a")


def write(record):
    out.write(json.dumps({"timestamp": time.strftime("%Y-%m-%dT%H:%M:%S.000Z", time.gmtime()), **record}, separators=(",", ":")) + "\n")
    out.flush()


def say(role, text):
    global parent
    if codex:
        item = {"type": "UserMessage", "content": [{"type": "text", "text": text}]} if role == "user" else {"type": "AgentMessage", "content": [{"type": "Text", "text": text}]}
        if role == "user":  # it writes these twice, and the daemon knows by this one that the message arrived
            write({"type": "response_item", "payload": {"type": "message", "role": role, "content": [{"type": "input_text", "text": text}]}})
        return write({"type": "event_msg", "payload": {"type": "item_completed", "item": {"id": str(uuid.uuid4()), **item}}})
    own = str(uuid.uuid4())
    content = {"content": text} if role == "user" else {"stop_reason": "end_turn", "content": [{"type": "text", "text": text}]}
    write({"type": role, "uuid": own, "parentUuid": parent, "message": {"role": role, **content}})
    parent = own


def send(text):
    talk.append((text, out.tell() if codex else parent))
    if codex:
        write({"type": "event_msg", "payload": {"type": "task_started"}})
    say("user", f"<bash-input>{text[2:]}</bash-input>" if text.startswith("! ") else text)
    if text.startswith("! "):
        say("user", "<bash-stdout>hi</bash-stdout><bash-stderr></bash-stderr>")
    say("assistant", f"Answer to {text}")
    if codex:
        write({"type": "event_msg", "payload": {"type": "task_complete"}})


def go_back():
    """Forgets the marked message and all after it, and puts its text into the box."""
    global state, box, parent, out
    text, before = talk[at]
    del talk[at:]
    state, box = "", text
    if not codex:
        parent = before
        return
    old = asked["file"]
    talk_id, _, part = re.search(r"([0-9a-f-]{36})(_([0-9a-f-]{36}))?(?=\.jsonl$)", old).groups()
    asked["file"] = os.path.join(os.path.dirname(old), f"rollout-{time.strftime('%Y-%m-%dT%H-%M-%S', time.gmtime())}-{talk_id}_{uuid.uuid4()}.jsonl")
    out.close()
    out = open(asked["file"], "a")
    write({"type": "session_meta", "payload": {"id": talk_id, "cwd": os.getcwd(), "originator": "codex-tui", "source": "cli", "thread_source": "user", "history_base": {"thread_id": part or talk_id, "end_byte_offset": before}}})


def shown(text):
    """Codex draws Markdown, and Claude's list leaves out elements."""
    return text.replace("`", "") if codex else re.sub(r"<(\w+)>.*?</\1>", "", text)


def draw():
    size = os.get_terminal_size(1)
    rule = "─" * size.columns
    cursor = ""
    if state == "list" and codex:
        rows = []
        for i, (text, _) in enumerate(talk):
            rows += [f"› \x1b[7m{shown(text)}\x1b[0m" if i == at else f"› {shown(text)}", "", "• ok", ""]
        rows = rows[-(size.lines - 5):] + [rule, "› Ask Codex", rule, "  Browsing transcript · ↵ rewind · esc back"]
    elif state == "list":
        rows = ["▔" * size.columns, "  Rewind", ""]
        first, last = max(0, at - 1), min(len(talk), at + 1)
        rows += [f"    ↑ {first} more"] if first else []
        for i in range(first, last + 1):
            mark = "  ❯ " if i == at else "    "
            rows += [mark + shown(talk[i][0]), "    No code changes", ""] if i < len(talk) else [mark + "(current)", ""]
        rows += [f"    ↓ {len(talk) - last} more", ""] if last < len(talk) else []
        rows += ["  ↑/↓ to navigate · enter to continue · esc to cancel"]
    elif state == "page":
        rows = ["▔" * size.columns, "  Rewind", "", f"  │ {talk[at][0]}", "  │ (1m ago)", ""]
        rows += [f"  {'❯' if i == line else ' '} {i + 1}. {choice}" for i, choice in enumerate(CHOICES)]
    else:
        written = box.split("\n")
        above = [row for text, _ in talk for row in (f"{'›' if codex else '❯'} {text}", "• ok" if codex else "● ok")]
        above = above[-max(0, size.lines - len(written) - 3):] if size.lines > len(written) + 3 else []
        below = "  esc again to edit previous message" if state == "hint" else "  ? for shortcuts"
        rows = above + [rule, *(f"{('› ' if codex else '❯ ') if i == 0 else '  '}{row}" for i, row in enumerate(written)), rule, below]
        cursor = f"\x1b[{len(above) + 1 + len(written)};{3 + len(written[-1])}H"
    os.write(1, ("\x1b[H\x1b[2J" + "\r\n".join(rows) + cursor).encode())


def press(key):
    global state, box, at, line
    if state == "list":
        if key == ("arrow D" if codex else "arrow A"):
            at = max(0, at - 1)
        elif key == "\x1b":
            state = ""
        elif key == "\r" and codex:
            go_back()
        elif key == "\r":
            state, line = ("page", 0) if at < len(talk) else ("", 0)
    elif state == "page":
        if key in ("arrow A", "arrow B"):
            line = min(len(CHOICES) - 1, max(0, line + (1 if key == "arrow B" else -1)))
        elif key == "\x1b":
            state = "list"
        elif key == "\r" and CHOICES[line] == "Restore conversation":
            go_back()
        elif key == "\r":
            state, box = "", f"WRONG CHOICE {CHOICES[line]}"
    elif codex and key == "\x1b" and not box:
        state, at = ("list", len(talk) - 1) if state == "hint" else ("hint", 0)
    elif key == "\r":
        text, box = box.strip(), ""
        if text == "/rewind" and not codex:
            state, at = "list", len(talk)
        elif text:
            send(text)
    elif key == "\x15":
        box = ""
    elif len(key) == 1 and key >= " ":
        box += key


tty.setraw(0)
os.write(1, b"\x1b[?2004h")
for message in asked["messages"]:
    send(message)
while True:
    draw()
    for pasted, arrow, key in KEYS.findall(os.read(0, 65536).decode("utf-8", "replace")):
        if pasted:
            box += pasted
        else:
            press(f"arrow {arrow}" if arrow else key)
