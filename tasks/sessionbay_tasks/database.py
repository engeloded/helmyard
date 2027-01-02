"""The file of a board in SQLite: making it, opening it, and one transaction on it.

A connection lives as long as its transaction. So a server that runs for days never holds an
old file, an old version or the log of a database that is gone, and each use finds out anew
whether the file is the board that the settings mean.
"""

from __future__ import annotations

import os
import re
import secrets
import sqlite3
import stat
import tempfile
import threading
from collections.abc import Callable, Iterator
from contextlib import closing, contextmanager
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any
from urllib.parse import quote

from sessionbay_tasks import schema
from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.settings import Project

#: How long a transaction waits for another one's.
BUSY_SECONDS = 30.0
#: What SQLite puts beside a database.
SIDE_SUFFIXES = ("-wal", "-shm", "-journal")

_REVISION_ID_LENGTH = 6


class Busy(BoardError):
    """Another program holds the board. That says nothing about the board itself."""


@dataclass(frozen=True)
class Transaction:
    connection: sqlite3.Connection
    #: The id of the board.
    board: str
    #: The tickets that were changed in here, in that order.
    changed: list[str] = field(default_factory=list)
    #: Each of them as it was before, by id, None for a new one.
    before: dict[str, Any] = field(default_factory=dict)

    def execute(self, sql: str, values: Any = ()) -> sqlite3.Cursor:
        return self.connection.execute(sql, values)

    def revision(self, number: int) -> str:
        """How a revision is shown. With the board's id in it, one of another board, or of one
        that was made anew under the same name, never fits."""
        return f"{self.board[:_REVISION_ID_LENGTH]}-{number}"


class Database:
    """The database of *project*. ``None`` as the *path* is one in memory, for tests."""

    def __init__(self, path: Path | None, project: Project) -> None:
        self.path, self._project = path, project
        self._memory: sqlite3.Connection | None = None
        self._memory_lock = threading.Lock()
        if path is None:
            self._memory = _configure(sqlite3.connect(":memory:", check_same_thread=False))
            _fill(self._memory, project)

    def read(self):
        """One state of the board, however many statements are asked."""
        return self._transaction("BEGIN")

    def write(self):
        """The only writer, from the start: what is read in here stays true until the end. An
        exception undoes everything."""
        return self._transaction("BEGIN IMMEDIATE")

    @contextmanager
    def write_to(self, board: str) -> Iterator[Transaction]:
        """Like :meth:`write`, of the board with this id, under whatever name or root."""
        with self._transaction("BEGIN IMMEDIATE", adopting=True) as tx:
            if tx.board != board:
                raise BoardError(f"there is another board at {self.path} now")
            yield tx

    def adoptable(self):
        """Like :meth:`read`, of a board that may have another name or root."""
        return self._transaction("BEGIN", adopting=True)

    def adopt(self) -> None:
        """Make the board this project's, which has another name or root."""
        with self._transaction("BEGIN IMMEDIATE", adopting=True) as tx:
            tx.execute(
                "UPDATE board SET project = ?, root = ?", (self._project.name, _root(self._project))
            )

    @contextmanager
    def taken_again(self) -> Iterator[Transaction]:
        """Like :meth:`write`, of a board that :func:`mark_moved_back` may have marked for this
        project. It is this project's again when all goes well in here."""
        with self._transaction("BEGIN IMMEDIATE", adopting=True) as tx:
            found = tuple(tx.execute("SELECT project, root FROM board").fetchone())
            name, root = self._project.name, _root(self._project)
            if found not in ((name, root), (_moved_back(name), root)):
                raise BoardError(f"the board at {self.path} belongs to project {found[0]} in {found[1]}")
            tx.execute("UPDATE board SET project = ?", (name,))
            _forget_acceptance(tx)  # also of one whose mark was cut off
            yield tx

    def read_left(self):
        """Like :meth:`read`, also of a board that this project has left."""
        return self._left("BEGIN")

    def write_left(self):
        """Like :meth:`write`, also of a board that this project has left."""
        return self._left("BEGIN IMMEDIATE")

    @contextmanager
    def _left(self, begin: str) -> Iterator[Transaction]:
        with self._transaction(begin, adopting=True) as tx:
            found = tuple(tx.execute("SELECT project, root FROM board").fetchone())
            name = self._project.name
            if found[0] not in (name, _moved_back(name), _replaced(name)) or found[1] != _root(self._project):
                raise BoardError(f"the board at {self.path} belongs to project {found[0]} in {found[1]}")
            yield tx

    def copy_to(self, path: Path) -> str:
        """Write the board as it was last committed into the empty file at *path*, which is
        complete without side files, and check it. The board's id. SQLite's backup never ends on
        a connection that holds a write, so this is always one of its own."""
        with self.read() as tx:
            try:
                with closing(sqlite3.connect(path)) as copy:
                    tx.connection.backup(copy)
                    copy.execute("PRAGMA journal_mode = DELETE")
                    broken = broken_parts(Transaction(copy, tx.board))
            except sqlite3.Error as exc:
                raise BoardError(f"the copy cannot be written or read: {exc}") from exc
            if broken:
                raise BoardError(f"the board at {self.path} is damaged: {'; '.join(broken[:3])}")
            return tx.board

    @contextmanager
    def _transaction(self, begin: str, *, adopting: bool = False) -> Iterator[Transaction]:
        if self._memory is not None:
            with self._memory_lock, _undone_on_error(self._memory, begin):
                yield Transaction(self._memory, self._check(self._memory, adopting))
            return
        self._check_files()
        with _readable_errors(self.path):
            uri = f"file:{quote(str(self.path))}?mode=rw"  # never makes a file
            with closing(_configure(sqlite3.connect(uri, uri=True, timeout=BUSY_SECONDS))) as connection:
                self._upgrade(connection, adopting)
                with _undone_on_error(connection, begin):
                    yield Transaction(connection, self._check(connection, adopting))

    # ------------------------------------------------------------------ checks

    def _check_files(self) -> None:
        """Refuse a file that is not there, or that others could read or change."""
        if not os.path.lexists(self.path):
            raise BoardError(
                f"there is no board at {self.path}. If this project never had one, make it: "
                f"sessionbay taskctl project init {self._project.name}"
            )
        refuse_foreign(self.path)
        _refuse_second_name(self.path)
        for suffix in SIDE_SUFFIXES:
            refuse_foreign(Path(f"{self.path}{suffix}"))

    def _version(self, connection: sqlite3.Connection) -> int:
        (mark,), (found,) = (
            connection.execute(f"PRAGMA {name}").fetchone() for name in ("application_id", "user_version")
        )
        if mark != schema.APPLICATION_ID or found < 1:
            raise _something_else(self.path)
        if found > schema.version():
            raise BoardError(
                f"{self.path} was made by a newer SessionBay (version {found}, this one knows "
                f"{schema.version()}): start the newer program, and an MCP server again"
            )
        return found

    def _upgrade(self, connection: sqlite3.Connection, adopting: bool) -> None:
        if self._version(connection) == schema.version():
            return
        with _undone_on_error(connection, "BEGIN IMMEDIATE"):
            self._check(connection, adopting, upgrading=True)
            found = self._version(connection)  # again, as another process may have been faster
            if found < schema.EMPTY_BEFORE:
                self._refuse_tickets(connection, found)
            for statements in schema.STEPS[found - 1:]:
                for statement in statements:
                    connection.execute(statement)
            connection.execute(f"PRAGMA user_version = {schema.version()}")

    def _refuse_tickets(self, connection: sqlite3.Connection, version: int) -> None:
        (count,) = connection.execute("SELECT COUNT(*) FROM tickets").fetchone()
        if count:
            raise BoardError(
                f"{self.path} has {count} ticket(s) in the form of version {version}, which cannot be "
                "converted without a guess about their texts. Nothing was changed: the SessionBay that "
                "made it still reads them"
            )

    def _check(
        self, connection: sqlite3.Connection, adopting: bool = False, upgrading: bool = False
    ) -> str:
        """Refuse a board that is not this project's, or not of this version. Its id."""
        found = self._version(connection)
        if found != schema.version() and not upgrading:
            raise BoardError(f"{self.path} is being changed by another SessionBay: try again")
        board = connection.execute("SELECT id, project, root, prefix, width FROM board").fetchone()
        if board is None:
            raise _something_else(self.path)
        ids = self._project.ids
        if (board["prefix"], board["width"]) != (ids.prefix, ids.width):
            raise BoardError(
                f"the board at {self.path} has ids with the prefix {board['prefix']} and the width "
                f"{board['width']}, and the settings of {self._project.name} say {ids.prefix} and "
                f"{ids.width}. They cannot change once there is a board"
            )
        if not adopting and board["project"] == _moved_back(self._project.name):
            raise BoardError(
                f"the board at {self.path} was moved back to files, which may have changed since. If the "
                "settings say so by now, run it again. If this database is to count: sessionbay taskctl "
                f"project init {self._project.name} --adopt"
            )
        if not adopting and board["project"] == _replaced(self._project.name):
            raise BoardError(
                f"the board at {self.path} was replaced by a restored one. If the settings do not name that one, "
                "the restore was cut off: run it again. If this database is to count: sessionbay taskctl "
                f"project init {self._project.name} --adopt"
            )
        if not adopting and (board["project"], board["root"]) != (self._project.name, _root(self._project)):
            raise BoardError(
                f"the board at {self.path} belongs to project {board['project']} in {board['root']}, "
                f"not to {self._project.name} in {_root(self._project)}. If that is this project under "
                f"another name or in another place: sessionbay taskctl project init {self._project.name} --adopt"
            )
        return board["id"]


def _moved_back(name: str) -> str:
    """Whose a board is that its project left for files: no project can have such a name."""
    return f"{name}, moved back to files"


def mark_moved_back(tx: Transaction, project: Project) -> None:
    """From now on the board is refused, also by a program that does not know this mark. If it
    ever counts again, nothing of it is published without a new word of the owner."""
    tx.execute("UPDATE board SET project = ?", (_moved_back(project.name),))
    _forget_acceptance(tx)


def _forget_acceptance(tx: Transaction) -> None:
    """Where the owner let it be published, and that this is private. What was sent stays known."""
    tx.execute("UPDATE publication SET target = '', vouched = ''")


def _replaced(name: str) -> str:
    """Whose a board is after another one was restored in its place."""
    return f"{name}, replaced by a restored board"


def mark_replaced(tx: Transaction, project: Project) -> None:
    """Like :func:`mark_moved_back`."""
    tx.execute("UPDATE board SET project = ?", (_replaced(project.name),))


def identity(path: Path) -> tuple[str, str, int]:
    """The project, prefix and width that the board in a file has, whoever's it is."""
    with _readable_errors(path):
        with closing(sqlite3.connect(f"file:{quote(str(path))}?mode=rw", uri=True)) as connection:
            (mark,) = connection.execute("PRAGMA application_id").fetchone()
            found = connection.execute("SELECT project, prefix, width FROM board").fetchone() \
                if mark == schema.APPLICATION_ID else None
    if found is None:
        raise _something_else(path)
    return found


def broken_parts(tx: Transaction) -> list[str]:
    """What SQLite itself finds wrong with the file, and rows that refer to a ticket that is
    not there."""
    found = [text for (text,) in tx.execute("PRAGMA integrity_check") if text != "ok"]
    return found + [
        f"a row of {table} refers to no row of {parent}"
        for table, _row, parent, _key in tx.execute("PRAGMA foreign_key_check")
    ]


# ---------------------------------------------------------------------- making one


def make(path: Path, project: Project, complete: Callable[[Path], None] | None = None) -> bool:
    """Make an empty board, or one that *complete* fills under a name that is only for now. It
    gets its name when it is complete, and never in place of a file that is there. False if
    another process was faster."""
    refuse_leftovers(path)
    make_folders(path.parent)
    number, name = tempfile.mkstemp(prefix=f".{path.name}.new-", suffix=".tmp", dir=path.parent)  # mode 0600
    os.close(number)
    try:
        with _readable_errors(path):
            with closing(_configure(sqlite3.connect(name, timeout=BUSY_SECONDS))) as connection:
                (mode,) = connection.execute("PRAGMA journal_mode = WAL").fetchone()
                if mode != "wal":
                    raise BoardError(f"no board can be at {path}: its file system cannot share a database")
                _fill(connection, project)
                if complete is not None:
                    complete(Path(name))
                (busy, *_pages) = connection.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone()
                if busy:
                    raise BoardError(f"cannot complete the new board at {path}: it is in use already")
        try:
            os.link(name, path)
        except FileExistsError:
            return False
    finally:
        for suffix in ("", *SIDE_SUFFIXES):
            Path(name + suffix).unlink(missing_ok=True)
    folder = os.open(path.parent, os.O_RDONLY)
    try:
        os.fsync(folder)
    finally:
        os.close(folder)
    return True


def _unfinished(path: Path) -> list[Path]:
    """What can be left beside a board of a run that was cut off, by the name alone."""
    name = re.compile(rf"\.{re.escape(path.name)}\.new-[a-z0-9_]{{8}}\.tmp")
    return [path.parent / found for found in os.listdir(path.parent) if name.fullmatch(found)]


def _fill(connection: sqlite3.Connection, project: Project) -> None:
    with _undone_on_error(connection, "BEGIN IMMEDIATE"):
        for statement in (*schema.TABLES, *(one for step in schema.STEPS for one in step)):
            connection.execute(statement)
        connection.execute(
            "INSERT INTO board (id, project, root, prefix, width) VALUES (?, ?, ?, ?, ?)",
            (secrets.token_hex(16), project.name, _root(project), project.ids.prefix, project.ids.width),
        )
        connection.execute(f"PRAGMA application_id = {schema.APPLICATION_ID}")
        connection.execute(f"PRAGMA user_version = {schema.version()}")


def _root(project: Project) -> str:
    return str(project.root.resolve())


def make_folders(folder: Path) -> None:
    """Private, each of them. One that is there already stays as it is."""
    missing = []
    while not folder.exists():
        missing.append(folder)
        folder = folder.parent
    for one in reversed(missing):
        one.mkdir(mode=0o700, exist_ok=True)


def refuse_leftovers(path: Path) -> None:
    """SQLite would take the log of a lost database for that of a new one."""
    for suffix in SIDE_SUFFIXES:
        side = Path(f"{path}{suffix}")
        if os.path.lexists(side):
            raise BoardError(
                f"{side} is left of a database that is gone, and may hold its last tickets. Put the "
                "database back, or move this file away"
            )


def refuse_foreign(path: Path) -> None:
    """Refuse a file that is not private to the user. One that is gone is none."""
    try:
        found = path.lstat()
    except FileNotFoundError:
        return
    if not stat.S_ISREG(found.st_mode):
        raise BoardError(f"a board must be a real file, and {path} is none")
    if found.st_uid != os.geteuid():
        raise BoardError(f"{path} belongs to another user")
    if found.st_mode & 0o077:
        raise BoardError(f"others can read or change {path}. If it is the board: chmod 600 '{path}'")


def _refuse_second_name(path: Path) -> None:
    """Under each name SQLite would keep another log, and so lose what the other one holds."""
    if path.lstat().st_nlink == 1:
        return
    for left in _unfinished(path):  # a cut between the two names of a new board
        if left.exists() and left.samefile(path):
            left.unlink(missing_ok=True)
    if path.lstat().st_nlink > 1:
        raise BoardError(f"{path} has a second name (a hard link). Remove the other one, or copy the file")


# ---------------------------------------------------------------------- SQLite


def _configure(connection: sqlite3.Connection) -> sqlite3.Connection:
    connection.isolation_level = None  # transactions begin and end only where we say so
    connection.row_factory = sqlite3.Row
    connection.execute("PRAGMA foreign_keys = ON")
    return connection


@contextmanager
def _undone_on_error(connection: sqlite3.Connection, begin: str) -> Iterator[None]:
    connection.execute(begin)
    try:
        yield
        connection.execute("COMMIT")
    except BaseException:
        if connection.in_transaction:  # SQLite ends it by itself when a disk is full
            connection.execute("ROLLBACK")
        raise


def _something_else(path: Path | None) -> BoardError:
    return BoardError(f"{path} holds something else than a board: nothing was changed")


@contextmanager
def _readable_errors(path: Path) -> Iterator[None]:
    try:
        yield
    except sqlite3.Error as exc:
        code = getattr(exc, "sqlite_errorcode", 0) & 0xFF
        if code == sqlite3.SQLITE_NOTADB:
            raise _something_else(path) from exc
        if code == sqlite3.SQLITE_BUSY:
            raise Busy(
                f"the board is locked by another program for more than {BUSY_SECONDS:g} seconds: {path}"
            ) from exc
        raise BoardError(f"the board at {path} cannot be used: {exc}") from exc
