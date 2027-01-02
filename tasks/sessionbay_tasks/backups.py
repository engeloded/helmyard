"""Copies of a database, made while it is used.

Before the first write of a day (UTC) the board as it is then is copied into a folder beside
it, and the newest ones are kept. A copy is one file that needs no other. Its name tells the
kind, the time, the start of the board's id and the start of its own checksum, so what happened
to a copy is seen before it is restored.
"""

from __future__ import annotations

import hashlib
import os
import re
import shlex
import stat
import tempfile
import time
from collections.abc import Callable
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path

from sessionbay_tasks import database
from sessionbay_tasks.database import Database
from sessionbay_tasks.errors import BoardError, TaskCoreError
from sessionbay_tasks.settings import Project

DAILY, MANUAL = "daily", "manual"
_BOARD_LENGTH, _SUM_LENGTH = 12, 32
_NAME = re.compile(
    rf"({DAILY}|{MANUAL})-(\d{{8}}T\d{{6}}Z)-([0-9a-f]{{{_BOARD_LENGTH}}})-([0-9a-f]{{{_SUM_LENGTH}}})\.db"
)
_UNFINISHED = ".backup-"
#: Exactly what :func:`make` can leave, by the name that it takes and those that SQLite puts beside it.
_LEFT = re.compile(
    rf"{re.escape(_UNFINISHED)}[a-z0-9_]{{8}}\.tmp(?:{'|'.join(map(re.escape, database.SIDE_SUFFIXES))})?"
)
_OLD_SECONDS = 60 * 60


@dataclass(frozen=True)
class Backup:
    path: Path
    kind: str
    at: str
    #: The start of the board's id.
    board: str
    checksum: str


def now() -> str:
    return datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")


def folder_of(project: Project) -> Path:
    """By the project's name, so that it stays the same when a restore gives another file."""
    return project.sqlite_path.with_name(f"{project.name}.backups")


def found_in(folder: Path) -> list[Backup]:
    """The newest first."""
    try:
        names = os.listdir(folder)
    except FileNotFoundError:
        return []
    found = [Backup(folder / name, *match.groups()) for name in names if (match := _NAME.fullmatch(name))]
    return sorted(found, key=lambda one: (one.at, one.path.name), reverse=True)


def make(project: Project, folder: Path, kind: str = MANUAL) -> Path:
    """A sound copy, which has its name only once it is complete."""
    _refuse_link(project, folder)
    database.make_folders(folder)
    number, name = tempfile.mkstemp(prefix=_UNFINISHED, suffix=".tmp", dir=folder)  # mode 0600
    try:
        board = Database(project.sqlite_path, project).copy_to(Path(name))
        os.fsync(number)
        path = folder / f"{kind}-{now()}-{board[:_BOARD_LENGTH]}-{_sum(Path(name))}.db"
        os.replace(name, path)
        for place in (folder, folder.parent):  # a power cut must not take the copy and leave the change
            _write_through(place)
    finally:
        os.close(number)
        for suffix in ("", *database.SIDE_SUFFIXES):
            Path(name + suffix).unlink(missing_ok=True)
    return path


def _refuse_link(project: Project, folder: Path) -> None:
    """The project's own folder, where copies are deleted too. One that somebody names can be a link."""
    if folder == folder_of(project) and folder.is_symlink():
        raise BoardError(
            f"{folder} is a link, and the program deletes old copies only in a real folder of its own. Put one in its "
            "place. For copies elsewhere there is: sessionbay taskctl backup FOLDER"
        )


def _write_through(folder: Path) -> None:
    number = os.open(folder, os.O_RDONLY)
    try:
        os.fsync(number)
    finally:
        os.close(number)


def daily(project: Project, board: str, *, in_use: Callable[[], set[Path] | None]) -> str | None:
    """The backup before the first write of a day. What went wrong is told and never stops the
    write. Only copies of this same board are counted and deleted, and none that became the database
    of a project: one that is *in_use*, or has been written to. The caller holds the board."""
    if not project.backup_keep:
        return None
    folder = folder_of(project)
    try:
        _refuse_link(project, folder)
        mine = [
            one for one in found_in(folder) if one.kind == DAILY and one.board == board[:_BOARD_LENGTH]
        ]
        if any(one.at[:8] == now()[:8] for one in mine):
            return None
        _remove_unfinished(folder)
        make(project, folder, DAILY)
        if len(mine) >= project.backup_keep and (used := in_use()) is not None:
            copies = [one for one in mine if one.path.resolve() not in used]
            for old in copies[project.backup_keep - 1:]:
                if _is_as_made(old):
                    old.path.unlink(missing_ok=True)
    except (TaskCoreError, OSError) as exc:
        return f"The daily backup in {folder} failed: {exc}"
    return None


def _is_as_made(backup: Backup) -> bool:
    """A database that is written to can have the newest changes in a file beside it."""
    if any(os.path.lexists(f"{backup.path}{suffix}") for suffix in database.SIDE_SUFFIXES):
        return False
    try:
        return _sum(backup.path) == backup.checksum
    except FileNotFoundError:
        return False


def _remove_unfinished(folder: Path) -> None:
    """What a cut left there."""
    for path in folder.glob(f"{_UNFINISHED}*"):
        if not _LEFT.fullmatch(path.name):
            continue
        try:
            found = path.lstat()
        except FileNotFoundError:  # a backup that ends just now
            continue
        if stat.S_ISREG(found.st_mode) and time.time() - found.st_mtime > _OLD_SECONDS:
            path.unlink(missing_ok=True)


def _sum(path: Path) -> str:
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()[:_SUM_LENGTH]


def take(path: Path, into: Path) -> None:
    """Copy a backup to *into*, which is private, so that opening it changes nothing at its
    place. One that is not as its name says is refused; a renamed one tells nothing.

    A copy of the engine is one file. A database that was copied by hand can have what was written last in a ``-wal``
    file beside it, without which an older state would be restored."""
    side = Path(f"{path}-wal")
    if side.is_file() and side.stat().st_size:
        raise BoardError(
            f"{side} holds changes that are not in {path}. Write them into it with: sqlite3 {shlex.quote(str(path))} "
            "'PRAGMA wal_checkpoint(TRUNCATE)', and run this again"
        )
    try:
        data = path.read_bytes()
    except OSError as exc:
        raise BoardError(f"cannot read the backup {path}: {exc}") from exc
    match = _NAME.fullmatch(path.name)
    if match is not None and hashlib.sha256(data).hexdigest()[:_SUM_LENGTH] != match[4]:
        raise BoardError(f"the backup {path} has changed since it was made. Take another one")
    into.touch(mode=0o600)
    into.write_bytes(data)
