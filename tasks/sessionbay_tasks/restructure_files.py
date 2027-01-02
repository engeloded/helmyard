"""A restructuring of a board of files: what has to be there before it, and what it writes."""

from __future__ import annotations

import dataclasses
import json
from collections.abc import Mapping
from pathlib import Path
from typing import TYPE_CHECKING

from sessionbay_tasks import chunk_sidecar, git, index_file
from sessionbay_tasks.board_reader import MEMBERS_KEYS
from sessionbay_tasks.export import Stored
from sessionbay_tasks.history import DIR_NAME as HISTORY_DIR
from sessionbay_tasks.migration import Plan
from sessionbay_tasks.restructure_result import Board, Result
from sessionbay_tasks.ticket_file import STATUS_DIRS, file_name, read_own_file

if TYPE_CHECKING:
    from sessionbay_tasks.files_backend import FilesBackend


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
        *(files.compared_with_commit().hidden if files.in_checkout else ()), *_hidden_by_another_name(files, folder),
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
        index=read_own_file(index) if index.exists() else None,
        lists={
            epic: read_own_file(chunk_sidecar.path_for(folder, epic)) for epic in whole.members
        },
    )


def _hidden_by_another_name(files: FilesBackend, folder: Path) -> list[str]:
    """Markdown files in the status folders that only the commit has, and that no reader takes
    for a ticket by their name or place. On the disk ``unread_files`` finds them."""
    if not files.in_checkout:
        return []
    return [
        f"{name}: is in the commit and not in the folder, and may hold a ticket. Get it back with: git sparse-checkout disable"
        for name in git.committed(files.project.root, folder)
        if name.endswith(".md") and name.partition("/")[0] in STATUS_DIRS and not (folder / name).exists()
        and not (name.count("/") == 1 and files.project.ids.file_name_any_width.match(Path(name).name))
    ]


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
        try:
            index = _index(files, result)
        except index_file.UnclearRow as exc:
            return [*found, str(exc)]
        found += [error for error in files.index_errors(index, after) if error not in known]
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
    for ticket_id, ticket in result.tickets.items():
        before = result.board.stored.get(ticket_id)
        path = result.board.paths.get(ticket_id)
        text = index_file.with_row(
            files.project.ids, text, ticket, before.ticket if before is not None else None,
            file=f"{path.parent.name}/{path.name}" if path is not None else None,
        )
    return text
