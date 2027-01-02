"""Sending what waits to the private repository of a board, and the owner's word about it.

A pass never judges whose a commit is. It knows the one commit that has to be there, and the
ids of all commits that it ever sent. Anything else on the branch stops it until the owner
names what is there. So nothing of others is overwritten, and an old copy of a database
cannot publish over a newer one.
"""

from __future__ import annotations

import dataclasses
import json
import shlex
import re
import shutil
import stat
import time
from collections.abc import Iterable, Iterator, Sequence
from contextlib import contextmanager
from pathlib import Path

from sessionbay_tasks import backups, export, projects, publish_process
from sessionbay_tasks import publication_state as state
from sessionbay_tasks.database import Transaction
from sessionbay_tasks.errors import BoardError, ProjectChoiceError
from sessionbay_tasks.projects import Places, Registry
from sessionbay_tasks.publication_address import same_repository
from sessionbay_tasks.publication_git import (
    DISK, FAILURES, MOVED, SLOW, NOT_PRIVATE, Commit, Failure, LocalFailure, Look, Repository, remotes_of,
    throw_away,
)
from sessionbay_tasks.settings import SQLITE, Project, Publish
from sessionbay_tasks.sqlite_backend import SqliteBackend

#: How often one pass looks again after it found that an answer was lost.
_LOOKS = 5
#: How long a command that gives the project another board waits for a pass on the old one.
_WAIT_SECONDS = 30.0
_TITLE_LENGTH = 200
#: The last line of a commit whose files are the whole board of one moment. Only such a one is restored.
COMPLETE = "Complete: yes"
#: How the folders for what is only looked at begin.
SCRATCH = "look-"
#: A folder is deleted later only with exactly this file in it, whatever its name is.
_MARK, _MARKED = ".sessionbay-scratch", "Made by SessionBay for one look, and deleted after it.\n"
_SCRATCH_NAME = re.compile(rf"{SCRATCH}[a-z0-9_]{{8}}")
_OLD_SECONDS = 2 * 60 * 60


class Stop(Exception):
    """What only the owner can end. The text says what to do."""


class NotAccepted(Exception):
    """The settings name an address that the owner did not accept with a command."""


def repository_path(project: Project) -> Path:
    return folder_of(project) / "repository.git"


def folder_of(project: Project) -> Path:
    """What publishing keeps beside the database, and as long as it."""
    return project.sqlite_path.with_suffix(".publish")


@contextmanager
def not_meanwhile(project: Project) -> Iterator[None]:
    """Hold the lock of publishing until the settings name another board: a pass that runs has ended then, and
    the next one finds the new board. So nothing is sent that the owner leaves behind. It comes before the lock of
    the settings, as in ``project publish``."""
    if not project.sqlite_path.parent.is_dir():  # all is lost, and with it what could be sent
        yield
        return
    with publish_process.turn(folder_of(project), wait=True, seconds=_WAIT_SECONDS):
        yield


def _refuse_own_places(remote: Path | None, owners: Iterable[Project]) -> None:
    """What lies beside a database is the program's: it makes and deletes things in there."""
    for owner in owners:
        for folder in (folder_of(owner), backups.folder_of(owner)) if owner.backend == SQLITE else ():
            if remote is not None and _is_in(remote, folder):
                raise Stop(f"This repository is in {folder}, where SessionBay keeps its own files. Tickets need one elsewhere")


def failure_text(project: Project, kind: str) -> str:
    """In our own words, never in Git's."""
    remote = project.publish.remote if project.publish is not None else "ADDRESS"
    return FAILURES[kind].format(check=f"git ls-remote {shlex.quote(remote)}", name=project.name)


def _accept_hint(name: str) -> str:
    return f"Look at it with: sessionbay taskctl project publish {name}"


# ---------------------------------------------------------------------- the address


def check_address(repository: Repository, project: Project, *, vouched: bool) -> None:
    """Refuse one that Git would change, that is the project's own, or that others can read."""
    remote = repository.publish.remote
    if repository.addresses() != {remote}:
        raise Stop(
            "Your Git configuration changes this address (url.<base>.insteadOf, or pushInsteadOf). Write the one "
            f"that Git really uses: sessionbay taskctl project publish {project.name} --remote ADDRESS"
        )
    if repository.publish.local_path is not None and _is_in(repository.publish.local_path, project.root):
        raise Stop("This repository is in the project's own folder. Tickets need one elsewhere")
    _refuse_own_places(repository.publish.local_path, [project])
    try:
        is_own = any(same_repository(remote, own) for own in remotes_of(project.root))
    except OSError:
        raise Failure(DISK) from None
    if is_own:
        raise Stop(
            "This is the project's own repository. Tickets need one of their own: "
            f"sessionbay taskctl project publish {project.name} --remote ADDRESS"
        )
    public = repository.is_public()
    if public:
        raise Stop("Anybody can read this repository. Make it private, or name another one")
    if public is None and not vouched:
        repository.look()  # fails with the true reason if nobody answers at all
        raise Failure(NOT_PRIVATE)


def _is_in(path: Path, folder: Path) -> bool:
    return path.resolve().is_relative_to(folder.resolve())


# ---------------------------------------------------------------------- a pass


@dataclasses.dataclass(frozen=True)
class _Snapshot:
    """The board and its queue at one moment."""

    board: str
    state: state.State
    queue: Sequence[state.Entry]
    stored: Sequence[export.Stored]


def run_pass(backend: SqliteBackend) -> None:
    """Send what waits. What came of it is in the database. Hold the lock of the passes."""
    project = backend.project
    _remove_leftovers(folder_of(project))
    if project.publish is None:
        return
    for attempt in (1, 2):
        try:
            _send(backend)
            return
        except NotAccepted:
            return  # every answer works it out anew
        except Stop as stop:
            return _note(backend, stopped=str(stop), failure="")
        except LocalFailure as failure:
            if attempt == 2:
                return _note(backend, failure=failure.kind, stopped="")
            throw_away(repository_path(project))
        except Failure as failure:
            return _note(backend, failure=failure.kind, stopped="")


def _remove_leftovers(folder: Path) -> None:
    """Copies of tickets that a command left which was cut off long ago."""
    for path in folder.glob(f"{SCRATCH}*"):
        if _SCRATCH_NAME.fullmatch(path.name) and _is_old_scratch(path):
            shutil.rmtree(path, ignore_errors=True)


def mark_scratch(folder: Path) -> None:
    """Before anything else is in there."""
    (folder / _MARK).write_text(_MARKED, encoding="ascii")


def _is_old_scratch(path: Path) -> bool:
    try:
        found, mark = path.lstat(), path / _MARK
        return (
            stat.S_ISDIR(found.st_mode) and time.time() - found.st_mtime > _OLD_SECONDS
            and stat.S_ISREG(mark.lstat().st_mode) and mark.read_bytes() == _MARKED.encode("ascii")
        )
    except OSError:
        return False


def _note(backend: SqliteBackend, *, failure: str, stopped: str) -> None:
    """In place of what the last attempt left, so nothing outlives its cause."""
    with backend.publication_write() as tx:
        since = state.read(tx).failing_since or state.now()
        state.change(
            tx, failure=failure, stopped=stopped, failing_since=since if failure or stopped else "",
            tried_at=state.now(),
        )


def note_slow(backend: SqliteBackend) -> None:
    """For a command that Git held up before it came to a pass."""
    _note(backend, failure=SLOW, stopped="")


def _snapshot(backend: SqliteBackend) -> _Snapshot | None:
    """Queue what no write queued, and read all in the same transaction, so that no write comes
    between the two. None if there is nothing to do."""
    project = backend.project
    with backend.publication_write() as tx:
        if state.read(tx).target != project.publish.target:
            raise NotAccepted
        state.catch_up(tx, project)
        found = state.queue(tx)
        if not found:
            state.change(tx, seen=project.digest, failure="", stopped="", failing_since="")
            return None
        return _Snapshot(tx.board, state.read(tx), found, backend.stored(tx))


def _send(backend: SqliteBackend) -> None:
    repository = None
    for _look in range(_LOOKS):
        now = _snapshot(backend)
        if now is None:
            break
        if repository is None:
            repository = Repository(repository_path(backend.project), backend.project.publish)
            _check_target(backend)
            check_address(repository, backend.project, vouched=now.state.vouched == now.state.target)
        tip = _real_tip(repository.look())
        if tip != now.state.expected:
            _take_lost_answer(backend, now, tip)
            continue
        _push(backend, repository, now)
        break
    else:
        raise Failure(MOVED)
    if repository is not None:
        repository.tidy()
        _snapshot(backend)  # so that the daemon knows that nothing is left


def _check_target(backend: SqliteBackend) -> None:
    """Again before each pass: a folder can lead to another repository since the acceptance."""
    try:
        backend.check_target()
    except ProjectChoiceError as error:
        raise Stop(str(error)) from None
    except OSError:
        raise Failure(DISK) from None


def _real_tip(look: Look) -> str:
    if look.leads_to:
        raise Stop(
            f"This branch only points to {look.leads_to}, and a push would move that one too. Make a real branch, "
            "or name another one"
        )
    return look.tip


def _take_lost_answer(backend: SqliteBackend, now: _Snapshot, tip: str) -> None:
    """A commit of ours that arrived, though no answer said so."""
    with backend.publication_read() as tx:
        commits = state.chain(tx, tip, now.state.expected) if tip else None
        back = state.came_back(tx, commits) if commits else []
    hint = _accept_hint(backend.project.name)
    if not commits:
        raise Stop(
            (f"The branch is at commit {tip[:12]}, which this board did not send" if tip else "The branch is gone")
            + f". Nothing is sent until you accept that. {hint}"
        )
    if back:
        names = ", ".join(f"whole board {one.change}" if one.whole else f"change {one.change}" for one in reversed(back))
        raise Stop(
            f"An old push arrived late and brought back what was dropped or replaced: {names}. It is in the "
            f"repository now. {hint}"
        )
    _confirm(backend, now.state, commits)


def _confirm(backend: SqliteBackend, before: state.State, commits: Sequence[state.Sent]) -> None:
    """The commits, the newest first, were found there."""
    with backend.publication_write() as tx:
        _are_there(tx, before, commits)


def _are_there(tx: Transaction, before: state.State, commits: Sequence[state.Sent]) -> None:
    now, tip = state.read(tx), commits[0].commit
    if (now.target, now.expected) != (before.target, before.expected):
        return
    state.remove_changes(tx, [one.change for one in commits])
    at = state.now()
    state.change(
        tx, expected=tip, confirmed_commit=tip, confirmed_change=max(one.covers for one in commits), confirmed_at=at,
        tried_at=at, failure="", stopped="", failing_since="",
    )


def _push(backend: SqliteBackend, repository: Repository, now: _Snapshot) -> None:
    base = now.state.expected
    if base:
        repository.fetch(base)
    plan = _commits(backend.project, now)
    ids = repository.build(base, [commit for _number, _whole, commit in plan])
    commits = [
        state.Sent(commit, parent, number, whole, now.state.changes if whole else number)
        for commit, parent, (number, whole, _commit) in zip(ids, [base, *ids], plan)
    ]
    with backend.publication_write() as tx:
        state.store_push(tx, now.state.target, base, commits)
    answer = repository.push(ids[-1], base)
    if answer.clear:
        _settle(backend, now, commits, arrived=answer.arrived)
    if not answer.arrived:
        raise Failure(answer.failure)
    repository.keep(ids[-1])


def _settle(backend: SqliteBackend, now: _Snapshot, commits: Sequence[state.Sent], *, arrived: bool) -> None:
    """Note a push's own answer at once and in one transaction, also if the settings or the
    project's name have changed since: what is known to be there must not be forgotten."""
    with backend.publication_settle(now.board) as tx:
        state.end_push(tx, now.state.target, now.state.expected, commits[-1].commit)
        if arrived:
            _are_there(tx, now.state, commits[::-1])
        else:
            state.forget_refused(tx, commits)


def _commits(project: Project, now: _Snapshot) -> list[tuple[int, bool, Commit]]:
    """One for each change, in order, with its number and whether it is the whole board."""
    changes: dict[int, list[state.Entry]] = {}
    for entry in now.queue:
        changes.setdefault(entry.change, []).append(entry)
    made = [(number, entries[0].action == state.WHOLE, _commit(project, now, entries))
            for number, entries in changes.items()]
    is_known = now.state.expected != "" and now.state.expected == now.state.confirmed_commit
    if now.queue[0].ticket_id and not is_known:
        number, whole, first = made[0]
        files = {**first.files, export.BOARD: _first_settings(project, now)}
        made[0] = (number, whole, dataclasses.replace(first, files=files))
    number, whole, last = made[-1]
    last = dataclasses.replace(last, message=f"{last.message}{COMPLETE}\n")
    made[-1] = (number, whole, last)
    if not whole:  # what describes all tickets has to fit those that are there then
        head = export.head_files(project, now.board, now.stored, now.state.changes)
        made[-1] = (number, whole, dataclasses.replace(last, files={**last.files, **head}))
    return made


def _first_settings(project: Project, now: _Snapshot) -> str:
    """For a ticket that comes first on a branch where its settings may not be. They are the next
    ones that are sent, or those in force, and never older ones: those can hold what the owner
    has dropped."""
    first = now.queue[0]
    following = next((entry.fields for entry in now.queue if entry.action == state.SETTINGS), None)
    if following is None:
        return export.board_json(project, now.board, tickets=first.tickets, change=first.change)
    return export.with_numbers(following, tickets=first.tickets, change=first.change)


def _commit(project: Project, now: _Snapshot, entries: Sequence[state.Entry]) -> Commit:
    first, number = entries[0], entries[0].change
    if first.action == state.WHOLE:
        number = now.state.changes
        files = export.whole_board(project, now.board, now.stored, number)
        return Commit(_message(f"Whole board at change {number}", number, now.board), first.at, files, export.OURS)
    if first.action == state.SETTINGS:
        return Commit(_message("Settings", number, now.board), first.at, {export.BOARD: first.fields})
    files: dict[str, str] = {}
    for entry in entries:
        files |= export.ticket_files(entry.ticket_id, entry.fields, entry.document)
    subject = f"{len(entries)} tickets {first.action}"
    if len(entries) == 1:
        subject = f"{first.ticket_id} {first.action}: {json.loads(first.fields)['title']}"
    return Commit(_message(subject, number, now.board), first.at, files)


def _message(subject: str, change: int, board: str) -> str:
    line = " ".join(subject.split())[:_TITLE_LENGTH]
    return f"{line}\n\nChange: {change}\n{_board_line(board)}\n"


def _board_line(board: str) -> str:
    return f"Board: {board}"


# ---------------------------------------------------------------------- the owner's word


@dataclasses.dataclass(frozen=True)
class Wish:
    """What ``project publish`` was given. None is what is there already."""

    remote: str | None = None
    branch: str | None = None
    private: bool = False
    #: The commit that the owner saw there, "none" for no branch.
    onto: str | None = None
    drop: int | None = None


NONE = "none"


def wished(places: Places, name: str, wish: Wish) -> tuple[Project, Project, str]:
    """The project as it is and as it would be, and the text of its settings then."""
    registry = Registry.read(places)
    project = registry.choose(name, Path.cwd())
    if project.backend != SQLITE:
        raise BoardError(
            f"the board of {name} is in files, which go wherever its repository goes. Only a database can be "
            f"published: sessionbay taskctl project import {name}"
        )
    before = project.publish
    remote = wish.remote or (before.remote if before is not None else None)
    if remote is None:
        raise ProjectChoiceError("say where to publish it: --remote ADDRESS")
    branch = wish.branch or (before.branch if before is not None else "main")
    changed, text = projects.published_settings(project, places, {"remote": remote, "branch": branch})
    dataclasses.replace(registry, projects={**registry.projects, name: changed}).refuse_twins(changed, publishes=True)
    projects.check_places(changed, places)
    try:
        _refuse_own_places(changed.publish.local_path, [*registry.projects.values(), changed])
    except Stop as stop:
        raise BoardError(str(stop)) from None
    return project, changed, text


def rehearse(places: Places, name: str, wish: Wish, scratch: Path) -> dict[str, object]:
    """What is there and what would become of it. Nothing is changed; *scratch* is an empty
    folder for the commits that are looked at."""
    project, changed, _text = wished(places, name, wish)
    backend = projects.open_backend(project, places)
    repository = Repository(scratch / "repository.git", changed.publish)
    with backend.publication_read() as tx:
        board, now, waiting, pushes = tx.board, state.read(tx), state.queue(tx), state.open_pushes(tx)
        _check_drop(now, wish.drop)
        sent_there = {push.tip: {one.change for one in state.chain(tx, push.tip, push.base) or ()} for push in pushes}
    problem, private = "", wish.private or now.vouched == changed.publish.target
    try:
        check_address(repository, changed, vouched=private)
    except Stop as stop:
        problem = str(stop)
    except Failure as failure:
        problem = _told(changed, failure)
    answer: dict[str, object] = {
        "name": name, "remote": changed.publish.remote, "branch": changed.publish.branch,
        "problem": problem, "waiting": _waiting(waiting, wish.drop, set()),
        "whole_board_waits": bool(now.gap_at) or any(entry.action == state.WHOLE for entry in waiting),
        "open_pushes": [
            {"remote": json.loads(push.target)[0], "branch": json.loads(push.target)[1], "since": push.since,
             "changes": sorted(sent_there[push.tip]), "count": push.count}
            for push in pushes
        ],
    }
    if problem:
        return answer | {"ok": False, "there": None, "command": None}
    try:
        there, arrived = _describe(repository, backend, board)
    except Stop as stop:
        return answer | {"ok": False, "problem": str(stop), "there": None, "command": None}
    except Failure as failure:
        return answer | {"ok": False, "problem": _told(changed, failure), "there": None, "command": None}
    dropped = _dropped(waiting, wish.drop, arrived)
    left = [entry for entry in waiting if entry not in dropped and entry.change not in arrived]
    warnings = there.pop("warnings")
    concerned = _concerned(pushes, sent_there, dropped, changed.publish.target, there["commit"] or "")
    return answer | {
        "ok": True, "there": there, "waiting": _waiting(waiting, wish.drop, arrived),
        "warnings": [*warnings, *_can_arrive(concerned, sent_there, left)],
        "command": _command(name, wish, changed.publish, there["commit"] or NONE),
    }


def _told(project: Project, failure: Failure) -> str:
    return failure_text(project, failure.kind)


def _check_drop(now: state.State, drop: int | None) -> None:
    """Only what there is by now, so that nobody drops what they never saw."""
    if drop is not None and drop > now.changes:
        raise BoardError(f"there is no change {drop} yet, the last one is {now.changes}. Nothing was changed")


def _dropped(queue: Sequence[state.Entry], drop: int | None, arrived: set[int]) -> list[state.Entry]:
    """What the owner withdraws: what is there already can only be told as arrived."""
    return [
        entry for entry in queue
        if drop is not None and entry.change <= drop and entry.change not in arrived and entry.action != state.WHOLE
    ]


def _concerned(
    pushes: Sequence[state.OpenPush], sent: dict[str, set[int]], dropped: Sequence[state.Entry], target: str, base: str
) -> list[state.OpenPush]:
    """What was dropped can arrive at any address, and the rest only where its base is back."""
    gone = {entry.change for entry in dropped}
    return [push for push in pushes if sent[push.tip] & gone or (push.target, push.base) == (target, base)]


def _waiting(queue: Sequence[state.Entry], drop: int | None, arrived: set[int]) -> list[dict[str, object]]:
    dropped = _dropped(queue, drop, arrived)
    return [
        {
            "change": entry.change, "at": entry.at, "action": entry.action, "ticket_id": entry.ticket_id or None,
            "revision": entry.revision or None, "dropped": entry in dropped,
            "there_already": entry.change in arrived,
        }
        for entry in queue if entry.action != state.WHOLE
    ]


def _describe(repository: Repository, backend: SqliteBackend, board: str) -> tuple[dict[str, object], set[int]]:
    """The newest commit there, and the numbers of our changes that have arrived."""
    tip = _real_tip(repository.look())
    if not tip:
        return {"commit": None, "at": None, "subject": None, "replaced": [], "board": None, "warnings": []}, set()
    repository.fetch(tip)
    at, subject = repository.about(tip)
    warnings = []
    newest, history = repository.newest_with(_board_line(board), tip), repository.history(tip)
    with backend.publication_read() as tx:
        unknown = bool(newest) and state.sent(tx, newest) is None
        arrived = _arrived(tx, history)
    if unknown:
        warnings.append(
            f"Another copy of this board has published here (commit {newest[:12]}), and this one may be the older. "
            "What only the other one has will be gone from the newest commit"
        )
    named = _named_board(repository.file(tip, export.BOARD))
    if named is not None and named.get("board") != board:
        warnings.append(f"This is the board of project {named.get('project')!r}, and would be replaced")
    return {
        "commit": tip, "at": at, "subject": subject,
        "replaced": [path for path in repository.paths(tip) if path in export.OURS],
        "board": named.get("project") if named is not None else None, "warnings": warnings,
    }, arrived


def _arrived(tx: Transaction, history: Sequence[str]) -> set[int]:
    return {one.change for commit in history if (one := state.sent(tx, commit)) is not None}


def _named_board(data: bytes | None) -> dict[str, object] | None:
    try:
        found = json.loads(data) if data is not None else None
    except ValueError:
        return None
    return found if isinstance(found, dict) else None


def _can_arrive(
    pushes: Sequence[state.OpenPush], changes: dict[str, set[int]], queue: Sequence[state.Entry]
) -> list[str]:
    """What is withdrawn and can be on its way all the same. An acceptance replaces the whole
    board that waits, so an earlier one is withdrawn too."""
    waits = {entry.change for entry in queue if entry.action != state.WHOLE}
    return [
        f"A push of {push.since} to {' branch '.join(json.loads(push.target))} has no answer, and can still bring change(s) "
        f"{', '.join(map(str, sorted(gone)))} there. It cannot be called back: if a secret is in it, change the secret"
        for push in pushes if (gone := changes[push.tip] - waits)
    ]


def _command(name: str, wish: Wish, publish: Publish, onto: str) -> str:
    parts = [f"sessionbay taskctl project publish {name}", f"--remote {shlex.quote(publish.remote)}",
             f"--branch {shlex.quote(publish.branch)}"]
    parts += ["--private"] if wish.private else []
    parts += [f"--drop {wish.drop}"] if wish.drop is not None else []
    return " ".join([*parts, f"--onto {onto}", "--apply"])


def accept(places: Places, name: str, wish: Wish) -> dict[str, object]:
    """Take the owner's word, and then the settings, so that they never name an address for
    which the database is not ready. Hold the lock of the passes. A pass has to follow."""
    if wish.onto is None:
        raise ProjectChoiceError(
            f"--apply needs --onto with what is there now. Look first: sessionbay taskctl project publish {name}"
        )
    project, changed, _text = wished(places, name, wish)
    backend = projects.open_backend(project, places)
    target = changed.publish.target
    with backend.publication_read() as tx:
        vouched = wish.private or state.read(tx).vouched == target
    history = _checked_history(changed, wish.onto, vouched=vouched)
    with projects.registering(places):
        again, changed_now, text = wished(places, name, wish)
        if again != project or changed_now != changed:
            raise ProjectChoiceError(f"the settings of {name} have changed meanwhile. Nothing was done: run it again")
        with backend.publication_write() as tx:
            answer = _accepted(tx, target, history, wish, vouched=vouched)
        if changed != project:
            projects.replace_settings(places, name, text)
    return {"name": name, "remote": changed.publish.remote, "branch": changed.publish.branch, **answer,
            "restart": changed != project}


def _checked_history(project: Project, onto: str, *, vouched: bool) -> list[str]:
    """The commits that are there, the newest first, if the newest is the one named."""
    try:
        repository = Repository(repository_path(project), project.publish)
        check_address(repository, project, vouched=vouched)
        tip = _real_tip(repository.look())
        if onto != (tip or NONE):
            raise BoardError(
                (f"the branch is at commit {tip}" if tip else "there is no such branch") + ", which is not what --onto "
                f"names. Nothing was changed. {_accept_hint(project.name)}"
            )
        if not tip:
            return []
        repository.fetch(tip)
        repository.keep(tip)
        return repository.history(tip)
    except Stop as stop:
        raise BoardError(f"nothing was changed. {stop}") from None
    except LocalFailure:
        throw_away(repository_path(project))
        raise BoardError("nothing was changed: the local copy was damaged and is removed. Run it again") from None
    except Failure as failure:
        raise BoardError(f"nothing was changed. {_told(project, failure)}") from None


def _accepted(tx: Transaction, target: str, history: Sequence[str], wish: Wish, *, vouched: bool) -> dict[str, object]:
    before = state.read(tx)
    _check_drop(before, wish.drop)
    there = _arrived(tx, history)
    pushes = state.open_pushes(tx)
    sent = {push.tip: {one.change for one in state.chain(tx, push.tip, push.base) or ()} for push in pushes}
    dropped = _dropped(state.queue(tx), wish.drop, there)
    state.remove_changes(tx, there | {entry.change for entry in dropped})
    queue = state.queue(tx)
    base = history[0] if history else ""
    concerned = _concerned(pushes, sent, dropped, target, base)
    other = {} if before.target == target else {"confirmed_commit": "", "confirmed_change": 0, "confirmed_at": ""}
    number = state.add_whole_board(tx, before.gap_at or state.now())
    state.change(
        tx, target=target, vouched=target if vouched else "", expected=base, accepted_change=number, gap_at="",
        failure="", stopped="", failing_since="", seen="", **other,
    )
    return {
        "onto": base or NONE,
        "dropped": [{"change": entry.change, "ticket_id": entry.ticket_id or None, "action": entry.action,
                     "revision": entry.revision or None} for entry in dropped],
        "warnings": [
            *_can_arrive(concerned, sent, queue),
            *(["The commits at the earlier address stay there"] if before.target not in ("", target) else []),
        ],
    }


def switch_off(places: Places, name: str) -> bool:
    """Take the address out of the settings. False if there was none."""
    with projects.registering(places):
        project = Registry.read(places).choose(name, Path.cwd())
        if project.publish is None:
            return False  # another command was faster
        _project, text = projects.published_settings(project, places, None)
        projects.replace_settings(places, name, text)
        return True
