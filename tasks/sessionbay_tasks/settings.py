"""A project's settings: one JSON file, checked before anything uses it.

A key that is unknown, a value of the wrong type and a rule that is broken are all refused,
with the file, the key and the reason. Only ``root`` has no default.

What needs the disk (does the folder exist, is it in the project's repository) is checked in
:mod:`sessionbay_tasks.projects`, when a board is opened.
"""

from __future__ import annotations

import dataclasses
import hashlib
import json
import re
from pathlib import Path, PurePosixPath
from typing import Any
from urllib.parse import SplitResult, urlsplit

from sessionbay_tasks.catalog import TestLabelRule
from sessionbay_tasks.components import ComponentRules, component_key
from sessionbay_tasks.contract import IMPLEMENTATION, PROOF, Anchor, ReleaseReport
from sessionbay_tasks.errors import SettingsError
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.labels import LabelAxis, LabelRules, normal

VERSION = 1
FILES, SQLITE = "files", "sqlite"
#: What must have no uncommitted change before a write.
CLEAN_FOLDER, CLEAN_REPOSITORY = "folder", "repository"

#: Names that a label axis cannot have, as the commands that filter by axis use them already.
RESERVED_AXES = frozenset({
    "classification", "component", "contract", "cursor", "depends-on", "detail", "effort", "help",
    "include-archived", "json", "labels", "limit", "priority", "project", "status", "type",
})

_PROJECT_NAME = re.compile(r"[a-z0-9][a-z0-9_-]*")
_PREFIX = re.compile(r"[A-Z][A-Z0-9]{0,15}")
_AXIS_NAME = re.compile(r"[a-z][a-z0-9-]*")
_AXIS_VALUE = re.compile(r"[a-z0-9][a-z0-9.+-]*")
_CONTRACT_KEY = re.compile(r"[a-z][a-z0-9_]*")
#: What a published board says of its settings: nothing of this computer.
_PORTABLE = ("ids", "components", "labels", "release", "files")
_HOST = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]*")
#: "user@host:path", as SSH and Git write it.
_SHORT_SSH = re.compile(r"(?:[A-Za-z0-9._][A-Za-z0-9._-]*@)?[A-Za-z0-9][A-Za-z0-9._-]*:[^:\s-]\S*")
_BRANCH = re.compile(r"(?!.*(?:\.\.|//|/\.|\.lock(?:/|$)))[A-Za-z0-9_][A-Za-z0-9._/-]*(?<![./])")
#: Keys of a contract that are no list of values.
_CONTRACT_FIXED = frozenset({"version", "coverage"})


@dataclasses.dataclass(frozen=True)
class FilesSettings:
    """A board of Markdown files in the project's own Git repository."""

    folder: str = "tasks"
    #: The only branch that may be written on, "" for any.
    branch: str = ""
    clean: str = CLEAN_FOLDER
    commit_prefix: str = "tasks"
    index_title: str = "Task index"
    #: None for no limit.
    max_ticket_bytes: int | None = None


@dataclasses.dataclass(frozen=True)
class Publish:
    """The private Git repository that gets every change of a board in a database."""

    remote: str
    branch: str = "main"

    @property
    def target(self) -> str:
        """Both as one text, to compare and to store."""
        return json.dumps([self.remote, self.branch], ensure_ascii=False)

    @property
    def local_path(self) -> Path | None:
        """Where it is, if it is a folder of this computer."""
        text = self.remote.removeprefix("file://")
        return Path(text) if text.startswith("/") else None


@dataclasses.dataclass(frozen=True)
class Project:
    """Everything the engine knows about one project."""

    name: str
    root: Path
    ids: TicketIds = TicketIds("TASK", 3)
    backend: str = FILES
    files: FilesSettings = FilesSettings()
    sqlite_path: Path | None = None
    components: ComponentRules = ComponentRules()
    labels: LabelRules = LabelRules()
    release: ReleaseReport | None = None
    test_labels: TestLabelRule | None = None
    publish: Publish | None = None
    #: How many daily backups of a database are kept. 0 makes none.
    backup_keep: int = 7
    #: The settings that a published board tells, as the file has them, in JSON.
    portable: str = "{}"
    #: Of the name and the file, as it is. SessionBay's daemon works out the same.
    digest: str = dataclasses.field(default="", compare=False)

    @property
    def tasks_dir(self) -> Path:
        return self.root / self.files.folder


def valid_name(name: str) -> bool:
    return _PROJECT_NAME.fullmatch(name) is not None


def load_project(path: Path) -> Project:
    """Read one settings file. The project's name is the file's."""
    file = str(path)
    if not valid_name(path.stem):
        raise SettingsError(file, "", "the name may have a-z, 0-9, _ and -, and starts with a letter or digit")
    try:
        data = path.read_bytes()
        text = data.decode("utf-8")
    except (OSError, UnicodeError) as exc:
        raise SettingsError(file, "", f"cannot be read: {exc}") from exc
    return dataclasses.replace(
        parse_project(path.stem, text, file=file), digest=settings_digest(path.stem, data)
    )


def settings_digest(name: str, data: bytes) -> str:
    return hashlib.sha256(name.encode("utf-8") + b"\0" + data).hexdigest()


def parse_project(name: str, text: str, *, file: str) -> Project:
    try:
        raw = json.loads(text, object_pairs_hook=lambda pairs: _object(pairs, file))
    except json.JSONDecodeError as exc:
        raise SettingsError(file, "", f"is not valid JSON: {exc}") from exc
    top = _Table(raw, "", file)
    if top.integer("version", VERSION) != VERSION:
        top.refuse("version", f"must be {VERSION}")
    root = Path(top.text("root"))
    if not root.is_absolute():
        top.refuse("root", "must be an absolute path")
    labels = _labels(top.table("labels"), root)
    project = Project(
        name=name,
        root=root,
        ids=_ids(top.table("ids")),
        backend=top.choice("backend", (FILES, SQLITE), FILES),
        files=_files(top.table("files")),
        sqlite_path=_sqlite_path(top.table("sqlite")),
        components=_components(top.table("components") if "components" in top else None),
        labels=labels,
        release=_release(top.table("release"), root, labels) if "release" in top else None,
        test_labels=_test_labels(top.table("test_labels"), labels) if "test_labels" in top else None,
        publish=_publish(top.table("publish"), root) if "publish" in top and raw.get("backend") == SQLITE else None,
        backup_keep=_backup_keep(top.table("backup")),
        portable=json.dumps(
            {key: raw[key] for key in _PORTABLE if key in raw}, sort_keys=True, ensure_ascii=False
        ),
    )
    top.unused("publish", project.backend == FILES)  # a board of files goes where its repository goes
    top.done()
    if project.backend == SQLITE and project.sqlite_path is None:
        top.refuse("sqlite.path", f'is needed with "backend": "{SQLITE}"')
    return project


# ---------------------------------------------------------------------- one section each


def _ids(table: _Table) -> TicketIds:
    prefix = table.text("prefix", "TASK")
    if not _PREFIX.fullmatch(prefix):
        table.refuse("prefix", "must be 1 to 16 capital letters and digits, and start with a letter")
    width = table.integer("width", 3)
    if not 1 <= width <= 9:
        table.refuse("width", "must be from 1 to 9")
    table.done()
    return TicketIds(prefix, width)


def _files(table: _Table) -> FilesSettings:
    default = FilesSettings()
    folder = table.inner_path("folder", default.folder)
    branch = table.line("branch", default.branch)
    if branch and (branch.startswith("-") or re.search(r"\s", branch)):
        table.refuse("branch", "is not a branch name")
    limit = table.integer("max_ticket_bytes", 0) if "max_ticket_bytes" in table else None
    if limit is not None and limit < 1024:
        table.refuse("max_ticket_bytes", "must be at least 1024")
    found = FilesSettings(
        folder=folder,
        branch=branch,
        clean=table.choice("clean", (CLEAN_FOLDER, CLEAN_REPOSITORY), default.clean),
        commit_prefix=table.line("commit_prefix", default.commit_prefix),
        index_title=table.line("index_title", default.index_title),
        max_ticket_bytes=limit,
    )
    for key in ("commit_prefix", "index_title"):
        if not getattr(found, key):
            table.refuse(key, "must not be empty")
    table.done()
    return found


def _sqlite_path(table: _Table) -> Path | None:
    text = table.text("path", "")
    table.done()
    if not text:
        return None
    if not Path(text).is_absolute():
        table.refuse("path", "must be an absolute path")
    if not text.endswith(".db"):
        # One called "a.db-wal" would be taken for the log of "a.db", and deleted.
        table.refuse("path", 'must end in ".db"')
    return Path(text)


def _backup_keep(table: _Table) -> int:
    keep = table.integer("keep", 7)
    if not 0 <= keep <= 1000:
        table.refuse("keep", "must be from 0 to 1000")
    table.done()
    return keep


def _publish(table: _Table, root: Path) -> Publish:
    remote = table.line("remote", _REQUIRED)
    if reason := _remote_error(remote):
        table.refuse("remote", reason)
    branch = table.line("branch", "main")
    if not _BRANCH.fullmatch(branch) or branch == "HEAD":
        table.refuse("branch", "is not a branch name")
    table.done()
    found = Publish(remote, branch)
    if found.local_path is not None and found.local_path.is_relative_to(root):
        table.refuse("remote", "must not be in the project's own folder")
    return found


def _remote_error(remote: str) -> str:
    """Why the address is refused, "" if it is not. It is never repeated: it could hold a login."""
    if any(char.isspace() or not char.isprintable() for char in remote):
        return "must not hold spaces or control characters"
    if remote.startswith("/"):
        return "" if ".." not in PurePosixPath(remote).parts else "must be a path without .."
    if "://" not in remote:
        if _SHORT_SSH.fullmatch(remote):
            return 'must not hold "?" or "#"' if "?" in remote or "#" in remote else ""
        return "must be an https or ssh address, user@host:path, file:// or an absolute path"
    try:
        url = urlsplit(remote)
        url.port  # noqa: B018  (raises for a bad one)
    except ValueError:
        return "is not a valid address"
    return _url_error(url)


def _url_error(url: SplitResult) -> str:
    if url.scheme not in ("https", "ssh", "file"):
        return "must be an https or ssh address, user@host:path, file:// or an absolute path"
    if url.query or url.fragment:
        return 'must not hold "?" or "#"'
    if ".." in PurePosixPath(url.path).parts:
        return "must be an address without .."
    if url.scheme == "file" and "%" in url.path:
        return 'must not hold "%": write the path itself'
    if url.scheme == "file":
        return "" if not url.netloc and url.path.startswith("/") else "must be file:// and an absolute path"
    if url.password is not None:
        return "must not hold a password: Git asks your credential helper"
    if url.username is not None and (url.scheme == "https" or not _HOST.fullmatch(url.username)):
        return "must not hold a user name with https: Git asks your credential helper"
    if not _HOST.fullmatch(url.hostname or "") or url.path in ("", "/"):
        return "must name a host and a repository"
    return ""


def _components(table: _Table | None) -> ComponentRules:
    if table is None:
        return ComponentRules()
    aliases: dict[str, str] = {}
    for spelling, family in table.texts_by_name("aliases").items():
        key = component_key(spelling)
        if not key or aliases.get(key, family) != family:
            table.refuse("aliases", f"{spelling!r} is empty or stands for two families")
        aliases[key] = family
    container = table.table("container")
    word = component_key(container.text("word", ""))
    alone = container.text("alone", "")
    container.done()
    if bool(word) != bool(alone):
        table.refuse("container", 'needs both "word" and "alone"')
    rules = ComponentRules(
        families=True,
        aliases=aliases,
        acronyms=frozenset(word.lower() for word in table.texts("acronyms")),
        container=word,
        container_alone=alone,
    )
    table.done()
    for family in {*aliases.values(), *([alone] if alone else [])}:
        if rules.normalize(family) != family:
            table.refuse("aliases", f"the family {family!r} is itself read as {rules.normalize(family)!r}")
    return rules


def _labels(table: _Table, root: Path) -> LabelRules:
    contract = table.inner_path("contract", "")
    axes: list[LabelAxis] = []
    for entry in table.tables("axes"):
        axis = _axis(entry, has_contract=bool(contract))
        if any(axis.name == other.name for other in axes):
            entry.refuse("name", f"{axis.name!r} is there twice")
        if axis.contract_key and any(axis.contract_key == other.contract_key for other in axes):
            entry.refuse("contract_key", f"{axis.contract_key!r} is there twice")
        if axis.required and any(other.required for other in axes):
            entry.refuse("required", "only one axis can be required")
        axes.append(axis)
    table.done()
    return LabelRules(tuple(axes), root / contract if contract else None)


def _axis(entry: _Table, *, has_contract: bool) -> LabelAxis:
    name = entry.text("name")
    if not _AXIS_NAME.fullmatch(name):
        entry.refuse("name", "must be small letters, digits and -, and start with a letter")
    if name in RESERVED_AXES:
        entry.refuse("name", f"{name!r} is an option of the commands already")
    values = entry.texts("values")
    contract_key = entry.text("contract_key", "")
    if bool(values) == bool(contract_key):
        entry.refuse("", 'needs either "values" or "contract_key"')
    if contract_key and not has_contract:
        entry.refuse("contract_key", "needs labels.contract")
    if contract_key and (not _CONTRACT_KEY.fullmatch(contract_key) or contract_key in _CONTRACT_FIXED):
        entry.refuse("contract_key", f"{contract_key!r} cannot name a list of values")
    required = entry.boolean("required", False)
    fallback = entry.text("fallback", "")
    for value in (*values, *([fallback] if fallback else [])):
        if normal(value) != value or not _AXIS_VALUE.fullmatch(value):
            entry.refuse("values", f"{value!r} must be small letters, digits, '.', '+' and '-'")
    if len(set(values)) != len(values) or fallback in values:
        entry.refuse("values", "a value is there twice")
    if required and contract_key:
        entry.refuse("required", 'needs an axis with "values"')
    if fallback and not required:
        entry.refuse("fallback", "is only for the required axis")
    entry.done()
    return LabelAxis(name, values, contract_key, required, fallback)


def _release(table: _Table, root: Path, labels: LabelRules) -> ReleaseReport:
    required = labels.required
    axis = table.text("axis")
    if required is None or axis != required.name:
        table.refuse("axis", "must be the required label axis")
    target = table.text("target")
    if target not in required.values:
        table.refuse("target", f"{target!r} is not one of the values of {axis!r}")
    found: dict[str, LabelAxis] = {}
    for key in ("subject", "group", "role_axis"):
        name = table.text(key)
        named = labels.axis(name)
        if named is None or named.name != name or not named.contract_key:
            table.refuse(key, f'{name!r} is not a label axis with a "contract_key"')
        if named in found.values():
            table.refuse(key, f"{name!r} is there twice")
        found[key] = named
    mapping = table.inner_path("mapping", None)
    anchors = _anchors(table, subject=found["subject"].name)
    table.done()
    return ReleaseReport(
        axis=axis,
        target=target,
        mapping=root / mapping,
        subject=found["subject"].name,
        subjects=found["subject"].contract_key,
        group=found["group"].name,
        groups=found["group"].contract_key,
        role_axis=found["role_axis"].name,
        anchors=anchors,
    )


def _anchors(table: _Table, *, subject: str) -> tuple[Anchor, ...]:
    anchors: list[Anchor] = []
    for entry in table.tables("anchors"):
        field, role = entry.text("field"), entry.text("role")
        if not _CONTRACT_KEY.fullmatch(field) or field == subject:
            entry.refuse("field", f"{field!r} cannot name a list of tickets")
        if any(field == other.field for other in anchors):
            entry.refuse("field", f"{field!r} is there twice")
        if normal(role) != role or not _AXIS_VALUE.fullmatch(role):
            entry.refuse("role", f"{role!r} is not a label value")
        anchors.append(Anchor(field, role, entry.choice("counts_as", (IMPLEMENTATION, PROOF))))
        entry.done()
    for kind in (IMPLEMENTATION, PROOF):
        if not any(anchor.counts_as == kind for anchor in anchors):
            table.refuse("anchors", f'needs an entry with "counts_as": "{kind}"')
    return tuple(anchors)


def _test_labels(table: _Table, labels: LabelRules) -> TestLabelRule:
    axis = table.text("axis")
    if not _AXIS_NAME.fullmatch(axis) or labels.axis(axis) is not None:
        table.refuse("axis", f"{axis!r} is not a free label name")
    command = table.texts("command")
    if "command" in table and (not command or not command[0]):
        table.refuse("command", "must name a program")
    table.done()
    return TestLabelRule(axis, command)


# ---------------------------------------------------------------------- reading JSON strictly


def _object(pairs: list[tuple[str, Any]], file: str) -> dict[str, Any]:
    found = dict(pairs)
    if len(found) != len(pairs):
        twice = next(key for i, (key, _v) in enumerate(pairs) if key in dict(pairs[:i]))
        raise SettingsError(file, twice, "is there twice")
    return found


_REQUIRED: Any = object()


class _Table:
    """A JSON object of which every key must be taken."""

    def __init__(self, raw: object, where: str, file: str) -> None:
        self._file, self._where = file, where
        if not isinstance(raw, dict):
            raise SettingsError(file, where, "must be an object")
        self._raw = raw
        self._taken: set[str] = set()

    def __contains__(self, key: str) -> bool:
        return key in self._raw

    def _key(self, key: str) -> str:
        return ".".join(part for part in (self._where, key) if part)

    def refuse(self, key: str, reason: str) -> None:
        raise SettingsError(self._file, self._key(key), reason)

    def done(self) -> None:
        for key in self._raw:
            if key not in self._taken:
                self.refuse(key, "is not a known key")

    def unused(self, key: str, when: bool) -> None:
        """Known, and not looked at."""
        if when:
            self._taken.add(key)

    def _take(self, key: str, default: Any, kind: type, name: str) -> Any:
        self._taken.add(key)
        value = self._raw.get(key, default)
        if value is _REQUIRED:
            self.refuse(key, "is missing")
        # bool is an int in Python, and not in JSON.
        if key in self._raw and (not isinstance(value, kind) or (kind is int and isinstance(value, bool))):
            self.refuse(key, f"must be {name}")
        return value

    def text(self, key: str, default: Any = _REQUIRED) -> str:
        value = self._take(key, default, str, "text")
        if key in self._raw and not value.strip():
            self.refuse(key, "must not be empty")
        if "\0" in value:
            self.refuse(key, "holds a NUL character")
        return value

    def line(self, key: str, default: Any) -> str:
        value = self.text(key, default)
        if value != value.strip() or "\n" in value or "\r" in value:
            self.refuse(key, "must be one line without spaces around it")
        return value

    def integer(self, key: str, default: int) -> int:
        return self._take(key, default, int, "a whole number")

    def boolean(self, key: str, default: bool) -> bool:
        return self._take(key, default, bool, "true or false")

    def choice(self, key: str, allowed: tuple[str, ...], default: Any = _REQUIRED) -> str:
        value = self.text(key, default)
        if value not in allowed:
            self.refuse(key, "must be " + " or ".join(allowed))
        return value

    def inner_path(self, key: str, default: str | None) -> str:
        """A path inside the project's root, "" when the default is."""
        value = self.text(key, _REQUIRED if default is None else default)
        if not value:
            return value
        parts = PurePosixPath(value).parts
        if PurePosixPath(value).is_absolute() or ".." in parts or not parts:
            self.refuse(key, "must be a path inside root, without ..")
        if any(part.lower() == ".git" for part in parts):
            self.refuse(key, "must not be in .git")
        return str(PurePosixPath(value))

    def table(self, key: str) -> _Table:
        return _Table(self._take(key, {}, dict, "an object"), self._key(key), self._file)

    def tables(self, key: str) -> list[_Table]:
        entries = self._take(key, [], list, "a list")
        return [_Table(entry, f"{self._key(key)}[{i}]", self._file) for i, entry in enumerate(entries)]

    def texts(self, key: str) -> tuple[str, ...]:
        entries = self._take(key, [], list, "a list")
        if any(not isinstance(entry, str) or "\0" in entry for entry in entries):
            self.refuse(key, "must be a list of text")
        return tuple(entries)

    def texts_by_name(self, key: str) -> dict[str, str]:
        entries = self._take(key, {}, dict, "an object")
        if any(not isinstance(value, str) or not value.strip() for value in entries.values()):
            self.refuse(key, "must have text as its values")
        return dict(entries)
