"""The check of a changed ticket against the whole board, before it is written."""

from __future__ import annotations

import dataclasses
from collections import Counter
from collections.abc import Callable, Iterable, Mapping

from sessionbay_tasks.graph import meant, reaches
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.model import Priority, Ticket
from sessionbay_tasks.ticket_file import dependency_parts


def refuse_replaced(
    ids: TicketIds, find: Callable[[str], Ticket | None], given: Iterable[str], *, already: Iterable[str] = ()
) -> None:
    """Refuse a dependency on a ticket that a restructuring closed: it would never be done. One
    that the ticket has *already* may stay."""
    known = {meant(ids, entry) for entry in already}
    for entry in (part for text in given for part in dependency_parts(text)):
        if not ids.looks_like_id(entry) or meant(ids, entry) in known:
            continue
        ticket = find(meant(ids, entry))
        if ticket is not None and ticket.replaced_by:
            raise ValueError(f"{ticket.id} was replaced: depend on {', '.join(ticket.replaced_by)} in its place")


def checked_dependencies(
    ids: TicketIds, given: Iterable[str], exists: Callable[[str], bool], *,
    ticket_id: str | None = None, already: Iterable[str] = (),
) -> tuple[str, ...]:
    """The dependencies as they are written. Each new one has to be the id of a ticket that is there, and can carry a
    note in parentheses. Those that the ticket has *already* stay as they are, whatever they say: ``validate`` reports
    what is wrong with them, and another ticket's must not stop a change of this one. Nor does a ticket that is there
    twice already, as long as it is not there once more."""
    kept = tuple(already)
    known = Counter(meant(ids, entry) for entry in kept)
    found: list[str] = []
    new: list[str] = []
    for dependency in given:
        if not isinstance(dependency, str):
            raise ValueError("depends_on entries must be ticket ids")
        if dependency in kept:
            found.append(dependency)
            continue
        # One line, as it is a cell of the ticket's table.
        written, bracket, note = " ".join(dependency.split()).partition("(")
        number = ids.parse(written.strip().upper())
        if number is None or bracket and not _is_closed(bracket + note):
            raise ValueError(
                f"invalid dependency id: {dependency!r}. Give ids like {ids.example}, each with a note in parentheses "
                "if you want"
            )
        canonical = ids.format(number)
        if canonical == ticket_id and canonical not in known:
            raise ValueError("ticket cannot depend on itself")
        if canonical not in known and not exists(canonical):
            raise ValueError(f"unknown dependency: {canonical}. There is no such ticket")
        new.append(f"{canonical} ({note}" if bracket else canonical)
        found.append(new[-1])
    for one, count in Counter(meant(ids, entry) for entry in found).items():
        if count > max(1, known[one]):
            raise ValueError(f"duplicate dependency: {one}")
    read_back = dependency_parts(", ".join(found))
    for entry in new:  # an old one with half a pair of parentheses could take it in
        if entry not in read_back:
            raise ValueError(f"invalid dependency id: {entry!r} would be read as a part of another entry. Correct that one first")
    return tuple(found)


def _is_closed(note: str) -> bool:
    """Whether the note, with its parentheses, is read back as one: each has its other one, and no comma is outside."""
    depth = 0
    for char in note:
        depth += (char == "(") - (char == ")")
        if depth < 0:
            return False
    return depth == 0 and note.endswith(")") and len(dependency_parts(note)) == 1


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

    entries = (part for text in given for part in dependency_parts(text))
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
    added = {meant(ids, entry) for entry in dependencies} - {meant(ids, entry) for entry in before}
    if reaches(ids, {**snapshot, normalized.id: normalized}, added, normalized.id):
        raise ValueError("proposed dependencies create a cycle")
    return normalized
