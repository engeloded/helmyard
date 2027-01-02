"""Replacing several files so that a crash at any point leaves no half of it.

Before the first file is touched, the old and the new content of all of them lie in a folder
inside the checkout's Git folder, where no reader meets them and Git does not count them. The
name of that folder tells what is to be done with it:

- ``taskctl-staging``: it is being made or removed. A leftover means nothing.
- ``taskctl-ready``: it is whole, and the files become the new ones.
- ``taskctl-back``: the files become the old ones again.

:func:`finish` does both. It can be cut off anywhere and be done again, as each file is either
the old or the new one. This module knows paths and bytes, and no tickets. Its caller holds the
lock for writing.
"""

from __future__ import annotations

import contextlib
import dataclasses
import hashlib
import json
import os
import shutil
from collections.abc import Iterable, Mapping
from pathlib import Path
from typing import Any

from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.git import BACK, READY

STAGING = "taskctl-staging"
_LIST = "list.json"


@dataclasses.dataclass(frozen=True)
class Place:
    """A checkout: its Git folder and its top folder, to which the paths in the list belong."""

    git: Path
    top: Path
    branch: str | None
    commit: str | None
    #: The folder of the tickets, with links resolved. One checkout can hold several.
    board: Path


@dataclasses.dataclass(frozen=True)
class Change:
    """The old and the new content of a file. None is no file."""

    old: bytes | None
    new: bytes | None


def write(place: Place, changes: Mapping[Path, Change]) -> None:
    """Replace all the files, or none: after an error they are the old ones again."""
    if there := sorted(str(_temporary(path)) for path in changes if os.path.lexists(_temporary(path))):
        raise BoardError(
            f"these files are in the way, and may be left from a write that was cut off: {', '.join(there)}. "
            "Nothing was changed. Look at them and remove them"
        )
    try:
        _stage(place, changes, READY)
        finish(place)
    except Exception as exc:
        _go_back(place, exc)
        raise


def undo(place: Place, changes: Mapping[Path, Change]) -> None:
    """Take back what :func:`write` did, when its folder is gone already."""
    _stage(place, changes, BACK)
    finish(place)


def finish(place: Place, *, left_over: bool = False) -> None:
    """Go on with the folder that is there, in the direction that its name tells. One that an
    earlier run has *left over* is only taken for the same branch and commit. All is looked at
    before the first file is touched: whose it is, where the files are, and what is to be put there."""
    _remove(place, STAGING)
    name = next((name for name in (BACK, READY) if (place.git / name).is_dir()), None)
    if name is None:
        return
    folder = place.git / name
    listed = _listed(folder)
    wanted = "new" if name == READY else "old"
    if listed["board"] != _board(place):
        raise BoardError(_other_board(folder, Path(os.path.normpath(place.top / listed["board"]))))
    if left_over and (listed["branch"], listed["commit"]) != (place.branch, place.commit):
        raise BoardError(_other_commit(folder, listed))
    files = [(Path(os.path.normpath(place.top / one["path"])), one, number) for number, one in enumerate(listed["files"])]
    if moved := sorted({str(at) for path, _one, _number in files if (at := _not_real(place.board, path)) is not None}):
        raise BoardError(_led_elsewhere(folder, moved))
    now = {path: _digest(_content(path)) for path, _one, _number in files}
    if strange := [path for path, one, _number in files if now[path] not in (one["old"], one["new"])]:
        raise BoardError(_somebody_else(folder, strange))
    contents = {path: _staged(folder, f"{wanted}-{number}", one[wanted]) for path, one, number in files}
    for path, _one, _number in files:
        _temporary(path).unlink(missing_ok=True)
    for path, one, _number in files:
        if now[path] != one[wanted]:
            _replace(path, contents[path])
    _write_through(path for path, _one, _number in files)
    os.rename(folder, place.git / STAGING)
    with contextlib.suppress(OSError):  # all is done, and what is left of the folder means nothing
        _sync(place.git)
        _remove(place, STAGING)


# ---------------------------------------------------------------------- the folder


def _stage(place: Place, changes: Mapping[Path, Change], name: str) -> None:
    _remove(place, STAGING)
    folder = place.git / STAGING
    folder.mkdir(mode=0o700)
    files = []
    for number, (path, change) in enumerate(sorted(changes.items())):
        for key, content in (("old", change.old), ("new", change.new)):
            if content is not None:
                _write(folder / f"{key}-{number}", content)
        files.append({
            "path": os.path.relpath(path.parent.resolve() / path.name, place.top), "old": _digest(change.old), "new": _digest(change.new)
        })
    listed = {"board": _board(place), "branch": place.branch, "commit": place.commit, "files": files}
    _write(folder / _LIST, json.dumps(listed, indent=1).encode("ascii"))
    _sync(folder)
    _rename(place, STAGING, name)


def _board(place: Place) -> str:
    return os.path.relpath(place.board, place.top)


def _listed(folder: Path) -> dict[str, Any]:
    try:
        listed = json.loads((folder / _LIST).read_text(encoding="utf-8"))
        if {"board", "branch", "commit"} <= set(listed) and all({"path", "old", "new"} <= set(one) for one in listed["files"]):
            return listed
    except (OSError, ValueError, LookupError, TypeError):
        pass
    raise BoardError(_damaged(folder, _LIST))


def _staged(folder: Path, name: str, digest: str | None) -> bytes | None:
    """A content as it was when the list was written."""
    if digest is None:
        return None
    try:
        content = (folder / name).read_bytes()
    except OSError:
        content = None
    if _digest(content) != digest:
        raise BoardError(_damaged(folder, name))
    return content


def _not_real(board: Path, path: Path) -> Path | None:
    """What keeps *path* from being a file in real folders of the board: behind a link a write
    would change files of somebody else. None if nothing does."""
    if not path.is_relative_to(board) or path == board:
        return path
    for folder in reversed([one for one in path.parents if one.is_relative_to(board)]):
        if folder.is_symlink() or folder.exists() and not folder.is_dir():
            return folder
    return path if path.is_symlink() or path.exists() and not path.is_file() else None


def _go_back(place: Place, error: Exception) -> None:
    """After an error before the files were all new. Without the folder none was touched."""
    try:
        if (place.git / READY).is_dir():
            _rename(place, READY, BACK)
        finish(place)  # removes what was being made, too
    except Exception as exc:
        raise BoardError(
            f"{error}. Putting the old files back failed too: {exc}. The next command for tickets goes on with "
            f"{place.git / BACK}, or with {place.git / READY}"
        ) from error


def _rename(place: Place, name: str, to: str) -> None:
    os.rename(place.git / name, place.git / to)
    _sync(place.git)


def _remove(place: Place, name: str) -> None:
    folder = place.git / name
    if folder.is_dir():
        shutil.rmtree(folder)
        _sync(place.git)


# ---------------------------------------------------------------------- the files


def _temporary(path: Path) -> Path:
    return path.with_name(f".{path.name}.taskctl-tmp")


def _replace(path: Path, content: bytes | None) -> None:
    if content is None:
        path.unlink()
        return
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary = _temporary(path)
    try:
        _write(temporary, content)
        os.replace(temporary, path)
    except Exception:
        temporary.unlink(missing_ok=True)
        raise


def _write(path: Path, content: bytes) -> None:
    with path.open("xb") as file:
        file.write(content)
        file.flush()
        os.fsync(file.fileno())


def _write_through(paths: Iterable[Path]) -> None:
    """All of them, also those that an earlier run replaced and may not have written through,
    and their folders with the folders above, which can be new."""
    folders: set[Path] = set()
    for path in paths:
        if path.exists():
            _sync(path)
        folders |= {folder for folder in (path.parent, path.parent.parent) if folder.is_dir()}
    for folder in sorted(folders):
        _sync(folder)


def _sync(path: Path) -> None:
    number = os.open(path, os.O_RDONLY)
    try:
        os.fsync(number)
    finally:
        os.close(number)


def _content(path: Path) -> bytes | None:
    return path.read_bytes() if path.exists() else None


def _digest(content: bytes | None) -> str | None:
    return hashlib.sha256(content).hexdigest() if content is not None else None


# ---------------------------------------------------------------------- what somebody has to do


def _other_commit(folder: Path, listed: Mapping[str, object]) -> str:
    return (
        f"a restructuring of tickets was cut off, and the checkout is not where it was then: on the branch "
        f"{listed['branch']} at the commit {str(listed['commit'])[:12]}. Nothing was changed. Either go back to that "
        f"branch and commit, and the next command finishes it. Or give it up, as after a git pull: remove {folder}, "
        "take the files of the board back with git restore, delete its new files that Git does not know, and make "
        "the plan again"
    )


def _other_board(folder: Path, board: Path) -> str:
    return (
        f"a restructuring of other tickets in this checkout was cut off, those in {board}. Nothing was changed. The next "
        f"command for the project that has them finishes it, such as: sessionbay taskctl --project NAME list. If there is "
        f"none any more, removing {folder} gives it up, and git restore brings back the files of the last commit"
    )


def _led_elsewhere(folder: Path, paths: Iterable[str]) -> str:
    return (
        "a restructuring of tickets was cut off, and these are no real files or folders of the board since: "
        f"{', '.join(paths)}. Nothing was changed. Put back what was there, and the next command finishes it. Removing "
        f"{folder} gives up the rest"
    )


def _damaged(folder: Path, name: str) -> str:
    return (
        f"a restructuring of tickets was cut off, and {folder / name} is not as it was written. Nothing was changed. Give it "
        f"up: remove {folder}, take the files of the board back with git restore, delete its new files that Git does not "
        "know, and make the plan again"
    )


def _somebody_else(folder: Path, paths: Iterable[Path]) -> str:
    return (
        "a restructuring of tickets was cut off, and somebody has changed these files since: "
        f"{', '.join(map(str, paths))}. Nothing was changed. Keep your own text elsewhere and put each file back as it "
        f"was, or delete it if there was none: the old contents are in {folder}, by the numbers of {_LIST}. The next "
        f"command then finishes it. Removing {folder} gives up the rest"
    )
