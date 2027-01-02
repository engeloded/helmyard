"""Short boards and plans for the tests of restructuring."""

from __future__ import annotations

import dataclasses

from sessionbay_tasks.backend import TaskBackend
from sessionbay_tasks.graph import canonical_root
from sessionbay_tasks.model import TERMINAL_STATUSES, Ticket, TicketStatus, TicketType
from tests.support import IDS, make_ticket

TODO, ACTIVE, FUTURE = TicketStatus.TODO, TicketStatus.IN_PROGRESS, TicketStatus.FUTURE
DONE, REJECTED = TicketStatus.DONE, TicketStatus.REJECTED


def ident(number: int) -> str:
    return IDS.format(number)


def names(*numbers: int) -> tuple[str, ...]:
    return tuple(map(ident, numbers))


def add(board: TaskBackend, number: int, *waits_for, members=(), epic=False, **fields) -> Ticket:
    """A ticket of this number that waits for others, given as numbers or as they are. An Epic if
    it has members."""
    depends_on = tuple(ident(one) if isinstance(one, int) else one for one in waits_for)
    ticket = make_ticket(number, **{"title": f"Ticket {number}", "depends_on": depends_on, **fields})
    if members or epic:
        ticket = dataclasses.replace(ticket, type=TicketType.EPIC)
    made = board.create(ticket)
    if members:
        board.attach_chunk_members(made.id, list(names(*members)))
    return made


def merge(*numbers: int, into: int) -> dict:
    return {"op": "merge", "tickets": list(names(*numbers)), "into": ident(into)}


def split(number: int, original: str, *parts) -> dict:
    return {"op": "split", "ticket": ident(number), "original": original, "parts": [
        {"title": part} if isinstance(part, str) else part for part in parts
    ]}


def move(*tickets, to, **more) -> dict:
    return {
        "op": "move", "tickets": [ident(one) if isinstance(one, int) else one for one in tickets],
        "to": ident(to) if to is not None else None,
        **{key.rstrip("_"): ident(value) for key, value in more.items()},
    }


def change(*numbers: int, **what) -> dict:
    return {"op": "change", "tickets": list(names(*numbers)), **what}


def plan(*operations: dict, active=()) -> dict:
    return {"operations": list(operations), **({"active": list(names(*active))} if active else {})}


def look(board: TaskBackend, *operations: dict, active=()) -> dict:
    """What would happen, which has to be possible."""
    answer = board.restructure(plan(*operations, active=active))
    assert answer["problems"] == [] and answer["ok"] and not answer["applied"], answer["problems"]
    return answer


def do(board: TaskBackend, *operations: dict, active=()) -> dict:
    known = board.validate()["errors"]
    expect = look(board, *operations, active=active)["expect"]
    answer = board.restructure(plan(*operations, active=active), apply=True, expect=expect)
    assert answer["applied"], answer["problems"]
    assert [error for error in board.validate()["errors"] if error not in known] == []
    return answer


def refused(board: TaskBackend, *operations: dict, active=()) -> str:
    """What is wrong. Nothing may have changed, and no code is given."""
    before = everything(board)
    answer = board.restructure(plan(*operations, active=active))
    assert (answer["ok"], answer["applied"], answer["expect"]) == (False, False, None), answer
    assert everything(board) == before
    return "\n".join(answer["problems"])


def everything(board: TaskBackend) -> dict:
    """Every ticket with its members."""
    return {
        ticket.id: (ticket, ticket.revision, tuple(board.chunk_members(ticket.id)))
        for ticket in board.list(include_archived=True)
    }


def waits(board: TaskBackend, number: int) -> tuple[str, ...]:
    return board.read(ident(number)).depends_on


def holds(board: TaskBackend, number: int) -> tuple[str, ...]:
    return tuple(board.chunk_members(ident(number)))


def open_work(tickets: dict[str, Ticket], ticket_id: str) -> set[str]:
    """The unfinished tickets that one waits for, over any number of steps."""
    seen: set[str] = set()
    waiting = [ticket_id]
    while waiting:
        for entry in tickets[waiting.pop()].depends_on if waiting else ():
            one = canonical_root(IDS, entry) if IDS.looks_like_id(entry) else entry
            if one in tickets and one not in seen:
                seen.add(one)
                waiting.append(one)
    return {one for one in seen if tickets[one].status not in TERMINAL_STATUSES}
