"""The check of a changed ticket against the whole board, before it is written."""

from __future__ import annotations

import dataclasses
from collections.abc import Callable, Iterable, Mapping

from sessionbay_tasks.graph import canonical_root, reaches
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


def checked_dependencies(
    ids: TicketIds, given: Iterable[str], exists: Callable[[str], bool], *,
    ticket_id: str | None = None, already: Iterable[str] = (),
) -> tuple[str, ...]:
    """The dependencies as they are written. Each new one has to be the id of a ticket that is there. Those that the
    ticket has *already* stay as they are, whatever they say: ``validate`` reports what is wrong with them, and
    another ticket's must not stop a change of this one."""
    kept = set(already)
    found: list[str] = []
    for dependency in given:
        if not isinstance(dependency, str):
            raise ValueError("depends_on entries must be ticket ids")
        if dependency in kept:
            found.append(dependency)
            continue
        number = ids.parse(dependency.strip().upper())
        if number is None:
            raise ValueError(f"invalid dependency id: {dependency!r}. Give ids like {ids.example}")
        canonical = ids.format(number)
        if canonical not in kept:
            if canonical == ticket_id:
                raise ValueError("ticket cannot depend on itself")
            if not exists(canonical):
                raise ValueError(f"unknown dependency: {canonical}. There is no such ticket")
        if canonical in found:
            raise ValueError(f"duplicate dependency: {canonical}")
        found.append(canonical)
    return tuple(found)


def given_dependencies(ids: TicketIds, find: Callable[[str], object], given: Iterable[str]) -> tuple[str, ...]:
    """The dependencies that a caller gives for a new ticket, each the id of a ticket that is there. An entry can
    hold several, as the ticket's table joins them with commas. *find* raises KeyError for an id without a ticket.

    This is asked where a caller comes in, and not by the stores: what a board holds already, they take."""

    def exists(ticket_id: str) -> bool:
        try:
            find(ticket_id)
        except KeyError:
            return False
        return True

    entries = (part.strip() for text in given for part in text.split(","))
    return checked_dependencies(ids, [entry for entry in entries if entry not in ("", "None")], exists)


def validate_proposed_update(
    ids: TicketIds, snapshot: Mapping[str, Ticket], candidate: Ticket, *, validate_full_graph: bool
) -> Ticket:
    """Validate and return a normalized candidate against one complete snapshot. Only what the change adds is
    checked: new dependencies, and the cycles that these close."""
    if not isinstance(candidate.priority, Priority):
        raise ValueError("priority must be a valid Priority enum")
    if not isinstance(candidate.depends_on, tuple):
        raise ValueError("depends_on must be a typed tuple")
    if not validate_full_graph:
        return candidate
    current = snapshot.get(candidate.id)
    before = current.depends_on if current is not None else ()
    dependencies = checked_dependencies(
        ids, candidate.depends_on, snapshot.__contains__, ticket_id=candidate.id, already=before
    )
    normalized = dataclasses.replace(candidate, depends_on=dependencies)
    added = [canonical_root(ids, entry) for entry in dependencies if entry not in before]
    if reaches(ids, {**snapshot, normalized.id: normalized}, added, normalized.id):
        raise ValueError("proposed dependencies create a cycle")
    return normalized
