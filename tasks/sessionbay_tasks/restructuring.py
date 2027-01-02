"""Merging, splitting, moving and changing tickets: the rules, for every store.

Everything here works on one state of a board and gives the next one. Nothing is read or
written, and no ticket is changed in place. A store reads the board, lets :func:`work_out` tell
what would come out, and writes that, all or nothing.

Two rules decide most of it. Whoever waits for a ticket goes on waiting for the same work, so a
dependency on a ticket that goes becomes one on all that takes its place. And no ticket is ever
deleted: a closed one says in ``Replaced By`` where its work is now.
"""

from __future__ import annotations

import dataclasses
from collections import Counter
from collections.abc import Callable, Collection, Iterable, Iterator, Mapping, Sequence

from sessionbay_tasks import document_edit
from sessionbay_tasks.export import Stored
from sessionbay_tasks.graph import canonical_root, meant
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.model import TERMINAL_STATUSES, VALID_TRANSITIONS, Ticket, TicketStatus, TicketType
from sessionbay_tasks.restructure_plan import CLOSE, EPIC, KEEP, LISTS, Change, Merge, Move, Operation, Part, Request, Split
from sessionbay_tasks.restructure_result import ROWS, Board, Result, Stale, loops
from sessionbay_tasks.settings import Project
from sessionbay_tasks.text_check import refuse_fields_in_text
from sessionbay_tasks.ticket_check import ALL_KINDS, as_file, findings
from sessionbay_tasks.ticket_file import REPLACED_BY, author_text, fields_of, parse_meta, render, without_own_heading


class _Refused(ValueError):
    """An operation cannot be done on this board."""


# ---------------------------------------------------------------------- the operations


@dataclasses.dataclass(frozen=True)
class _Text:
    """What becomes of a ticket's text: a new one below the table, and lines for merged tickets."""

    given: str | None = None
    merged: tuple[str, ...] = ()


@dataclasses.dataclass(frozen=True)
class _State:
    """The board after some of the operations."""

    project: Project
    board: Board
    check_labels: Callable[[Ticket], Ticket]
    tickets: Mapping[str, Ticket]
    members: Mapping[str, tuple[str, ...]]
    #: The parts that were made: their names, and the id of each name.
    made: Mapping[str, str | None] = dataclasses.field(default_factory=dict)
    texts: Mapping[str, _Text] = dataclasses.field(default_factory=dict)
    #: The tickets whose own work an operation changes, and not only what they wait for.
    changed: frozenset[str] = frozenset()
    touched: frozenset[str] = frozenset()
    named: frozenset[str] = frozenset()
    notes: tuple[str, ...] = ()
    stale: tuple[Stale, ...] = ()

    @property
    def ids(self) -> TicketIds:
        return self.project.ids

    def plus(
        self, *, tickets: Mapping[str, Ticket] | None = None, members: Mapping[str, tuple[str, ...]] | None = None,
        made: Mapping[str, str | None] | None = None, texts: Mapping[str, _Text] | None = None,
        changed: Iterable[str] = (), touched: Iterable[str] = (), named: Iterable[str] = (), notes: Iterable[str] = (),
        stale: Iterable[Stale] = (),
    ) -> _State:
        return dataclasses.replace(
            self, tickets={**self.tickets, **(tickets or {})},
            members={key: listed for key, listed in {**self.members, **(members or {})}.items() if listed},
            made={**self.made, **(made or {})}, texts={**self.texts, **(texts or {})},
            changed=self.changed | set(changed), touched=self.touched | set(touched),
            named=self.named | set(named), notes=(*self.notes, *notes),
            stale=(*self.stale, *stale),
        )

    def id_of(self, given: str) -> str:
        """The ticket that a caller means, which is there."""
        if given.startswith("@"):
            found = next((key for key, name in self.made.items() if name == given[1:]), None)
            if found is None:
                raise _Refused(f"no part was named {given} before this")
            return found
        ticket_id = self.ids.canonical(given)
        if ticket_id not in self.tickets:
            raise _Refused(f"there is no ticket {ticket_id}")
        return ticket_id

    def ids_of(self, given: Iterable[str]) -> tuple[str, ...]:
        found = tuple(self.id_of(one) for one in given)
        if twice := next((one for one in found if found.count(one) > 1), None):
            raise _Refused(f"{twice} is named twice")
        return found

    def unfinished(self, ticket_id: str) -> Ticket:
        ticket = self.tickets[ticket_id]
        if ticket.status in TERMINAL_STATUSES:
            raise _Refused(f"{ticket_id} is {ticket.status.value}, and only unfinished tickets can be taken")
        return ticket


def work_out(
    project: Project, board: Board, request: Request, check_labels: Callable[[Ticket], Ticket]
) -> Result:
    """What the plan makes of this board, with everything that keeps it from being written."""
    empty = Result(project, board, request)
    if board.problems:
        return empty.with_problems(board.problems)
    state = _State(
        project, board, check_labels, {key: one.ticket for key, one in board.stored.items()},
        {key: one.members for key, one in board.stored.items() if one.members},
    )
    try:
        active = state.ids_of(request.active)
    except _Refused as exc:
        return empty.with_problems([f"active: {exc}"])
    for number, operation in enumerate(request.operations, 1):
        try:
            state = _DO[type(operation)](state, operation)
        except _Refused as exc:
            return empty.with_problems([f"operation {number}: {exc}"])
    return _finished(state.plus(named=(*active, *_dependencies_named(state, request))), request, active)


def _dependencies_named(state: _State, request: Request) -> Iterator[str]:
    for one in request.operations:
        lists = [part.depends_on for part in one.parts] if isinstance(one, Split) else (
            [values.get("depends_on", ()) for values in (one.set, one.add, one.remove)] if isinstance(one, Change) else []
        )
        for entry in (entry for listed in lists for entry in listed):
            if (found := _maybe_id(state, entry)) in state.tickets:
                yield found


def _merge(state: _State, asked: Merge) -> _State:
    sources, into = state.ids_of(asked.tickets), state.id_of(asked.into)
    if into in sources:
        raise _Refused(f"{into} cannot be merged into itself")
    target, others = state.unfinished(into), [state.unfinished(one) for one in sources]
    if len({ticket.type is TicketType.EPIC for ticket in (target, *others)}) > 1:
        raise _Refused("an Epic can be merged with Epics only")
    table, group = {one: (into,) for one in sources}, {into, *sources}
    _refuse_other_spellings(state, table)
    for ticket in others:
        _refuse_own_row(ticket)
        _refuse_unclear(state.ids, ticket)
    depends_on = _without(_joined(target.depends_on, *(ticket.depends_on for ticket in others)), group)
    if depends_on != target.depends_on:
        _refuse_unclear(state.ids, target)
    own = state.members.get(into, ())
    listed = _without(_joined(own, *(state.members.get(one, ()) for one in sources)), group)
    came = {member for one in sources for member in state.members.get(one, ())}
    text = state.texts.get(into, _Text())
    state = _take_places(state, table, but=group)
    return state.plus(
        tickets={
            into: dataclasses.replace(target, depends_on=depends_on),
            **{ticket.id: dataclasses.replace(
                ticket, status=TicketStatus.REJECTED, replaced_by=(into,),
                depends_on=_placed(ticket.depends_on, table, owner=ticket.id),
            ) for ticket in others},
        },
        members={**{one: () for one in sources}, into: listed},
        texts={into: dataclasses.replace(
            text, merged=(*text.merged, *(f"{ticket.id}: {ticket.title}" for ticket in others))
        )},
        changed=group, touched=group | came, notes=_merge_notes(target, others),
    )


def _merge_notes(target: Ticket, others: Sequence[Ticket]) -> Iterator[str]:
    for ticket in others:
        if ticket.priority.value < target.priority.value:
            yield f"{ticket.id} had the priority {ticket.priority.value}, and {target.id} keeps {target.priority.value}"
        if only := [label for label in ticket.labels if label not in target.labels]:
            yield f"{ticket.id} had labels that {target.id} does not have: {', '.join(only)}"


def _split(state: _State, asked: Split) -> _State:
    original = state.unfinished(state.id_of(asked.ticket))
    is_epic = original.type is TicketType.EPIC
    if is_epic and asked.original == EPIC:
        raise _Refused(f"{original.id} is an Epic already. Split it with {CLOSE} or {KEEP}")
    if asked.original == CLOSE:
        _refuse_own_row(original)
    _refuse_unclear(state.ids, original)
    new = _new_ids(state, asked.parts)
    parts = tuple(new)
    table = {original.id: {CLOSE: parts, KEEP: (original.id, *parts), EPIC: (original.id,)}[asked.original]}
    if asked.original != EPIC:
        _refuse_other_spellings(state, table)
    named = state.plus(made=new)
    given = _given_members(named, original, asked)
    parts_made = {
        one: _part(named, original, one, part, closed=asked.original == CLOSE)
        for one, part in zip(parts, asked.parts)
    }
    if asked.original != EPIC:
        named = _take_places(named, table, but={original.id, *parts})
    if asked.original == CLOSE:
        after = dataclasses.replace(original, status=TicketStatus.REJECTED, replaced_by=parts)
    elif asked.original == EPIC:
        after = dataclasses.replace(original, type=TicketType.EPIC, depends_on=_joined(original.depends_on, parts))
    else:
        after = original
    gone = {member for listed in given.values() for member in listed}
    own = _without(state.members.get(original.id, ()), gone)
    return named.plus(
        tickets={**parts_made, original.id: after},
        members={**given, original.id: _joined(own, parts) if asked.original == EPIC else own},
        texts={one: _Text(part.body) for one, part in zip(parts, asked.parts)},
        changed=(original.id, *parts), touched={original.id, *parts, *gone},
    )


def _new_ids(state: _State, parts: Sequence[Part]) -> dict[str, str | None]:
    """An id for each part, with its name. None of them may have a meaning on the board yet."""
    ids, first = state.ids, state.board.next_number + len(state.made)
    new = {ids.format(first + n): part.name for n, part in enumerate(parts)}
    names = [name for name in (*state.made.values(), *new.values()) if name is not None]
    if twice := next((name for name in names if names.count(name) > 1), None):
        raise _Refused(f"two parts have the name {twice}")
    for ticket in state.tickets.values():
        for entry in (*ticket.depends_on, *ticket.replaced_by, *state.members.get(ticket.id, ())):
            if ids.looks_like_id(entry) and canonical_root(ids, entry) in new:
                raise _Refused(
                    f"{ticket.id} already names {entry!r}, which is no ticket yet and would become one of the parts. "
                    "Correct that first"
                )
    return new


def _given_members(state: _State, original: Ticket, asked: Split) -> dict[str, tuple[str, ...]]:
    """The members that each part of an Epic takes over."""
    own, parts = state.members.get(original.id, ()), tuple(state.made)[-len(asked.parts):]
    given: dict[str, tuple[str, ...]] = {}
    for one, part in zip(parts, asked.parts):
        if part.members is None:
            continue
        if original.type is not TicketType.EPIC:
            raise _Refused(f"{original.id} is no Epic, so its parts cannot have members")
        listed = state.ids_of(part.members)
        for member in listed:
            if member not in own:
                raise _Refused(f"{member} is no member of {original.id}")
            if any(member in others for others in given.values()):
                raise _Refused(f"{member} is given to two parts")
        given[one] = listed
    left = _without(own, {member for listed in given.values() for member in listed})
    if left and original.type is TicketType.EPIC and asked.original == CLOSE:
        raise _Refused(f"{original.id} is closed, so every member has to go to a part: {', '.join(left)}")
    return given


def _part(state: _State, original: Ticket, ticket_id: str, part: Part, *, closed: bool) -> Ticket:
    fields = dict(part.fields)
    if "type" in fields and (fields["type"] is TicketType.EPIC) != (original.type is TicketType.EPIC):
        raise _Refused(f"the parts of an Epic are Epics, and no others: {part.title!r}")
    component = fields.pop("component", original.component)
    depends_on = _given_dependencies(state, part.depends_on, ticket_id)
    if closed and original.id in depends_on:
        raise _Refused(f"{part.title!r} cannot depend on {original.id}, which is closed by the split")
    made = Ticket(
        id=ticket_id, title=part.title, status=(
            TicketStatus.FUTURE if original.status is TicketStatus.FUTURE else TicketStatus.TODO
        ),
        **{
            "type": original.type, "priority": original.priority, "effort": original.effort,
            "classification": original.classification, "labels": original.labels,
            "allowed_models": original.allowed_models, **fields,
        },
        component=state.project.components.normalize(component), created=state.board.today,
        updated=state.board.today, depends_on=_without(_joined(original.depends_on, depends_on), {ticket_id}),
        related=original.id, body="",
    )
    if part.body is not None:
        _refuse_fields(state, made, part.body)
    return _with_labels(state, made)


def _move(state: _State, asked: Move) -> _State:
    tickets = state.ids_of(asked.tickets)
    to = state.id_of(asked.to) if asked.to is not None else None
    source = state.id_of(asked.source) if asked.source is not None else None
    before = state.id_of(asked.before) if asked.before is not None else None
    for epic in filter(None, (to, source)):
        if state.tickets[epic].type is not TicketType.EPIC:
            raise _Refused(f"{epic} is no Epic")
    if to is not None and state.tickets[to].status in TERMINAL_STATUSES:
        raise _Refused(f"{to} is {state.tickets[to].status.value}, and nothing can be put into a finished Epic")
    if to in tickets:
        raise _Refused(f"{to} cannot become its own member")
    leave = (source,) if source is not None else tuple(
        epic for epic in state.members if epic in state.tickets and state.tickets[epic].status not in TERMINAL_STATUSES
    )
    for ticket in tickets:
        if source is not None and ticket not in state.members.get(source, ()):
            raise _Refused(f"{ticket} is no member of {source}")
        if to is None and not any(ticket in state.members.get(epic, ()) for epic in leave):
            raise _Refused(f"{ticket} is in no unfinished Epic")
    members = {epic: _without(state.members.get(epic, ()), tickets) for epic in leave}
    if to is not None:
        listed = _without(state.members.get(to, ()), tickets)
        if before is not None and before not in listed:
            raise _Refused(f"{before} is none of the members of {to} that stay at their place")
        at = listed.index(before) if before is not None else len(listed)
        members[to] = (*listed[:at], *tickets, *listed[at:])
    return state.plus(members=members, touched=tickets, named=filter(None, (to, source, before)))


def _change(state: _State, asked: Change) -> _State:
    tickets = state.ids_of(asked.tickets)
    texts = {}
    if "body" in asked.set:
        if state.texts.get(tickets[0], _Text()).merged:
            raise _Refused(f"{tickets[0]} takes in other tickets before, and a new text would lose what they say. Change it in a plan of its own")
        _refuse_fields(state, state.tickets[tickets[0]], asked.set["body"], own_id=tickets[0])
        texts = {tickets[0]: _Text(asked.set["body"])}
    return state.plus(
        tickets={one: _changed(state, state.tickets[one], asked) for one in tickets}, texts=texts,
        changed=tickets, touched=tickets, stale=_stale(state, tickets, asked),
    )


def _refuse_fields(state: _State, ticket: Ticket, text: str, *, own_id: str | None = None) -> None:
    """The rule of every other command that takes a text."""
    try:
        refuse_fields_in_text(state.project, dataclasses.replace(ticket, body=text), own_id=own_id)
    except ValueError as exc:
        raise _Refused(str(exc)) from None


def _stale(state: _State, tickets: Iterable[str], asked: Change) -> Iterator[Stale]:
    """The fields that somebody else changed since the caller looked. One that has the wanted
    value already is none."""
    for name, was in asked.was.items():
        for ticket_id in tickets:
            now = _shown(state, state.tickets[ticket_id], name)
            wanted = asked.set[name]
            if name == "component":
                wanted = state.project.components.normalize(wanted)
            if _compared(name, now) not in (_compared(name, was), _compared(name, getattr(wanted, "value", wanted))):
                yield Stale(ticket_id, name, now)


def _shown(state: _State, ticket: Ticket, name: str) -> str:
    """A field as ``read`` tells it, and of the text what the author wrote."""
    if name == "body":
        given = state.texts.get(ticket.id, _Text()).given
        return given if given is not None else author_text(state.ids, ticket)[0]
    value = getattr(ticket, name)
    return state.project.components.normalize(value) if name == "component" else getattr(value, "value", value)


def _compared(name: str, text: str) -> str:
    """What is blank around a field says nothing, but the indentation of a text's first line does:
    it can make it code."""
    return document_edit.without_blank_ends(text).rstrip() if name == "body" \
        else document_edit.plain_line_ends(text).strip()


def _can_go(ticket: Ticket, status: TicketStatus) -> bool:
    """The steps that ``update``, ``archive``, ``reject`` and ``reopen`` take."""
    return status in VALID_TRANSITIONS.get(ticket.status, set()) or (
        ticket.status is TicketStatus.DONE and status is TicketStatus.IN_PROGRESS
    )


def _changed(state: _State, ticket: Ticket, asked: Change) -> Ticket:
    values = {name: value for name, value in asked.set.items() if name not in ("body", *LISTS)}
    status = values.get("status", ticket.status)
    if status is not ticket.status and not _can_go(ticket, status):
        raise _Refused(f"{ticket.id} cannot go from {ticket.status.value} to {status.value}")
    if values.get("type", TicketType.EPIC) is not TicketType.EPIC and ticket.id in state.members:
        raise _Refused(f"{ticket.id} has members, so it has to stay an Epic")
    if "component" in values:
        values["component"] = state.project.components.normalize(values["component"])
    for name in LISTS:
        if name not in asked.set and name not in asked.add and name not in asked.remove:
            continue
        own = getattr(ticket, name)
        added, taken = asked.set.get(name, asked.add.get(name, ())), asked.remove.get(name, ())
        if name == "depends_on":
            added = _given_dependencies(state, added, ticket.id, already=own)
            # One that is given as it is written is that one, and an id is every entry for this ticket.
            wanted = {_maybe_id(state, one) for one in taken if one not in own}
            taken = [entry for entry in own if entry in taken or meant(state.ids, entry) in wanted]
        left = () if name in asked.set else tuple(entry for entry in own if entry not in taken)
        if name == "depends_on":
            there = {meant(state.ids, entry) for entry in left}
            added = tuple(entry for entry in added if entry in left or meant(state.ids, entry) not in there)
        values[name] = _joined(left, added)
    after = dataclasses.replace(ticket, **values)
    return _with_labels(state, after) if after.labels != ticket.labels else after


_DO: dict[type, Callable[[_State, Any], _State]] = {Merge: _merge, Split: _split, Move: _move, Change: _change}


# ---------------------------------------------------------------------- lists


def _joined(first: Iterable[str], *more: Iterable[str]) -> tuple[str, ...]:
    """The first list as it is, and after it what the others have besides, each once."""
    found = list(first)
    for entries in more:
        for entry in entries:
            if entry not in found:
                found.append(entry)
    return tuple(found)


def _without(entries: Iterable[str], others: Collection[str]) -> tuple[str, ...]:
    return tuple(entry for entry in entries if entry not in others)


def _placed(entries: tuple[str, ...], table: Mapping[str, Sequence[str]], *, owner: str) -> tuple[str, ...]:
    """The one way to rewrite a list. What takes a ticket's place stands where that stood. What
    the list has already keeps its own place and is not added again."""
    if not any(entry in table for entry in entries):
        return entries
    there = {entry for entry in entries if entry not in table} | {owner}
    found: list[str] = []
    for entry in entries:
        if entry not in table:
            found.append(entry)
            continue
        for one in table[entry]:
            if one not in there:
                there.add(one)
                found.append(one)
    return tuple(found)


def _take_places(state: _State, table: Mapping[str, Sequence[str]], *, but: Collection[str]) -> _State:
    """Rewrite every list on the board that names a ticket of the table, finished tickets too, as
    the walk over dependencies goes through them."""
    tickets: dict[str, Ticket] = {}
    for ticket in state.tickets.values():
        if ticket.id in but:
            continue
        depends_on = _placed(ticket.depends_on, table, owner=ticket.id)
        if depends_on != ticket.depends_on:
            _refuse_unclear(state.ids, ticket)
        # Elsewhere than on a closed ticket it is a row that its author wrote.
        closed = ticket.status is TicketStatus.REJECTED
        replaced_by = _placed(ticket.replaced_by, table, owner=ticket.id) if closed else ticket.replaced_by
        if (depends_on, replaced_by) != (ticket.depends_on, ticket.replaced_by):
            tickets[ticket.id] = dataclasses.replace(ticket, depends_on=depends_on, replaced_by=replaced_by)
    members = {
        epic: _placed(listed, table, owner=epic) for epic, listed in state.members.items()
        if any(entry in table for entry in listed)
    }
    return state.plus(tickets=tickets, members=members)


def _unclear(ids: TicketIds, entry: str) -> bool:
    """Something that a command takes for a ticket, and that is not written as its id."""
    return ids.looks_like_id(entry) and not ids.is_plain(entry)


def _refuse_unclear(ids: TicketIds, ticket: Ticket) -> None:
    for entry in ticket.depends_on:
        if _unclear(ids, entry):
            raise _Refused(f"{ticket.id} depends on {entry!r}, which is not written as an id. Set its depends_on right first")


def _refuse_other_spellings(state: _State, table: Collection[str]) -> None:
    for ticket in state.tickets.values():
        for what, entries in (
            ("depends on", ticket.depends_on), ("is replaced by", ticket.replaced_by),
            ("has the member", state.members.get(ticket.id, ())),
        ):
            for entry in entries:
                if _unclear(state.ids, entry) and canonical_root(state.ids, entry) in table:
                    raise _Refused(
                        f"{ticket.id} {what} {entry!r}, which means {canonical_root(state.ids, entry)} and is not "
                        "written as its id. Correct that first"
                    )


def _refuse_own_row(ticket: Ticket) -> None:
    if ticket.replaced_by or REPLACED_BY in parse_meta(ticket.body):
        raise _Refused(f"{ticket.id} has a row {REPLACED_BY!r} that somebody wrote. Rename it first")


def _maybe_id(state: _State, given: str) -> str:
    return state.id_of(given) if given.startswith("@") else canonical_root(state.ids, given)


def _given_dependencies(
    state: _State, given: Iterable[str], owner: str, *, already: Collection[str] = ()
) -> tuple[str, ...]:
    found: list[str] = []
    known = Counter(meant(state.ids, entry) for entry in already)
    for entry in given:
        if entry in already:
            found.append(entry)
            continue
        if not entry.startswith("@") and not state.ids.is_plain(entry):
            raise _Refused(f"depends_on takes ids like {state.ids.example} and names like @part, and no {entry!r}")
        one = state.id_of(entry)
        if one == owner:
            raise _Refused(f"{owner} cannot depend on itself")
        if one not in known and one in state.tickets and (places := state.tickets[one].replaced_by):
            raise _Refused(f"{one} was replaced: depend on {', '.join(places)} in its place")
        found.append(one)
    for one, count in Counter(meant(state.ids, entry) for entry in found).items():
        if count > max(1, known[one]):
            raise _Refused(f"{owner} would depend on {one} twice")
    return tuple(found)


def _with_labels(state: _State, ticket: Ticket) -> Ticket:
    try:
        return state.check_labels(ticket)
    except ValueError as exc:
        raise _Refused(f"{ticket.id}: {exc}") from exc


# ---------------------------------------------------------------------- the result


def _finished(state: _State, request: Request, active: Collection[str]) -> Result:
    """Write the documents, and look at all that comes out."""
    stored, problems = state.board.stored, []
    tickets: dict[str, Ticket] = {}
    dated: set[str] = set()
    notes = list(state.notes)
    for ticket_id in sorted(state.tickets, key=lambda one: state.tickets[one].number):
        before, after = stored.get(ticket_id), state.tickets[ticket_id]
        text = state.texts.get(ticket_id, _Text())
        if before is not None and before.ticket is after and text == _Text():
            continue
        try:
            if before is None:
                written = _new_document(state, after, text)
                dated.add(ticket_id)
            else:
                written = _changed_document(state, before.ticket, after, text)
                if written == before.ticket:
                    continue
                if before.ticket.status not in TERMINAL_STATUSES or ticket_id in state.changed:
                    dated.add(ticket_id)
                    written = _changed_document(state, written, dataclasses.replace(written, updated=state.board.today))
                if text.given is not None and document_edit.between(written.body, ticket_id):
                    notes.append(f"{ticket_id} has text between its heading and its fields, which stays there")
        except document_edit.DocumentError as exc:
            problems.append(f"{ticket_id}: {exc}")
            continue
        tickets[ticket_id] = written
        problems += [f"{ticket_id}: {error}" for error in _new_findings(state.project, before, written)]
    members = {
        epic: state.members.get(epic, ()) for epic in sorted({*state.members, *(k for k, s in stored.items() if s.members)})
        if state.members.get(epic, ()) != (stored[epic].members if epic in stored else ())
    }
    touched = state.touched | set(tickets) | set(members) | _other_epics(stored, state.members)
    missing = tuple(
        ticket_id for ticket_id in sorted(touched & set(stored))
        if stored[ticket_id].ticket.status is TicketStatus.IN_PROGRESS and ticket_id not in active
    )
    problems += [f"{one.id}: its {one.field} was changed meanwhile" for one in state.stale]
    if missing:
        problems.append(f"in progress, and not named in active: {', '.join(missing)}")
    after = {**{key: one.ticket for key, one in stored.items()}, **tickets}
    problems += loops(
        "the dependencies would make a cycle", _dependencies(state.ids, {k: s.ticket for k, s in stored.items()}),
        _dependencies(state.ids, after),
    )
    problems += loops(
        "an Epic would become its own member", {key: one.members for key, one in stored.items()}, state.members,
    )
    if not tickets and not members and not problems:
        problems.append("the plan changes nothing")
    return Result(
        state.project, state.board, request, tickets, members, state.made, frozenset(touched), state.named,
        frozenset(dated), missing, tuple(notes), tuple(problems), state.stale,
    )


def _new_document(state: _State, ticket: Ticket, text: _Text) -> Ticket:
    document = render(state.ids, dataclasses.replace(ticket, body=""))
    if text.given is not None:
        document = document_edit.with_text(document, ticket.id, without_own_heading(state.ids, ticket, text.given))
    if text.merged:
        document = document_edit.with_merged(document, ticket.id, text.merged)
    return _as_read(state.project, ticket, document, ROWS)


def _changed_document(state: _State, before: Ticket, after: Ticket, text: _Text = _Text()) -> Ticket:
    """The ticket with its document written. Only what the plan changes is written, and read
    back from its row, as a file would give it. All else stays as it is stored."""
    names = [name for name in ROWS if getattr(before, name) != getattr(after, name)]
    document = before.body
    if names:
        document = document_edit.with_fields(state.ids, document, after, {ROWS[name] for name in names})
    if text.given is not None:
        document = document_edit.with_text(document, after.id, without_own_heading(state.ids, after, text.given))
    if text.merged:
        document = document_edit.with_merged(document, after.id, text.merged)
    return _as_read(state.project, after, document, names)


def _as_read(project: Project, ticket: Ticket, document: str, names: Iterable[str]) -> Ticket:
    read = fields_of(project, ticket, parse_meta(document), body=document)
    return dataclasses.replace(ticket, body=document, **{name: getattr(read, name) for name in names})


def _new_findings(project: Project, before: Stored | None, after: Ticket) -> Iterator[str]:
    """What a move into files or into a database would refuse of this ticket, and did not
    before."""
    def found(ticket: Ticket) -> dict[str, list[str]]:
        # Every reader shows a component by today's settings.
        shown = dataclasses.replace(ticket, component=project.components.normalize(ticket.component))
        return findings(project, as_file(shown, before.detail if before is not None else None), ALL_KINDS)

    old = found(before.ticket) if before is not None else {}
    for kind, errors in found(after).items():
        yield from (error for error in errors if error not in old.get(kind, ()))


def _other_epics(stored: Mapping[str, Stored], members: Mapping[str, tuple[str, ...]]) -> set[str]:
    """The tickets that come into the list of an Epic, or leave one."""
    found: set[str] = set()
    for epic in {*stored, *members}:
        found |= set(stored[epic].members if epic in stored else ()) ^ set(members.get(epic, ()))
    return found


def _dependencies(ids: TicketIds, tickets: Mapping[str, Ticket]) -> dict[str, list[str]]:
    return {
        key: [canonical_root(ids, entry) for entry in ticket.depends_on if ids.looks_like_id(entry)]
        for key, ticket in tickets.items()
    }
