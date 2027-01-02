"""``project settings`` and ``project configure``: a project's settings file, read and replaced whole.

SessionBay's page for the settings uses these. Nothing is written unless the whole new file is
right, and no change can leave tickets behind: what says where a board is, or what its ids
look like, stays as it is.
"""

from __future__ import annotations

import contextlib
import dataclasses
import json
import re
from collections.abc import Iterator, Mapping
from pathlib import Path
from typing import Any

from sessionbay_tasks import git, projects, publish_process
from sessionbay_tasks.contract import load_contract, load_mapping
from sessionbay_tasks.errors import SettingsError, SettingsRefused, TaskCoreError
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.projects import Places, Registry
from sessionbay_tasks.publishing import folder_of
from sessionbay_tasks.settings import FILES, SQLITE, Project, parse_project, settings_digest

MAX_BYTES = 256 * 1024
#: Never changed here, and how it is done instead.
_ADOPTS = "change it in the settings file, and then run: sessionbay taskctl project init {name} --adopt"
ALWAYS_FIXED = {
    "root": f"the board belongs to its folder. If the folder has moved, {_ADOPTS}",
    "backend": "only a move takes the tickets along: sessionbay taskctl project import {name}{back}",
    "sqlite.path": "the tickets are in that file. If you moved it, change it in the settings file",
}
#: Changed only while a board of files has no ticket.
FIXED_WITH_TICKETS = {
    "ids.prefix": "the tickets there have it in their ids",
    "ids.width": "the tickets there have it in their ids",
    "files.folder": "the tickets are in that folder",
}
#: A password in an address, or any login in one of the web.
_LOGIN = re.compile(r"[a-z][a-z0-9+.-]*://[^/\s\"@]*:[^/\s\"@]*@|https?://[^/\s\"@]+@", re.IGNORECASE)
#: What Git takes in no name of a branch.
_NO_BRANCH = re.compile(r"\.\.|@\{|//|/\.|[\x00-\x20\x7f~^:?*\[\\]|^[/.-]|[/.]$|\.lock(/|$)|^(@|HEAD)$")
_WITHHELD = "the file has an address with a login in it, so it is not shown. Take the login out on the machine itself"


@dataclasses.dataclass(frozen=True)
class _File:
    """A settings file as it is, right or not."""

    name: str
    path: Path
    data: bytes
    text: str | None
    project: Project | None
    error: SettingsError | None

    @property
    def revision(self) -> str:
        return settings_digest(self.name, self.data)


def holds_login(text: str) -> bool:
    """Whether the text has a login, also one that is written with escapes."""
    forms = [text, text.replace("\\/", "/")]
    with contextlib.suppress(ValueError, RecursionError):
        forms.append(json.dumps(json.loads(text), ensure_ascii=False))
    return any(_LOGIN.search(form) for form in forms)


def without_login(said: str) -> str:
    """What is said about a file can quote it."""
    return "the settings are refused, and the file has an address with a login in it" if holds_login(said) else said


def root_of_refused(places: Places, name: str) -> str | None:
    """The folder that a refused file names, if it says so once and in full, so that the board is
    still told with its project and can be corrected there."""
    try:
        root = json.loads(places.file(name).read_bytes(), object_pairs_hook=_once)["root"]
    except (OSError, ValueError, TypeError, KeyError, RecursionError):
        return None
    return root if isinstance(root, str) and Path(root).is_absolute() and not holds_login(root) else None


def read(places: Places, name: str) -> dict[str, Any]:
    """The file's text, its revision, what is wrong with it, and which keys are fixed."""
    found = _file(places, name)
    withheld = found.text is not None and holds_login(found.text)
    error = found.error
    return {
        "name": name,
        "file": str(found.path),
        "text": None if withheld else found.text,
        "revision": found.revision,
        "error": None if error is None else {"key": "" if withheld else error.key, "message": _WITHHELD if withheld else error.reason},
        "withheld": _WITHHELD if withheld else None,
        "fixed": _fixed(found.project, name),
    }


def configure(places: Places, name: str, data: bytes, revision: str, *, check: bool) -> dict[str, Any]:
    """Replace the file by *data*, if it still has that *revision*. With *check* only tell
    whether it could be."""
    with _told_as_refused():
        return _configure(places, name, data, revision, check=check)


@contextlib.contextmanager
def _told_as_refused() -> Iterator[None]:
    """Whatever is wrong is one kind of error here, with its key where there is one."""
    try:
        yield
    except SettingsRefused:
        raise
    except SettingsError as exc:
        raise SettingsRefused("invalid", exc.key, exc.reason) from exc
    except TaskCoreError as exc:
        raise SettingsRefused("invalid", "", str(exc)) from exc


def _configure(places: Places, name: str, data: bytes, revision: str, *, check: bool) -> dict[str, Any]:
    projects.require_name(name)
    text = _text(data)
    with _not_sending(places, name, text, check=check), projects.registering(places):
        before = _file(places, name)
        if before.revision != revision:
            raise SettingsRefused("changed", "", "the settings were changed since you read them. Nothing was saved")
        changed = parse_project(name, text, file=str(before.path))
        with _no_first_ticket(before.project, changed):
            _refuse_moves(before, changed, places)
            _refuse_new_address(before, changed)
            _refuse_unusable(changed, places)
            saved = not check and data != before.data
            if saved:
                projects.replace_settings(places, name, text)
    return {"name": name, "revision": settings_digest(name, data), "saved": saved}


def _text(data: bytes) -> str:
    if len(data) > MAX_BYTES:
        raise SettingsRefused("invalid", "", f"the settings have more than {MAX_BYTES // 1024} KB")
    try:
        text = data.decode("utf-8")
    except UnicodeError as exc:
        raise SettingsRefused("invalid", "", "the settings are not UTF-8 text") from exc
    try:
        json.loads(text)
    except RecursionError as exc:
        raise SettingsRefused("invalid", "", "the settings are nested too deep") from exc
    except ValueError:
        pass  # the parser says where
    if holds_login(text):
        raise SettingsRefused(
            "invalid", "", "an address has a login in it. Leave it out: Git asks your credential helper"
        )
    return text


def _file(places: Places, name: str) -> _File:
    projects.require_name(name)
    path = places.file(name)
    try:
        data = path.read_bytes()
    except FileNotFoundError as exc:
        raise SettingsRefused("missing", "", f"there is no project {name!r}") from exc
    try:
        text = data.decode("utf-8")
    except UnicodeError:
        return _File(name, path, data, None, None, SettingsError(str(path), "", "is not UTF-8 text"))
    try:
        return _File(name, path, data, text, parse_project(name, text, file=str(path)), None)
    except SettingsError as exc:
        return _File(name, path, data, text, None, exc)


# ---------------------------------------------------------------------- what must not change


def _fixed(project: Project | None, name: str) -> dict[str, str]:
    """The keys that cannot be changed now, with the reason. Of a file that is refused, all."""
    fixed = ALWAYS_FIXED if project is not None and _is_empty(project) else ALWAYS_FIXED | FIXED_WITH_TICKETS
    back = " --undo" if project is not None and project.backend == SQLITE else ""
    return {key: why.format(name=name, back=back) for key, why in fixed.items()}


def _is_empty(project: Project) -> bool:
    """Whether it is a board of files without tickets. The ids of a database never change."""
    return project.backend == FILES and not projects.has_ticket_files(project)


def _no_first_ticket(before: Project | None, changed: Project) -> contextlib.AbstractContextManager[None]:
    """Hold an empty board while its ids or its folder change, so that it stays empty."""
    if before is None or before.backend != FILES or (before.ids, before.tasks_dir) == (changed.ids, changed.tasks_dir):
        return contextlib.nullcontext()
    if git.unfinished_write(before.root):  # its lock would finish it, and a check writes nothing
        raise SettingsRefused("busy", "", "a ticket is being written, or that was cut off. Open the board, and then try again")
    return FilesBackend(before.tasks_dir, before).held(for_write=True)


def _refuse_moves(before: _File, changed: Project, places: Places) -> None:
    was = _places_of(before)
    now = _values(changed)
    for key, why in _fixed(before.project, before.name).items():
        if was[key] != now[key]:
            raise SettingsRefused("invalid", key, f"cannot be changed here: {why}")
    if any(was[key] != now[key] for key in FIXED_WITH_TICKETS):
        if not changed.tasks_dir.is_dir():
            raise SettingsRefused("invalid", "files.folder", "there is no such folder in the project")
        if was["files.folder"] != now["files.folder"]:
            with _named("files.folder"):
                FilesBackend(changed.tasks_dir, changed).require_readable_names()
        projects.check_new_board(changed, places)


def _refuse_new_address(before: _File, changed: Project) -> None:
    """Publishing is only turned off here. Where tickets are sent needs the owner's word, after a
    look at what is there, and the database remembers an address that was accepted once."""
    if changed.publish is not None and _address(changed) != _publish_of(before.text or ""):
        raise SettingsRefused(
            "invalid", "publish", "where the board is published is not chosen here, as you first have to look at what is "
            f"there. Run: sessionbay taskctl project publish {before.name} --remote ADDRESS"
        )


def _values(project: Project) -> dict[str, Any]:
    return {
        "root": str(project.root),
        "backend": project.backend,
        "sqlite.path": str(project.sqlite_path) if project.sqlite_path else "",
        "ids.prefix": project.ids.prefix,
        "ids.width": project.ids.width,
        "files.folder": project.files.folder,
    }


#: The keys that say where a board is, at any depth.
_PLACE_KEYS = {"root", "backend", "ids", "sqlite", "files", "prefix", "width", "path", "folder"}


def _once(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    """Of two places nobody can tell which one has the tickets."""
    names = [key for key, _ in pairs]
    if any(names.count(key) > 1 for key in _PLACE_KEYS):
        raise ValueError("a place is there twice")
    return dict(pairs)


def _places_of(before: _File) -> dict[str, Any]:
    """Where the board is by a file that can be refused for something else."""
    if before.project is not None:
        return _values(before.project)
    try:
        raw = json.loads(before.text or "", object_pairs_hook=_once)
        kept: dict[str, Any] = {key: raw[key] for key in ("root", "backend") if key in raw}
        for table, keys in (("ids", ("prefix", "width")), ("sqlite", ("path",)), ("files", ("folder",))):
            values = {key: raw[table][key] for key in keys if key in raw.get(table, {})}
            kept |= {table: values} if values else {}
        return _values(parse_project(before.name, json.dumps(kept), file=str(before.path)))
    except (SettingsError, ValueError, TypeError, AttributeError) as exc:
        raise SettingsRefused(
            "invalid", "",
            f"the file as it is does not say where the board is, so it has to be corrected on the machine: {before.path}",
        ) from exc


# ---------------------------------------------------------------------- whether it can be used


def _refuse_unusable(project: Project, places: Places) -> None:
    """All that the text alone does not tell. It only reads, and never the tickets."""
    registry = Registry.read(places)
    registry = dataclasses.replace(
        registry, projects={**registry.projects, project.name: project},
        refused={name: error for name, error in registry.refused.items() if name != project.name},
    )
    registry.refuse_twins(project, publishes=project.publish is not None)
    projects.check_places(project, places)
    for key, path in (
        ("labels.contract", project.labels.contract),
        ("release.mapping", project.release.mapping if project.release else None),
    ):
        if path is not None and path.exists() and not path.is_file():
            raise SettingsRefused("invalid", key, "is not a file")
    if project.files.branch and _NO_BRANCH.search(project.files.branch):
        raise SettingsRefused("invalid", "files.branch", "is not a branch name")
    if project.labels.contract is not None:
        with _named("labels.contract"):
            load_contract(project.labels.contract, project.labels, project.release, project.ids)
    if project.release is not None:
        with _named("release.mapping"):
            load_mapping(project.release.mapping)


@contextlib.contextmanager
def _named(key: str) -> Iterator[None]:
    try:
        yield
    except (TaskCoreError, ValueError, OSError) as exc:
        raise SettingsRefused("invalid", key, str(exc)) from exc


@contextlib.contextmanager
def _not_sending(places: Places, name: str, text: str, *, check: bool) -> Iterator[None]:
    """Hold the lock of publishing while its address changes, so that nothing is sent to the
    old one afterwards. It comes before the lock of the settings, as in ``project publish``."""
    before = _file(places, name).project
    if check or before is None or before.backend != SQLITE or _publish_of(text) == _address(before):
        yield
        return
    with publish_process.turn_now(folder_of(before)) as mine:
        if not mine:
            raise SettingsRefused("busy", "publish", "the board is being published right now. Try again in a moment")
        yield


def _address(project: Project) -> Mapping[str, str] | None:
    return None if project.publish is None else {"remote": project.publish.remote, "branch": project.publish.branch}


def _publish_of(text: str) -> object:
    try:
        publish = json.loads(text).get("publish")
        return None if publish is None else {"branch": "main", **publish}
    except (ValueError, TypeError, AttributeError):
        return None  # the parser says what is wrong with it
