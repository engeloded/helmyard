"""Making a lost or damaged board again, from a backup or from its published repository.

A restore never writes into a database that is there. It makes a new one under another name,
compares it with its source, marks the old one as replaced, and then lets the settings name the
new one. It is another board, with an id of its own, so nothing of it is published until the
owner has accepted what is in the repository.
"""

from __future__ import annotations

import json
import secrets
import tempfile
from collections.abc import Iterator, Sequence
from contextlib import contextmanager, nullcontext
from dataclasses import dataclass, field, replace
from pathlib import Path
from typing import Any

from sessionbay_tasks import backups, change_log, database, export, history, projects, publication_check, publish_process
from sessionbay_tasks import publication_state as state
from sessionbay_tasks.change_log import Log
from sessionbay_tasks.database import Busy, Database, Transaction
from sessionbay_tasks.errors import BoardError, ProjectChoiceError
from sessionbay_tasks.export import Stored
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.model import Classification, Effort, Priority, Ticket, TicketStatus, TicketType
from sessionbay_tasks.projects import Places, Registry
from sessionbay_tasks.publication_git import FAILURES, Failure, Repository
from sessionbay_tasks.publishing import COMPLETE, folder_of
from sessionbay_tasks.settings import SQLITE, VERSION, Project, Publish, parse_project
from sessionbay_tasks.sqlite_backend import SqliteBackend

#: The settings that a repository or a backup may give. Never a command or a path of a computer.
_TAKEN = ("components", "labels", "release", "files")
#: How long a restore waits for a pass that publishes the old board.
_WAIT_SECONDS = 30.0


class _Waiting(BoardError):
    pass


@dataclass(frozen=True)
class Wish:
    """What the owner asks for. *published* is a commit, or "" for the newest one."""

    backup: Path | None = None
    published: str | None = None
    #: Only without a settings file.
    root: Path | None = None
    remote: str | None = None
    branch: str | None = None
    leave_waiting: bool = False


@dataclass(frozen=True)
class _Source:
    #: What it is, in words.
    what: str
    project: str
    ids: TicketIds
    stored: list[Stored]
    #: The number of its last change.
    changes: int
    settings: dict[str, Any] = field(default_factory=dict)
    #: Those of a commit, to compare the new board with.
    files: dict[str, bytes | None] | None = None
    #: What was noted of the changes. A repository has none of it.
    log: Log | None = None


@dataclass(frozen=True)
class _Now:
    """The board that is there. Without *stored* it cannot be read, for that *reason*."""

    stored: list[Stored] | None = None
    waits: bool = False
    reason: str = ""


def backups_of(places: Places, name: str) -> dict[str, Any]:
    project = _with_database(places, name)
    folder = backups.folder_of(project)
    return {"name": name, "folder": str(folder), "backups": [
        {"file": str(one.path), "kind": one.kind, "at": one.at, "bytes": one.path.stat().st_size, "board": one.board}
        for one in backups.found_in(folder)
    ]}


def restore(places: Places, name: str, wish: Wish, *, apply: bool = False) -> dict[str, Any]:
    """Tell what a restore would change, or make it."""
    _check(wish)
    projects.require_name(name)
    project = _with_database(places, name) if wish.root is None else None
    alone = _not_published_meanwhile(project) if apply and project is not None else nullcontext()
    with alone, tempfile.TemporaryDirectory(prefix="sessionbay-restore-") as folder:
        scratch = Path(folder)
        if wish.backup is not None:
            source, publish = _from_backup(wish.backup, scratch), None
        else:
            publish = _address(places, name, project, wish)
            source = _from_repository(name, publish, wish.published, scratch)
        if project is not None and source.ids != project.ids:
            raise BoardError(
                f"{source.what} has ids like {source.ids.example}, and the settings of {name} say {project.ids.example}"
            )
        path = _new_place(places, name, project)
        if project is not None:
            target, text = projects.moved_settings(project, places, SQLITE, path)
        else:
            target, text = _new_settings(places, name, wish.root, path, source, publish)
        if apply:
            now = _apply(places, project, target, text, source, leave_waiting=wish.leave_waiting)
        else:
            _check_target(places, project, target)
            _make(scratch / "rehearsal.db", target, source)
            now = _look(project) if project is not None else None
    return _answer(places, project, target, text, source, now, wish, apply=apply)


@contextmanager
def _not_published_meanwhile(project: Project) -> Iterator[None]:
    """Hold the lock of publishing until the settings name the new board: a pass that runs has
    ended then, and the next one finds the new board. So nothing is sent that the owner leaves
    behind. It comes before the lock of the settings, as in ``project publish``."""
    if not project.sqlite_path.parent.is_dir():  # all is lost, and with it what could be sent
        yield
        return
    with publish_process.turn(folder_of(project), wait=True, seconds=_WAIT_SECONDS):
        yield


def _check(wish: Wish) -> None:
    if (wish.backup is None) == (wish.published is None):
        raise ProjectChoiceError("say what to restore from: either --backup FILE or --published [COMMIT]")
    if wish.backup is not None and (wish.remote or wish.branch):
        raise ProjectChoiceError("--remote and --branch go with --published")


def _with_database(places: Places, name: str) -> Project:
    registry = Registry.read(places)
    if name not in registry.names:
        raise ProjectChoiceError(
            f"there is no project {name!r}. If its settings are lost too, give its folder with --root FOLDER"
        )
    project = registry.choose(name, Path.cwd())
    if project.backend != SQLITE:
        raise BoardError(f"the tickets of {name} are in files, which their own repository keeps: {project.tasks_dir}")
    return project


def _new_place(places: Places, name: str, project: Project | None) -> Path:
    folder = project.sqlite_path.parent if project is not None else places.boards
    return folder / f"{name}.{secrets.token_hex(4)}.db"


# ---------------------------------------------------------------------- the two sources


def _from_backup(path: Path, scratch: Path) -> _Source:
    copy = scratch / "backup.db"
    backups.take(path.absolute(), copy)
    owner, prefix, width = database.identity(copy)
    project = Project(owner, Path("/"), TicketIds(prefix, width), SQLITE, sqlite_path=copy)
    with Database(copy, project).adoptable() as tx:  # which upgrades an older one
        if broken := database.broken_parts(tx):
            raise BoardError(f"the backup {path} is damaged: {'; '.join(broken[:3])}")
        known = state.read(tx)
        settings = json.loads(known.settings)[1] if known.settings else "{}"
        return _Source(
            f"the backup {path}", owner, project.ids, SqliteBackend(copy, project).stored(tx), known.changes,
            json.loads(settings), log=change_log.whole(tx),
        )


def _address(places: Places, name: str, project: Project | None, wish: Wish) -> Publish:
    known = project.publish if project is not None else None
    branch = wish.branch or (known.branch if known is not None else "main")
    if wish.remote is None:
        if known is None:
            raise ProjectChoiceError("the settings name no repository: give it with --remote ADDRESS")
        return replace(known, branch=branch)
    given = {"remote": wish.remote, "branch": branch}
    if project is not None:
        return projects.published_settings(project, places, given)[0].publish
    raw = {"root": str(wish.root.resolve()), "backend": SQLITE, "sqlite": {"path": "/x.db"}, "publish": given}
    return parse_project(name, json.dumps(raw), file="--remote").publish


def _from_repository(name: str, publish: Publish, wanted: str, scratch: Path) -> _Source:
    try:
        repository = Repository(scratch / "repository.git", publish)
        if repository.addresses() != {publish.remote}:
            raise BoardError(
                "nothing was restored: your Git configuration changes this address. Give the one that Git uses with --remote"
            )
        tip = repository.look().tip
        if not tip:
            raise BoardError(f"there is no branch {publish.branch} in {publish.remote}")
        repository.fetch(tip)
        commit = _complete(repository, tip, wanted)
        files = repository.files(commit, export.OURS)
        at, _subject = repository.about(commit)
    except Failure as failure:
        text = FAILURES[failure.kind].format(check=f"git ls-remote '{publish.remote}'", name=name)
        raise BoardError(f"nothing was restored. {text}") from None
    what = f"commit {commit[:12]} of {at}" + ("" if commit == tip else f" (the newest one is {tip[:12]})")
    return _parsed(what, files)


def _complete(repository: Repository, tip: str, wanted: str) -> str:
    """Between the commits of one push the files are not those of one moment."""
    if not wanted:
        if found := repository.newest_complete(COMPLETE, tip):
            return found
        raise BoardError(f'no commit there has the line "{COMPLETE}", so none is known to hold a whole board')
    commit = repository.full_id(wanted)
    if commit not in repository.history(tip):
        raise BoardError(f"there is no commit {wanted} on the branch")
    if repository.newest_complete(COMPLETE, commit) != commit:
        raise BoardError(f'commit {wanted} has no line "{COMPLETE}": it may hold tickets of different moments')
    return commit


def _parsed(what: str, files: dict[str, bytes | None]) -> _Source:
    """Whatever is read wrongly here is found by the comparison with the new board."""
    try:
        texts = {name: data.decode("utf-8") for name, data in files.items()}
        head = json.loads(texts[export.BOARD])
        if head["format"] != export.FORMAT:
            raise BoardError(f"{what} has the form {head['format']}, and this SessionBay reads {export.FORMAT}")
        ids = TicketIds(head["prefix"], head["width"])
        stored = [
            _ticket(ids, texts, json.loads(text)) for name, text in texts.items() if name.startswith(f"{export.JSON}/")
        ]
        return _Source(
            what, head["project"], ids, sorted(stored, key=lambda one: one.ticket.number), head["change"],
            dict(head["settings"]), files,
        )
    except (LookupError, ValueError, TypeError, AttributeError) as exc:
        raise BoardError(f"{what} cannot be read as a board: {type(exc).__name__} {exc}") from exc


def _ticket(ids: TicketIds, texts: dict[str, str], fields: dict[str, Any]) -> Stored:
    ticket_id = fields["id"]
    return Stored(
        Ticket(
            id=ticket_id,
            title=fields["title"],
            type=TicketType(fields["type"]),
            priority=Priority(fields["priority"]),
            status=TicketStatus(fields["status"]),
            component=fields["component"],
            created=fields["created"],
            updated=fields["updated"],
            depends_on=tuple(fields["depends_on"]),
            effort=Effort(fields["effort"]),
            related=fields["related"],
            body=texts[f"{export.TICKETS}/{ticket_id}.md"],
            classification=Classification(fields["classification"]),
            labels=tuple(fields["labels"]),
            allowed_models=tuple(fields["allowed_models"]),
            replaced_by=tuple(fields.get("replaced_by", ())),
        ),
        fields["revision"],
        tuple(fields["members"]),
        texts.get(history.history_path(ids, Path("."), ticket_id).as_posix()),
    )


# ---------------------------------------------------------------------- the new board


def _new_settings(
    places: Places, name: str, root: Path, path: Path, source: _Source, publish: Publish | None
) -> tuple[Project, str]:
    """For a computer that has none."""
    raw = {
        "version": VERSION, "root": str(root.resolve()), "ids": {"prefix": source.ids.prefix, "width": source.ids.width},
        "backend": SQLITE, "sqlite": {"path": str(path)},
        **{key: source.settings[key] for key in _TAKEN if key in source.settings},
    }
    if publish is not None:
        raw["publish"] = {"remote": publish.remote, "branch": publish.branch}
    text = json.dumps(raw, indent=2, ensure_ascii=False) + "\n"
    return parse_project(name, text, file=str(places.file(name))), text


def _check_target(places: Places, project: Project | None, target: Project) -> None:
    registry = Registry.read(places)
    if project is None:
        if target.name in registry.names:
            raise ProjectChoiceError(
                f"there is a project {target.name!r} already: {places.file(target.name)}. Restore it without --root"
            )
        projects.refuse_linked_worktree(target)
        projects.refuse_database_beside(target, places)
    projects.check_places(target, places)
    registry.refuse_twins(target, new=project is None)
    projects.refuse_to_dirty(target, places, target.sqlite_path)


def _make(path: Path, target: Project, source: _Source) -> None:
    """The new database. It has its name only once it holds the same as the source."""
    def complete(unnamed: Path) -> None:
        backend = SqliteBackend(unnamed, target)
        by_id = {one.ticket.id: one for one in source.stored}
        try:
            backend.fill(
                [one.ticket for one in source.stored],
                {ticket_id: one.members for ticket_id, one in by_id.items() if one.members},
                {ticket_id: one.detail for ticket_id, one in by_id.items() if one.detail is not None},
                revisions={ticket_id: one.revision for ticket_id, one in by_id.items()}, changes=source.changes,
                log=source.log,
            )
        except (ValueError, TypeError) as exc:
            raise BoardError(f"{source.what} cannot be made a board: {exc}") from exc
        with Database(unnamed, target).read() as tx:
            wrong = database.broken_parts(tx)
            if source.files is not None:
                wrong += publication_check.check_restored(tx, target.portable, source.files)
            if backend.stored(tx) != source.stored:
                wrong.append("the new board holds something else than its source")
            if source.log is not None and change_log.whole(tx) != source.log:
                wrong.append("the new board has another log of changes than its source")
        if wrong:
            more = f", and {len(wrong) - 10} more" if len(wrong) > 10 else ""
            raise BoardError(f"{source.what} was not restored, as it is not sound: {'; '.join(wrong[:10])}{more}")

    if not database.make(path, target, complete):
        raise BoardError(f"there is a file at {path} already: run it again")


def _state(tx: Transaction, project: Project) -> _Now:
    waits = project.publish is not None and state.pending(tx)
    return _Now(SqliteBackend(project.sqlite_path, project).stored(tx), waits)


def _look(project: Project) -> _Now:
    try:
        with Database(project.sqlite_path, project).read_left() as tx:
            return _state(tx, project)
    except Busy:
        raise
    except (BoardError, ValueError, OSError) as exc:
        return _Now(reason=str(exc))


def _leave(project: Project, *, leave_waiting: bool) -> _Now:
    """Mark the old board, so that every program refuses it from now on. One that cannot be read
    stays as it is."""
    try:
        with Database(project.sqlite_path, project).write_left() as tx:
            now = _state(tx, project)
            if now.waits and not leave_waiting:
                raise _Waiting(_waits(project))
            database.mark_replaced(tx, project)
            return now
    except (Busy, _Waiting):
        raise
    except (BoardError, ValueError, OSError) as exc:
        return _Now(reason=str(exc))


def _waits(project: Project) -> str:
    return (
        f"changes of {project.name} wait to be published. Send them first with: sessionbay taskctl publish. "
        "Or leave them in the old database with --leave-waiting"
    )


def _apply(
    places: Places, project: Project | None, target: Project, text: str, source: _Source, *, leave_waiting: bool
) -> _Now | None:
    with projects.registering(places):
        if project is not None:
            projects.require_same_settings(project, places)
        _check_target(places, project, target)
        _make(target.sqlite_path, target, source)
        try:
            if project is None:
                projects.write_new_settings(places, target.name, text)
                return None
            now = _leave(project, leave_waiting=leave_waiting)
        except BaseException:
            target.sqlite_path.unlink(missing_ok=True)  # nobody knows it yet
            raise
        projects.replace_settings(places, target.name, text)
        return now


# ---------------------------------------------------------------------- what is told


def _answer(
    places: Places, project: Project | None, target: Project, text: str, source: _Source, now: _Now | None, wish: Wish,
    *, apply: bool,
) -> dict[str, Any]:
    blocks = [_waits(project)] if now is not None and now.waits and not wish.leave_waiting and not apply else []
    return {
        "name": target.name,
        "ok": not blocks,
        "applied": apply,
        "source": source.what,
        "source_project": source.project,
        "tickets": len(source.stored),
        "database": str(target.sqlite_path) if apply else None,
        "replaces": str(project.sqlite_path) if project is not None else None,
        "not_readable": now.reason or None if now is not None else None,
        "compared": _compared(now.stored, source.stored) if now is not None and now.stored is not None else None,
        "settings": json.loads(text) if project is None else None,
        "blocked_by": blocks,
        "notes": _notes(places, project, target, now, apply=apply, ok=not blocks),
    }


def _compared(now: Sequence[Stored], then: Sequence[Stored]) -> dict[str, list[str]]:
    old, new = ({one.ticket.id: replace(one, revision=0) for one in some} for some in (now, then))
    return {
        "only_now": [ticket_id for ticket_id in old if ticket_id not in new],
        "only_restored": [ticket_id for ticket_id in new if ticket_id not in old],
        "different": [ticket_id for ticket_id in new if ticket_id in old and old[ticket_id] != new[ticket_id]],
    }


def _notes(
    places: Places, project: Project | None, target: Project, now: _Now | None, *, apply: bool, ok: bool
) -> list[str]:
    notes = []
    if project is None:
        notes.append(
            "These settings are as they were last sent, or none if the board was never published, so they may be old: "
            f"look at them {'in ' + str(places.file(target.name)) if apply else 'before you go on'}"
        )
    if now is not None and now.waits and ok:
        notes.append("Changes that waited to be published stay in the old database alone")
    if not apply:
        return [*notes, "Nothing was changed", *(["The restore is made with --apply"] if ok else [])]
    if project is not None and project.sqlite_path.exists():
        notes.append(f"The old database stays at {project.sqlite_path}" + (
            ", and no command uses it any more" if now is not None and now.stored is not None else ", as it was"
        ))
    if project is not None:
        notes.append("The settings have changed: start an MCP server that runs again")
    if target.publish is not None:
        notes.append(
            "Nothing is published until you accept what is in the repository: "
            f"sessionbay taskctl project publish {target.name}"
        )
    return notes
