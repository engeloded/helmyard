"""Compares a board of files with the same board in a database, on a scratch clone of a real one.

Run by hand, it is no part of the test suite::

    python tests/compare_stores.py --board REPOSITORY --commit COMMIT --settings FILE

It moves the clone into a new database with ``project import``, gives both the same commands, and compares every answer
and exit code, then every ticket, then a series of writes, then the whole boards. Only what
``docs/tasks-design.md`` lists as a difference between the stores may differ. Everything runs in
this one process, which cannot write outside its scratch folder.
"""

from __future__ import annotations

import argparse
import collections
import contextlib
import dataclasses
import datetime
import io
import json
import multiprocessing
import os
import re
import sys
import tempfile
import time
from collections.abc import Callable
from pathlib import Path
from types import SimpleNamespace

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from sessionbay_tasks import cli, git as engine_git, projects  # noqa: E402
from sessionbay_tasks.backend import TaskBackend  # noqa: E402
from sessionbay_tasks.files_backend import FilesBackend  # noqa: E402
from sessionbay_tasks.model import TERMINAL_STATUSES  # noqa: E402
from sessionbay_tasks.settings import Project, parse_project  # noqa: E402
from sessionbay_tasks.sqlite_backend import SqliteBackend  # noqa: E402
from sessionbay_tasks.ticket_file import parse_inline_meta  # noqa: E402
from tests import write_guard  # noqa: E402
from tests.compare_cases import Board, Case  # noqa: E402
from tests.compare_reads import reads  # noqa: E402
from tests.compare_sides import Answer, git  # noqa: E402

#: Commands that only a board of files has. The database has to refuse them.
FILES_ONLY = {"migrate", "reconcile-index"}
#: The words of the checks that need a file: its name, folder and size, and the index.
_ABOUT_FILES = re.compile(r"INDEX\.md|ticket file exceeds|doesn't match directory|doesn't match filename '|^\S+/\S+\.md: ")
_ABOUT_COLUMNS = "doesn't match the stored value"
EVERY_NTH = 40
PROCESSES = 4
SHARED: dict[str, Comparison] = {}


def run(backend: TaskBackend, args: tuple[str, ...]) -> Answer:
    """The command line on this board."""
    cli._choose = lambda _name, _rest: backend.project
    projects.Places.from_environment = classmethod(lambda places: places(Path("/nonexistent")))
    projects.open_backend = lambda _project, _places: backend
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        try:
            code = cli.main(list(args))
        except SystemExit as exc:  # the parser refuses
            code = int(exc.code or 0)
    return Answer(code, out.getvalue(), err.getvalue())


def plain(value):
    """An answer without revisions, which only a database has."""
    if isinstance(value, dict):
        return {key: plain(entry) for key, entry in value.items() if key != "revision"}
    return [plain(entry) for entry in value] if isinstance(value, list) else value


class Comparison:
    def __init__(self, files: FilesBackend, database: TaskBackend) -> None:
        self.files, self.database, self.project = files, database, files.project
        self.failures: list[str] = []
        #: What differed and may, by its name.
        self.expected: collections.Counter[str] = collections.Counter()
        self.compared = 0

    def same(self, what: str, files: object, database: object) -> None:
        self.compared += 1
        if files != database:
            self.failures.append(f"{what}\n--- files\n{_first(files, database)}\n--- database\n{_first(database, files)}")

    # ------------------------------------------------------------------ one command

    def command(self, *args: str, writes: bool = False) -> None:
        one, other = run(self.files, args), run(self.database, args)
        name = next(arg for arg in args if not arg.startswith("-"))
        what = " ".join(args)[:160]
        for arg in args[1:]:  # an error of files repeats the id as it was given
            full = f"ticket '{self.project.ids.canonical(arg)}' not found"
            given = f"ticket '{arg}' not found"
            if given != full and given in one.out + one.err:
                one = Answer(one.code, one.out.replace(given, full), one.err.replace(given, full))
                self.expected["an unknown id is spelled in full"] += 1
        if name in FILES_ONLY:
            self.expected[f"{name} is refused"] += 1
            self.same(what, True, other.code == cli.EXIT_ERROR and "only supported by the files backend" in other.out + other.err)
            return
        if "--json" not in args:
            self._same_text(name, what, one, other)
            return
        left, right = json.loads(one.out), json.loads(other.out)
        if name == "validate":
            for store, answer, code in (("files", left, one.code), ("database", right, other.code)):
                clean = not answer["data"]["errors"]
                wanted = (clean, cli.EXIT_OK if clean else cli.EXIT_ERROR)
                self.same(f"{what}: verdict of {store}", wanted, (answer["data"]["ok"], code))
        if writes and left["ok"] and right["ok"]:
            self._stored(what, args, left["data"], right["data"])
        if left["ok"] and right["ok"]:
            if writes:  # files answers with the values as given, so the tickets themselves are compared
                left["data"], right["data"] = left["data"]["id"], right["data"]["id"]
            elif settle := {
                "board": self._counts, "status": self._counts, "validate": self._validation,
                "release-readiness-report": self._readiness,
            }.get(name):
                left["data"], right["data"] = settle(left["data"], right["data"])
        same_code = one.code == other.code or name == "validate"  # its code says "no errors"
        self.same(what, (plain(left), same_code), (plain(right), True))

    def _same_text(self, name: str, what: str, one: Answer, other: Answer) -> None:
        if name in ("validate", "board", "status", "release-readiness-report"):
            self.same(f"{what} (code)", one.code, other.code)  # as JSON it is compared in full
            return
        if name == "read":
            other = dataclasses.replace(other, out=re.sub(r" Revision: \S+", "", other.out))
            one = dataclasses.replace(one, out=one.out.replace("  \n", "\n"))
            other = dataclasses.replace(other, out=other.out.replace(" \n", "\n"))
        self.same(what, one, other)

    def _stored(self, what: str, args: tuple[str, ...], files: dict, database: dict) -> None:
        """Every ticket of a write, read again at once, as a later write can hide what is wrong.
        The database has to have answered with what it holds."""
        self.same(f"{what}: the answer", _of(self.database, database["id"]), database)
        for ticket_id in sorted({files["id"], *(arg for arg in args if self.project.ids.parse(arg) is not None)}):
            self.same(f"{what}: {ticket_id}", *(
                (plain(_of(board, ticket_id)), board.chunk_members(ticket_id)) for board in (self.files, self.database)
            ))

    # ------------------------------------------------------------------ what may differ

    def _counts(self, files: dict, database: dict) -> tuple[dict, dict]:
        """Files counts the words of the table, which can be older than an alias."""
        parts: collections.Counter[str] = collections.Counter()
        for name, count in files["by_component"].items():
            parts[self.project.components.normalize(name)] += count
        if parts != files["by_component"]:
            self.expected["board: present names of components"] += 1
        efforts = dict(files["by_effort"])
        if missing := efforts.pop("?", 0):
            efforts["M"] = efforts.get("M", 0) + missing
            self.expected["board: effort that is missing"] += 1
        return {**files, "by_component": dict(parts), "by_effort": efforts}, database

    def _errors(self, files: list[str], database: list[str]) -> tuple[list[str], list[str]]:
        about_files = [error for error in files if _ABOUT_FILES.search(error)]
        columns = [error for error in database if _ABOUT_COLUMNS in error]
        self.expected["validate: errors about files"] += len(about_files)
        self.expected["validate: a column differs from its cell"] += len(columns)
        for error in columns:
            ticket_id, _colon, about = error.partition(": ")
            bold = parse_inline_meta(self.project, self.files.read(ticket_id).body).get(about.partition(" field '")[0])
            if bold is None or not about.endswith(f"{_ABOUT_COLUMNS} '{bold}'"):
                self.failures.append(f"a column differs, and no bold field explains it: {error}")
        return (
            [error for error in files if error not in about_files],
            [error for error in database if error not in columns],
        )

    def _validation(self, files: dict, database: dict) -> tuple[dict, dict]:
        files["errors"], database["errors"] = self._errors(files["errors"], database["errors"])
        return {**files, "ok": not files["errors"]}, {**database, "ok": not database["errors"]}

    def _readiness(self, files: dict, database: dict) -> tuple[dict, dict]:
        key = "corpus_integrity_errors"
        files[key], database[key] = self._errors(files[key], database[key])
        self.expected["validate: errors about files"] += len(files["physical_corpus_errors"])
        return {**files, "physical_corpus_errors": []}, database

    # ------------------------------------------------------------------ the parts

    def reads(self) -> None:
        shim = SimpleNamespace(old=SimpleNamespace(
            clone=self.project.root,
            run=lambda args, mode="cli": run(self.files, tuple(args)) if mode == "cli" else Answer(0, "[]", ""),
        ))
        board = Board(self.project, shim)
        for case in reads(board):
            for step in case.steps if isinstance(case, Case) else ():
                self.command(*step.args)

    def tickets(self) -> None:
        """Only reads, so several processes share them, each with every PROCESSES-th ticket."""
        SHARED["comparison"] = self  # a fork has it as it is; it cannot be sent
        with multiprocessing.get_context("fork").Pool(PROCESSES) as pool:
            for failures, expected, compared in pool.map(_share_of_tickets, range(PROCESSES), chunksize=1):
                self.failures += failures
                self.expected.update(expected)
                self.compared += compared

    def share_of_tickets(self, share: int) -> tuple[list[str], collections.Counter[str], int]:
        self.failures, self.expected, self.compared = [], collections.Counter(), 0
        self._tickets(share)
        return [*self.failures, *write_guard.VIOLATIONS], self.expected, self.compared

    def _tickets(self, share: int) -> None:
        tickets = self.files.list(include_archived=True)
        finished = {ticket.id for ticket in tickets if ticket.status in TERMINAL_STATUSES}
        waiting = [t.id for t in tickets if any(d not in finished for d in t.depends_on)]
        others = [t.id for t in tickets if t.id not in waiting][::EVERY_NTH]
        for ticket in tickets[share::PROCESSES]:
            for ask in (lambda b: plain(dataclasses.asdict(b.read(ticket.id))),
                        lambda b: b.chunk_members(ticket.id), lambda b: _or_error(lambda: b.history(ticket.id))):
                self.same(ticket.id, ask(self.files), ask(self.database))
        for ticket_id in (*waiting, *others)[share::PROCESSES]:
            self.command("--json", "is-blocked", ticket_id)
            self.command("--json", "deps", ticket_id)

    def writes(self) -> None:
        before = self.files.board_snapshot()
        ordinary = [  # a bold field overrides the table in files only
            t for t in before["tickets"]
            if t.id not in before["chunk_members"] and not parse_inline_meta(self.project, t.body)
            and not any(d not in {o.id for o in before["tickets"]} for d in t.depends_on)
        ]

        def some(status: str) -> str:
            return next(t.id for t in ordinary if t.status.value == status and not t.depends_on)

        todo, doing, future, done, rejected = map(some, ("Todo", "In Progress", "Future", "Done", "Rejected"))
        needing = next(t for t in ordinary if t.depends_on and t.status.value == "Todo")
        with_detail = next(t.id for t in ordinary if self.files.history(t.id).linked)
        epic = next(iter(before["chunk_members"]))
        required = self.project.labels.required
        labels = f"{required.name}:{required.known[0]}"
        number = self.files.next_number()
        made = [self.project.ids.format(number + n) for n in range(4)]
        new = ("--type", "Task", "--priority", "P2", "--component", "ui", "--effort", "S", "--labels", labels)
        for args in (
            ("create", "--title", "a | b\\c", *new),
            ("create", "--title", " two\nlines ", *new, "--body", "words\r\nmore", "--allowed-models", "b,a,b"),
            ("create", "--title", "doc", *new, "--body", "## Description\n\nhey\n\n## More\n\nx", "--depends-on", todo),
            ("create", "--title", "bad", *new[:-1], "own"),
            ("chunk-create", "--title", "All", "--members", f"{todo},{done},{todo}", "--component", "ui", "--labels", labels),
            ("chunk-create", "--title", "All", "--members", "", "--component", "ui", "--labels", labels),
            ("chunk-attach-members", made[3], "--members", f"{doing},{todo}"),
            ("chunk-attach-members", epic, "--members", todo),
            ("chunk-attach-members", todo, "--members", done),
            ("update", todo, "--body", "all new"), ("update", todo, "--body", ""),
            ("update", todo, "--status", "In Progress"), ("update", todo, "--priority", "P0"),
            ("update", todo, "--component", "test infrastructure"), ("update", todo, "--labels", f"{labels},own"),
            ("update", todo, "--labels", "own"), ("update", todo, "--allowed-models", "x,y"),
            ("update", todo, "--classification", "tech_debt"), ("update", todo, "--status", "Done"),
            ("update", needing.id, "--depends-on", f"{doing},{future}"), ("update", needing.id, "--depends-on", needing.id),
            ("update", needing.id, "--depends-on", ""), ("update", needing.id, "--depends-on", self.project.ids.format(99999)),
            ("update", future, "--status", "Todo"), ("update", done, "--component", "ui"),
            ("update", with_detail, "--component", "ui"), ("update", epic, "--priority", "P0"),
            ("update", done, "--status", "Todo"), ("archive", todo), ("archive", future), ("archive", doing),
            ("reopen", done), ("reopen", rejected), ("reject", future), ("reject", rejected), ("reject", made[1]),
        ):
            self.command("--json", *args, writes=True)
        mapping = self.project.root.parent / "mapping.json"
        ready = {made[0]: [f"{required.name}:{required.known[1]}"], done: [labels]}
        mapping.write_text(json.dumps({"version": 1, "tickets": ready}))
        migrate = ("--json", "release-migrate", "--contract", str(self.project.labels.contract), "--mapping", str(mapping))
        for more in ((), ("--apply",)):
            self.command(*migrate, *more)
        changed = sum(a != b for a, b in zip(self.files.board_snapshot()["tickets"], before["tickets"]))
        self.same("the writes changed the board", True, changed > 10)

    def whole(self) -> None:
        left, right = (b.board_snapshot() for b in (self.files, self.database))
        for one, other in zip(left.pop("tickets"), right.pop("tickets"), strict=True):
            self.same(f"{one.id} at the end", one, dataclasses.replace(other, revision=None))
        self.same("blockers and members at the end", left, right)


def _share_of_tickets(share: int) -> tuple[list[str], collections.Counter[str], int]:
    return SHARED["comparison"].share_of_tickets(share)


def _of(board: TaskBackend, ticket_id: str) -> dict:
    return json.loads(run(board, ("--json", "read", ticket_id)).out)["data"]


def _or_error(ask: Callable[[], object]) -> object:
    try:
        return ask()
    except Exception as exc:
        return f"{type(exc).__name__}: {exc}"


def _first(one: object, other: object) -> str:
    """The text of *one*, from shortly before the first place where the two differ."""
    left, right = str(one), str(other)
    at = next((n for n, (a, b) in enumerate(zip(left, right)) if a != b), min(len(left), len(right)))
    return left[max(0, at - 150):at + 400]


def _clone(board: Path, commit: str, folder: Path, project: Callable[[Path], Project]) -> Project:
    clone = folder / "clone"
    git(folder, "clone", "--quiet", "--shared", "--no-checkout", str(board), str(clone))
    git(clone, "remote", "remove", "origin")
    git(clone, "checkout", "--quiet", "-B", project(clone).files.branch or "main", commit)
    return project(clone)


def _imported(folder: Path, raw: dict, root: Path, today: str) -> SqliteBackend:
    """The database that the command makes, opened as the settings then say."""
    own = folder / "own"
    own.mkdir()
    settings = projects.Places(own / "tasks", (own,), own / "boards")
    settings.settings.mkdir()
    settings.file("compared").write_text(json.dumps({**raw, "root": str(root), "backend": "files"}))
    os.environ |= {
        projects.SETTINGS_ENV: str(settings.settings), projects.OWN_FOLDERS_ENV: str(own),
        projects.BOARDS_ENV: str(settings.boards),
    }
    said = io.StringIO()
    with contextlib.redirect_stdout(said):
        code = cli.main(["--json", "project", "import", "compared", "--apply"])
    if code != cli.EXIT_OK:
        raise SystemExit(f"the import failed: {said.getvalue()}")
    answer = json.loads(said.getvalue())["data"]
    print(f"imported {answer['tickets']} tickets, fingerprint {answer['fingerprint']}", flush=True)
    project = projects.Registry.read(settings).projects["compared"]
    return SqliteBackend(project.sqlite_path, project, today=today)


def _environment() -> None:
    for name in set(os.environ) - set(engine_git.environment()):
        del os.environ[name]
    os.environ.update(GIT_CONFIG_GLOBAL="/dev/null", GIT_CONFIG_NOSYSTEM="1")
    for who in ("AUTHOR", "COMMITTER"):
        os.environ |= {f"GIT_{who}_NAME": "Compare", f"GIT_{who}_EMAIL": "compare@example.com"}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for name in ("--board", "--settings"):
        parser.add_argument(name, type=Path, required=True)
    parser.add_argument("--commit", required=True)
    args = parser.parse_args()
    started, today = time.monotonic(), datetime.date.today().isoformat()
    board, raw = args.board.resolve(), json.loads(args.settings.read_text(encoding="utf-8"))
    commit = git(board, "rev-parse", args.commit).strip()
    _environment()
    with tempfile.TemporaryDirectory(prefix="compare-") as name:
        folder = Path(name).resolve()
        tempfile.tempdir = str(folder)
        write_guard.install([folder])
        project = _clone(board, commit, folder, lambda root: parse_project(
            "compared", json.dumps({**raw, "root": str(root)}), file=str(args.settings)
        ))
        os.chdir(project.root)
        files = FilesBackend(project.tasks_dir, project, today=today)
        both = Comparison(files, _imported(folder, raw, project.root, today))
        for part in (both.whole, both.reads, both.tickets, both.writes, both.whole, both.reads):
            begun = time.monotonic()
            part()
            print(f"{part.__name__}: {time.monotonic() - begun:.0f} s", flush=True)
        os.chdir("/")
    for failure in both.failures[:40]:
        print(f"DIFFERENT {failure}\n")
    for what, count in sorted(both.expected.items()):
        print(f"on purpose, {count} times: {what}")
    if write_guard.VIOLATIONS:
        both.failures.append("something tried to write outside")
        print(*write_guard.VIOLATIONS, sep="\n")
    print(f"{both.compared} comparisons, {len(both.failures)} different, {time.monotonic() - started:.0f} s")
    return 1 if both.failures else 0


if __name__ == "__main__":
    raise SystemExit(main())
