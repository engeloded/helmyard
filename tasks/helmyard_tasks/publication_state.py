"""What a published board still has to send, and what is known to have arrived.

It is in the board's own database, so a change and its place in the queue are one transaction.
There are three kinds of change: tickets that one write changed, the settings, and the whole
board, which holds nothing, as its content is the board at the moment it is sent. Only one
whole board waits at a time, and it is always sent last.

A commit's id is the only proof of what has arrived: it stands for the exact content and for
all that came before it. So each is stored before it is sent, and the rows stay.
"""

from __future__ import annotations

import dataclasses
import json
from collections.abc import Iterable, Sequence
from datetime import datetime, timezone

from helmyard_tasks import export
from helmyard_tasks.database import Transaction
from helmyard_tasks.settings import Project

WHOLE, SETTINGS = "whole board", "settings"


def now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


@dataclasses.dataclass(frozen=True)
class State:
    changes: int
    gap_at: str
    settings: str
    settings_by: int
    seen: str
    target: str
    vouched: str
    expected: str
    accepted_change: int
    confirmed_commit: str
    confirmed_change: int
    confirmed_at: str
    tried_at: str
    failure: str
    failing_since: str
    stopped: str


@dataclasses.dataclass(frozen=True)
class Entry:
    """One ticket of a change, or a change of the settings, or the whole board."""

    change: int
    at: str
    action: str
    ticket_id: str
    revision: int
    fields: str
    document: str
    #: How many the board had then.
    tickets: int = 0


@dataclasses.dataclass(frozen=True)
class OpenPush:
    target: str
    base: str
    tip: str
    count: int
    since: str


_FIELDS = tuple(field.name for field in dataclasses.fields(State))


def read(tx: Transaction) -> State:
    row = tx.execute(f"SELECT {', '.join(_FIELDS)} FROM publication").fetchone()
    state = State(**{name: row[name] for name in _FIELDS})
    # The step that made the table wrote the time as SQL does, in UTC too.
    gap = state.gap_at
    return state if not gap or "T" in gap else dataclasses.replace(state, gap_at=f"{gap.replace(' ', 'T')}Z")


def change(tx: Transaction, **values: str | int) -> None:
    if unknown := set(values) - set(_FIELDS):
        raise ValueError(f"no such field: {unknown}")
    tx.execute(f"UPDATE publication SET {', '.join(f'{name} = ?' for name in values)}", tuple(values.values()))


def queue(tx: Transaction) -> list[Entry]:
    """In the order in which it is sent."""
    names = [field.name for field in dataclasses.fields(Entry)]
    rows = tx.execute(f"SELECT {', '.join(names)} FROM queued_changes ORDER BY change, position")
    entries = [Entry(*(row[name] for name in names)) for row in rows]
    return sorted(entries, key=lambda entry: entry.action == WHOLE)


def pending(tx: Transaction) -> bool:
    return bool(read(tx).gap_at) or tx.execute("SELECT 1 FROM queued_changes").fetchone() is not None


# ---------------------------------------------------------------------- queueing


def _next(tx: Transaction) -> int:
    tx.execute("UPDATE publication SET changes = changes + 1")
    return read(tx).changes


def _add(tx: Transaction, entries: Iterable[Entry], first: int = 0) -> None:
    tickets = _tickets(tx)
    for position, entry in enumerate(entries, first):
        tx.execute(
            "INSERT INTO queued_changes (change, position, at, action, ticket_id, revision, fields, document, tickets)"
            " VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
            (entry.change, position, entry.at, entry.action, entry.ticket_id, entry.revision, entry.fields,
             entry.document, tickets),
        )


def add_tickets(tx: Transaction, action: str, tickets: Sequence[export.Stored]) -> None:
    number, at = _next(tx), now()
    _add(tx, (
        Entry(number, at, action, one.ticket.id, one.revision, export.ticket_json(one), one.ticket.body)
        for one in tickets
    ))


def add_whole_board(tx: Transaction, at: str) -> int:
    """In place of the one that waits, with a number of its own."""
    replaces = _waiting_board(tx)
    tx.execute("DELETE FROM queued_changes WHERE action = ?", (WHOLE,))
    number = _next(tx)
    if replaces and read(tx).settings_by == replaces:
        change(tx, settings_by=number)
    _add(tx, [Entry(number, at, WHOLE, "", 0, "", "")])
    return number


def note_gap(tx: Transaction) -> None:
    """A change that is not queued is only counted."""
    _next(tx)
    tx.execute("UPDATE publication SET gap_at = ? WHERE gap_at = ''", (now(),))


def settings_text(project: Project) -> str:
    return json.dumps([project.name, project.portable], ensure_ascii=False)


def catch_up(tx: Transaction, project: Project) -> None:
    """Queue what no write did: what a gap left out, and other settings. It comes before a
    write's own change, so that the settings are there before the tickets written under them."""
    state, settings = read(tx), settings_text(project)
    if state.gap_at:
        add_whole_board(tx, state.gap_at)
        change(tx, gap_at="")
    if state.settings == settings:
        return
    board = _waiting_board(tx)
    withdrawn = board != 0 and state.settings_by == board  # nothing but the board would have told the old ones
    if state.settings or not board:
        tell_settings(tx, _settings_now(tx, project), before=settings if withdrawn else state.settings)
        board = 0
    change(tx, settings=settings, settings_by=board, seen="")


def settings_only_in_board(tx: Transaction, project: Project) -> str:
    """The settings, if only the whole board that still waits tells them. It is sent last, so
    they have to go before a ticket that is written now. Else ""."""
    by = read(tx).settings_by
    return _settings_now(tx, project) if by and by == _waiting_board(tx) else ""


def tell_settings(tx: Transaction, text: str, *, before: str = "") -> None:
    """In a change of their own, with what :func:`settings_only_in_board` gave. The entry keeps
    the settings *before* it, under which the tickets that wait already were written."""
    _add(tx, [Entry(_next(tx), now(), SETTINGS, "", 0, text, before or read(tx).settings)])
    change(tx, settings_by=0)


def withdraw_settings(tx: Transaction, project: Project, whole_board: int) -> None:
    """After a change of the settings was dropped, whose text must go nowhere: a ticket that was
    written under them gets the next ones, which are sent anyway."""
    following = next((entry for entry in queue(tx) if entry.action == SETTINGS), None)
    if following is not None:
        told = json.loads(following.fields)
        portable = json.dumps(told["settings"], sort_keys=True, ensure_ascii=False)
        tx.execute(
            "UPDATE queued_changes SET document = ? WHERE change = ? AND action = ?",
            (json.dumps([told["project"], portable], ensure_ascii=False), following.change, SETTINGS),
        )
        return
    settings = settings_text(project)
    if settings == read(tx).settings:  # still in force, and can be corrected until the board is sent
        change(tx, settings_by=whole_board)
        return
    tell_settings(tx, _settings_now(tx, project), before=settings)
    change(tx, settings=settings)


def tell_settings_first(tx: Transaction, project: Project, whole_board: int) -> None:
    """For a branch where the settings may not be: they go with the first change that waits, or
    if only the *whole_board* does, before a ticket that is written until it is sent."""
    state, waiting = read(tx), [entry for entry in queue(tx) if entry.action != WHOLE]
    if not state.settings or not waiting:
        change(tx, settings_by=whole_board if state.settings else 0)
        return
    withdrawn = state.settings_by == whole_board
    if not withdrawn:
        change(tx, settings_by=0)
    first = waiting[0]
    if first.action == SETTINGS:
        return
    # Written under those that the first change of them replaced.
    known = next((entry.document for entry in waiting if entry.action == SETTINGS), "" if withdrawn else state.settings)
    text = ""  # as they are when it is sent
    if known:
        name, portable = json.loads(known)
        text = _board_json(tx, dataclasses.replace(project, name=name, portable=portable), first.change, first.tickets)
    # The change keeps its number, by which it is known if it arrives by an old push.
    _add(tx, [Entry(first.change, first.at, SETTINGS, "", 0, text, known)], first=-1)


def _settings_now(tx: Transaction, project: Project) -> str:
    return _board_json(tx, project, read(tx).changes + 1, _tickets(tx))


def _board_json(tx: Transaction, project: Project, number: int, tickets: int) -> str:
    return export.board_json(project, tx.board, tickets=tickets, change=number)


def _tickets(tx: Transaction) -> int:
    (found,) = tx.execute("SELECT COUNT(*) FROM tickets").fetchone()
    return found


def _waiting_board(tx: Transaction) -> int:
    """The number of the whole board that waits, 0 for none."""
    found = tx.execute("SELECT change FROM queued_changes WHERE action = ?", (WHOLE,)).fetchone()
    return found[0] if found is not None else 0


# ---------------------------------------------------------------------- commits and pushes


@dataclasses.dataclass(frozen=True)
class Sent:
    commit: str
    parent: str
    change: int
    whole: bool
    #: The last change that it contains.
    covers: int


def sent(tx: Transaction, commit: str) -> Sent | None:
    row = tx.execute(
        "SELECT commit_id, parent, change, whole, covers FROM sent_commits WHERE commit_id = ?", (commit,)
    ).fetchone()
    return Sent(row[0], row[1], row[2], bool(row[3]), row[4]) if row is not None else None


def chain(tx: Transaction, tip: str, base: str) -> list[Sent] | None:
    """The commits of ours from *tip* down to *base*, which is not one of them. None if they do
    not lead there."""
    found: list[Sent] = []
    while tip != base:
        one = sent(tx, tip)
        if one is None:
            return None
        found.append(one)
        tip = one.parent
    return found


def store_push(tx: Transaction, target: str, base: str, commits: Sequence[Sent]) -> None:
    """Before it is sent. The commits are in their order."""
    for one in commits:
        if sent(tx, one.commit) is None:
            tx.execute(
                "INSERT INTO sent_commits (commit_id, parent, change, whole, covers) VALUES (?, ?, ?, ?, ?)",
                (one.commit, one.parent, one.change, int(one.whole), one.covers),
            )
    key = (target, base, commits[-1].commit)
    if tx.execute("SELECT 1 FROM open_pushes WHERE target = ? AND base = ? AND tip = ?", key).fetchone():
        tx.execute("UPDATE open_pushes SET count = count + 1 WHERE target = ? AND base = ? AND tip = ?", key)
    else:
        tx.execute("INSERT INTO open_pushes (target, base, tip, count, since) VALUES (?, ?, ?, 1, ?)", (*key, now()))


def end_push(tx: Transaction, target: str, base: str, tip: str) -> None:
    """One push has its own answer."""
    key = (target, base, tip)
    tx.execute("UPDATE open_pushes SET count = count - 1 WHERE target = ? AND base = ? AND tip = ?", key)
    tx.execute("DELETE FROM open_pushes WHERE count < 1")


def forget_refused(tx: Transaction, commits: Sequence[Sent]) -> None:
    """Commits that nobody has, unless another push of them can still arrive."""
    kept = {one.commit for push in open_pushes(tx) for one in chain(tx, push.tip, push.base) or ()}
    for one in commits:
        if one.commit not in kept:
            tx.execute("DELETE FROM sent_commits WHERE commit_id = ?", (one.commit,))


def open_pushes(tx: Transaction) -> list[OpenPush]:
    return [
        OpenPush(*row) for row in
        tx.execute("SELECT target, base, tip, count, since FROM open_pushes ORDER BY since, tip")
    ]


def came_back(tx: Transaction, commits: Sequence[Sent]) -> list[Sent]:
    """Those of commits that arrived whose change was withdrawn before they did."""
    waiting = {entry.change for entry in queue(tx)}
    accepted = read(tx).accepted_change
    return [
        one for one in commits
        if (one.change < accepted if one.whole else one.change not in waiting)
    ]


def remove_changes(tx: Transaction, numbers: Iterable[int]) -> None:
    for number in set(numbers):
        tx.execute("DELETE FROM queued_changes WHERE change = ?", (number,))
