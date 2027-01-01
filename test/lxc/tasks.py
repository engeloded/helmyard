"""Tries the ticket board of an installed SessionBay as its user would: tasks.py STEP. A failed check ends it.

guest.py runs the steps in the container. "fresh", "move" and "github" need no daemon and also run elsewhere, always with
an environment of their own, so that they cannot find an installed SessionBay:

    env -i HOME=EMPTY-FOLDER PATH=FOLDER-OF-SESSIONBAY:/usr/bin:/bin LANG=C.UTF-8 python3 test/lxc/tasks.py fresh

It knows only the program, Git and files. What one way wrote is read in another one.
"""
import calendar
import hashlib
import json
import os
import pwd
import re
import shutil
import subprocess
import sys
import threading
import time
from pathlib import Path

HOME = Path(os.environ["HOME"])
CONFIG = HOME / ".config/sessionbay"
SETTINGS = CONFIG / "tasks/shop.json"
BOARDS = HOME / ".local/share/sessionbay/tasks/boards"
SHOP, REMOTE, AWAY = HOME / "shop", HOME / "tickets.git", HOME / "tickets-away.git"
STATE, ANSWERED = HOME / "tasks-state.json", HOME / "answered.jsonl"
NEW = ("--type", "Task", "--priority", "P2", "--component", "till", "--effort", "S")
FOREIGN = "not from SessionBay"
#: The daemon looks every 5 minutes, and at its start.
TICK, AT_START, MOST_TICKETS = 360, 120, 240


def check(ok, what, detail=""):
    print(("ok    " if ok else "FAIL  ") + what, flush=True)
    if not ok:
        print(str(detail)[:4000], flush=True)
        sys.exit(1)


def same(found, wanted, what):
    check(found == wanted, what, differing(found, wanted))


def differing(found, wanted, where=""):
    """The first place where two values differ."""
    if isinstance(found, dict) and isinstance(wanted, dict):
        for key in sorted({*found, *wanted}, key=str):
            if key not in found or key not in wanted or found[key] != wanted[key]:
                return differing(found.get(key), wanted.get(key), f"{where}/{key}")
    return f"at {where or 'all'}\nwanted {wanted!r}\nfound  {found!r}"


def wait_for(what, probe, seconds=60):
    end = time.monotonic() + seconds
    while not (got := probe()):
        if time.monotonic() > end:
            check(False, what, f"not within {seconds} s")
        time.sleep(0.5)
    check(True, what)
    return got


def run(*args, cwd=HOME, ok=True, env=None):
    """The output. ok=False wants a refusal and returns all that was said, ok=None takes both."""
    done = subprocess.run([str(a) for a in args], cwd=cwd, text=True, capture_output=True, stdin=subprocess.DEVNULL,
                          env={**os.environ, **(env or {})}, timeout=300)
    said = done.stdout + done.stderr
    if ok is not None and (done.returncode == 0) != ok:
        check(False, " ".join(map(str, args)) + (" works" if ok else " is refused"), said)
    return done.stdout if ok else said


def git(folder, *args):
    return run("git", "-C", folder, *args).strip()


def answer(*args, project="shop", cwd=HOME, env=None):
    """What taskctl answers as JSON, with "ok" of its envelope and its exit code."""
    given = ["--project", project] if project else []
    done = subprocess.run(["sessionbay", "taskctl", *given, "--json", *map(str, args)], cwd=cwd, text=True, capture_output=True,
                          stdin=subprocess.DEVNULL, env={**os.environ, **(env or {})}, timeout=300)
    try:
        return json.loads(done.stdout) | {"code": done.returncode}
    except ValueError:
        return {"ok": False, "error": done.stdout + done.stderr, "code": done.returncode}


def ctl(*args, **more):
    said = answer(*args, **more)
    if not said["ok"] or said["code"]:
        check(False, "taskctl " + " ".join(map(str, args)), said)
    return said["data"]


def refused(*args, about, **more):
    said = answer(*args, **more)
    check(not said["ok"] and re.search(about, said["error"]), f"refused: {' '.join(map(str, args))[:80]}", said)


def create(title, *more, **where):
    return ctl("create", "--title", title, *NEW, *more, **where)["id"]


def contents(project="shop", revisions=True, **more):
    """All that a board holds: tickets with their documents, members and detail texts. Of a revision, which begins with
    the board's id, only the count."""
    board = ctl("board-snapshot", project=project, **more)
    same(board["chunk_errors"], {}, f"the board of {project} can be read whole")
    tickets = {t["id"]: t for t in board["tickets"]}
    for ticket in tickets.values():
        count = ticket.pop("revision", "").rpartition("-")[2]
        if revisions and count:
            ticket["revision"] = count
    details = {i: ctl("history", i, project=project, **more)["detail"] for i in tickets if "_history/" in tickets[i]["body"]}
    return {"tickets": tickets, "members": board["chunk_members"], "details": details}


def board_id(**more):
    return ctl("read", "1", **more)["revision"].rpartition("-")[0]


def sound(project="shop", **more):
    same(ctl("validate", project=project, **more)["errors"], [], f"validate finds no error in {project}")


def remember(**more):
    STATE.write_text(json.dumps({**recall(), **more}))


def recall():
    return json.loads(STATE.read_text()) if STATE.exists() else {}


class Server:
    """An MCP server, as an agent starts one."""

    def __init__(self, project="shop"):
        self.process = subprocess.Popen(["sessionbay", "taskctl", "--project", project, "mcp"], cwd=HOME, text=True,
                                        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        self.number = 0
        self.ask("initialize", protocolVersion="2025-06-18", capabilities={}, clientInfo={"name": "test", "version": "1"})
        self.say(method="notifications/initialized")

    def say(self, **message):
        self.process.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
        self.process.stdin.flush()

    def ask(self, method, **params):
        self.number += 1
        self.say(id=self.number, method=method, params=params)
        while line := self.process.stdout.readline():
            if (got := json.loads(line)).get("id") == self.number:
                return got["result"]
        check(False, f"the MCP server answers {method}", self.process.poll())

    def call(self, tool, **arguments):
        """The inner answer, which says itself whether it worked."""
        return json.loads(self.ask("tools/call", name=tool, arguments=arguments)["content"][0]["text"])

    def create(self, title):
        said = self.call("task_create", title=title, type="Task", priority="P2", component="till", effort="S")
        check(said["ok"], f"MCP creates {title}", said)
        return said["data"]["id"]

    def close(self):
        self.process.stdin.close()
        self.process.wait(30)


# --- the published repository, read by Git alone ---


def tip(remote=REMOTE):
    return git(remote, "rev-parse", "main")


def commits(since="", remote=REMOTE):
    """(number of the change, subject) of each commit after *since*, the oldest first. Only FOREIGN has no number."""
    text = git(remote, "log", "--reverse", "--format=%s%x00%b%x01", f"{since}..main" if since else "main")
    entries = [one.strip().split("\0") for one in text.split("\x01") if one.strip()]
    found = [(re.search(r"^Change: (\d+)$", (entry + [""])[1], re.M), entry[0]) for entry in entries]
    same([subject for number, subject in found if not number and subject != FOREIGN], [], "every commit names its change")
    return [(int(number[1]), subject) for number, subject in found if number]


def senders():
    """The processes that publish the board "shop" of this home now."""
    engine = str(HOME.resolve() / ".local/share/sessionbay").encode() + b"/"
    found = []
    for path in Path("/proc").glob("[0-9]*/cmdline"):
        try:
            words = path.read_bytes().split(b"\0")
            if path.stat().st_uid == os.getuid() and words[-4:-1] == [b"shop", b"publish", b"--background"] and any(
                    w.startswith(engine) and w.endswith(b"/taskctl.py") for w in words):
                found.append(path.parent.name)
        except OSError:
            pass
    return found


def no_senders():
    wait_for("every process that sends has ended", lambda: not senders())


def all_sent():
    """Git shows the last change there, and only then the program is asked to compare."""
    no_senders()
    state = ctl("publication")
    same((state["state"], state["waiting"], state["confirmed"]["commit"]), ("current", 0, tip()), "all is published")
    same(max(n for n, _ in commits()), state["confirmed"]["change"], "the last commit is the last change")
    same(ctl("publish", "--verify")["ok"], True, "the repository holds what the board holds")


def delivered(since, ids, what):
    """Exactly one commit for each of the tickets, in order."""
    got = commits(since)
    same([subject.split()[0] for _, subject in got], ids, what)
    numbers = [number for number, _ in got]
    same(numbers, list(range(numbers[0], numbers[0] + len(ids))), "each change once, in order")


def write_offline(count, name):
    REMOTE.rename(AWAY)
    ids = [create(f"{name} {i}") for i in range(count)]
    no_senders()
    state = ctl("publication")
    same((state["state"], state["waiting"]), ("failing", count), "what is written while the repository is away waits")
    check(state["reason"], "and a reason is given")
    return ids


# --- steps ---


def turned_on():
    (CONFIG).mkdir(parents=True, exist_ok=True)
    with (CONFIG / "config.yaml").open("a") as file:
        file.write("experimental: { tasks: true }\n")


def repository(folder):
    run("git", "init", "-q", "-b", "main", folder)
    git(folder, "commit", "-q", "--allow-empty", "-m", "start")


def configure_git():
    for key, value in (("user.name", "Test"), ("user.email", "test@example.com"), ("init.defaultBranch", "main")):
        run("git", "config", "--global", key, value)


def fresh():
    for args in (["tasks", "install"], ["taskctl", "list"]):
        said = run("sessionbay", *args, ok=False)
        check("experimental: { tasks: true }" in said, f"{args[0]} is off, and says how to turn it on", said)
    turned_on()
    print(run("sessionbay", "tasks", "install", "--mcp"))
    status = run("sessionbay", "tasks", "status")
    check("MCP server: ready" in status, "the ticket board and its MCP server are installed", status)
    python = re.search(r"\((/.*?)\)", status)[1]
    probe = "import sqlite3 as s, sys; c=s.connect(sys.argv[1]); c.execute('pragma journal_mode=wal'); print(*c.execute('pragma synchronous').fetchone())"
    same(run(python, "-I", "-c", probe, HOME / "probe.db").strip(), "2", "its SQLite waits for the disk at each write (FULL)")
    configure_git()
    repository(SHOP)
    for name in "ab":
        git(SHOP, "worktree", "add", "-q", HOME / f"shop-{name}", "-b", name)
    ctl("project", "add", "shop", "--root", SHOP, "--prefix", "SHOP", "--database", project=None)
    same(create("First"), "SHOP-001", "a new project has its first ticket")
    (backup,) = ctl("project", "restore", "shop", project=None)["backups"]
    look = ctl("project", "restore", "shop", "--backup", backup["file"], project=None)
    same((backup["kind"], look["tickets"], look["compared"]["only_now"]), ("daily", 0, ["SHOP-001"]), "a backup was made before the first write")
    publish()
    together()
    race()
    freshness()
    sound()
    no_senders()
    numbers = [n for n, _ in commits()]
    same(numbers, list(range(numbers[0], numbers[0] + 1 + recall()["changes"])), "one commit for each change, in order, and none is missing")
    all_sent()


def publish():
    run("git", "init", "-q", "--bare", "-b", "main", REMOTE)
    want = ("project", "publish", "shop", "--remote", REMOTE, "--private")
    look = ctl(*want, project=None)
    check(look["ok"] and not look["applied"] and "publish" not in json.loads(SETTINGS.read_text()), "a look changes nothing", look)
    done = ctl(*want, "--onto", "none", "--apply", project=None)
    same((done["applied"], done["publication"]["state"]), (True, "current"), "publishing is on")
    remember(changes=0)


def counted(number):
    remember(changes=recall()["changes"] + number)


def together():
    """Six command lines in three checkouts and an MCP server write at once."""
    server, made, count = Server(), [], 5
    before = set(contents()["tickets"])

    def lines(who, folder):
        made.extend((create(f"{who}-{i}", project=None, cwd=folder), f"{who}-{i}") for i in range(count))

    work = [threading.Thread(target=lines, args=(f"line{n}", HOME / ("shop", "shop-a", "shop-b")[n % 3])) for n in range(6)]
    work.append(threading.Thread(target=lambda: made.extend((server.create(f"mcp-{i}"), f"mcp-{i}") for i in range(count))))
    for one in work:
        one.start()
    for one in work:
        one.join()
    server.close()
    same(sorted(i for i, _ in made), [f"SHOP-{n:03d}" for n in range(2, 2 + 7 * count)], "35 tickets at once: each id once, none left out")
    now = contents()["tickets"]
    same({i: now[i]["title"] for i in set(now) - before}, dict(made), "and each ticket is the one that was answered")
    counted(len(made))


def race():
    seen = ctl("read", "2")["revision"]
    said = {}
    both = [threading.Thread(target=lambda c=c: said.update({c: answer("update", "2", "--component", c, "--if-revision", seen)}))
            for c in ("left", "right")]
    for one in both:
        one.start()
    for one in both:
        one.join()
    won = [c for c, a in said.items() if a["ok"]]
    same(len(won), 1, "of two updates of the same revision one wins")
    lost = next(a for a in said.values() if not a["ok"])
    check("revision" in lost["error"], "the other one is told why", lost)
    same(ctl("read", "2")["component"].lower(), won[0], "and the ticket is the winner's")
    counted(1)


def freshness():
    server = Server()
    made = create("From the command line")
    said = server.call("task_read", ticket_id=made)
    check(said["ok"] and said["data"]["title"] == "From the command line", "an open MCP server sees a new ticket at once", said)
    ctl("update", made, "--priority", "P0")
    same(server.call("task_read", ticket_id=made)["data"]["priority"], "P0", "and its change")
    said = server.call("task_update", ticket_id=made, component="desk")
    check(said["ok"], "it changes the ticket", said)
    same(ctl("read", made)["component"].lower(), "desk", "and the command line sees that")
    no_senders()  # one that began before would refuse the new settings, and its change wait for the next write
    SETTINGS.write_text(json.dumps(json.loads(SETTINGS.read_text()) | {"backup": {"keep": 5}}, indent=2))
    said = server.call("task_read", ticket_id=made)
    check(not said["ok"] and "start the MCP server again" in said["error"], "after a change of the settings it refuses, and says what to do", said)
    server.close()
    server = Server()
    check(server.call("task_read", ticket_id=made)["ok"], "a new one works")
    server.close()
    counted(3)


def move():
    """From files into a database and back, in a project of its own."""
    root = HOME / "store"
    repository(root)
    ctl("project", "add", "store", "--root", root, "--prefix", "STORE", project=None)
    here, file = {"project": "store"}, CONFIG / "tasks/store.json"
    long = "## Description\n\nLong.\n\n## Notes\n\n" + "A line of notes.\n" * 500
    ids = [create("Long", "--body", long, **here), create("Labels", "--labels", "size:big,free", **here)]
    ids += [create(name, "--depends-on", ids[0], **here) for name in ("Doing", "Done", "Rejected")]
    ids.append(create("Later", "--status", "Future", **here))
    for i in ids[2:4]:
        ctl("update", i, "--status", "In Progress", **here)
    ctl("archive", ids[3], **here)
    ctl("reject", ids[4], **here)
    ctl("chunk-create", "--title", "Bundle", "--component", "till", "--members", ",".join(ids[:2]), **here)
    file.write_text(json.dumps(json.loads(file.read_text()) | {"files": {"max_ticket_bytes": 4096}}, indent=2))
    ctl("migrate", "--apply", **here)
    files = contents("store")
    same({t["status"] for t in files["tickets"].values()}, {"Todo", "In Progress", "Future", "Done", "Rejected"}, "the files have every status")
    check(files["members"] and "A line of notes." in "".join(map(str, files["details"].values())), "an Epic and a detail text", files["members"])

    head, settings, server = git(root, "rev-parse", "HEAD"), file.read_text(), Server("store")
    look = ctl("project", "import", "store", project=None)
    check(look["ok"] and not look["applied"], "the import is rehearsed", look)
    same((git(root, "rev-parse", "HEAD"), git(root, "status", "--porcelain"), file.read_text(), list(BOARDS.glob("store*"))),
         (head, "", settings, []), "which changes nothing")
    check(ctl("project", "import", "store", "--apply", project=None)["applied"], "the import is made")
    same(contents("store", revisions=False), files, "the database holds the same")
    said = server.call("task_board")
    check(not said["ok"] and "start the MCP server again" in said["error"], "an MCP server from before refuses", said)
    server.close()

    check(ctl("project", "import", "store", "--undo", "--apply", project=None)["applied"], "without writes it goes back")
    same((json.loads(file.read_text())["backend"], contents("store")), ("files", files), "to the same files")
    check(ctl("project", "import", "store", "--apply", project=None)["applied"], "and in again")
    same(create("Made in the database", **here), f"STORE-{len(files['tickets']) + 1:03d}", "the ids go on")
    ctl("update", ids[1], "--component", "only-in-the-database", **here)
    wanted = contents("store", revisions=False)
    refused_plain = answer("project", "import", "store", "--undo", "--apply", project=None)
    check(refused_plain["code"] != 0, "after writes the plain way back is refused", refused_plain)
    check(ctl("project", "import", "store", "--undo", "--write", "--apply", project=None)["applied"], "with --write it goes back")
    same(json.loads(file.read_text())["backend"], "files", "the settings name the files")
    same(contents("store"), wanted, "the files hold what the database held")
    same(git(root, "status", "--porcelain"), "", "all of it is committed")
    check("nly-in-the-database" in git(root, "grep", "-i", "only-in-the-database", "HEAD", "--", "tasks"), "with the change made in the database")
    made = create("Made in files", **here)
    check(made in git(root, "log", "-1", "--stat", "--format=%s"), "the next ticket is a commit again")
    sound("store")
    conflict()


def conflict():
    root = HOME / "twins"
    repository(root)
    ctl("project", "add", "twins", "--root", root, "--prefix", "TWIN", project=None)
    create("One", project="twins")
    (path,) = root.glob("tasks/todo/TWIN-001-*.md")
    shutil.copy(path, path.with_name("TWIN-001-P2-another.md"))
    git(root, "add", "-A")
    git(root, "commit", "-qm", "a second file with one id")
    said = answer("project", "import", "twins", "--apply", project=None)
    check(said["code"] == 1 and "TWIN-001" in json.dumps(said) and not list(BOARDS.glob("twins*")), "two files with one id are named, and no database is made", said)


def seconds(stamp):
    return calendar.timegm(time.strptime(stamp, "%Y-%m-%dT%H:%M:%SZ"))


def daemon():
    """The number of its process and when it started, None without one."""
    said = run("systemctl", "--user", "show", "sessionbay", "-p", "MainPID", "-p", "ExecMainStartTimestamp", "--timestamp=unix")
    shown = dict(line.split("=", 1) for line in said.splitlines())
    return (int(shown["MainPID"]), int(shown["ExecMainStartTimestamp"].lstrip("@"))) if int(shown["MainPID"] or 0) else None


def arrives(since, ids, seconds, what):
    wait_for(what, lambda: tip() != since and len(commits(since)) >= len(ids), seconds)
    delivered(since, ids, "and exactly what waited")


def outage():
    before, (pid, _) = tip(), daemon()
    ids = write_offline(3, "Offline")
    AWAY.rename(REMOTE)
    same(tip(), before, "nothing has arrived yet")
    arrives(before, ids, TICK, "the daemon delivers without any command")
    same(daemon()[0], pid, "it is the same daemon")
    all_sent()

    before, ids = tip(), write_offline(2, "Before a restart")
    run("systemctl", "--user", "stop", "sessionbay")
    check(daemon() is None, "the daemon is stopped")
    no_senders()
    AWAY.rename(REMOTE)
    time.sleep(TICK)
    same((tip(), daemon()), (before, None), "without a daemon nothing arrives in 6 minutes")
    run("systemctl", "--user", "start", "sessionbay")
    arrives(before, ids, AT_START, "a new daemon delivers at its start")
    all_sent()


def before_reboot():
    remember(before=tip(), ids=write_offline(2, "Before the reboot"), seen=contents())


def after_reboot():
    old = recall()
    _, started = wait_for("the daemon runs", daemon)
    arrives(old["before"], old["ids"], AT_START, "what waited is delivered after the boot")
    no_senders()
    at = seconds(ctl("publication")["confirmed"]["at"])
    check(0 <= at - started <= AT_START, "at the start of the daemon, not by its later look", at - started)
    same(contents(), old["seen"], "the board is as before")
    all_sent()


def writer():
    """One ticket after another until the computer stops. Detached, so nobody hears it."""
    with ANSWERED.open("a", buffering=1) as file:
        def note(**what):
            file.write(json.dumps(what | {"at": time.time()}) + "\n")
            os.fsync(file.fileno())
        for i in range(MOST_TICKETS):
            said = answer("create", "--title", f"Slow {i}", *NEW)
            if not said["ok"]:
                note(failed=said)
                return
            note(id=said["data"]["id"], title=f"Slow {i}")
            time.sleep(0.5)
        note(failed="it came to its end")


def notes():
    """A line that the stop cut in two was never answered in full."""
    lines = ANSWERED.read_text().split("\n")[:-1] if ANSWERED.exists() else []
    return [json.loads(line) for line in lines]


def before_stop():
    before = tip()
    REMOTE.rename(AWAY)
    process = subprocess.Popen([sys.executable, __file__, "writer"], start_new_session=True, stdin=subprocess.DEVNULL,
                               stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    remember(before=before, writer=[process.pid, start_time(process.pid)])
    wait_for("the writer writes", lambda: len(notes()) >= 3)


def start_time(pid):
    try:
        return Path(f"/proc/{pid}/stat").read_text().rpartition(")")[2].split()[19]
    except OSError:
        return None


def writing():
    """Asked directly before the stop."""
    pid, started = recall()["writer"]
    done = notes()
    check(start_time(pid) == started and not any("failed" in n for n in done), "the writer still runs", done[-1:])
    check(3 <= len(done) < MOST_TICKETS and time.time() - done[-1]["at"] < 5, "and has just written", done[-1:])


def after_stop():
    old, done = recall(), notes()
    check(3 <= len(done) < MOST_TICKETS and not any("failed" in n for n in done), f"the stop cut it off after {len(done)} tickets", done[-1:])
    same(start_time(old["writer"][0]) == old["writer"][1], False, "the writer is gone")
    _, started = wait_for("the daemon runs", daemon)

    def looked():
        at = ctl("publication")["last_attempt"]
        return seconds(at) if at and seconds(at) >= started else None

    at = wait_for("the new daemon has tried while the repository is away", looked, AT_START)
    check(at - started <= AT_START, "at its start", at - started)
    same(ctl("publication")["state"], "failing", "which failed")
    now = contents()["tickets"]
    slow = {i: t["title"] for i, t in now.items() if t["title"].startswith("Slow ")}
    answered = {n["id"]: n["title"] for n in done}
    same(len(answered), len(done), "each answer named another ticket")
    same({i: slow.get(i) for i in answered}, answered, "every ticket that was answered is there")
    check(len(slow) - len(answered) <= 1, "and at most the one that was being made", set(slow) - set(answered))
    sound()
    no_senders()
    AWAY.rename(REMOTE)
    arrives(old["before"], sorted(slow), TICK, "all of it is delivered")
    all_sent()


def accept(what):
    look = ctl("project", "publish", "shop", "--private", project=None)
    check(look["ok"] and look["there"]["commit"] == tip(), f"{what}: the owner is shown what is there", look)
    done = ctl("project", "publish", "shop", "--private", "--onto", tip(), "--apply", project=None)
    same(done["publication"]["state"], "current", "and accepts it")
    all_sent()


def restored(wanted, what, *args):
    look = ctl("project", "restore", "shop", *args, project=None)
    check(look["ok"] and not look["applied"], f"{what}: rehearsed", look)
    check(ctl("project", "restore", "shop", *args, "--apply", project=None)["applied"], f"{what}: made")
    same(contents(), wanted, f"{what}: the tickets, documents, revisions and members are those of then")
    sound()


def silent():
    """A restored board sends nothing before the owner's word."""
    before = tip()
    made = create("After a restore")
    no_senders()
    same((tip(), ctl("publication")["state"]), (before, "stopped"), "nothing is published before the owner accepts")
    return made


def lose(*paths):
    lost = HOME / f"lost-{time.time_ns()}"
    lost.mkdir()
    for path in paths:
        path.rename(lost / path.name)


def recover():
    """The daemon is off, so that only what is done here can send."""
    run("systemctl", "--user", "stop", "sessionbay")
    other = HOME / "other"
    run("git", "clone", "-q", REMOTE, other)
    (other / "README.md").write_text("by somebody else\n")
    git(other, "add", "-A")
    git(other, "commit", "-qm", FOREIGN)
    git(other, "push", "-q", "origin", "main")
    foreign, made = tip(), create("Beside a foreign commit")
    no_senders()
    state = ctl("publication")
    same((tip(), state["state"]), (foreign, "stopped"), "a foreign commit stops publishing")
    check(foreign[:7] in state["reason"], "and is named", state)
    second = create("While it is stopped")
    no_senders()
    same([ctl("read", i)["title"] for i in (made, second)], ["Beside a foreign commit", "While it is stopped"], "tickets can still be written")
    same((tip(), ctl("publication")["waiting"]), (foreign, 2), "and wait")
    accept("a foreign commit")
    same(git(REMOTE, "merge-base", "main", foreign), foreign, "the foreign commit is kept")

    ctl("chunk-create", "--title", "Bundle", "--component", "till", "--members", f"{made},SHOP-001")
    ctl("update", made, "--component", "first")
    backup, first = ctl("backup")["file"], contents()
    ctl("update", made, "--component", "second")
    no_senders()
    second = contents()
    all_sent()
    check(first != second, "the copy and the repository hold different boards")
    boards = [board_id()]

    lose(*BOARDS.glob("shop*.db*"))
    refused("list", about="(?i)database|board")
    restored(first, "from a backup", "--backup", backup)
    boards.append(board_id())
    silent()
    accept("after a restore")

    published = contents()
    REMOTE.rename(AWAY)
    ctl("update", made, "--component", "never-sent")
    no_senders()
    AWAY.rename(REMOTE)
    refused("project", "restore", "shop", "--published", "--apply", project=None, about="wait")
    restored(published, "from the repository", "--published", "--leave-waiting")
    boards.append(board_id())
    silent()
    accept("after a restore from the repository")

    latest = contents()
    lose(*BOARDS.glob("shop*.db*"))
    restored(latest, "a lost database from the repository", "--published")
    boards.append(board_id())
    silent()
    accept("after a restore of a lost database")

    latest = contents()
    lose(SETTINGS, *BOARDS.glob("shop*.db*"))
    restored(first, "without settings, from a backup", "--root", SHOP, "--backup", backup)
    boards.append(board_id())
    lose(SETTINGS, *BOARDS.glob("shop*.db*"))
    restored(latest, "without settings, from the repository", "--root", SHOP, "--published", "--remote", REMOTE)
    boards.append(board_id())
    silent()
    accept("after a restore without settings")
    same(len(set(boards)), len(boards), "each restored board has a new id")
    run("systemctl", "--user", "start", "sessionbay")
    wait_for("the daemon runs", daemon)
    no_senders()
    remember(kept=contents(), settings=SETTINGS.read_text(), backups=backups(), databases=databases())


def backups():
    return {name: digest for name, digest in sums().items() if ".backups/" in name}


def databases():
    return sorted(set(sums()) - set(backups()))


def kept():
    """After an uninstall and a new install of the program."""
    old = recall()
    check(old["backups"] and old["databases"], "there are a database and backups to keep")
    same((SETTINGS.read_text(), backups(), databases()), (old["settings"], old["backups"], old["databases"]),
         "an uninstall kept the settings, the database and each backup")
    said = run("sessionbay", "taskctl", "list", ok=False)
    check("sessionbay tasks install" in said, "the ticket board is not installed any more, and that is said", said)
    run("sessionbay", "tasks", "install", "--mcp")
    same(contents(), recall()["kept"], "a new install finds the board as it was")
    no_senders()
    remember(files=sums())


def sums():
    return {str(p.relative_to(BOARDS)): hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted(BOARDS.rglob("*.db")) if p.is_file()}


def purged():
    same(sums(), recall()["files"], "a purge keeps every database and backup, byte for byte")
    same((sorted(backups()), databases()), (sorted(recall()["backups"]), recall()["databases"]), "the same as before the uninstall")


def github(address, https, public, branch="main"):
    """A real server: *address* over SSH, the same repository as *https*, and one that anybody can read. A second run
    needs another branch."""
    turned_on()
    run("sessionbay", "tasks", "install")
    configure_git()
    repository(SHOP)
    ctl("project", "add", "shop", "--root", SHOP, "--prefix", "SHOP", "--database", project=None)
    made = create("First")

    def there():
        return run("git", "ls-remote", address, f"refs/heads/{branch}").split("\t")[0]

    def all_here():
        return SETTINGS.read_text(), contents(), board_id(), ctl("publication"), run("git", "ls-remote", public)

    def sent(before, what):
        """Read before --verify, which would send what still waits."""
        no_senders()
        state = ctl("publication")
        check(there() != before, what)
        same((state["state"], state["waiting"], state["confirmed"]["commit"]), ("current", 0, there()), "and confirmed")
        same(ctl("publish", "--verify")["ok"], True, "and compared")

    before = all_here()
    said = answer("project", "publish", "shop", "--remote", public, project=None)
    check(said["code"] == 1 and not said["data"]["applied"] and "Anybody can read" in said["data"]["problem"], "a public repository is refused", said)
    same(all_here(), before, "and nothing is changed, here or there")
    same(there(), "", "the private repository does not have the branch")
    done = ctl("project", "publish", "shop", "--remote", address, "--branch", branch, "--private", "--onto", "none", "--apply", project=None)
    same((done["publication"]["state"], done["publication"]["confirmed"]["commit"]), ("current", there()), "published over SSH")
    before = there()
    ctl("update", made, "--component", "changed")
    sent(before, "a change is there at once")
    done = ctl("project", "publish", "shop", "--remote", https, "--branch", branch, "--onto", there(), "--apply", project=None)
    same((done["publication"]["state"], done["publication"]["confirmed"]["commit"]), ("current", there()), "published over https, without --private")
    before = there()
    create("Over https")
    sent(before, "a new ticket is there at once")

    wanted, second = contents(), HOME / "second"
    second.mkdir()
    env = {"HOME": str(second)}
    (second / ".config/sessionbay").mkdir(parents=True)
    shutil.copy(CONFIG / "config.yaml", second / ".config/sessionbay/config.yaml")
    run("sessionbay", "tasks", "install", env=env)
    repository(second / "shop")
    args = ("project", "restore", "shop", "--root", second / "shop", "--published", "--remote", address, "--branch", branch, "--apply")
    check(ctl(*args, project=None, env=env)["applied"], "restored on another computer")
    same(contents(env=env), wanted, "with the same tickets, documents and revisions")
    check(board_id(env=env) != board_id(), "in a board of its own")
    sound(env=env)


STEPS = {f.__name__: f for f in (fresh, move, github, outage, before_reboot, after_reboot, before_stop, writing, writer, after_stop,
                                 recover, kept, purged)}
ANYWHERE = {"fresh", "move", "github"}


if __name__ == "__main__":
    step, *given = sys.argv[1:]
    if step not in ANYWHERE and os.environ.get("SESSIONBAY_TEST_CONTAINER") != "1":
        sys.exit(f"{step} controls the user's services: it runs only in the container of run.sh")
    if os.environ.get("SESSIONBAY_TEST_CONTAINER") != "1":
        known = {"HOME", "PATH", "LANG", "LC_CTYPE", "PWD", "OLDPWD", "SHLVL", "_"}
        if HOME.resolve() == Path(pwd.getpwuid(os.getuid()).pw_dir).resolve() or set(os.environ) - known:
            sys.exit(f"{step} changes settings of SessionBay and Git: give it an empty home and nothing else, as its first lines show")
    STEPS[step](*given)
