"""A restructuring of a board of files: what has to be there before it, and what it writes."""

from __future__ import annotations

import dataclasses
import json
from collections.abc import Mapping
from pathlib import Path
from typing import TYPE_CHECKING

from helmyard_tasks import chunk_sidecar, git, index_file
from helmyard_tasks.board_reader import MEMBERS_KEYS
from helmyard_tasks.export import Stored
from helmyard_tasks.history import DIR_NAME as HISTORY_DIR
from helmyard_tasks.migration import Plan
from helmyard_tasks.restructure_result import Board, Result
from helmyard_tasks.ticket_file import file_name

if TYPE_CHECKING:
    from helmyard_tasks.files_backend import FilesBackend


@dataclasses.dataclass(frozen=True)
class FilesBoard(Board):
    #: Where each ticket is, by id.
    paths: Mapping[str, Path] = dataclasses.field(default_factory=dict)
    #: None without an index.
    index: str | None = None
    #: The files with the lists of members, as they are, by the id of their Epic.
    lists: Mapping[str, str] = dataclasses.field(default_factory=dict)


def read_board(files: FilesBackend, folder: Path) -> FilesBoard:
    """One state of everything. The lock is held. A dependent that nobody sees would be
    overlooked, so a board of which a part is missing or in doubt is refused."""
    whole = files.whole()
    twice: dict[str, list[str]] = {}
    for entry in whole.tickets:
        twice.setdefault(entry.ticket.id, []).append(entry.path.relative_to(folder).as_posix())
    problems = [
        *(problem for problem in whole.problems if not problem.startswith(f"{HISTORY_DIR}/")),
        *(f"{ticket_id} is the id of several files: {', '.join(names)}" for ticket_id, names in twice.items() if len(names) > 1),
        *files.unread_files(whole.tickets), *files.tickets_out_of_sight(),
        *(files.compared_with_commit().hidden if files.in_checkout else ()),
    ]
    index = folder / index_file.FILE_NAME
    return FilesBoard(
        place=(str(folder.resolve()), git.branch(files.project.root) or ""),
        stored={
            entry.ticket.id: Stored(
                entry.ticket, 0, tuple(whole.members.get(entry.ticket.id, ())), whole.details.get(entry.ticket.id)
            ) for entry in whole.tickets
        },
        next_number=files.next_number(), today=files.today, problems=tuple(dict.fromkeys(problems)),
        paths={entry.ticket.id: entry.path for entry in whole.tickets},
        index=index.read_text(encoding="utf-8") if index.exists() else None,
        lists={
            epic: chunk_sidecar.path_for(folder, epic).read_text(encoding="utf-8") for epic in whole.members
        },
    )


def cannot_hold(files: FilesBackend, result: Result) -> list[str]:
    """What is wrong with the files that would be written, but not with any ticket for itself."""
    board = result.board
    found = []
    for epic, listed in result.members.items():
        further = sorted(set(json.loads(board.lists[epic])) - MEMBERS_KEYS) if epic in board.lists else []
        if further and not listed:
            found.append(
                f"{epic} would have no members any more, and its list has further keys, which would be lost: "
                + ", ".join(further)
            )
    if board.index is not None:
        before = {key: path.parent.name for key, path in board.paths.items()}
        after = before | {key: ticket.status.to_dir() for key, ticket in result.tickets.items()}
        known = files.index_errors(board.index, before)
        found += [
            error for error in files.index_errors(_index(files, result), after) if error not in known
        ]
    return found


def files_of(files: FilesBackend, folder: Path, result: Result) -> Plan:
    """All files that change, and those that go."""
    board, plan = result.board, Plan({})
    for ticket_id, ticket in result.tickets.items():
        path = folder / ticket.status.to_dir() / file_name(ticket)
        plan.writes[path] = ticket.body
        if board.paths.get(ticket_id, path) != path:
            plan.deletes.add(board.paths[ticket_id])
    for epic, listed in result.members.items():
        path = chunk_sidecar.path_for(folder, epic)
        if not listed:
            plan.deletes.add(path)
        elif epic in board.lists:
            plan.writes[path] = chunk_sidecar.with_members(board.lists[epic], listed)
        else:
            plan.writes[path] = chunk_sidecar.render(epic, listed, board.today)
    if board.index is not None and (index := _index(files, result)) != board.index:
        plan.writes[folder / index_file.FILE_NAME] = index
    return plan


def _index(files: FilesBackend, result: Result) -> str:
    text = result.board.index
    for ticket in result.tickets.values():
        text = index_file.with_row(files.project.ids, text, ticket)
    return text
