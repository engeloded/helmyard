"""The way back to files for a board that has taken writes since it is in a database.

The tickets are written as files, first in a private folder, where the readers of files have
to find exactly what the database holds. Then they replace the files of the board in one
commit, the database is marked as left, and the settings name the files.
"""

from __future__ import annotations

import dataclasses
import tempfile
from collections.abc import Sequence
from datetime import date
from pathlib import Path
from typing import Any

from sessionbay_tasks import chunk_sidecar, database, history, index_file, projects, publication_state
from sessionbay_tasks.database import Database, Transaction
from sessionbay_tasks.errors import BoardError, TaskCoreError
from sessionbay_tasks.export import Stored
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.import_proof import prove
from sessionbay_tasks.importing import ENDS, RESTART
from sessionbay_tasks.migration import Plan
from sessionbay_tasks.projects import Places, Registry
from sessionbay_tasks.settings import FILES, SQLITE, Project
from sessionbay_tasks.sqlite_backend import SqliteBackend
from sessionbay_tasks.ticket_file import file_name, parse_ticket


def write_back(places: Places, name: str, *, apply: bool = False) -> dict[str, Any]:
    project = Registry.read(places).choose(name, Path.cwd())
    if project.backend != SQLITE:
        raise BoardError(f"the tickets of {name} are in files already: {project.tasks_dir}")
    projects.check_places(project, places)
    target, text = projects.moved_settings(project, places, FILES, project.sqlite_path)
    with projects.registering(places):
        projects.require_same_settings(project, places)
        projects.check_places(target, places)
        Registry.read(places).refuse_twins(target)
        projects.refuse_to_dirty(target, places, project.sqlite_path)
        files, board = FilesBackend(target.tasks_dir, target), Database(project.sqlite_path, project)
        with files.held(for_write=apply):
            blocks = [str(block) for block in files.write_blocks()]
            hidden = [*files.tickets_out_of_sight(), *files.compared_with_commit().hidden] if target.tasks_dir.is_dir() else []
            committed = False
            try:
                with board.write() if apply else board.read() as tx:
                    if project.publish is not None and publication_state.pending(tx):
                        blocks.append(
                            "changes wait to be published. Send them first with: sessionbay taskctl publish. "
                            f"Or stop publishing: sessionbay taskctl project publish {name} --off --apply"
                        )
                    stored = _as_read(tx, project)
                    plan = _plan(files, target, stored)
                    problems = [*hidden, *_unknown(files, target, stored), *_unlike(tx, project, target, plan, stored)]
                    ready = not problems and not blocks
                    if apply and ready:
                        files.write_board(plan)
                        committed = True
                        database.mark_moved_back(tx, project)
                        projects.replace_settings(places, name, text)
            except (TaskCoreError, OSError) as exc:
                if not committed:
                    raise
                raise BoardError(
                    f"the files are written and committed, but the change to them was not completed: {exc}. "
                    f"Look at the project with: sessionbay taskctl project check {name}, and run this again if its "
                    "board is still the database"
                ) from exc
    done = apply and ready
    return {
        "name": name,
        "ok": ready,
        "applied": done,
        "board": str(target.tasks_dir if done else project.sqlite_path),
        "database": str(project.sqlite_path),
        "tickets": len(stored),
        "written": len(plan.writes),
        "removed": len(plan.deletes),
        "removed_files": sorted(path.relative_to(target.tasks_dir).as_posix() for path in plan.deletes),
        "problems": problems,
        "blocked_by": blocks,
        "notes": [
            f"The database at {project.sqlite_path} stays there, and no command uses it any more",
            *([ENDS] if project.publish is not None else []), RESTART,
        ] if done else [
            "Nothing was changed",
            *(["The files are written and committed with --apply"] if ready and not apply else []),
            *([ENDS] if ready and project.publish is not None else []),
        ],
    }


def _as_read(tx: Transaction, project: Project) -> list[Stored]:
    """With the components as every reader shows them."""
    return [
        dataclasses.replace(one, ticket=dataclasses.replace(
            one.ticket, component=project.components.normalize(one.ticket.component)
        )) for one in SqliteBackend(project.sqlite_path, project).stored(tx)
    ]


def _plan(files: FilesBackend, target: Project, stored: Sequence[Stored]) -> Plan:
    """Only what differs is written. A file keeps its name while its folder and priority fit."""
    folder, ids = target.tasks_dir, target.ids
    here = _engine_files(files, target)
    names = {
        (path.parent.name, ids.format(int(match[1])), match[2]): path for path in here if (match := ids.file_name.match(path.name))
    }
    wanted: dict[Path, str] = {}
    links: dict[str, str] = {}
    for one in stored:
        ticket = one.ticket
        place = ticket.status.to_dir()
        path = names.get((place, ticket.id, ticket.priority.value[1:]), folder / place / file_name(ticket))
        wanted[path] = ticket.body
        links[ticket.id] = path.relative_to(folder).as_posix()
        if one.members:
            path = chunk_sidecar.path_for(folder, ticket.id)
            wanted[path] = _members(files, folder, one)
        if one.detail is not None:
            wanted[history.history_path(ids, folder, ticket.id)] = one.detail
    wanted[folder / index_file.FILE_NAME] = index_file.render(
        target.files.index_title, [one.ticket for one in stored], link=lambda ticket: links[ticket.id]
    )
    return Plan(
        {path: text for path, text in wanted.items() if path not in here or _text(path) != text},
        here - set(wanted),
    )


def _engine_files(files: FilesBackend, target: Project) -> set[Path]:
    """The files of the board that have a name that the engine gives. Others, like a README among the detail
    texts, are left alone."""
    ids = target.ids

    def named(path: Path) -> bool:
        if path.parent.name == chunk_sidecar.DIR_NAME:
            return path.suffix == ".json" and ids.parse(path.stem) is not None
        if path.parent.name == history.DIR_NAME:
            return path.suffix == ".md" and path.stem.isdigit() and ids.pad(int(path.stem)) == path.stem
        return True

    return {path for path in files.board_files() if named(path)}


def _unknown(files: FilesBackend, target: Project, stored: Sequence[Stored]) -> list[str]:
    """The files that hold what the database never had, and that the way back would remove or overwrite. A
    ticket that was written after the move, as on another branch, can have the number of one of the database:
    the day of its making tells them apart, which no command changes."""
    folder, ids = target.tasks_dir, target.ids
    tickets = {one.ticket.id: one for one in stored}
    details = {ids.pad(one.ticket.number) for one in stored if one.detail is not None}

    def known(path: Path) -> bool:
        if path == folder / index_file.FILE_NAME:
            return True
        if path.parent.name == chunk_sidecar.DIR_NAME:
            return path.stem in tickets
        if path.parent.name == history.DIR_NAME:
            return path.stem in details
        try:
            found = parse_ticket(target, path, path.parent.name)
        except UnicodeError:
            return False
        return found is not None and found.id in tickets and found.created == tickets[found.id].ticket.created

    return [
        f"{path.relative_to(folder).as_posix()}: holds what the database never had, and would be lost. Keep what "
        "you need of it (a ticket is made anew with: sessionbay taskctl create), then remove the file and commit that"
        for path in sorted(_engine_files(files, target)) if not known(path)
    ]


def _text(path: Path) -> str | None:
    """As a reader sees it, for whom every line end is the same. None if it is no text."""
    try:
        return path.read_text(encoding="utf-8")
    except UnicodeError:
        return None


def _members(files: FilesBackend, folder: Path, one: Stored) -> str:
    """The file that is there also has a date, which no database keeps."""
    try:
        if chunk_sidecar.read(folder, one.ticket.id) == list(one.members):
            return chunk_sidecar.path_for(folder, one.ticket.id).read_text(encoding="utf-8")
    except TaskCoreError:
        pass
    return chunk_sidecar.render(one.ticket.id, one.members, date.today().isoformat())


def _unlike(tx: Transaction, project: Project, target: Project, plan: Plan, stored: Sequence[Stored]) -> list[str]:
    """What the readers of files would find otherwise than it is in the database."""
    folder = target.tasks_dir
    with tempfile.TemporaryDirectory(prefix="sessionbay-return-") as scratch:
        copy = Path(scratch) / "tasks"
        kept = {path: path.read_bytes() for path in _engine_files(FilesBackend(folder, target), target) - plan.deletes}
        for path, data in (kept | {path: text.encode("utf-8") for path, text in plan.writes.items()}).items():
            there = copy / path.relative_to(folder)
            there.parent.mkdir(parents=True, exist_ok=True)
            there.write_bytes(data)
        files = FilesBackend(copy, target)
        whole = files.whole()
        proof = prove(tx, project, copy, first_revisions=False, next_numbers={
            "files": files.next_number(),
            "database": SqliteBackend(project.sqlite_path, project).next_number_in(tx),
        })
    problems = [*whole.problems, *proof.discrepancies]
    read = {entry.ticket.id: entry.ticket for entry in whole.tickets}
    problems += [
        f"{one.ticket.id}: a reader of files would find other fields than the database has"
        for one in stored if read.get(one.ticket.id) != one.ticket
    ]
    return list(dict.fromkeys(problems))
