"""Compares this engine with the one it was taken from, on scratch clones of a real board.

Run by hand, it is no part of the test suite::

    python tests/compare_engines.py --old ENGINE --board REPOSITORY --commit COMMIT --settings FILE

``--old`` is the folder that holds the other engine's package, ``--settings`` the project's
settings, whose root is replaced by a clone's. Both engines get the same commands. Answers,
errors, exit codes, files, staged state and commits have to be the same, except where a case
says what differs. Every command has the outcome it must have, so that two engines that fail
in the same way do not pass.
"""

from __future__ import annotations

import argparse
import datetime
import json
import queue
import sys
import tempfile
import threading
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from sessionbay_tasks.settings import parse_project  # noqa: E402
from tests import compare_cases  # noqa: E402
from tests.compare_runner import MISDIRECTED, load_guard  # noqa: E402
from tests.compare_sides import Difference, Pair, Side, git  # noqa: E402

ENGINE = Path(__file__).resolve().parent.parent


def check_guard(pair: Pair, board: str) -> None:
    """A process that is sent to another clone must refuse before it opens a board, and one
    ticket made by each engine must change only that engine's clone."""
    decoy = pair.old.clone.parent.parent / "decoy"
    git(pair.old.clone.parent, "clone", "--quiet", "--shared", str(pair.old.clone), str(decoy))
    git(decoy, "checkout", "--quiet", "-B", pair.old.branch)
    wrong_settings = pair.new.home / "wrong"
    wrong_settings.mkdir()
    right = json.loads((pair.new.home / "config/tasks/compared.json").read_text())
    (wrong_settings / "compared.json").write_text(json.dumps({**right, "root": str(decoy)}))
    before = sorted(p.name for p in (decoy / ".git").iterdir()), git(decoy, "status", "--porcelain")
    for side, env in (
        (pair.old, {"TASK_CORE_DEVELOP_CHECKOUT": str(decoy), "TASK_CORE_TASKS_DIR": str(decoy / board)}),
        (pair.old, {"TASK_CORE_TASKS_DIR": str(decoy / board)}),
        (pair.new, {"SESSIONBAY_TASKS_SETTINGS": str(wrong_settings)}),
    ):
        try:
            code = side.run(["next-number"], env=env).code
        except Difference:
            code = MISDIRECTED  # it named the decoy's path in its refusal
        if code != MISDIRECTED:
            raise Difference(f"a wrong root was not refused: {env}")
    if (sorted(p.name for p in (decoy / ".git").iterdir()), git(decoy, "status", "--porcelain")) != before:
        raise Difference("a refused process touched the decoy")


class Run:
    def __init__(self, pairs: list[Pair], cases: list) -> None:
        self._pairs, self._cases = pairs, queue.SimpleQueue()
        for case in cases:
            self._cases.put(case)
        self.failures: list[str] = []
        self.commands = self.finished = 0

    def all(self) -> None:
        workers = [threading.Thread(target=self._work, args=(pair,)) for pair in self._pairs]
        for worker in workers:
            worker.start()
        for worker in workers:
            worker.join()

    def _work(self, pair: Pair) -> None:
        while True:
            try:
                case = self._cases.get_nowait()
            except queue.Empty:
                return
            try:
                done = case.run(pair)
                self.commands += done
            except Exception as exc:  # every case is reported, not only the first
                self.failures.append(f"{case.name}: {type(exc).__name__}: {exc}")
            self.finished += 1
            try:
                if case.writes:
                    pair.reset()
            except Exception as exc:  # these clones are of no use any more
                self.failures.append(f"cannot reset after {case.name}: {exc}")
                return


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for name in ("--old", "--board", "--settings"):
        parser.add_argument(name, type=Path, required=True)
    parser.add_argument("--commit", required=True)
    parser.add_argument("--only", default="", help="only the cases whose name holds this")
    parser.add_argument("--clones", type=int, default=4, help="pairs of clones that work side by side")
    args = parser.parse_args()
    started, today = time.monotonic(), datetime.date.today()
    board = args.board.resolve()
    before = git(board, "rev-parse", "HEAD"), git(board, "status", "--porcelain")
    raw = json.loads(args.settings.read_text(encoding="utf-8"))
    with tempfile.TemporaryDirectory(prefix="compare-") as scratch_name:
        scratch = Path(scratch_name).resolve()
        load_guard().install([scratch])
        project = parse_project("compared", json.dumps({**raw, "root": "/nonexistent"}), file=str(args.settings))
        pairs = [
            Pair(*(
                Side(scratch / f"pair{i}" / name, old=name == "old", python=sys.executable, settings=raw,
                     engine=(args.old if name == "old" else ENGINE).resolve())
                for name in ("old", "new")
            ))
            for i in range(args.clones)
        ]
        commit = git(board, "rev-parse", args.commit).strip()
        branch = project.files.branch or "main"
        for pair in pairs:
            pair.both(lambda side: side.make_clone(board, commit, branch))
        check_guard(pairs[0], project.files.folder)
        cases = [case for case in compare_cases.build(project, pairs[0]) if args.only in case.name]
        run = Run(pairs, cases)
        run.all()
        if run.finished != len(cases):
            run.failures.append(f"only {run.finished} of {len(cases)} cases ran")
    if (git(board, "rev-parse", "HEAD"), git(board, "status", "--porcelain")) != before:
        run.failures.append("the board itself changed meanwhile, by somebody else or by this")
    if datetime.date.today() != today:
        run.failures.append("midnight passed, so the dates in the files can differ: run it again")
    for failure in run.failures:
        print(f"DIFFERENT {failure}\n")
    print(f"{len(cases)} cases, {run.commands} commands on each engine, {len(run.failures)} different, "
          f"{time.monotonic() - started:.0f} s")
    return 1 if run.failures or not cases else 0


if __name__ == "__main__":
    raise SystemExit(main())
