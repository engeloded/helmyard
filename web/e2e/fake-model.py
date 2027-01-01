"""A stand-in for the message box and the model menu of Claude 2.1.358 and Codex 0.180.0.
"fake-model.py ask claude|codex" answers which models there are, as their own programs do.
"fake-model.py builtin" tells the commands of both.
"fake-model.py claude|codex <transcript>" shows the box until ctrl+c. In its menu Enter would make a model the default of
all sessions, which it writes to <transcript>.default: no test may find that. A line that begins with "!" really runs, and
is noted in <transcript>.ran. Any other text is a message, which it answers, "work 9" only after nine seconds."""
import json
import os
import re
import select
import signal
import subprocess
import sys
import termios
import textwrap
import time
import tty

CLAUDE = [["Default (recommended)", "Opus 5.6 · For complex work", "claude-opus-5-6"], ["Opus 5.6", "For complex work", "claude-opus-5-6"], ["Haiku 5.5", "Fastest for quick answers", "claude-haiku-5-5"],
          ["Opus 5", "For complex work and everyday tasks", "claude-opus-5"], ["Sonnet 5", "Most efficient", "claude-sonnet-5"]]
CODEX = [["GPT-6.2 Sol", "Fast, go-to model", "gpt-6.2-sol"], ["GPT-6.3 Astra", "Our most capable model", "gpt-6.3-astra"],
         *([name, "Earlier model", name.lower().replace(" ", "-")] for name in ("GPT-6.2 Astra", "GPT-6.1 Terra", "GPT-6.1 Sol", "GPT-6 Astra", "GPT-6 Sol",
                                                                               "GPT-6 Luna", "GPT-5.6 Sol", "GPT-5.6 Terra", "GPT-5.6 Luna", "GPT-5.5"))]
IN_SIGHT = 8  # Codex shows so many at a time, and arrows at the edge of the screen for the others
EFFORTS = ["low", "medium", "high"]
# What their lists show for "/", which the page has from there and nowhere else.
BUILTIN = {
    "claude": {"/clear": "Start a new conversation", "/compact": "Free up context by summarizing the conversation", "/effort": "Set the effort level", "/exit": "Exit the CLI", "/fast": "Toggle fast mode", "/fork": "Copy this conversation into a new session",
               "/hooks": "View hook configurations", "/init": "Write a guide to this codebase", "/mcp": "Manage MCP servers", "/model": "Set the AI model", "/notes": "Edit your notes", "/permissions": "Manage tool permission rules",
               "/resume": "Resume a previous conversation", "/status": "Show version, model, account and connections", "/usage": "Show plan usage limits"},
    "codex": {"/model": "choose model and reasoning effort", "/permissions": "choose what Codex is allowed to do", "/mcp": "list configured MCP tools", "/compact": "summarize the conversation",
              "/new": "start a new chat", "/effort": "choose the effort", "/fast": "toggle Fast mode", "/hooks": "view hooks", "/init": "create an AGENTS.md file", "/fork": "fork the current chat", "/quit": "exit Codex", "/resume": "resume a saved chat", "/status": "show session configuration"},
}
# The servers of its /mcp menu, with a sign, what is said beside the name, and a command or address that no page may show.
SERVERS = [["✘", "bookings", "", "npx bookings-mcp --token SECRET"], ["⚠", "calendar", "needs sign-in", "https://calendar.example/mcp?key=SECRET"], ["✔", "docs", "3 tools", "uvx docs-mcp --api-key SECRET"], ["◯", "mail", "", "npx mail-mcp"]]
TOOLS = [["search_docs", "read-only"], ["read_page", "read-only"], ["delete_page", "destructive"]]
ENDS = "http://localhost:4978/callback"
SIGN_IN = f"https://calendar.example/authorize?response_type=code&client_id=c1&redirect_uri={ENDS.replace(':', '%3A').replace('/', '%2F')}&state=S1"
KEYS = re.compile(r"\x1b\[200~(.*?)\x1b\[201~|\x1b[\[O]([ABCDZ])|(\x1bp|\x1b|.)", re.S)


def ask(agent):
    if agent == "codex":
        for line in sys.stdin:
            if json.loads(line).get("id") == 2:
                data = [{"model": id, "displayName": name.replace(" ", "-"), "description": says, "supportedReasoningEfforts": [{"reasoningEffort": e} for e in EFFORTS]} for name, says, id in CODEX]
                print(json.dumps({"id": 2, "result": {"data": data}}), flush=True)
        return
    for line in sys.stdin:
        asked = json.loads(line)
        kind = asked["request"]["subtype"]
        if kind == "initialize":
            said = {"commands": [], "models": [{"value": f"m{n}", "resolvedModel": id, "displayName": name, "description": says, "supportedEffortLevels": EFFORTS} for n, (name, says, id) in enumerate(CLAUDE)]}
        elif kind == "get_context_usage":
            said = {"maxTokens": 1_000_000, "autoWindowAhead": 400_000, "autocompactSource": "auto", "autoCompactThreshold": 967_000, "isAutoCompactEnabled": True}
        else:
            said = {}
        print(json.dumps({"type": "control_response", "response": {"request_id": asked["request_id"], "response": said}}), flush=True)


def write(line):
    with open(transcript, "a") as out:
        out.write(json.dumps({"timestamp": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), **line}) + "\n")


class Agent:
    model, effort, mode = 0, 1, 0
    text, said, page, cursor, unfolded, picked, pick_effort = "", "", "box", 0, False, 0, 0
    shell, runs, line, by_key = False, None, "", False
    until, asked = 0, ""

    def paste(self, text):
        if text.startswith("!") and not self.text and not self.shell:
            self.shell, text = True, text[1:]
        self.text += text

    def run(self):
        self.line, self.text, self.shell = self.text.strip(), "", False
        with open(transcript + ".ran", "a") as out:
            out.write(json.dumps(self.line) + "\n")
        self.runs = subprocess.Popen(["bash", "-c", self.line], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
        self.began()

    def look(self):
        """Whether the turn, or the line that runs, has ended."""
        if self.until and time.time() > self.until:
            self.until = 0
            self.finish()
        if self.runs and self.runs.poll() is not None:
            out, code, self.runs = self.runs.stdout.read().decode(), self.runs.returncode, None
            self.ended(out, code)

    def works(self, text):
        """Whether the message makes a long turn."""
        seconds = re.fullmatch(r"work (\d+)", text)
        self.until, self.asked = time.time() + int(seconds[1]) if seconds else 0, text
        return bool(seconds)

    def stop(self):
        if self.until:
            self.until = 0
            return self.interrupted()
        os.killpg(self.runs.pid, signal.SIGKILL)
        self.runs.wait()
        self.runs = None
        self.stopped()

    def draw(self):
        width, height = os.get_terminal_size(1)
        rows, at = getattr(self, self.page)(width)
        if self.page == "box" and self.name == "claude" and height < 8:
            rows = rows[: at[1] + 1]  # there is no room for the rule below the box
        above = max(0, len(rows) - height) if self.page == "box" else 0  # it scrolled away
        rows, at = rows[above:], (at[0], at[1] - above)
        body = "\r\n".join(row[: width - 1] if not row.startswith("─") else row for row in rows)
        os.write(1, f"\x1b[?2026h\x1b[H\x1b[2J{body}\x1b[{at[1] + 1};{at[0] + 1}H\x1b[?2026l".encode())

    def box_rows(self, width, top, mark, below):
        shown = self.in_short() or self.text
        lines = [part for line in shown.split("\n") for part in ([line[n : n + width - 4] for n in range(0, len(line), width - 4)] or [""])]
        box = [f"{('!' if self.shell else mark) if n == 0 else ' '} {line}" for n, line in enumerate(lines)]
        rows = [*top, "", *self.said.split("\n"), "", "─" * width, *box, "─" * width, below]
        at = (2 + len(lines[-1]), len(rows) - 3)
        if re.fullmatch(r"/[a-z]*", self.text):
            matches = [(name, says) for name, says in BUILTIN[self.name].items() if name.startswith(self.text)]
            if self.name == "claude":
                suggestions = [f"  {mark if n == 0 else ' '} {name:<16}{says}" for n, (name, says) in enumerate(matches)]
            else:
                suggestions = [f"\x1b[7m{mark} {name}  {says}\x1b[0m" for name, says in matches[:1]]
            rows[at[1] - len(box):at[1] - len(box)] = suggestions
            at = (at[0], at[1] + len(suggestions))
        return rows, at

    def status(self, width):
        """Four tabs, as /status of Claude has them. The first and third name no key, as when the end of
        it does not fit, and the third draws itself anew while it reads."""
        body = [["  Version:   2.1.358", "  Directory: ~/work", "", "  MCP servers: docs, mail"],
                ["  ⌕ Search settings…", "", "  ❯ Auto-compact   on", "    Show tips      on", "    ↓ 39 more", "", "  ↓ to navigate · ←/→ to switch · esc to close"],
                ["  Current week   41% used", "", f"  {'·✽✻'[int(time.time() * 3) % 3]} Scanning local sessions…   ↓"],
                ["  Sessions: 12", "", "  ←/→ to switch · esc to close"]][self.tab]
        return ["─" * width, "  Settings  Status  Config  Usage  Stats", "", *body], (0, 1)

    def notes(self, width):
        """An editor: Esc does not close it."""
        return ["# Notes", "", "~", "~", '"notes.md" 1L, 8B'], (0, 0)

    def mark(self, n):
        return self.sign if n == self.cursor else " "


class Claude(Agent):
    name = "claude"
    sign, model = "❯", 1
    live_model_notice = ""
    modes = ["⏵⏵ bypass permissions", "⏵⏵ auto mode", "⏸ manual mode", "⏵⏵ accept edits", "⏸ plan mode"]

    def in_short(self):
        breaks = self.text.count("\n")
        return f"[Pasted text #1{f' +{breaks} lines' if breaks else ''}]" if breaks > 2 or len(self.text) > 800 else ""

    def says(self, status):
        """What Claude tells of its process, which is the shell above this program."""
        file = os.path.expanduser(f"~/.claude/sessions/{os.getppid()}.json")
        told = {**json.load(open(file)), "status": status, "statusUpdatedAt": int(time.time() * 1000)}
        with open(file + ".part", "w") as out:
            json.dump(told, out)
        os.rename(file + ".part", file)

    def began(self):
        self.says("busy")

    def ended(self, out, code):
        safe = out.rstrip("\n").replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
        printed = ("", safe) if code else (safe or "(Bash completed with no output)", "")
        write({"type": "user", "message": {"role": "user", "content": f"<bash-input>{self.line}</bash-input>"}})
        write({"type": "user", "message": {"role": "user", "content": f"<bash-stdout>{printed[0]}</bash-stdout><bash-stderr>{printed[1]}</bash-stderr>"}})
        self.answer("I have seen what it printed.")
        self.says("idle")

    def stopped(self):
        self.text, self.shell = self.line, True
        self.says("idle")

    def message(self, text):
        self.live_model_notice = ""
        write({"type": "user", "message": {"role": "user", "content": text}})
        if self.works(text):
            return self.says("busy")
        self.answer(f"Answer to {text}")

    def finish(self):
        self.answer(f"Answer to {self.asked}")
        self.says("idle")

    def interrupted(self):
        write({"type": "user", "message": {"role": "user", "content": [{"type": "text", "text": "[Request interrupted by user]"}]}})
        self.says("idle")

    def answer(self, text):
        write({"type": "assistant", "message": {"role": "assistant", "stop_reason": "end_turn", "content": [{"type": "text", "text": text}]}})

    def box(self, width):
        top = [" ▐▛███▛█   Claude Code v2.1.358", f"▝▜██████▀  {CLAUDE[1][0]} with medium effort · Claude Max"]
        rows, at = self.box_rows(width, top, "❯", self.below(width))
        if self.until and self.live_model_notice and not self.text:
            rows[at[1] - 2] = f"  {self.live_model_notice}"
        return rows, at

    def below(self, width):
        """The row of the mode, which tells that something runs, but only while the box is empty."""
        if self.shell:
            return "  ! for shell mode"
        runs = " · esc to interrupt" if (self.runs or self.until) and not self.text else ""
        row = f"  {self.modes[self.mode]} on (shift+tab to cycle){runs}"
        if len(row) > width - 2:
            row = row.replace(" (shift+tab to cycle)", "")
        return row if len(row) <= width - 2 else row[: width - 3] + "…"

    def servers(self, width):
        self.can = [[f"{sign} {name:<10} {note}".strip(), "server"] for sign, name, note, _ in SERVERS]
        return self.list(width, ["MCP servers", "4 servers", "", "  User MCPs (~/.claude.json)"], ["Learn more: https://code.claude.com/docs/en/mcp"], "view", "close")

    def server(self, width):
        sign, name, _, start = SERVERS[self.at]
        says = {"✔": "connected", "✘": "failed", "⚠": "needs sign-in", "◯": "disabled"}[sign]
        self.can = [["Enable", "toggle"]] if sign == "◯" else [["Disable in this project", "toggle"]]
        if sign != "◯":
            self.can.insert(0, ["Authenticate", "sign_in"] if sign == "⚠" else ["Reconnect", "reconnect"])
        if sign == "✔":
            self.can.insert(0, ["View tools", "tools"])
        self.can.append(["Back", "servers"])
        where = "URL:    " if start.startswith("http") else "Command:"
        return self.list(width, [name, "MCP server", "", f"Status:           {sign} {says}", f"{where}          {start}", "Config location:  ~/.claude.json", ""], [], "select", "go back")

    def tools(self, width):
        self.can = [[f"{name:<13} {kind}", "tool"] for name, kind in TOOLS]
        return self.list(width, ["Tools for docs", "3 tools", ""], [], "view", "go back")

    def tool(self, width):
        name, kind = TOOLS[self.cursor]
        return ["● ok", "▔" * width, f"  {name}", "  docs", "", f"  Full name:  mcp__docs__{name}", f"  Behavior:   {kind}", "", "  Description", "  Search the docs", "", "  esc to go back"], (0, 2)

    def sign_in(self, width):
        self.can = []
        link = [SIGN_IN[n : n + width - 1] for n in range(0, len(SIGN_IN), width - 1)]
        rows = ["● ok", "▔" * width, "  Authenticate with calendar", "", f"  {'✶✻'[int(time.time()) % 2]} Waiting for you to sign in with your browser…", "", *link, "",
                "  If the redirect page shows a connection error, paste the URL from your browser's address bar", f"  > {self.address}".rstrip(), "", "  enter to submit · esc to go back"]
        return rows, (4 + len(self.address), len(rows) - 3)

    def list(self, width, top, below, enter, esc):
        rows = ["● ok", "▔" * width, *(f"  {row}".rstrip() for row in top), *(f"  {self.mark(n)} {line}" for n, (line, _) in enumerate(self.can)), "", *(f"  {row}" for row in below)]
        return [*rows, "", f"  ↑/↓ to navigate · enter to {enter} · esc to {esc}"], (2, 2 + len(top) + self.cursor)

    def go(self, key):
        """A key in the menu of the servers."""
        if key == "\x1b":
            self.page, self.cursor = {"servers": ("box", 0), "server": ("servers", self.at), "tools": ("server", 0), "tool": ("tools", self.cursor), "sign_in": ("server", 0)}[self.page]
        elif key in ("A", "B") and self.page != "tool":
            self.cursor = (self.cursor + (1 if key == "B" else -1)) % len(self.can)
        elif key == "\r" and self.page == "sign_in":
            self.end("⚠", "✔", "40 tools", "Signed in and connected to calendar.") if self.address.startswith(ENDS) else None
        elif key == "\r" and self.page != "tool":
            to = self.can[self.cursor][1]
            if to == "reconnect":
                return self.end("", "", "", f"Reconnected to {SERVERS[self.at][1]}.")
            if to == "toggle":
                sign = SERVERS[self.at][0]
                SERVERS[self.at][0], SERVERS[self.at][2], to = ("✔", "3 tools", "servers") if sign == "◯" else ("◯", "", "servers")
            if to == "server":
                self.at = self.cursor
            self.page, self.address = to, ""
            self.cursor = self.at if to == "servers" else self.cursor if to == "tool" else 0

    def end(self, was, sign, note, says):
        if SERVERS[self.at][0] == was:
            SERVERS[self.at][0], SERVERS[self.at][2] = sign, note
        self.page = "box"
        write({"type": "system", "subtype": "local_command", "content": f"<local-command-stdout>{says}</local-command-stdout>"})

    def lines(self):
        """The models that are in sight, with the line that unfolds the older ones as None."""
        return [0, 1, 2, None, 3, 4] if self.unfolded else [0, 1, 2, None]

    def menu(self, width):
        def row(at, n):
            if n is None:
                return f"  {self.mark(at)} {'▾' if self.unfolded else '▸'}   More models"
            name, says, _ = CLAUDE[n]
            return f"  {self.mark(at)} {n + 1}.  {name + (' ✔' if n == self.model else ''):<24}{says}"

        fold = f" · enter to {'collapse' if self.unfolded else 'expand'}" if self.lines()[self.cursor] is None else ""
        rows = ["● ok", "▔" * width, "  Select model", "", *(row(*line) for line in enumerate(self.lines()))]
        rows += ["", f"  ◐ {EFFORTS[self.pick_effort].capitalize()} effort ←/→ to adjust", "", f"  s to use this session only{fold} · esc to cancel"]
        return rows, (2, 4 + self.cursor)

    def switch(self, width):
        name = CLAUDE[self.picked][0]
        rows = ["● ok", "▔" * width, "  Switch model?", "  Your next response will be slower and use more tokens", "",
                *textwrap.wrap(f"This conversation is cached for the current model. Switching to {name} means the full history gets re-read.",
                               max(width - 4, 20), initial_indent="  ", subsequent_indent="  "), ""]
        return rows + [f"  ❯ 1. Yes, switch to {name}", "    2. No, go back", "", "  enter to confirm · esc to cancel"], (2, len(rows))

    def take(self):
        """The choice holds, for this session only."""
        self.model, self.effort, self.page = self.picked, self.pick_effort, "box"
        model, effort = CLAUDE[self.model][0], EFFORTS[self.effort]
        if self.by_key:  # it has other words for it then, and notes nothing in the conversation
            notice = f"Model set to {model.split()[0].lower()} ({CLAUDE[self.model][2]}) for this session only"
            self.live_model_notice, self.said = (notice, self.said) if self.until else ("", f"∷ {notice}")
            return
        notice = f"Set model to {model} for this session only with {effort} effort"
        if self.until:
            self.live_model_notice = notice
        else:
            self.said = f"❯ /model\n  ⎿  {notice}"
            write({"type": "system", "subtype": "local_command", "content": f"<local-command-stdout>Set model to `{model}` for this session only with `{effort}` effort</local-command-stdout>"})

    def press(self, key):
        lines = len(self.lines())
        on = self.lines()[self.cursor % lines]
        if self.page == "switch":
            if key == "\r":
                self.take()
            elif key == "\x1b":
                self.page = "menu"
        elif key == "\x1b":
            self.page = "box"
        elif key in ("A", "B"):
            self.cursor = (self.cursor + (1 if key == "B" else -1)) % lines
        elif key in ("C", "D"):
            self.pick_effort = min(max(self.pick_effort + (1 if key == "C" else -1), 0), 2)
        elif key == "\r" and on is None:
            self.unfolded = not self.unfolded
        elif key == "s" and on is not None:
            self.picked = on
            # Only another model costs more: Claude asks nothing about an effort.
            if on == self.model or self.by_key:
                self.take()
            else:
                self.page = "switch"
        elif key == "\r" or key.isdigit():
            open(transcript + ".default", "w").close()


class Codex(Agent):
    name = "codex"
    sign, top = "›", 0

    def in_short(self):
        return f"[Pasted Content {len(self.text)} chars]" if len(self.text) >= 1000 else ""

    def event(self, **payload):
        write({"type": "event_msg", "payload": payload})

    def began(self):
        self.event(type="task_started")

    def ended(self, out, code):
        self.event(type="item_completed", item={"type": "CommandExecution", "source": "user_shell", "id": f"u{time.time()}", "command": ["/bin/bash", "-lc", self.line], "status": "failed" if code else "completed", "aggregated_output": out, "exit_code": code})
        self.event(type="task_complete")

    def stopped(self):
        self.event(type="item_completed", item={"type": "CommandExecution", "source": "user_shell", "id": f"u{time.time()}", "command": ["/bin/bash", "-lc", self.line], "status": "failed", "aggregated_output": "command aborted by user", "exit_code": -1})
        self.event(type="turn_aborted")

    def message(self, text):
        self.event(type="task_started")
        write({"type": "response_item", "payload": {"type": "message", "role": "user", "content": [{"type": "input_text", "text": text}]}})
        self.event(type="item_completed", item={"type": "UserMessage", "id": f"m{time.time()}", "content": [{"type": "text", "text": text}]})
        self.asked = text
        if not self.works(text):
            self.finish()

    def finish(self):
        self.event(type="item_completed", item={"type": "AgentMessage", "id": f"a{time.time()}", "content": [{"type": "Text", "text": f"Answer to {self.asked}"}]})
        self.event(type="task_complete")

    def interrupted(self):
        self.event(type="turn_aborted")

    def box(self, width):
        return self.box_rows(width, ["  >_ OpenAI Codex (v0.180.0)", "", "› Hello", "• Hi"], "›", f"  {CODEX[self.model][0]} {EFFORTS[self.effort]} · ~/work")

    def menu(self, width):
        self.top = min(max(self.top, self.cursor - IN_SIGHT + 1), self.cursor)
        rows = ["• Hi", "", "  Select Model and Effort", "", "↑" if self.top else ""]
        for n, (name, says, _) in list(enumerate(CODEX))[self.top : self.top + IN_SIGHT]:
            number = f" {n + 1}. " if n < 9 else "     "  # it has no key for the tenth
            rows.append(f"{self.mark(n)}{number}{name}{' (current)' if n == self.model else ''}  {says}")
        return rows + ["↓" if self.top + IN_SIGHT < len(CODEX) else "", "  enter select · esc back"], (0, 5 + self.cursor - self.top)

    def efforts(self, width):
        rows = ["• Hi", "", f"  Select Reasoning Level for {CODEX[self.picked][0]}", ""]
        rows += [f"{self.mark(n)} {n + 1}. {e.capitalize()}  Thinks" for n, e in enumerate(EFFORTS)]
        return rows + ["", "  enter default · s session · esc back"], (0, 4 + self.cursor)

    def press(self, key):
        lines = len(CODEX if self.page == "menu" else EFFORTS)
        if key == "\x1b":
            self.page = "box" if self.page == "menu" else "menu"
        elif key in ("A", "B"):
            self.cursor = (self.cursor + (1 if key == "B" else -1)) % lines
        elif self.page == "menu" and key == "\r":
            self.picked, self.page, self.cursor = self.cursor, "efforts", 1
        elif self.page == "efforts" and key == "s":
            self.model, self.effort, self.page = self.picked, self.cursor, "box"
            self.said = f"• Model changed to {CODEX[self.model][2]} {EFFORTS[self.effort]} for this session only"
        elif key == "\r" or key.isdigit():
            open(transcript + ".default", "w").close()


if sys.argv[1] == "builtin":
    print(json.dumps(BUILTIN))
    sys.exit()
if sys.argv[1] == "ask":
    ask(sys.argv[2])
    sys.exit()
transcript = sys.argv[2]
agent = {"claude": Claude, "codex": Codex}[sys.argv[1]]()
before = termios.tcgetattr(0)
tty.setraw(0)
os.write(1, b"\x1b[?2004h")
signal.signal(signal.SIGWINCH, lambda *_: agent.draw())
while True:
    agent.draw()
    if (agent.page == "status" or agent.runs or agent.until) and not select.select([0], [], [], 0.3)[0]:
        agent.look()
        continue
    for pasted, arrow, key in KEYS.findall(os.read(0, 65536).decode("utf-8", "replace")):
        if key == "\x03":
            termios.tcsetattr(0, termios.TCSADRAIN, before)
            sys.exit()
        if agent.page in ("status", "notes"):
            if key == "\x1b" and agent.page == "status":
                agent.page = "box"
            elif arrow in ("C", "D"):
                agent.tab = (agent.tab + (1 if arrow == "C" else -1)) % 4
        elif agent.page in ("servers", "server", "tools", "tool", "sign_in"):
            if agent.page == "sign_in" and pasted:
                agent.address += pasted
            else:
                agent.go(arrow or key)
        elif agent.page != "box":
            agent.press(arrow or key)
        elif key == "\x1b":
            if agent.runs or agent.until:
                agent.stop()
        elif key == "\x1bp" and agent.name == "claude":  # the menu opens over the text, which stays
            agent.page, agent.cursor, agent.pick_effort, agent.unfolded, agent.by_key = "menu", min(agent.model, 2), agent.effort, False, True
        elif key == "\x7f":
            agent.shell, agent.text = agent.shell and agent.text != "", agent.text[:-1]
        elif key == "\r" and agent.shell:
            agent.run()
        elif key == "\t":  # changes the mode in one step
            agent.mode = 0 if agent.mode == 4 else 4
        elif arrow == "Z" and agent.name == "claude":
            agent.mode = (agent.mode + 1) % len(agent.modes)
        elif key == "\x15":
            agent.text = ""
        elif key == "\x0b":
            pass  # the cursor is at the end, so there is nothing after it
        elif key == "\r":
            if agent.text.strip() == "/model":
                agent.by_key = False
                agent.page, agent.cursor, agent.pick_effort, agent.unfolded = "menu", agent.model if sys.argv[1] == "codex" else min(agent.model, 2), agent.effort, False
            typed = agent.text.strip()
            if typed and not typed.startswith("/"):
                agent.message(typed)
            if typed.startswith("/"):
                with open(transcript + ".typed", "a") as out:
                    out.write(typed + "\n")
            if typed in ("/status", "/notes") and agent.name == "claude":
                agent.page, agent.tab = typed[1:], 0
            elif typed == "/mcp" and agent.name == "claude":
                agent.page, agent.cursor = "servers", 0
            elif typed in ("/mcp", "/mcp verbose") and agent.name == "codex":
                if os.path.exists(transcript + ".slow"):  # as with a slow server, and without animations
                    before_it, agent.said, agent.text = agent.said, agent.said + "\n\n• Loading MCP inventory…", ""
                    agent.draw()
                    time.sleep(8)
                    agent.said = before_it
                tools = "\n    • Auth: Unsupported\n    • Tools: delete_page, read_page, search_docs" if "verbose" in typed else ""
                agent.said += f"\n\n{typed}\n\n🔌  MCP Tools\n\n  • calendar: authentication required (0 tools)\n  • docs: connected (3 tools){tools}\n  • mail: failed (0 tools)"
            agent.text = ""
        else:
            agent.paste(pasted or key)
