"""What changed in each ticket of a database, for the page that shows a ticket's history.

A write notes the ticket before its first change and compares it with what it left. One row is one
field, or one entry that a list gained or lost. Of a text only the fact is kept. Nobody is named,
as a board does not know who runs a command. A board of files has its Git history instead.
"""

from __future__ import annotations

import dataclasses
from collections.abc import Iterable, Iterator, Mapping, Sequence
from datetime import datetime, timezone
from typing import TYPE_CHECKING, Any

from sessionbay_tasks.export import Stored
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.ticket_file import author_text

if TYPE_CHECKING:
    from sessionbay_tasks.database import Transaction

CREATED, MEMBERS, TEXT = "created", "members", "body"
#: How many rows an answer has at most.
NEWEST = 200
_VALUES = ("title", "type", "priority", "status", "component", "effort", "related", "classification")
_LISTS = ("depends_on", "labels", "allowed_models", "replaced_by")
_COLUMNS = ("ticket_id", "revision", "position", "at", "action", "field", "old", "new")

#: The action of the rows that tell which files a board was filled from: what such a file holds in ``field``, and the
#: digest of its text in ``new``. They are no changes, and come before the first revision.
_TAKEN_IN = "file"

#: A field with its old and its new value.
Row = tuple[str, str, str]
#: The ticket that a file is of, and what it holds of it.
FileKey = tuple[str, str]


@dataclasses.dataclass(frozen=True)
class Log:
    """All of it, for a board that is made again."""

    since: str
    rows: tuple[tuple[Any, ...], ...]


def differences(ids: TicketIds, before: Stored, after: Stored) -> Iterator[Row]:
    for name in _VALUES:
        old, new = (_word(getattr(one.ticket, name)) for one in (before, after))
        if old != new:
            yield name, old, new
    for name in _LISTS:
        yield from _entries(name, getattr(before.ticket, name), getattr(after.ticket, name))
    yield from _entries(MEMBERS, before.members, after.members)
    if before.ticket.body != after.ticket.body and (
        author_text(ids, before.ticket)[0] != author_text(ids, after.ticket)[0]
    ):
        yield TEXT, "", ""


def _word(value: Any) -> str:
    return str(getattr(value, "value", value))


def _entries(name: str, old: Sequence[str], new: Sequence[str]) -> Iterator[Row]:
    """What went and what came. With neither, only the order is another one."""
    if old == new:
        return
    changed = [(name, entry, "") for entry in old if entry not in new] + [(name, "", entry) for entry in new if entry not in old]
    yield from changed or [(name, "", "")]


def add(
    tx: Transaction, ids: TicketIds, action: str, before: Mapping[str, Stored | None], after: Iterable[Stored]
) -> None:
    now = _now()
    for one in after:
        old = before.get(one.ticket.id)
        rows = differences(ids, old, one) if old is not None else [(CREATED, "", "")]
        for position, row in enumerate(rows):
            _insert(tx, (one.ticket.id, one.revision, position, now, action, *row))


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _insert(tx: Transaction, values: Sequence[Any]) -> None:
    tx.execute(
        f"INSERT INTO ticket_changes ({', '.join(_COLUMNS)}) VALUES ({', '.join('?' * len(_COLUMNS))})", values
    )


def _since(tx: Transaction) -> str:
    (at,) = tx.execute("SELECT at FROM change_log_start").fetchone()
    return at if "T" in at else at.replace(" ", "T") + "Z"  # as a database writes its own time


def read(tx: Transaction, ticket_id: str) -> dict[str, Any]:
    """The changes of a ticket, the newest first. ``since`` is when the board began to note
    them, None if the ticket was made after that."""
    found = tx.execute(
        "SELECT at, action, field, old, new FROM ticket_changes WHERE ticket_id = ? AND action <> ? "
        "ORDER BY revision DESC, position",
        (ticket_id, _TAKEN_IN),
    ).fetchmany(NEWEST + 1)
    whole = tx.execute(
        "SELECT 1 FROM ticket_changes WHERE ticket_id = ? AND field = ?", (ticket_id, CREATED)
    ).fetchone()
    return {
        "ticket_id": ticket_id, "since": None if whole else _since(tx), "truncated": len(found) > NEWEST,
        "changes": [dict(zip(("at", "action", "field", "old", "new"), tuple(row))) for row in found[:NEWEST]],
    }


def note_files(tx: Transaction, digests: Mapping[FileKey, str]) -> None:
    """Keep which files this board and its files had in common last, for the way back to them."""
    tx.execute("DELETE FROM ticket_changes WHERE action = ?", (_TAKEN_IN,))
    now = _now()
    for position, ((ticket_id, what), digest) in enumerate(digests.items()):
        _insert(tx, (ticket_id, 0, position, now, _TAKEN_IN, what, "", digest))


def noted_files(tx: Transaction) -> dict[FileKey, str]:
    """Empty for a board that came from elsewhere, or was filled before this was noted."""
    return {
        (ticket_id, what): digest for ticket_id, what, digest in
        tx.execute("SELECT ticket_id, field, new FROM ticket_changes WHERE action = ?", (_TAKEN_IN,))
    }


def whole(tx: Transaction) -> Log:
    rows = tx.execute(f"SELECT {', '.join(_COLUMNS)} FROM ticket_changes ORDER BY ticket_id, revision, position")
    return Log(_since(tx), tuple(tuple(row) for row in rows))


def take(tx: Transaction, log: Log) -> None:
    """Into a board that is made again, and so has none of its own yet."""
    tx.execute("UPDATE change_log_start SET at = ?", (log.since,))
    for row in log.rows:
        _insert(tx, row)
