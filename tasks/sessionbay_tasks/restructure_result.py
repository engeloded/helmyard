"""A board as a restructuring finds it, and what comes out: the changed tickets and lists, what
is told about them, and the code that lets only what was looked at be done."""

from __future__ import annotations

import dataclasses
import hashlib
import json
from collections.abc import Iterable, Iterator, Mapping, Sequence
from typing import Any

from sessionbay_tasks import document_edit
from sessionbay_tasks.export import Stored
from sessionbay_tasks.model import Ticket
from sessionbay_tasks.restructure_plan import Change, Request
from sessionbay_tasks.settings import Project
from sessionbay_tasks.ticket_file import REPLACED_BY

#: The row of the table that holds a field. The text has none.
ROWS = {
    "title": "Title", "type": "Type", "priority": "Priority", "status": "Status", "component": "Component",
    "created": "Created", "updated": "Updated", "depends_on": "Depends On", "effort": "Effort", "related": "Related",
    "classification": "Classification", "labels": "Labels", "allowed_models": "Allowed Models",
    "replaced_by": REPLACED_BY,
}


@dataclasses.dataclass(frozen=True)
class Board:
    """One state of a board."""

    #: Where it is, so that an answer for one board is none for another.
    place: tuple[str, ...]
    stored: Mapping[str, Stored]
    next_number: int
    today: str
    #: What keeps the whole board from being known.
    problems: tuple[str, ...] = ()


@dataclasses.dataclass(frozen=True)
class Stale:
    """A field that is no longer what the caller saw."""

    id: str
    field: str
    now: str


@dataclasses.dataclass(frozen=True)
class Result:
    """What a plan makes of a board."""

    project: Project
    board: Board
    request: Request
    #: The tickets with other fields or another text, and the new ones, by id.
    tickets: Mapping[str, Ticket] = dataclasses.field(default_factory=dict)
    #: The lists of members that change, by the id of their Epic. An empty one goes.
    members: Mapping[str, tuple[str, ...]] = dataclasses.field(default_factory=dict)
    made: Mapping[str, str | None] = dataclasses.field(default_factory=dict)
    touched: frozenset[str] = frozenset()
    named: frozenset[str] = frozenset()
    dated: frozenset[str] = frozenset()
    needs_active: tuple[str, ...] = ()
    notes: tuple[str, ...] = ()
    problems: tuple[str, ...] = ()
    stale: tuple[Stale, ...] = ()

    @property
    def only_one_changed(self) -> bool:
        """Whether this is what ``update`` does too: a change of one single ticket."""
        operations = self.request.operations
        return all(isinstance(one, Change) for one in operations) and len(
            {self.project.ids.canonical(ticket) for one in operations for ticket in one.tickets}
        ) == 1

    def with_problems(self, problems: Iterable[str]) -> Result:
        return dataclasses.replace(self, problems=(*self.problems, *problems))

    def members_of(self, ticket_id: str) -> tuple[str, ...]:
        if ticket_id in self.members:
            return self.members[ticket_id]
        stored = self.board.stored.get(ticket_id)
        return stored.members if stored is not None else ()

    def after(self) -> dict[str, Ticket]:
        """All tickets as they will be."""
        return {**{key: one.ticket for key, one in self.board.stored.items()}, **self.tickets}

    def code(self) -> str:
        """A digest of the request, of every ticket that it names or touches as it was and as it
        will be, and of the place. The dates that the plan sets are left out of what will be,
        so that midnight changes nothing."""
        before = {key: self.board.stored[key] for key in sorted(self.named | self.touched) if key in self.board.stored}
        after = self.after()
        said = [
            self.project.name, str(self.project.root), self.board.place, self.request.given,
            [[_plain(one.ticket), one.members] for one in before.values()],
            [
                [_plain(_undated(after[key], key in self.dated, key in self.made)), self.members_of(key)]
                for key in sorted(self.named | self.touched) if key in after
            ],
        ]
        return hashlib.sha256(json.dumps(said, sort_keys=True).encode("ascii")).hexdigest()[:16]

    def answer(self) -> dict[str, Any]:
        after = self.after()
        closed = [
            key for key, ticket in self.tickets.items()
            if key in self.board.stored and ticket.replaced_by and not self.board.stored[key].ticket.replaced_by
        ]
        return {
            "ok": not self.problems,
            "applied": False,
            "expect": self.code() if not self.problems else None,
            "created": [
                {"id": key, "title": after[key].title, **({"name": name} if name else {})}
                for key, name in self.made.items() if key in after
            ],
            "closed": [
                {"id": key, "title": after[key].title, "replaced_by": list(after[key].replaced_by)} for key in closed
            ],
            "changed": [
                {"id": key, "title": ticket.title, "fields": self._changed_fields(key)}
                for key, ticket in self.tickets.items() if key not in self.made and key not in closed
            ],
            "members": {key: list(listed) for key, listed in self.members.items()},
            "needs_active": list(self.needs_active),
            "stale": [dataclasses.asdict(one) for one in self.stale],
            "notes": list(self.notes),
            "problems": list(self.problems),
        }

    def _changed_fields(self, ticket_id: str) -> list[str]:
        before, after = self.board.stored[ticket_id].ticket, self.tickets[ticket_id]
        found = [name for name in ROWS if name != "updated" and getattr(before, name) != getattr(after, name)]
        return found + ["body"] * (_below(before) != _below(after))


def _plain(ticket: Ticket) -> dict[str, Any]:
    return {field.name: getattr(ticket, field.name) for field in dataclasses.fields(ticket) if field.compare}


def _undated(ticket: Ticket, dated: bool, new: bool) -> Ticket:
    if not dated:
        return ticket
    blank = dataclasses.replace(ticket, updated="", **({"created": ""} if new else {}))
    rows = ("Updated", "Created") if new else ("Updated",)
    return dataclasses.replace(blank, body=document_edit.update_meta(ticket.body, blank, only=rows))


def _below(ticket: Ticket) -> str:
    table = document_edit.fields_table(ticket.body, ticket.id)
    return ticket.body.partition(table)[2] if table else ticket.body


def loops(what: str, before: Mapping[str, Sequence[str]], after: Mapping[str, Sequence[str]]) -> Iterator[str]:
    """The circles that go over a connection that was not there before, each told once."""
    told: set[frozenset[str]] = set()
    for start, ends in after.items():
        for end in ends:
            if end in before.get(start, ()) or (way := _way(after, end, start)) is None:
                continue
            if (circle := frozenset(way)) not in told:
                told.add(circle)
                yield f"{what}: {' -> '.join((start, *way))}"


def _way(after: Mapping[str, Sequence[str]], start: str, end: str) -> list[str] | None:
    """The shortest way from one ticket to another, with both."""
    came: dict[str, str | None] = {start: None}
    waiting = [start]
    for one in waiting:
        if one == end:
            found: list[str] = []
            at: str | None = one
            while at is not None:
                found.insert(0, at)
                at = came[at]
            return found
        for following in after.get(one, ()):
            if following not in came:
                came[following] = one
                waiting.append(following)
    return None
