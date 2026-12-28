"""A stand-in for the dialogs of Claude, drawn and used as Claude 2.1.358 does. The first
argument is a JSON file: {"questions": [...]} as in a call of AskUserQuestion, or {"permission":
"<command>"}, or {"plan": "<markdown>", "file": "<name>"}, with "codex": true for that of Codex 0.180.0,
or {"message": {"file": "<transcript>", "lines": [...]}} for the message box alone, which takes one message and
writes the lines with it in the place of TEXT, or {"pane": "<text>"} for a pane beside the message box, with the cursor in the pane. With "box": true the message box is
back afterwards. What was answered goes to the file named by the second one: a list with an answer for each question, the
number of the permission or of the choice about the plan, the user's own words about it, whatever was typed in the pane, or
null for Escape."""
import json
import os
import re
import signal
import sys
import textwrap
import termios
import tty

asked = json.load(open(sys.argv[1]))
questions = asked.get("questions", [])
RULE = "─" * 80
KEYS = re.compile(r"\x1b\[200~(.*?)\x1b\[201~|\x1b[\[O]([ABCD])|(\x1b|.)", re.S)

page, cursor, writing = 0, 1, False
own_words = ""  # about a plan, or a message
rule = "make *"  # that a permission counts for: the second line is a field for it
chosen = [set() for _ in questions]
own = ["" for _ in questions]


def draw_pane():
    """The line of the pane goes down to the rule above the message box, which is across the screen."""
    size = os.get_terminal_size(1)
    left = size.columns // 2
    beside = ["● an earlier message"] + [""] * (size.lines - 5)
    pane = ["", " " + asked["pane"]] + [""] * (size.lines - 6)
    lines = [f"{own:<{left}}│{text}" for own, text in zip(beside, pane)]
    lines += ["─" * size.columns, "❯ ", "─" * size.columns, "  ? for shortcuts"]
    os.write(1, ("\x1b[H\x1b[2J" + "\r\n".join(lines) + f"\x1b[2;{left + 3}H").encode())


def draw_message():
    mark, hint = ("›", "Ask Codex to do anything") if asked.get("codex") else ("❯", "")
    shown = own_words or f"\x1b[2m{hint}\x1b[0m"
    os.write(1, f"\x1b[H\x1b[2J● an earlier message\r\n{RULE}\r\n{mark} {shown}\r\n{RULE}\r\n  ? for shortcuts\x1b[3;{3 + len(own_words)}H".encode())


def press_for_message(key):
    global own_words
    if key != "\r":
        own_words += key
        return
    text = own_words.strip()
    with open(asked["message"]["file"], "a") as transcript:
        for line in asked["message"]["lines"]:
            transcript.write(json.dumps(line).replace("TEXT", json.dumps(text)[1:-1]) + "\n")
    finish(text)


def plan_lines():
    """No more of the plan than there is room for, and all of the choices."""
    at = lambda n: "›❯"[not asked.get("codex")] if n == cursor else " "
    size = os.get_terminal_size(1)
    rows = [row[i : i + size.columns - 6] for row in asked["plan"].split("\n") for i in range(0, max(1, len(row)), size.columns - 6)]
    if asked.get("codex"):
        # It draws tables with columns, and code without its fences.
        rows = [re.sub("[-|]", lambda m: "━" if m[0] == "-" else " ", row) if set(row) <= set("-| ") else row.replace("|", " ") for row in rows if not row.startswith("```")]
        below = ["", "  Worked for 6s • 09:30", "", "  Implement this plan?", "", *(f"{at(n)} {n}. {text}" for n, text in enumerate(("Yes, implement this plan          Switch to Default and start coding", "Yes, clear context and implement  Start a fresh thread", "No, stay in Plan mode             Continue planning with the model"), 1)), "", "  enter select · esc back"]
        return [f"  {row}" for row in rows][-(size.lines - len(below) - 1):] + below
    below = [" " * 60 + "↓", "  " + "─" * 60, "   Would you like to proceed?", "", f"   {at(1)} 1. Yes, and bypass permissions", f"   {at(2)} 2. Yes, manually approve edits", f"   {at(3)} 3. {own_words or 'Tell Claude what to change'}", "        shift+tab to approve with this feedback", "", f"   ctrl+g to edit in Vim · …{asked['file'][-20:]} · esc to cancel"]
    above = ["▔" * 80, "   Ready to code?", "   Here is Claude's plan:", "  " + "╌" * 60]
    return above + [f"   {re.sub('[#*`]', '', row).strip()}" for row in rows][: max(0, size.lines - len(above) - len(below) - 1)] + below


def cut_off(lines):
    """The end of a dialog that is taller than the screen, with a note."""
    rows = os.get_terminal_size(1).lines
    if len(lines) <= rows:
        return lines
    return [*lines[-rows:-2], f" ↑ {len(lines) - rows + 1} more lines", lines[-1]]


def wrapped(text):
    """Long words of the user's own, on as many rows as they take."""
    return "\r\n         ".join(textwrap.wrap(text, os.get_terminal_size(1).columns - 12))


def draw():
    if "pane" in asked:
        return draw_pane()
    if "message" in asked:
        return draw_message()
    lines = ["● an earlier message", "", RULE]
    if "plan" in asked:
        lines = plan_lines()
    elif not questions:
        lines += [" Bash command", "╌" * 80, *(f" {row}" for row in asked["permission"].split("\n")), "╌" * 80, " Do you want to proceed?"]
        lines += [f" {'❯' if n == cursor else ' '} {n}. {text}" for n, text in enumerate(("Yes", f"Yes, and don't ask again for: {rule}", "No"), 1)]
        lines += ["", " tab to amend · esc to cancel" if cursor == 1 else " esc to cancel"]
        lines = cut_off(lines)
    elif page == len(questions):
        lines += [names(), ""]
        for q, picked, words in zip(questions, chosen, own):
            lines.append(f"  {q['header']}:  " + wrapped(", ".join(answers(q, picked, words, quoted=q["multiSelect"]))))
        lines += ["", "❯ 1. Submit answers", "  2. Cancel", "", "  esc to cancel"]
    else:
        q = questions[page]
        last = len(q["options"]) + 1
        mark = lambda n: "" if not q["multiSelect"] else "[✔] " if n in chosen[page] else "[ ] "
        at = lambda n: "❯" if n == cursor else " "
        taken = lambda n: " ✔" if not q["multiSelect"] and n in chosen[page] else ""
        lines += [names(), "", "  " + q["question"]]
        for n, option in enumerate(q["options"], 1):
            lines += [f"  {at(n)} {n}. {mark(n)}{option['label']}{taken(n)}"]
            if option.get("description"):
                lines.append(f"         {option['description']}")
        lines.append(f"  {at(last)} {last}. {mark(last)}{wrapped(own[page] or 'Type something else')}{taken(last)}")
        if q["multiSelect"]:
            lines.append(f"  {at(last + 1)}    {'Next' if len(questions) > 1 else 'Submit'}")
        lines += ["", "  enter to select · esc to cancel"]
    if questions:
        lines = cut_off("\r\n".join(lines).split("\r\n"))
    os.write(1, ("\x1b[H\x1b[2J" + "\r\n".join(lines)).encode())


def names():
    return "  Ask  " + "   ".join(q["header"] + (" ✔" if picked else "") for q, picked in zip(questions, chosen)) + "   Submit"


def answers(q, picked, words, quoted=False):
    labels = [o["label"] for o in q["options"]] + [json.dumps(words, ensure_ascii=False) if quoted and "," in words else words]
    return [labels[n - 1] for n in sorted(picked)]


def finish(result):
    os.write(1, b"\x1b[?2004l\x1b[H\x1b[2J")
    termios.tcsetattr(0, termios.TCSADRAIN, before)
    if asked.get("box"):
        os.write(1, f"{RULE}\r\n❯ \r\n{RULE}\x1b[2;3H".encode())
    else:
        print("the-dialog-is-gone", flush=True)
    with open(sys.argv[2] + ".part", "w") as out:
        json.dump(result, out)
    os.rename(sys.argv[2] + ".part", sys.argv[2])
    sys.exit()


def turn_to(to):
    global page, cursor, writing
    page, cursor, writing = to, 1, False
    if len(questions) == 1 and to == 1:
        finish([answers(*each) for each in zip(questions, chosen, own)])


def press_for_plan(key):
    global cursor, own_words
    takes_words = cursor == 3 and not asked.get("codex")
    if takes_words and key == "\r" and own_words:
        finish(own_words)
    elif takes_words and key == "\x15":
        own_words = ""
    elif key == "A":
        cursor = max(1, cursor - 1)
    elif takes_words:
        own_words += key.strip()
    elif key == "3" and not asked.get("codex"):
        cursor = 3
    elif key in "123":
        finish(int(key))


def press_for_permission(key):
    """A number is text while the cursor is in the rule."""
    global cursor, rule
    if key in ("A", "B"):
        cursor = min(3, max(1, cursor + (1 if key == "B" else -1)))
    elif key == "\r":
        finish(cursor)
    elif cursor == 2:
        rule += key
    elif key in "123":
        finish(int(key))


def press(key):
    global cursor, writing
    if "pane" in asked:
        finish(key)
    if "message" in asked:
        return press_for_message(key)
    if key == "\x1b":
        finish(None)
    if "plan" in asked:
        return press_for_plan(key)
    if not questions:
        return press_for_permission(key)
    if page == len(questions):
        if key == "1":
            finish([answers(*each) for each in zip(questions, chosen, own)])
        if key == "D":
            turn_to(page - 1)
        return
    many, last = questions[page]["multiSelect"], len(questions[page]["options"]) + 1
    if writing:
        if key == "\x15":
            own[page] = ""
        elif key == "\r" and many:
            writing, cursor = False, last + 1
        elif key == "\r":
            chosen[page] = {last}
            turn_to(page + 1)
    elif key.isdigit() and 1 <= int(key) <= last:
        if many:
            chosen[page] ^= {int(key)}
        elif int(key) == last:
            cursor, writing = last, True
        else:
            chosen[page] = {int(key)}
            turn_to(page + 1)
    elif key == "\r" and cursor == last + 1:
        turn_to(page + 1)
    elif key == "D" and page > 0:
        turn_to(page - 1)
    elif key == "C" and len(questions) > 1:
        turn_to(page + 1)
    elif key == "C" and many:
        cursor = last + 1


def paste(text):
    global cursor, writing, own_words
    if "pane" in asked:
        finish(text)
    if "message" in asked:
        own_words += text
        return
    if "plan" in asked:
        own_words += text if cursor == 3 else ""
        return
    last = len(questions[page]["options"]) + 1
    if writing or last in chosen[page]:
        own[page] += text
        cursor, writing = last, True


before = termios.tcgetattr(0)
tty.setraw(0)
os.write(1, b"\x1b[?2004h")
if questions:
    signal.signal(signal.SIGWINCH, lambda *_: draw())
while True:
    draw()
    for pasted, arrow, key in KEYS.findall(os.read(0, 65536).decode("utf-8", "replace")):
        if pasted:
            paste(pasted)
        else:
            press(arrow or key)
