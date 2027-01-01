"""The stores that a board can be in, for the tests that hold for each of them.

Another store joins with one entry in :data:`STORES`, and then has to pass every test that asks
for the fixture ``store`` or ``board``: those in ``test_every_store*.py``, and those of the
release report through ``opened``.
"""

from __future__ import annotations

import dataclasses
import tempfile
from collections.abc import Callable
from pathlib import Path

from sessionbay_tasks import database
from sessionbay_tasks.backend import TaskBackend
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.sqlite_backend import SqliteBackend
from sessionbay_tasks.model import Ticket
from tests.support import demo_project, make_checkout, make_ticket

TODAY = "2026-12-26"


@dataclasses.dataclass(frozen=True)
class Store:
    name: str
    #: Makes an empty board in this folder, for the demo project with these settings changed.
    make: Callable[..., TaskBackend]
    #: The same board for another client.
    again: Callable[[TaskBackend], TaskBackend]
    #: This store with the tickets of a board of files, or that board itself.
    holding: Callable[[FilesBackend, Path], TaskBackend]
    revisions: bool
    commits: bool


def _files(folder: Path, *, today: str = TODAY, **settings) -> FilesBackend:
    """A real board: in a checkout, with a commit for every write."""
    project = demo_project(make_checkout(folder / "checkout"), **settings)
    backend = FilesBackend(project.tasks_dir, project, today=today)
    backend.make_board()
    return backend


def _sqlite(folder: Path, *, today: str = TODAY, **settings) -> SqliteBackend:
    root = folder / "project"
    root.mkdir(parents=True)
    project = demo_project(root, backend="sqlite", sqlite_path=folder / "board.db", **settings)
    database.make(project.sqlite_path, project)
    return SqliteBackend(project.sqlite_path, project, today=today)


def filled_from(files: FilesBackend, path: Path) -> SqliteBackend:
    """A new database at *path* with all that a board of files holds, copied as the import does."""
    project = dataclasses.replace(files.project, backend="sqlite", sqlite_path=path)
    database.make(path, project)
    filled = SqliteBackend(path, project, today=files._today)
    files.whole().copy_to(filled)
    return filled


def new(board: TaskBackend, **fields) -> Ticket:
    """A new ticket with the next number."""
    return board.create_next(make_ticket(**fields))


def put(board: TaskBackend, *tickets: Ticket) -> None:
    """Tickets with the numbers that they have."""
    for ticket in tickets:
        board.create(ticket)


STORES = {
    store.name: store
    for store in (
        Store(
            "files", _files,
            lambda b: FilesBackend(b.project.tasks_dir, b.project, today=TODAY),
            lambda files, _folder: files, revisions=False, commits=True,
        ),
        Store(
            "sqlite", _sqlite,
            lambda b: SqliteBackend(b.project.sqlite_path, b.project, today=TODAY),
            lambda files, folder: filled_from(files, Path(tempfile.mkdtemp(dir=folder)) / "filled.db"), revisions=True, commits=False,
        ),
    )
}
