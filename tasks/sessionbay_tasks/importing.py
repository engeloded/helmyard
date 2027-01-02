"""Moving a board of files into a database, and back.

``project import`` rehearses in a private folder and changes nothing. With ``--apply`` it makes
the database and then lets the settings name it. The files stay as they are. The way back,
``--undo``, is open while nothing was written to the database: the files still hold everything.

Whatever is in doubt is refused and left to the owner, and :mod:`sessionbay_tasks.import_proof`,
which reads the files for itself, has to agree before a database gets its name. Everything
happens under the locks that every write takes, in this order: the settings, the board of files,
the database. See "Moving a board" in the design document.
"""

from __future__ import annotations

import dataclasses
import os
import tempfile
from collections import Counter
from collections.abc import Iterator
from contextlib import contextmanager, nullcontext
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from sessionbay_tasks import change_log, database, projects
from sessionbay_tasks.board_reader import WholeBoard
from sessionbay_tasks.database import Database, Transaction
from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.history import links_in
from sessionbay_tasks.import_proof import Copy, Proof, fingerprint, prove
from sessionbay_tasks.projects import Places, Registry
from sessionbay_tasks.publishing import folder_of, not_meanwhile
from sessionbay_tasks.settings import FILES, SQLITE, Project
from sessionbay_tasks.sqlite_backend import SqliteBackend

RESTART = (
    "A program from before this feature does not notice the move. Once after its upgrade: end every taskctl "
    "that runs, before the move, and start the MCP servers again after it"
)


class _NotProven(Exception):
    def __init__(self, discrepancies: list[str]) -> None:
        super().__init__("; ".join(discrepancies))
        self.discrepancies = discrepancies


@dataclass(frozen=True)
class _Proven:
    proof: Proof
    fingerprint: str


# ---------------------------------------------------------------------- into a database


def import_board(places: Places, name: str, *, path: Path | None = None, apply: bool = False) -> dict[str, Any]:
    """Rehearse the move, or make it. ``ok`` in the answer tells whether it could be made, or was."""
    project = Registry.read(places).choose(name, Path.cwd())
    if project.backend != FILES:
        raise BoardError(f"the tickets of {name} are in a database already: {project.sqlite_path}")
    path = _full(path) if path is not None else project.sqlite_path or places.boards / f"{name}.db"
    files = _files(project, places)
    left = dataclasses.replace(project, backend=SQLITE, sqlite_path=path)
    # A database that the board has left can lie there, and a pass that began before that.
    alone = not_meanwhile(left) if apply and folder_of(left).is_dir() else nullcontext()
    with alone, _alone(project, places, files, for_write=apply) as whole:
        target, text = projects.moved_settings(project, places, SQLITE, path)
        _check_target(target, places)
        there = os.path.lexists(path)
        if not there and path.parent.is_dir():
            database.refuse_leftovers(path)
        commit = files.compared_with_commit()
        problems = [*files.problems_of(whole), *commit.hidden]
        blocks = [str(block) for block in files.write_blocks()]
        proven = None
        if not problems and not (apply and blocks):
            try:
                if apply:
                    proven = _use(path, target, whole, files) if there else _make(path, target, whole, files)
                else:
                    proven = _rehearse(target, whole, files)
            except _NotProven as exc:
                problems = [f"the proof failed: {what}" for what in exc.discrepancies]
        done = apply and proven is not None
        if done:
            projects.replace_settings(places, name, text)
        return {
            "name": name,
            "ok": proven is not None and not blocks,
            "applied": done,
            "board": str(path if done else project.tasks_dir),
            "database": str(path),
            **_contents(whole, files),
            "commit": commit.id,
            "fingerprint": proven.fingerprint if proven else None,
            "differences": dict(sorted(proven.proof.explained.items())) if proven else {},
            "copies": [
                dict(zip(("ticket_id", "field", "counts", "other"), copy)) for copy in files.copies_in(whole)
            ],
            "left_out": files.left_out(whole),
            "problems": problems,
            "blocked_by": blocks,
            "notes": _notes(project, path, there=there, done=done, ready=proven is not None and not blocks, apply=apply),
        }


def _full(path: Path) -> Path:
    if not path.name:
        raise BoardError(f"{path} is a folder: name the file of the database")
    return path.parent.resolve() / path.name  # ".." after a link is another folder than the text says


def _files(project: Project, places: Places) -> FilesBackend:
    files = projects.open_backend(project, places)
    assert isinstance(files, FilesBackend)
    return files


@contextmanager
def _alone(
    project: Project, places: Places, files: FilesBackend, *, for_write: bool
) -> Iterator[WholeBoard]:
    """The whole board under the locks. The project's own command, which may read the board
    itself, runs before them."""
    before = files.whole().labels
    with files.asked_for_test_names(before), projects.registering(places):
        projects.require_same_settings(project, places)
        with files.held(for_write=for_write):
            whole = files.whole()
            if files.needs_test_names(whole.labels) and not files.needs_test_names(before):
                raise BoardError(f"the tickets of {project.name} have changed meanwhile: run it again")
            yield whole


def _check_target(target: Project, places: Places) -> None:
    """All that can be known of the new settings before anything is made."""
    projects.check_places(target, places)
    Registry.read(places).refuse_twins(target)
    projects.refuse_to_dirty(target, places, target.sqlite_path)


def _rehearse(target: Project, whole: WholeBoard, files: FilesBackend) -> _Proven:
    with tempfile.TemporaryDirectory(prefix="sessionbay-import-") as folder:
        return _make(Path(folder) / "rehearsal.db", target, whole, files)


def _make(path: Path, target: Project, whole: WholeBoard, files: FilesBackend) -> _Proven:
    """A new database that holds the board. It has its name only once it is proven."""
    found: list[_Proven] = []

    def complete(unnamed: Path) -> None:
        whole.copy_to(SqliteBackend(unnamed, target))
        with Database(unnamed, target).write() as tx:
            change_log.note_files(tx, files.digests())
        with Database(unnamed, target).read() as tx:
            found.append(_proven(tx, target, whole, files))

    if not database.make(path, target, complete):
        raise BoardError(f"somebody else made {path} meanwhile: run it again")
    return found[0]


def _use(path: Path, target: Project, whole: WholeBoard, files: FilesBackend) -> _Proven:
    """The database that a cut or a way back left there, if a new one would be the same."""
    fresh = _rehearse(target, whole, files)
    try:
        with Database(path, target).taken_again() as tx:
            found = _proven(tx, target, whole, files)
            if found.fingerprint != fresh.fingerprint:
                raise _NotProven(["it holds other values than a new one would, as after a change of the settings"])
            change_log.note_files(tx, files.digests())
            return found
    except (_NotProven, BoardError) as exc:
        raise BoardError(
            f"there is a database at {path} that is not this board as it is now: {exc}. Move it away, or give "
            "another place with --database FILE. Nothing was changed"
        ) from exc


def _proven(tx: Transaction, target: Project, whole: WholeBoard, files: FilesBackend) -> _Proven:
    proof = prove(tx, target, files.project.tasks_dir, next_numbers=_next_numbers(tx, target, files))
    if {Copy(*copy) for copy in files.copies_in(whole)} != set(proof.copies):
        proof.discrepancies.append("the import and the proof name different further values in the tickets' texts")
    if proof.discrepancies:
        raise _NotProven(proof.discrepancies)
    return _Proven(proof, fingerprint(tx))


def _next_numbers(tx: Transaction, target: Project, files: FilesBackend) -> dict[str, int]:
    return {
        "files": files.next_number(),
        "database": SqliteBackend(target.sqlite_path, target).next_number_in(tx),
    }


def _contents(whole: WholeBoard, files: FilesBackend) -> dict[str, Any]:
    named = {entry.ticket.id for entry in whole.tickets if links_in(entry.ticket.body)}
    try:
        next_number = files.next_number()
    except BoardError:  # an id of another width, which is among the problems
        next_number = None
    return {
        "tickets": len(whole.tickets),
        "by_status": dict(Counter(entry.ticket.status.value for entry in whole.tickets)),
        "member_lists": len(whole.members),
        "detail_texts": len(whole.details),
        "details_not_named": sorted(set(whole.details) - named),
        "next_number": next_number,
    }


ENDS = "Publishing ends with it, as only a database is published. What is in the repository stays"


def _notes(project: Project, path: Path, *, there: bool, done: bool, ready: bool, apply: bool) -> list[str]:
    if done:
        return [
            f"The files in {project.tasks_dir} are a copy now, which no command for tickets reads or changes. Keep them while "
            f"you may want to go back: sessionbay taskctl project import {project.name} --undo",
            RESTART,
        ]
    if apply or not ready:
        return ["Nothing was changed"]
    return [
        "This was a rehearsal: nothing was changed. The move is made with --apply",
        *([f"There is a file at {path} already, which was not opened. The move uses it if it is a database with "
           "exactly this board, and else stops"] if there else []),
        RESTART,
    ]


# ---------------------------------------------------------------------- and back


def undo(places: Places, name: str, *, apply: bool = False) -> dict[str, Any]:
    """Tell whether the files can be the board again, or make them so."""
    project = Registry.read(places).choose(name, Path.cwd())
    if project.backend != SQLITE:
        raise BoardError(f"the tickets of {name} are in files already: {project.tasks_dir}")
    projects.check_places(project, places)
    target, text = projects.moved_settings(project, places, FILES, project.sqlite_path)
    with not_meanwhile(project) if apply else nullcontext(), projects.registering(places):
        projects.require_same_settings(project, places)
        projects.check_places(target, places)
        Registry.read(places).refuse_twins(target)
        projects.refuse_to_dirty(target, places, project.sqlite_path)
        files = FilesBackend(target.tasks_dir, target)
        with files.held(for_write=apply):
            whole = files.whole()
            problems = [*files.problems_of_the_files(whole), *files.compared_with_commit().hidden]
            blocks = [str(block) for block in files.write_blocks()]
            if apply and not problems and not blocks:
                problems = _go_back(places, project, files, text)
            else:
                try:
                    with Database(project.sqlite_path, project).read() as tx:
                        problems += _unlike(tx, project, files)
                except BoardError:
                    if not problems:
                        raise
            ready = not problems and not blocks
            done = apply and ready
            return {
                "name": name,
                "ok": ready,
                "applied": done,
                "board": str(target.tasks_dir if done else project.sqlite_path),
                "database": str(project.sqlite_path),
                "tickets": len(whole.tickets),
                "problems": problems,
                "blocked_by": blocks,
                "notes": [
                    f"The database at {project.sqlite_path} stays there, and no command uses it any more",
                    *([ENDS] if project.publish is not None else []), RESTART,
                ] if done else ["Nothing was changed"] + ["Going back is made with --apply"] * (ready and not apply)
                + [ENDS] * (ready and not apply and project.publish is not None),
            }


def _unlike(tx: Transaction, project: Project, files: FilesBackend) -> list[str]:
    return prove(tx, project, files.project.tasks_dir, next_numbers=_next_numbers(tx, project, files)).discrepancies


def _go_back(places: Places, project: Project, files: FilesBackend, text: str) -> list[str]:
    """What keeps the files from being the board again. Without any, the settings name them
    when this returns."""
    switched = False
    try:
        with Database(project.sqlite_path, project).write() as tx:
            if problems := _unlike(tx, project, files):
                return problems
            database.mark_moved_back(tx, project)
            projects.replace_settings(places, project.name, text)
            switched = True
    except BoardError as exc:
        if not switched:
            raise
        # The files hold all of it, and the next import looks at the database anew.
        raise BoardError(
            f"the tickets of {project.name} are in files again, but {project.sqlite_path} could not be marked as "
            f"left: {exc}. Move it away"
        ) from exc
    return []
