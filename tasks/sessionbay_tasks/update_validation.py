"""The check of a changed ticket against the whole board, before it is written."""

from __future__ import annotations

import dataclasses
from collections.abc import Callable, Iterable, Mapping

from sessionbay_tasks.graph import canonical_root
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.model import Priority, Ticket


def refuse_replaced(
    ids: TicketIds, find: Callable[[str], Ticket | None], given: Iterable[str], *, already: Iterable[str] = ()
) -> None:
    """Refuse a dependency on a ticket that a restructuring closed: it would never be done. One
    that the ticket has *already* may stay."""
    known = set(already)
    for entry in (part.strip() for text in given for part in text.split(",")):
        if entry in known or not ids.looks_like_id(entry):
            continue
        ticket = find(canonical_root(ids, entry))
        if ticket is not None and ticket.replaced_by:
            raise ValueError(f"{ticket.id} was replaced: depend on {', '.join(ticket.replaced_by)} in its place")


def validate_proposed_update(
    ids: TicketIds, snapshot: Mapping[str, Ticket], candidate: Ticket, *, validate_full_graph: bool
) -> Ticket:
    """Validate and return a normalized candidate against one complete snapshot."""
    if not isinstance(candidate.priority, Priority):
        raise ValueError("priority must be a valid Priority enum")
    if not isinstance(candidate.depends_on, tuple):
        raise ValueError("depends_on must be a typed tuple")
    if not validate_full_graph:
        return candidate
    dependencies: list[str] = []
    seen: set[str] = set()
    for dependency in candidate.depends_on:
        if not isinstance(dependency, str):
            raise ValueError("depends_on entries must be ticket ids")
        number = ids.parse(dependency.strip().upper())
        if number is None:
            raise ValueError(f"invalid dependency id: {dependency!r}")
        canonical = ids.format(number)
        if canonical in seen:
            raise ValueError(f"duplicate dependency: {canonical}")
        if canonical == candidate.id:
            raise ValueError("ticket cannot depend on itself")
        if canonical not in snapshot:
            raise ValueError(f"unknown dependency: {canonical}")
        seen.add(canonical)
        dependencies.append(canonical)

    normalized = dataclasses.replace(candidate, depends_on=tuple(dependencies))
    proposed = dict(snapshot)
    proposed[normalized.id] = normalized

    for ticket in proposed.values():
        for dependency in ticket.depends_on:
            if dependency not in proposed:
                raise ValueError(f"existing dependency is unknown: {dependency}")

    visiting: set[str] = set()
    visited: set[str] = set()

    def visit(ticket_id: str) -> bool:
        if ticket_id in visiting:
            return True
        if ticket_id in visited:
            return False
        visiting.add(ticket_id)
        has_cycle = any(
            visit(dependency) for dependency in proposed[ticket_id].depends_on
        )
        visiting.remove(ticket_id)
        visited.add(ticket_id)
        return has_cycle

    if any(visit(ticket_id) for ticket_id in proposed):
        raise ValueError("proposed dependencies create a cycle")
    return normalized
