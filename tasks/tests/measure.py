"""Measures the engine that it came from and this one on scratch copies of a real board.

Run by hand on Linux with bwrap, strace and systemd, it is no part of the test suite::

    python tests/measure.py PART --board REPOSITORY --commit COMMIT --settings FILE --old TASKCTL --sessionbay PROGRAM --out FILE.json

PART is ``commands``, ``publishing`` (needs a quiet computer and waits for one), ``backup``, ``cpu``,
``processes``, ``mcp`` or ``idle`` (13 minutes). ``--settings`` is the project's settings, whose root is replaced.

Everything is measured in one sandbox: the computer is read-only but for a scratch folder, there is no network, and
nothing of the caller's environment is known. The answers are checked outside of the measured time, so that a
command which did nothing never counts as a fast one. FILE.json holds figures only, and no text of a ticket.
"""

from __future__ import annotations

import argparse
import contextlib
import json
import os
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from tests import measure_results as results  # noqa: E402

OLD, FILES, DATABASE, PUBLISHED = SIDES = ("old", "files", "database", "published")
READS, WRITES = ("read", "list", "board-snapshot", "search"), ("create", "update")
BRANCH_NAME = {"GIT_AUTHOR_NAME": "Measure", "GIT_AUTHOR_EMAIL": "measure@example.com",
               "GIT_COMMITTER_NAME": "Measure", "GIT_COMMITTER_EMAIL": "measure@example.com"}
IDLE_SECONDS, WARM_UP, TRACED_SECONDS, TICK = 660, 60, 360, 330
TITLE = "Measured ticket"

#: Starts the commands. It stays small, as a large process would lend its size to each child.
LAUNCHER = """
import json, os, sys, time
for line in sys.stdin:
    argv, env, cwd, out = json.loads(line)
    os.chdir(cwd)
    file = os.open(out, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    null = os.open(os.devnull, os.O_RDONLY)
    begun = time.monotonic()
    pid = os.posix_spawn(argv[0], argv, env, file_actions=[
        (os.POSIX_SPAWN_DUP2, null, 0), (os.POSIX_SPAWN_DUP2, file, 1), (os.POSIX_SPAWN_DUP2, file, 2)])
    _, status, used = os.wait4(pid, 0)
    seconds = time.monotonic() - begun
    os.close(file); os.close(null)
    print(json.dumps([os.waitstatus_to_exitcode(status), seconds, used.ru_utime + used.ru_stime, used.ru_maxrss,
                      time.process_time()]), flush=True)
"""


def said(*args: object, cwd: Path, env: dict[str, str]) -> str:
    done = subprocess.run([str(a) for a in args], cwd=cwd, env=env, capture_output=True, text=True, stdin=subprocess.DEVNULL)
    if done.returncode != 0:
        raise SystemExit(f"{' '.join(map(str, args))[:200]}: {(done.stdout + done.stderr)[-2000:]}")
    return done.stdout


class Home:
    """A private home with SessionBay Tasks, and the projects that it gets in the sandbox."""

    def __init__(self, folder: Path, plan: dict) -> None:
        self.folder, self._plan = folder, plan
        self.env = {"HOME": str(folder), "PATH": "/usr/bin:/bin", "LANG": "C.UTF-8", "GIT_CONFIG_NOSYSTEM": "1", **BRANCH_NAME}

    def install(self, *options: str, on: bool = True) -> None:
        (self.folder / ".config/sessionbay/tasks").mkdir(parents=True)
        (self.folder / ".config/sessionbay/config.yaml").write_text(f"experimental: {{ tasks: {str(on).lower()} }}\n")
        if not on:
            return
        said(self._plan["sessionbay"], "tasks", "install", *options, cwd=self.folder, env=self.env)

    def clone(self, name: str) -> Path:
        """A whole checkout of the board's commit, on the branch that the settings name."""
        clone, board = self.folder / name, self._plan["board"]
        branch = self._plan["settings"].get("files", {}).get("branch") or "main"
        for args in (
            ("clone", "--quiet", "--shared", "--no-checkout", board, clone),
            ("-C", clone, "remote", "remove", "origin"),
            ("-C", clone, "checkout", "--quiet", "-B", branch, self._plan["commit"]),
        ):
            said("git", *args, cwd=self.folder, env=self.env)
        return clone

    def project(self, name: str) -> Path:
        raw = {key: value for key, value in self._plan["settings"].items() if key not in ("sqlite", "publish")}
        clone = self.clone(name)
        file = self.folder / f".config/sessionbay/tasks/{name}.json"
        file.write_text(json.dumps({**raw, "root": str(clone), "backend": "files"}))

        def ctl(*args: object) -> None:
            said(self._plan["sessionbay"], "taskctl", "--json", *args, cwd=self.folder, env=self.env)

        ctl("project", "init", name)
        if name != FILES:
            ctl("project", "import", name, "--apply")
        if name == PUBLISHED:
            remote = self.folder / "remote.git"
            said("git", "init", "--quiet", "--bare", "-b", "main", remote, cwd=self.folder, env=self.env)
            ctl("project", "publish", name, "--remote", remote, "--private", "--onto", "none", "--apply")
        return clone


def install(plan: dict) -> None:
    """All that needs the network."""
    Home(Path(plan["home"]), plan).install("--mcp")
    if plan["part"] == "idle":
        Home(Path(plan["traced"]), plan).install()
        Home(Path(plan["off"]), plan).install(on=False)


def set_up(plan: dict) -> None:
    """In the sandbox, as settings may name places and a command."""
    if plan["part"] == "idle":
        for name in ("home", "traced"):
            Home(Path(plan[name]), plan).project(PUBLISHED)
        return
    home = Home(Path(plan["home"]), plan)
    for side in SIDES[1:]:
        home.project(side)
    home.clone(OLD)


def outside(args: argparse.Namespace) -> int:
    """Prepare, then start this program again in the sandbox."""
    for tool in ("bwrap", "strace", "systemd-run", "git"):
        if shutil.which(tool) is None:
            raise SystemExit(f"{tool} is needed")
    for name in ("board", "settings", "old", "sessionbay", "out"):
        setattr(args, name, getattr(args, name).absolute())
    clean = {"PATH": "/usr/bin:/bin", "HOME": "/nonexistent", "GIT_CONFIG_NOSYSTEM": "1"}
    args.commit = said("git", "-C", args.board, "rev-parse", args.commit, cwd=Path("/"), env=clean).strip()
    with tempfile.TemporaryDirectory(prefix="measure-", dir=args.scratch) as name:
        scratch = Path(name).resolve()
        plan = {
            "part": args.part, "old": str(args.old), "sessionbay": str(args.sessionbay), "patience": args.patience,
            "settings": json.loads(args.settings.read_text()), "board": str(args.board.resolve()), "commit": args.commit,
            "scratch": str(scratch), **{name: str(scratch / name) for name in ("home", "traced", "off")},
        }
        install(plan)
        (scratch / "plan.json").write_text(json.dumps(plan))
        done = subprocess.run([
            "systemd-run", "--user", "--scope", "--quiet", "--collect", "env", "-i", "PATH=/usr/bin:/bin", "LANG=C.UTF-8",
            "bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--bind", scratch, scratch,
            "--unshare-net", "--unshare-pid", "--die-with-parent", "--chdir", scratch,
            sys.executable, "-B", Path(__file__).resolve(), "inside", "--plan", scratch / "plan.json",
        ])
        found = scratch / "found.json"
        if done.returncode == 0:
            args.out.write_text(found.read_text())
    return done.returncode


# ---------------------------------------------------------------------- in the sandbox


class Invalid(Exception):
    """A command did not do what it is measured for."""


class Bench:
    def __init__(self, plan: dict) -> None:
        self.plan, self.home, self.scratch = plan, Path(plan["home"]), Path(plan["scratch"])
        self.env = Home(self.home, plan).env
        self.remote, self.out = self.home / "remote.git", self.scratch / "said"
        self._launcher = subprocess.Popen(
            [sys.executable, "-I", "-S", "-c", LAUNCHER], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True
        )
        self.own_cpu = 0.0  # the launcher's
        self.count = 0
        self.ticket = ""

    def command(self, side: str, *args: str) -> tuple[list[str], dict[str, str], str]:
        clone, env = self.home / side, self.env
        if side == OLD:
            return [self.plan["old"], *args], env | self.old_places(), str(clone)
        return [self.plan["sessionbay"], "taskctl", "--project", side, *args], env, str(clone)

    def old_places(self) -> dict[str, str]:
        clone = self.home / OLD
        return {"TASK_CORE_DEVELOP_CHECKOUT": str(clone),
                "TASK_CORE_TASKS_DIR": str(clone / self.plan["settings"].get("files", {}).get("folder", "tasks"))}

    def run(self, side: str, *args: str, trace: Path | None = None) -> tuple[dict, dict[str, float]]:
        """The answer and what it took."""
        argv, env, cwd = self.command(side, "--json", *args)
        if trace is not None:
            argv = ["/usr/bin/strace", "-f", "-qq", "-s", "300", "-e", "trace=execve,execveat,fork,vfork,clone,clone3",
                    "-o", str(trace), *argv]
        load = os.getloadavg()[0]
        self._launcher.stdin.write(json.dumps([argv, env, cwd, str(self.out)]) + "\n")
        self._launcher.stdin.flush()
        code, seconds, cpu, memory, self.own_cpu = json.loads(self._launcher.stdout.readline())
        text = self.out.read_text()
        try:
            answer = json.loads(text[text.index("{"):text.rindex("}") + 1])
        except ValueError:
            answer = {"ok": False}
        if code != 0 or not answer["ok"]:
            raise Invalid(f"{side} {args[0]}: exit {code}")
        return answer["data"], {"seconds": seconds, "cpu": cpu, "memory_kib": memory, "load": load}

    def git(self, *args: str) -> str:
        return said("git", "-C", self.remote, *args, cwd=self.scratch, env=self.env).strip()

    # ------------------------------------------------------------------ the same work on every side

    def choose(self) -> None:
        """An open ticket that every side has, of a priority and component that an update leaves."""
        tickets, _ = self.run(DATABASE, "list", "--status", "Todo")
        self.ticket = tickets[len(tickets) // 2]["id"]

    def arguments(self, name: str) -> list[str]:
        return {
            "read": ["read", self.ticket],
            "list": ["list"],
            "board-snapshot": ["board-snapshot"],
            "search": ["search", "restore"],
            "create": ["create", "--title", f"{TITLE} {self.count}", "--type", "Task", "--priority", "P3", "--component",
                       "Measured", "--effort", "S", "--labels", self.label()],
            "update": ["update", self.ticket, "--component", f"Measured{self.count % 2}"],
        }[name]

    def label(self) -> str:
        """A value for each axis that has to have one, not the one of tickets without any."""
        axes = [axis for axis in self.plan["settings"].get("labels", {}).get("axes", []) if axis.get("required")]
        return ",".join(f"{a['name']}:{next(v for v in a['values'] if v != a.get('fallback'))}" for a in axes)

    def work(self, side: str, name: str, trace: Path | None = None) -> dict[str, float]:
        """One command, checked, with nothing of it left running."""
        before = self.git("rev-parse", "main") if side == PUBLISHED and name in WRITES else ""
        answer, took = self.run(side, *self.arguments(name), trace=trace)
        self.settle()
        if name == "create":
            self.effect(side, answer["id"], before, "title", f"{TITLE} {self.count}")
        elif name == "update":
            self.effect(side, answer["id"], before, "component", f"Measured{self.count % 2}")
        if name in ("read", "update") and answer["id"] != self.ticket:
            raise Invalid(f"{side} {name}: another ticket")
        took["what"] = answer["id"] if name in ("read", *WRITES) else ids(answer)
        return took

    def effect(self, side: str, ticket: str, before: str, field: str, value: str) -> None:
        """What a write has to leave: the ticket, and its one commit after *before* on the published side alone."""
        stored, _ = self.run(side, "read", ticket)
        if stored["id"] != ticket or stored[field] != value:
            raise Invalid(f"{side} {ticket}: it is not written")
        if before:
            commits = self.git("log", "--format=%s", f"{before}..main").splitlines()
            if [subject.split()[0] for subject in commits] != ([ticket] if side == PUBLISHED else []):
                raise Invalid(f"{side} {ticket}: what was published is not this one change")

    def settle(self) -> None:
        end = time.monotonic() + 120
        while senders():
            if time.monotonic() > end:
                raise Invalid("a process that publishes does not end")
            time.sleep(0.02)

    def round(self, name: str, sides: tuple[str, ...], turn: int) -> dict[str, dict]:
        self.count += 1
        took = {side: self.work(side, name) for side in results.order(sides, turn)}
        if any(one["what"] != took[sides[0]]["what"] for one in took.values()):
            raise Invalid(f"{name}: the sides answer about other tickets")
        for one in took.values():
            del one["what"]
        return took


def _rows(answer: dict | list) -> list[dict]:
    """The tickets of ``list``, of ``board-snapshot``, or of the MCP list."""
    if isinstance(answer, list):
        return answer
    return answer["tickets"] if "tickets" in answer else answer["items"]


def ids(answer: dict | list) -> list[str]:
    found = sorted(ticket["id"] for ticket in _rows(answer))
    if not found:
        raise Invalid("no tickets")
    return found


def senders() -> list[int]:
    found = []
    for path in Path("/proc").glob("[0-9]*/cmdline"):
        with contextlib.suppress(OSError):
            if b"--background" in path.read_bytes().split(b"\0"):
                found.append(int(path.parent.name))
    return found


def rounds(bench: Bench, names: tuple[str, ...], sides: tuple[str, ...], quiet: bool = False) -> dict:
    """The first round of each warms up."""
    found = {name: {side: [] for side in sides} for name in names}
    end = time.monotonic() + bench.plan["patience"] * 60
    for name in names:
        turn = 0
        while turn <= results.ROUNDS:
            if quiet and os.getloadavg()[0] >= results.QUIET_LOAD:
                if time.monotonic() > end:
                    break
                time.sleep(15)
                continue
            took = bench.round(name, sides, turn)
            if quiet and max(one["load"] for one in took.values()) >= results.QUIET_LOAD:
                continue
            for side, one in took.items():
                if turn:
                    found[name][side].append(one)
            turn += 1
    return found


def commands(bench: Bench) -> dict:
    found = rounds(bench, READS + WRITES, SIDES)
    table = {name: {side: results.summary(s) for side, s in sides.items()} for name, sides in found.items()}
    for name, sides in table.items():
        for side, one in sides.items():
            print(f"{name:15} {side:10} {one['median'] * 1000:7.0f} ms  p95 {one['p95'] * 1000:6.0f} ms  "
                  f"CPU {one['cpu'] * 1000:6.0f} ms  {one['memory_kib'] / 1024:5.0f} MiB")
        print(f"{name:15} against the old engine: {results.commands_verdict(sides[OLD], sides[DATABASE])}")
    return {"samples": found, "summary": table}


def publishing(bench: Bench) -> dict:
    found = rounds(bench, WRITES, (DATABASE, PUBLISHED), quiet=True)
    verdicts = {}
    for name, sides in found.items():
        off, on = sides[DATABASE], sides[PUBLISHED]
        verdicts[name] = results.publishing_verdict(off, on)
        more = f"{(results.summary(on)['median'] - results.summary(off)['median']) * 1000:.0f} ms more" if on else "no quiet round"
        print(f"{name}: {len(on)} quiet rounds, {more}: {verdicts[name]}")
    return {"samples": found, "verdicts": verdicts}


def backup(bench: Bench) -> dict:
    """The first write of a day beside one that is not."""
    bench.work(DATABASE, "create")  # which makes the folder
    folder = bench.home / f".local/share/sessionbay/tasks/boards/{DATABASE}.backups"
    first, later = [], []
    for turn in range(5):
        folder.rename(folder.with_name(f"moved-{turn}"))
        bench.count += 1
        first.append(bench.work(DATABASE, "create"))
        if len(list(folder.glob("daily-*.db"))) != 1:
            raise Invalid("the first write of the day made no backup")
        bench.count += 1
        later.append(bench.work(DATABASE, "create"))
    for name, samples in (("first of a day", first), ("later", later)):
        print(f"{name}: {results.summary(samples)}")
    return {"first": first, "later": later}


def cpu(bench: Bench) -> dict:
    """All CPU of a write until its sender has ended, by the scope's own count."""
    group = Path("/sys/fs/cgroup") / Path("/proc/self/cgroup").read_text().strip().rpartition("::")[2].lstrip("/")

    def used() -> float:
        fields = dict(line.split() for line in (group / "cpu.stat").read_text().splitlines())
        return int(fields["usage_usec"]) / 1e6 - time.process_time() - bench.own_cpu

    found = {side: [] for side in (DATABASE, PUBLISHED)}
    for turn in range(11):
        for side in results.order(tuple(found), turn):
            bench.count += 1
            old = bench.git("rev-parse", "main")
            time.sleep(0.05)
            before = used()
            answer, _ = bench.run(side, *bench.arguments("create"))
            bench.settle()
            spent = used() - before
            bench.effect(side, answer["id"], old, "title", f"{TITLE} {bench.count}")
            if turn:
                found[side].append(spent)
    medians = {side: statistics.median(values) for side, values in found.items()}
    print(f"CPU of a new ticket and all that it starts: {medians}")
    return {"samples": found, "median": medians}


def processes(bench: Bench) -> dict:
    found = {}
    for name in READS + WRITES:
        bench.count += 1
        for side in SIDES:
            trace = bench.scratch / "trace"
            bench.work(side, name, trace=trace)
            seen = results.started(trace.read_text(errors="replace").splitlines())
            found.setdefault(name, {})[side] = {"engines": seen.engines, "processes": seen.processes}
        print(f"{name:15} {found[name]}")
    return found


class Server:
    def __init__(self, argv: list[str], env: dict[str, str], cwd: str) -> None:
        begun = time.monotonic()
        self.process = subprocess.Popen(argv, env=env, cwd=cwd, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                        stderr=subprocess.DEVNULL, text=True)
        self.number = 0
        self.ask("initialize", protocolVersion="2025-06-18", capabilities={}, clientInfo={"name": "measure", "version": "1"})
        self._say(method="notifications/initialized")
        self.start = time.monotonic() - begun

    def _say(self, **message: object) -> None:
        self.process.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
        self.process.stdin.flush()

    def ask(self, method: str, **params: object) -> dict:
        self.number += 1
        self._say(id=self.number, method=method, params=params)
        while line := self.process.stdout.readline():
            if (got := json.loads(line)).get("id") == self.number:
                return got["result"]
        raise Invalid("the MCP server ended")

    def call(self, name: str, **arguments: object) -> tuple[float, dict | list]:
        begun = time.monotonic()
        answer = self.ask("tools/call", name=name, arguments=arguments)
        seconds = time.monotonic() - begun
        inner = json.loads(answer["content"][0]["text"])
        if not inner["ok"]:
            raise Invalid(f"MCP {name} failed")
        return seconds, inner["data"]

    def memory_kib(self) -> int:
        status = Path(f"/proc/{self.process.pid}/status").read_text()
        return int(status.partition("VmRSS:")[2].split()[0])


def mcp(bench: Bench) -> dict:
    found, listed = {}, []
    for side in (OLD, DATABASE, PUBLISHED):
        argv, env, cwd = bench.command(side, "mcp")
        if side == OLD:
            argv = [str(Path(bench.plan["old"]).with_name("python")), "-m", "task_core.mcp_server"]
        server = Server(argv, env, cwd)
        calls = {"task_read": [], "task_list": [], "task_update": []}
        for turn in range(results.ROUNDS + 1):
            for name, arguments in (
                ("task_read", {"ticket_id": bench.ticket}), ("task_list", {}),
                ("task_update", {"ticket_id": bench.ticket, "component": f"Measured{turn % 2}"}),
            ):
                before = bench.git("rev-parse", "main")
                took, data = server.call(name, **arguments)
                bench.settle()
                if name == "task_list":
                    listed.append(ids(data))
                elif data["id"] != bench.ticket:
                    raise Invalid(f"{side} MCP {name}: another ticket")
                if name == "task_update":
                    bench.effect(side, bench.ticket, before, "component", arguments["component"])
                if turn:
                    calls[name].append(took)
        found[side] = {"start": server.start, "memory_kib": server.memory_kib(),
                       "median": {name: statistics.median(took) for name, took in calls.items()}, "samples": calls}
        server.process.stdin.close()
        server.process.wait(30)
        shown = {name: f"{took * 1000:.0f} ms" for name, took in found[side]["median"].items()}
        if listed != [listed[0]] * len(listed):
            raise Invalid("the MCP servers list other tickets")
        print(f"MCP {side:10} start {found[side]['start']:.2f} s, {found[side]['memory_kib'] / 1024:.0f} MiB, {shown}")
    return found


def idle(bench: Bench) -> dict:
    """Three daemons side by side: with the board on, off, and on under strace."""
    ticks = os.sysconf("SC_CLK_TCK")
    trace = bench.scratch / "trace"
    traced = Path(bench.plan["traced"])
    started = {}
    for number, (name, env, before) in enumerate((
        ("on", bench.env, []), ("off", Home(Path(bench.plan["off"]), bench.plan).env, []),
        ("traced", Home(traced, bench.plan).env, ["/usr/bin/strace", "-f", "-qq", "-s", "300", "-o", str(trace),
                                          "-e", "trace=execve,execveat,fork,vfork,clone,clone3"]),
    )):
        folder = bench.scratch / f"tmux-{number}"
        folder.mkdir(mode=0o700)
        started[name] = subprocess.Popen(
            [*before, bench.plan["sessionbay"], "serve", "--addr", f"127.0.0.1:{18100 + number}"], cwd=env["HOME"],
            env=env | {"SESSIONBAY_TMUX_DIR": str(folder)}, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
            stderr=(bench.scratch / f"{name}.log").open("w"),
        )

    def spent(name: str) -> float:
        return results.cpu_ticks(Path(f"/proc/{started[name].pid}/stat").read_text()) / ticks

    def engines() -> int:
        return results.started(trace.read_text(errors="replace").splitlines()).engines

    time.sleep(WARM_UP)
    for name, daemon in started.items():
        if daemon.poll() is not None:
            raise Invalid(f"the daemon {name} ended: {(bench.scratch / f'{name}.log').read_text()[-500:]}")
    begun, before, seen_before = time.monotonic(), {name: spent(name) for name in ("on", "off")}, engines()
    time.sleep(TRACED_SECONDS)
    seen = engines() - seen_before
    # The proof that a start would have been seen: a change that waits for the daemon.
    remote, away = traced / "remote.git", traced / "away.git"
    remote.rename(away)
    said(bench.plan["sessionbay"], "taskctl", "--project", PUBLISHED, *bench.arguments("create"), cwd=traced,
         env=Home(traced, bench.plan).env)
    bench.settle()
    due, end = engines(), time.monotonic() + TICK
    while engines() == due and time.monotonic() < end:
        time.sleep(1)
    due = engines() - due
    time.sleep(max(0.0, IDLE_SECONDS - (time.monotonic() - begun)))
    minutes = (time.monotonic() - begun) / 60
    used = {name: (spent(name) - before[name]) / minutes for name in before}
    memory = {name: int(Path(f"/proc/{started[name].pid}/status").read_text().partition("VmRSS:")[2].split()[0]) for name in before}
    verdict = results.idle_verdict(seen, due, used["on"], used["off"])
    print(f"idle for {minutes:.1f} minutes: {seen} starts of the engine ({due} once a change waited), "
          f"CPU seconds a minute {used}, KiB {memory}: {verdict}")
    return {"minutes": minutes, "engines": seen, "engines_when_due": due, "cpu_a_minute": used, "memory_kib": memory, "verdict": verdict}


PARTS = {f.__name__: f for f in (commands, publishing, backup, cpu, processes, mcp, idle)}


def inside(plan: dict) -> int:
    set_up(plan)
    bench = Bench(plan)
    load = os.getloadavg()
    if plan["part"] != "idle":
        bench.choose()
    try:
        found = PARTS[plan["part"]](bench)
    except Invalid as exc:
        print(f"INVALID, nothing is scored: {exc}")
        return 1
    about = {
        "part": plan["part"], "load": {"before": load, "after": os.getloadavg()}, "python": sys.version.split()[0],
        "sessionbay": said(plan["sessionbay"], "version", cwd=bench.scratch, env=bench.env).strip(), "processors": os.cpu_count(),
    }
    print(f"load {load[0]:.0f} before and {about['load']['after'][0]:.0f} after, on {about['processors']} processors")
    (bench.scratch / "found.json").write_text(json.dumps(about | {"found": found}, indent=1))
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("part", choices=[*PARTS, "inside"])
    for name in ("--board", "--settings", "--old", "--sessionbay", "--out", "--plan"):
        parser.add_argument(name, type=Path)
    parser.add_argument("--commit", default="HEAD")
    parser.add_argument("--scratch", type=Path, help="where the scratch folder is made")
    parser.add_argument("--patience", type=float, default=60, help="minutes to wait for a quiet computer")
    args = parser.parse_args()
    if args.part == "inside":
        return inside(json.loads(args.plan.read_text()))
    if missing := [n for n in ("board", "settings", "old", "sessionbay", "out") if getattr(args, n) is None]:
        parser.error(f"also needed: {', '.join('--' + n for n in missing)}")
    return outside(args)


if __name__ == "__main__":
    raise SystemExit(main())
