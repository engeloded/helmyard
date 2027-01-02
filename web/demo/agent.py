"""The agents of the demo in the README: what they say and change is made up, and no model is called.

"agent.py claude|codex <the arguments SessionBay gives>". The folder it starts in says which part it plays.
It writes a conversation as the real program does, and draws a screen for the terminal."""
import datetime
import json
import os
import signal
import subprocess
import sys
import textwrap
import time
import uuid

E2E = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "e2e")
HOME = os.path.expanduser("~")
DIM, BOLD, GREEN, RED, BLUE, OFF = "\x1b[2m", "\x1b[1m", "\x1b[32m", "\x1b[31m", "\x1b[36m", "\x1b[0m"

screen = []  # (kind, text) pairs, the lines of the terminal
working = ""


def stamp():
    return datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z")


def draw(*_):
    cols, rows = os.get_terminal_size(1)
    wide = min(cols, 78)  # narrower than any terminal of the pictures, so no line is cut
    out = []
    for kind, text in screen:
        if kind == "user":
            out += [f"{DIM}> {line}{OFF}" for line in textwrap.wrap(text, wide - 3)] + [""]
        elif kind == "say":
            lines = textwrap.wrap(text, wide - 3)
            out += [f"● {lines[0]}"] + [f"  {line}" for line in lines[1:]] + [""]
        elif kind == "tool":
            out.append(f"{GREEN}●{OFF} {BOLD}{text[:cols - 3]}{OFF}")
        elif kind == "out":
            out.append(f"  {DIM}{text[:cols - 3]}{OFF}")
        elif kind in "+-":
            out.append(f"     {GREEN if kind == '+' else RED}{kind} {text[:cols - 8]}{OFF}")
        else:
            out.append(text[:cols - 1])
    if working:
        out += [f"{BLUE}✻{OFF} {working}… {DIM}(esc to interrupt){OFF}"]
    rule = DIM + "─" * cols + OFF
    foot = [rule, "❯ ", rule, f"  {DIM}? for shortcuts{OFF}"]
    out = out[-(rows - len(foot) - 1):]
    body = out + [""] + foot
    os.write(1, ("\x1b[H\x1b[2J" + "\r\n".join(body) + f"\x1b[{len(body) - 2};3H").encode())


class Claude:
    def __init__(self, args):
        named = [args[n + 1] for n, arg in enumerate(args[:-1]) if arg in ("--session-id", "--resume")]
        self.conversation = named[0] if named else str(uuid.uuid4())
        os.makedirs(f"{HOME}/.claude/sessions", exist_ok=True)
        with open("/proc/self/stat") as stat:
            start = stat.read().rsplit(")", 1)[1].split()[19]
        with open(f"{HOME}/.claude/sessions/{os.getpid()}.json", "w") as file:
            json.dump({"pid": os.getpid(), "sessionId": self.conversation, "procStart": start}, file)
        folder = "".join(c if c.isalnum() else "-" for c in os.getcwd())
        self.path = f"{HOME}/.claude/projects/{folder}/{self.conversation}.jsonl"
        os.makedirs(os.path.dirname(self.path), exist_ok=True)

    def line(self, entry):
        with open(self.path, "a") as file:
            file.write(json.dumps({"uuid": str(uuid.uuid4()), "timestamp": stamp(), "cwd": os.getcwd(), **entry}) + "\n")

    def message(self, role, content, stop=None, **more):
        message = {"role": role, "content": content}
        if role == "assistant":
            message.update(model="claude-opus-5-6", usage={"input_tokens": 4, "cache_read_input_tokens": 41_000})
        if stop:
            message["stop_reason"] = stop
        self.line({"type": role, "message": message, **more})

    def user(self, text):
        screen.append(("user", text))
        self.message("user", text, permissionMode="default")

    def say(self, text, end=False):
        screen.append(("say", text))
        self.message("assistant", [{"type": "text", "text": text}], "end_turn" if end else None)

    def tool(self, name, shown, given, result, said=""):
        call = "toolu_" + uuid.uuid4().hex[:12]
        screen.append(("tool", shown))
        if said:
            screen.append(("out", "⎿  " + said))
        self.message("assistant", [{"type": "tool_use", "id": call, "name": name, "input": given}])
        self.message("user", [{"type": "tool_result", "tool_use_id": call, "content": said or "ok"}], toolUseResult=result)

    def read(self, path, lines):
        self.tool("Read", f"Read({path})", {"file_path": f"{os.getcwd()}/{path}"}, {}, f"Read {lines} lines")

    def run(self, command, output):
        self.tool("Bash", f"Bash({command})", {"command": command}, {"stdout": output, "stderr": ""}, output)

    def edit(self, path, old_start, lines):
        old = sum(1 for line in lines if line[0] != "+")
        new = sum(1 for line in lines if line[0] != "-")
        hunk = {"oldStart": old_start, "oldLines": old, "newStart": old_start, "newLines": new, "lines": lines}
        full = f"{os.getcwd()}/{path}"
        diff = {"files": [{"filePath": full, "hunks": [hunk]}], "moreFiles": 0, "changedFiles": [full]}
        self.tool("Bash", f"Update({path})", {"command": f"apply the change to {path}"}, {"stdout": "", "stderr": "", "bashEditDiff": diff})
        screen.extend((line[0], line[1:]) if line[0] in "+-" else ("out", "     " + line[1:]) for line in lines)
        screen.append(("", ""))

    def waits(self, asks, prompt):
        """What Claude's hook writes when it waits for the user."""
        data = os.environ["DEMO_DATA"]
        os.makedirs(f"{data}/markers", exist_ok=True)
        with open(f"{data}/markers/{self.conversation}.json", "w") as file:
            json.dump({"conversation": self.conversation, "harness": "claude", "cwd": os.getcwd(), "config_dir": f"{HOME}/.claude",
                       "session_id": os.environ.get("SESSIONBAY_SESSION_ID", ""), "transcript": self.path, "asks": asks, "prompt": prompt,
                       "written_at": (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(seconds=1)).isoformat()}, file)

    def dialog(self, asked):
        """Shows a dialog as Claude draws it, and returns the answer."""
        base = f"{HOME}/.demo/dialog-{self.conversation}"
        with open(base + ".asked", "w") as file:
            json.dump({**asked, "box": True}, file)
        signal.signal(signal.SIGWINCH, signal.SIG_DFL)
        subprocess.run([sys.executable, os.path.join(E2E, "fake-dialog.py"), base + ".asked", base + ".answered"])
        with open(base + ".answered") as file:
            return json.load(file)


# The parts, one for each project.

def bakery(a, _prompt):
    a.user("Show on the website whether the shop is open right now.")
    a.say("I will look at how the opening hours are stored.")
    a.read("site/hours.py", 38)
    a.edit("site/hours.py", 12, [
        " def status(now):",
        "     opens, closes = HOURS[now.weekday()]",
        '-    return f"{opens} to {closes}"',
        "+    if opens <= now.time() < closes:",
        '+        return f"Open until {closes:%H:%M}"',
        '+    return f"Closed, opens {next_opening(now):%a %H:%M}"',
    ])
    a.run("python -m pytest -q", "14 passed in 0.31s")
    a.say("The page now says whether the shop is open, and when it opens next if it is closed. All 14 tests pass.", end=True)


def bikes(a, _prompt):
    plan = textwrap.dedent("""\
        # Pay each refund only once

        The refund job pays first and writes it down afterwards, so a restart in between pays twice.

        ## Changes

        1. Add a table `refund_log` with one row for each booking.
        2. Write the row **before** the payment, in the step that claims the refund.
        3. After a restart, check the payment of every booking that has a row.

        | File | What changes |
        | --- | --- |
        | `refunds/schema.sql` | the new table |
        | `refunds/job.py` | claim first, then pay |

        ## How it is tested

        - Stop the job between the two steps and start it again: one payment.
        - Run two jobs at once: one payment.
        """)
    a.user("A customer was refunded twice after the server restarted. Plan a fix.")
    file = f"{HOME}/.claude/plans/pay-each-refund-once.md"
    os.makedirs(os.path.dirname(file), exist_ok=True)
    with open(file, "w") as out:
        out.write(plan)
    a.line({"type": "attachment", "attachment": {"type": "plan_mode", "reminderType": "full", "isSubAgent": False, "planFilePath": file, "planExists": False}})
    a.read("refunds/job.py", 64)
    a.say("The job pays and then records it. I wrote a plan that claims the refund first.")
    a.waits("dialog", "Claude Code needs your approval for the plan")
    a.dialog({"plan": plan, "file": "pay-each-refund-once.md"})


def recipes(a, prompt):
    global working
    a.user(prompt or "Let people scale a recipe for more or fewer guests.")
    a.say("I will look at how a recipe is stored first.")
    a.read("recipes/model.py", 52)
    working = "Thinking"
    draw()
    time.sleep(2.5)
    working = ""
    question = {"question": "How should amounts such as 1.5 eggs be shown?", "header": "Rounding", "multiSelect": False, "options": [
        {"label": "Round to what you can measure", "description": "2 eggs, ¾ cup"},
        {"label": "Show the exact number", "description": "1.5 eggs, 0.75 cup"},
        {"label": "Both", "description": "2 eggs (1.5)"}]}
    call = "toolu_ask"
    a.message("assistant", [{"type": "tool_use", "id": call, "name": "AskUserQuestion", "input": {"questions": [question]}}])
    a.waits("question", question["question"])
    answered = a.dialog({"questions": [question]})
    said = ", ".join(answered[0]) if answered else ""
    a.message("user", [{"type": "tool_result", "tool_use_id": call, "content": said}],
              toolUseResult={"questions": [question], "answers": {question["question"]: said}})
    screen.append(("say", f"You chose: {said}."))
    working = "Writing"
    signal.signal(signal.SIGWINCH, draw)
    draw()
    time.sleep(1.5)
    a.edit("recipes/scale.py", 1, [
        "+def scale(amount, unit, factor):",
        "+    exact = amount * factor",
        "+    return nearest_measure(exact, unit)",
    ])
    draw()
    time.sleep(1)
    a.run("python -m pytest -q", "22 passed in 0.44s")
    working = ""
    a.say("Done. Change the number of guests and every amount follows, rounded to eggs, spoons and cups you can measure.", end=True)


def photos(a, _prompt):
    a.user("Remove the photos that are there twice.")
    a.read("sorter/clean.py", 41)
    a.say("I found 212 photos that are exact copies. I can move them to the trash folder.")
    a.waits("dialog", "Claude needs your permission to use Bash")
    a.dialog({"permission": "python sorter/clean.py --copies --to trash/"})


def notes(a, _prompt):
    a.user("Tidy up the README.")
    a.say("I grouped the setup steps and fixed two broken links.", end=True)


def trails(args):
    """Codex, in the middle of its work."""
    global working
    conversation = str(uuid.uuid4())
    now = datetime.datetime.now()
    folder = f"{HOME}/.codex/sessions/{now:%Y/%m/%d}"
    os.makedirs(folder, exist_ok=True)
    rollout = open(f"{folder}/rollout-{now:%Y-%m-%dT%H-%M-%S}-{conversation}.jsonl", "a", buffering=1)

    def line(kind, payload):
        rollout.write(json.dumps({"timestamp": stamp(), "type": kind, "payload": payload}) + "\n")

    def item(kind, **more):
        line("event_msg", {"type": "item_completed", "item": {"type": kind, "id": str(uuid.uuid4()), **more}})

    line("session_meta", {"id": conversation, "cwd": os.getcwd(), "originator": "codex-tui", "source": "cli", "thread_source": "user"})
    line("event_msg", {"type": "task_started"})
    line("turn_context", {"model": "gpt-6.2-sol", "effort": "medium", "approval_policy": "on-request"})
    ask, say = "Keep the map usable without a signal.", "I will store the tiles of a saved trail on the phone."
    item("UserMessage", content=[{"type": "text", "text": ask}])
    item("AgentMessage", content=[{"type": "Text", "text": say}])
    screen.extend([("user", ask), ("say", say), ("tool", "Ran npm test"), ("out", "└ 31 passed"), ("", "")])
    item("CommandExecution", cwd=os.getcwd(), status="completed", command=["bash", "-lc", "npm test"], parsed_cmd=[], aggregated_output="31 passed\n", exit_code=0)
    working = "Working"
    return rollout


def main():
    kind, args = sys.argv[1], sys.argv[2:]
    if "-p" in args or args[-1:] == ["app-server"]:
        # SessionBay asks which models and commands there are. That is no session.
        os.execv(sys.executable, [sys.executable, os.path.join(E2E, "fake-model.py"), "ask", kind])
    os.makedirs(f"{HOME}/.demo", exist_ok=True)
    prompt = args[args.index("--") + 1] if "--" in args[:-1] else ""
    signal.signal(signal.SIGWINCH, draw)
    project = os.path.basename(os.getcwd())
    if kind == "codex":
        keep = trails(args)  # noqa: F841, the open file says whose conversation it is
    else:
        parts = {"bakery-orders": bakery, "bike-shop": bikes, "recipe-box": recipes, "notes": notes, "photo-sorter": photos}
        if project in parts:
            parts[project](Claude(args), prompt)
    signal.signal(signal.SIGWINCH, draw)
    draw()
    subprocess.run(["stty", "-echo"])
    while True:
        time.sleep(3600)


main()
