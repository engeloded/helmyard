"""A board in an SQLite database, for a project that keeps no ticket files.

It answers like the files backend, as :mod:`sessionbay_tasks.backend` works out every answer. A
ticket's ``body`` is its whole document, as a file would hold it. The columns are the authority for
the fields, and the document's table is written from them in the same transaction.

Only :mod:`sessionbay_tasks.database` knows SQLite. The statements here are plain SQL with ``?`` for a
value, so that another database can take them.

Every read and every write is one transaction of :mod:`sessionbay_tasks.database`. A write has
the database for itself from its start, so two processes never take the same number.
"""

from __future__ import annotations

import dataclasses
from collections.abc import Callable, Iterable, Iterator, Mapping
from contextlib import contextmanager
from datetime import date
from itertools import chain
from pathlib import Path
from typing import TYPE_CHECKING, Optional, Sequence

from sessionbay_tasks import change_log, publication_state
from sessionbay_tasks.database import Database, Transaction
from sessionbay_tasks.errors import (
    BoardError,
    InvalidTransitionError,
    NotAnEpicError,
    RevisionConflictError,
    TicketNotFound,
)
from sessionbay_tasks.export import Stored
from sessionbay_tasks.labels import EnforcementMode
from sessionbay_tasks.model import (
    VALID_TRANSITIONS,
    Classification,
    Effort,
    Priority,
    Ticket,
    TicketStatus,
    TicketType,
)
from sessionbay_tasks.release_report import Examined, ReleaseReports, held
from sessionbay_tasks.settings import Project
from sessionbay_tasks.ticket_check import DETAIL, DOCUMENT, as_file, findings, stored_field_errors
from sessionbay_tasks.ticket_file import as_stored, chunk_body, parse_meta, status_of_cell
from sessionbay_tasks.update_validation import refuse_replaced, validate_proposed_update

if TYPE_CHECKING:
    from sessionbay_tasks.restructure_result import Board, Result

#: The lists of a ticket: the field, its table and its column.
_LISTS = (
    ("depends_on", "ticket_dependencies", "depends_on"),
    ("labels", "ticket_labels", "label"),
    ("allowed_models", "ticket_allowed_models", "model"),
    ("replaced_by", "ticket_replacements", "replaced_by"),
)
#: In the order in which a row is written. The id is last, as an update ends with it.
_COLUMNS = (
    "title", "type", "priority", "status", "component", "created", "updated", "effort", "related",
    "body", "classification", "revision", "id",
)
_ACTIVE = "status NOT IN ('Done', 'Rejected')"


class SqliteBackend(ReleaseReports):
    """*path* is the database, which is there already, or ``:memory:`` in tests. *today* is for
    tests."""

    def __init__(self, path: str | Path, project: Project, *, today: str | None = None) -> None:
        self.project = project
        self._database = Database(None if str(path) == ":memory:" else Path(path), project)
        self._today = today
        #: Called after a write that leaves something to publish.
        self.after_write: Callable[[], None] = lambda: None
        #: Called with the board's id at the start of a write. What it answers is wrong with the backup.
        self.before_write: Callable[[str], str | None] = lambda _board: None
        #: Called in the write of a restructuring, before its first change. The copy that it made.
        self.before_restructure: Callable[[], Path | None] = lambda: None
        #: Why the last write could make no backup, None if nothing is wrong.
        self.backup_failure: str | None = None
        #: Before tickets are sent: raises if another board is published to the same place.
        self.check_target: Callable[[], None] = lambda: None
        #: How the publication was at the last write, None if this board is not published.
        self.publication: publication_state.State | None = None

    def _today_str(self) -> str:
        return self._today if self._today is not None else date.today().isoformat()

    # ------------------------------------------------------------------ rows

    def _rows(self, tx: Transaction, where: str = "", values: Sequence[object] = ()) -> list[Ticket]:
        """The tickets that the condition finds, by priority and number."""
        rows = tx.execute(f"SELECT * FROM tickets {where}", values).fetchall()
        lists: dict[str, dict[str, list[str]]] = {}
        only = "WHERE ticket_id = ?" if len(rows) == 1 else ""
        for field, table, column in _LISTS:
            found: dict[str, list[str]] = {}
            for ticket_id, entry in tx.execute(
                f"SELECT ticket_id, {column} FROM {table} {only} ORDER BY ticket_id, position",
                (rows[0]["id"],) if only else (),
            ) if rows else ():
                found.setdefault(ticket_id, []).append(entry)
            lists[field] = found
        tickets = [
            self._ticket(tx, row, {field: tuple(lists[field].get(row["id"], ())) for field in lists})
            for row in rows
        ]
        return sorted(tickets, key=lambda ticket: (ticket.priority.value, ticket.number))

    def _ticket(self, tx: Transaction, row: Mapping[str, object], lists: dict[str, tuple[str, ...]]) -> Ticket:
        return Ticket(
            id=row["id"],
            title=row["title"],
            type=TicketType(row["type"]),
            priority=Priority(row["priority"]),
            status=TicketStatus(row["status"]),
            component=self.project.components.normalize(row["component"]),
            created=row["created"],
            updated=row["updated"],
            effort=Effort(row["effort"]),
            related=row["related"],
            body=row["body"],
            classification=Classification(row["classification"]),
            revision=tx.revision(row["revision"]),
            **lists,
        )

    def _one(self, tx: Transaction, ticket_id: str) -> Ticket:
        canonical = self.project.ids.canonical(ticket_id)
        found = self._rows(tx, "WHERE id = ?", (canonical,))
        if not found:
            raise TicketNotFound(canonical)
        return found[0]

    def stored(self, tx: Transaction, ticket_ids: Iterable[str] | None = None) -> list[Stored]:
        """Tickets as their rows are, all of them or these, by number."""
        if ticket_ids is None:
            tickets, members = self._rows(tx), self._all_members(tx)
            details = dict(tuple(row) for row in tx.execute("SELECT ticket_id, text FROM ticket_details"))
        else:
            tickets, members, details = [], {}, {}
            for ticket_id in dict.fromkeys(ticket_ids):
                tickets += self._rows(tx, "WHERE id = ?", (ticket_id,))
                members[ticket_id] = [member for (member,) in tx.execute(
                    "SELECT member_id FROM chunk_members WHERE epic_id = ? ORDER BY position", (ticket_id,)
                )]
                for (text,) in tx.execute("SELECT text FROM ticket_details WHERE ticket_id = ?", (ticket_id,)):
                    details[ticket_id] = text
        rows = {
            row["id"]: row for row in (
                tx.execute("SELECT id, component, revision FROM tickets") if ticket_ids is None else
                (tx.execute("SELECT id, component, revision FROM tickets WHERE id = ?", (t.id,)).fetchone()
                 for t in tickets)
            )
        }
        return [
            Stored(
                dataclasses.replace(ticket, component=rows[ticket.id]["component"]),
                rows[ticket.id]["revision"], tuple(members.get(ticket.id, ())), details.get(ticket.id),
            )
            for ticket in sorted(tickets, key=lambda ticket: ticket.number)
        ]

    def _store(
        self, tx: Transaction, ticket: Ticket, *, new: bool = False, body_is_document: bool = True,
        exact: bool = False,
    ) -> Ticket:
        """Write a changed ticket with the next revision, or a *new* one, which never replaces
        one that is there. Returns it as it is stored. With *exact* its document and fields are
        written as they are."""
        self._note(tx, ticket.id, new=new)
        if not exact:
            ticket = as_stored(self.project, ticket, body_is_document=body_is_document)
        number = 1
        if not new:
            (last,) = tx.execute("SELECT revision FROM tickets WHERE id = ?", (ticket.id,)).fetchone()
            number = last + 1
        self._write_row(tx, ticket, number, new=new)
        return dataclasses.replace(ticket, revision=tx.revision(number))

    def _note(self, tx: Transaction, ticket_id: str, *, new: bool = False) -> None:
        """Keep a ticket as it is before its first change in here, for the log."""
        if ticket_id not in tx.before:
            tx.before[ticket_id] = None if new else next(iter(self.stored(tx, [ticket_id])), None)

    @staticmethod
    def _write_row(tx: Transaction, ticket: Ticket, revision: int, *, new: bool) -> None:
        values = (
            ticket.title, ticket.type.value, ticket.priority.value, ticket.status.value, ticket.component,
            ticket.created, ticket.updated, ticket.effort.value, ticket.related, ticket.body,
            ticket.classification.value, revision, ticket.id,
        )
        if new:
            tx.execute(
                f"INSERT INTO tickets ({', '.join(_COLUMNS)}) VALUES ({', '.join('?' * len(_COLUMNS))})", values
            )
        else:
            changes = ", ".join(f"{name} = ?" for name in _COLUMNS if name != "id")
            tx.execute(f"UPDATE tickets SET {changes} WHERE id = ?", values)
        tx.changed.append(ticket.id)
        for field, table, column in _LISTS:
            _replace_list(tx, table, "ticket_id", column, ticket.id, getattr(ticket, field))

    def _raise_revision(self, tx: Transaction, ticket_id: str) -> Ticket:
        """For a change of something that is not in the ticket's own row."""
        tx.execute("UPDATE tickets SET revision = revision + 1 WHERE id = ?", (ticket_id,))
        tx.changed.append(ticket_id)
        return self._one(tx, ticket_id)

    @staticmethod
    def _expect(ticket: Ticket, if_revision: str | None) -> None:
        if if_revision is not None and ticket.revision != if_revision:
            raise RevisionConflictError(ticket.id, if_revision, str(ticket.revision))

    @contextmanager
    def _write(self, action: str, *, unnamed: bool = False) -> Iterator[Transaction]:
        """The one way to write tickets: no other method calls the database's own. What it
        changes is queued for a published board in the same transaction. *unnamed* is for a
        board that is not at its place yet, and so cannot be sent."""
        waits = False
        with self._database.write() as tx:
            self.check_settings()
            if not unnamed:
                self.backup_failure = self.before_write(tx.board)
            queues = self.project.publish is not None and not unnamed
            if queues:
                publication_state.catch_up(tx, self.project)
                settings = publication_state.settings_only_in_board(tx, self.project)
            yield tx
            written = self.stored(tx, tx.changed) if tx.changed and not unnamed else []
            change_log.add(tx, self.project.ids, action, tx.before, written)
            if tx.changed and queues:
                if settings:
                    publication_state.tell_settings(tx, settings)
                publication_state.add_tickets(tx, action, written)
            elif tx.changed:
                publication_state.note_gap(tx)
            if queues:
                self.publication, waits = publication_state.read(tx), publication_state.pending(tx)
        if waits:
            self.after_write()

    @contextmanager
    def publication_write(self) -> Iterator[Transaction]:
        """The other way to write, for the tables of the publication alone."""
        with self._database.write() as tx:
            self.check_settings()
            yield tx

    @contextmanager
    def publication_settle(self, board: str) -> Iterator[Transaction]:
        """Only to note the answer of a push of this *board*, which counts whatever the settings
        say by now, and whatever the project is called."""
        with self._database.write_to(board) as tx:
            yield tx

    def publication_read(self):
        """One state of the board and its publication."""
        return self._database.read()

    # ------------------------------------------------------------------ reads

    def read(self, ticket_id: str) -> Ticket:
        with self._database.read() as tx:
            return self._one(tx, ticket_id)

    def _tickets(self, *, include_archived: bool, complete: bool = False) -> list[Ticket]:
        with self._database.read() as tx:
            return self._rows(tx, "" if include_archived else f"WHERE {_ACTIVE}")

    def _chunks(self) -> tuple[list[Ticket], dict[str, list[str]], dict[str, str]]:
        with self._database.read() as tx:
            return self._rows(tx), self._all_members(tx), {}

    @staticmethod
    def _all_members(tx: Transaction) -> dict[str, list[str]]:
        found: dict[str, list[str]] = {}
        for epic_id, member in tx.execute(
            "SELECT epic_id, member_id FROM chunk_members ORDER BY epic_id, position"
        ):
            found.setdefault(epic_id, []).append(member)
        return found

    def _with_detail(self, ticket_id: str) -> tuple[Ticket, str | None]:
        with self._database.read() as tx:
            ticket = self._one(tx, ticket_id)
            row = tx.execute("SELECT text FROM ticket_details WHERE ticket_id = ?", (ticket.id,)).fetchone()
            return ticket, row[0] if row is not None else None

    def log(self, ticket_id: str) -> dict:
        """What changed in a ticket since the board notes it."""
        with self._database.read() as tx:
            return change_log.read(tx, self._one(tx, ticket_id).id)

    def next_number(self) -> int:
        with self._database.read() as tx:
            return self.next_number_in(tx)

    def next_number_in(self, tx: Transaction) -> int:
        """Counted here and not in SQL, whose whole numbers have an end that an id does not."""
        parse = self.project.ids.parse
        return max((parse(ticket_id) or 0 for (ticket_id,) in tx.execute("SELECT id FROM tickets")), default=0) + 1

    def chunk_members(self, ticket_id: str) -> list[str]:
        """The members as they were set, also those that are finished since."""
        with self._database.read() as tx:
            rows = tx.execute(
                "SELECT member_id FROM chunk_members WHERE epic_id = ? ORDER BY position",
                (self._one(tx, ticket_id).id,),
            )
            return [member for (member,) in rows]

    # ------------------------------------------------------------------ checks

    def _with_details(self) -> tuple[list[Ticket], dict[str, str]]:
        """All tickets and all detail texts, of one state."""
        with self._database.read() as tx:
            details = tx.execute("SELECT ticket_id, text FROM ticket_details")
            return self._rows(tx), {ticket_id: text for ticket_id, text in details}

    def validate(
        self, *, enforcement_mode: EnforcementMode = EnforcementMode.LEGACY_READ_NEW_WRITE
    ) -> dict:
        """The general checks, those of each document, and where a document and the stored
        fields differ."""
        tickets, details = self._with_details()
        with self._one_test_catalog():
            general = super().validate(
                prescanned=tickets, check_required_fields=False, enforcement_mode=enforcement_mode
            )
        errors = [*general["errors"], *self._content_errors(tickets, details)]
        return {**general, "errors": errors, "ok": not errors}

    def _content_errors(self, tickets: Iterable[Ticket], details: Mapping[str, str]) -> list[str]:
        return [
            f"{ticket.id}: {error}"
            for ticket in tickets
            for error in (
                *chain(*findings(self.project, as_file(ticket, details.get(ticket.id)), (DOCUMENT, DETAIL)).values()),
                *stored_field_errors(self.project, ticket),
            )
        ]

    def _examine(
        self, evidence: Callable[[Sequence[Ticket]], dict[str, bool]], *, thorough: bool
    ) -> Examined:
        tickets, details = self._with_details()
        return Examined(
            tickets=tickets,
            statuses={ticket.id: _verified_status(ticket) for ticket in tickets},
            evidence=evidence(tickets),
            physical_errors=[],
            content_errors=held(lambda: self._content_errors(tickets, details) if thorough else []),
        )

    # ------------------------------------------------------------------ writes
    #
    # ``commit`` is about Git, so it means nothing here. Labels are checked before a
    # transaction starts, as that can run a command of the project's.

    def _dated(self, ticket: Ticket) -> Ticket:
        today = self._today_str()
        return dataclasses.replace(
            ticket, created=ticket.created or today, updated=ticket.updated or today
        )

    def create(self, ticket: Ticket, *, commit: bool = True) -> Ticket:
        ticket = self._checked_labels(self._dated(ticket))
        with self._write("created") as tx:
            if tx.execute("SELECT 1 FROM tickets WHERE id = ?", (ticket.id,)).fetchone():
                raise ValueError(f"Ticket {ticket.id} already exists — use next_number() under the lock")
            self._refuse_replaced(tx, ticket.depends_on)
            return self._store(tx, ticket, new=True, body_is_document=False)

    def create_next(self, ticket: Ticket, *, commit: bool = True) -> Ticket:
        ticket = self._checked_labels(self._dated(ticket))
        with self._write("created") as tx:
            self._refuse_replaced(tx, ticket.depends_on)
            return self._store(tx, self._numbered(tx, ticket), new=True, body_is_document=False)

    def _refuse_replaced(self, tx: Transaction, given: Iterable[str], already: Iterable[str] = ()) -> None:
        refuse_replaced(
            self.project.ids, lambda ticket_id: next(iter(self._rows(tx, "WHERE id = ?", (ticket_id,))), None),
            given, already=already,
        )

    def _numbered(self, tx: Transaction, ticket: Ticket) -> Ticket:
        return dataclasses.replace(ticket, id=self.project.ids.format(self.next_number_in(tx)))

    def create_chunk(
        self,
        member_ids: list[str],
        title: str,
        *,
        component: str,
        priority: Priority = Priority.P1,
        effort: Effort = Effort.L,
        classification: Classification = Classification.OTHER,
        labels: Sequence[str] = (),
        allowed_models: Sequence[str] = (),
        related: str = "None",
        commit: bool = True,
    ) -> Ticket:
        with self._database.read() as tx:
            self._members(tx, member_ids)  # what is wrong with them is said first
        epic = self._checked_labels(self._dated(Ticket(
            id=self.project.ids.placeholder,
            title=title,
            type=TicketType.EPIC,
            priority=priority,
            status=TicketStatus.TODO,
            component=self.project.components.normalize(component),
            created="",
            updated="",
            depends_on=(),
            effort=effort,
            related=related,
            body="",
            classification=classification,
            labels=tuple(labels),
            allowed_models=tuple(allowed_models),
        )))
        with self._write("created") as tx:
            members = self._members(tx, member_ids)
            epic = self._numbered(tx, epic)
            epic = self._store(tx, dataclasses.replace(epic, body=chunk_body(epic, members)), new=True)
            self._store_members(tx, epic.id, [member.id for member in members])
            return epic

    def attach_chunk_members(
        self, epic_id: str, member_ids: list[str], *, commit: bool = True, if_revision: Optional[str] = None
    ) -> Ticket:
        with self._write("members set") as tx:
            epic = self._one(tx, epic_id)
            if epic.type is not TicketType.EPIC:
                raise NotAnEpicError(epic.id, epic.type.value)
            self._expect(epic, if_revision)
            self._store_members(tx, epic.id, [member.id for member in self._members(tx, member_ids)])
            return self._raise_revision(tx, epic.id)

    def _members(self, tx: Transaction, member_ids: list[str]) -> list[Ticket]:
        if not member_ids:
            raise ValueError("chunk membership requires at least one member id")
        return [self._one(tx, member) for member in member_ids]

    def _store_members(self, tx: Transaction, epic_id: str, members: Iterable[str]) -> None:
        self._note(tx, epic_id)
        _replace_list(tx, "chunk_members", "epic_id", "member_id", epic_id, members)

    def update(
        self,
        ticket_id: str,
        *,
        body: Optional[str] = None,
        status: Optional[TicketStatus] = None,
        priority: Optional[Priority] = None,
        depends_on: Optional[Sequence[str]] = None,
        updated: Optional[str] = None,
        component: Optional[str] = None,
        classification: Optional[Classification] = None,
        labels: Optional[Sequence[str]] = None,
        allowed_models: Optional[Sequence[str]] = None,
        commit: bool = True,
        if_revision: Optional[str] = None,
    ) -> Ticket:
        changes: dict[str, object] = {
            name: value
            for name, value in (
                ("body", body), ("status", status), ("priority", priority), ("component", component),
                ("classification", classification),
            )
            if value is not None
        }
        if depends_on is not None:
            changes["depends_on"] = tuple(depends_on)
        if allowed_models is not None:
            changes["allowed_models"] = tuple(allowed_models)
        if labels is not None:
            before = dataclasses.replace(self.read(ticket_id), labels=tuple(labels))
            changes["labels"] = self._checked_labels(before).labels
        changes["updated"] = updated if updated is not None else self._today_str()
        with self._write("updated") as tx:
            current = self._one(tx, ticket_id)
            self._expect(current, if_revision)
            if status is not None and status is not current.status:
                _require_step(current, status)
            self._refuse_replaced(tx, depends_on or (), current.depends_on)
            changed = validate_proposed_update(
                self.project.ids,
                {ticket.id: ticket for ticket in self._rows(tx)},
                dataclasses.replace(current, **changes),
                validate_full_graph=priority is not None or depends_on is not None,
            )
            return self._store(tx, changed, body_is_document=body is None)

    def _move(
        self, ticket_id: str, to: TicketStatus, if_revision: str | None,
        check: Callable[[Ticket, TicketStatus], None],
    ) -> Ticket:
        with self._write(f"moved to {to.value}") as tx:
            current = self._one(tx, ticket_id)
            self._expect(current, if_revision)
            check(current, to)
            return self._store(tx, dataclasses.replace(current, status=to, updated=self._today_str()))

    def archive(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        return self._move(ticket_id, TicketStatus.DONE, if_revision, _require_step)

    def reopen(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        return self._move(ticket_id, TicketStatus.IN_PROGRESS, if_revision, _require_done)

    def reject(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        return self._move(ticket_id, TicketStatus.REJECTED, if_revision, _require_step)

    def _relabel(
        self, change: Callable[[dict[str, Ticket]], list[Ticket]], *, dry_run: bool, commit: bool
    ) -> list[Ticket]:
        with self._database.read() if dry_run else self._write("labels set") as tx:
            updates = change({ticket.id: ticket for ticket in self._rows(tx)})
            return updates if dry_run else [self._store(tx, ticket) for ticket in updates]

    def _restructure_board(self, tx: Transaction) -> Board:
        from sessionbay_tasks.restructure_result import Board

        return Board(
            (tx.board,), {one.ticket.id: one for one in self.stored(tx)}, self.next_number_in(tx), self._today_str()
        )

    def _whole_board(self) -> Board:
        with self._database.read() as tx:
            return self._restructure_board(tx)

    def _write_restructured(self, work: Callable[[Board], Result]) -> tuple[Result, dict]:
        copy: Path | None = None
        try:
            with self._write("restructured") as tx:
                result = work(self._restructure_board(tx))
                if not result.only_one_changed:
                    copy = self.before_restructure()
                for ticket_id, ticket in result.tickets.items():
                    self._store(tx, ticket, new=ticket_id in result.made, exact=True)
                for epic_id, members in result.members.items():
                    self._store_members(tx, epic_id, members)
                    if epic_id not in result.tickets:
                        self._raise_revision(tx, epic_id)
        except Exception as exc:
            if copy is None:
                raise
            raise BoardError(f"nothing was changed: {exc}. The copy made before stays at {copy}") from exc
        if copy is None:
            return result, {}
        return result, {"copy_before": str(copy), "copy_note": (
            "This copy is for an emergency and no undo: restoring it takes back the whole board, with all later work "
            "of others, and gives the numbers of new tickets again. Put a mistake right with another restructuring"
        )}

    def fill(
        self, tickets: Iterable[Ticket], members: Mapping[str, Sequence[str]], details: Mapping[str, str],
        *, revisions: Mapping[str, int] | None = None, changes: int = 0, log: change_log.Log | None = None,
    ) -> None:
        """Write a whole board into this empty one, all or nothing, with ids, dates, order and
        documents exactly as they are given. *members*, *details* and *revisions* are by ticket
        id. A ticket's revision is 1 unless it is given. *changes* is how many there were before, and *log* what was
        noted of them."""
        ids = self.project.ids
        with self._write("imported", unnamed=True) as tx:
            if tx.execute("SELECT 1 FROM tickets").fetchone():
                raise BoardError("only an empty board can be filled, and this one has tickets")
            known: set[str] = set()
            for ticket in tickets:
                number = ids.parse(ticket.id)
                if number is None or ids.format(number) != ticket.id:
                    raise ValueError(f"{ticket.id!r} is not in the form of this project's ids, {ids.example}")
                if ticket.id in known:
                    raise ValueError(f"{ticket.id} is there twice")
                known.add(ticket.id)
                self._write_row(tx, ticket, (revisions or {}).get(ticket.id, 1), new=True)
            if strange := sorted((set(members) | set(details)) - known):
                raise ValueError("members or a detail text of no ticket: " + ", ".join(strange))
            for epic_id, listed in members.items():
                _replace_list(tx, "chunk_members", "epic_id", "member_id", epic_id, listed)
            for ticket_id, text in details.items():
                tx.execute("INSERT INTO ticket_details (ticket_id, text) VALUES (?, ?)", (ticket_id, text))
            if changes:
                publication_state.change(tx, changes=changes)
            if log is not None:
                change_log.take(tx, log)


def _verified_status(ticket: Ticket) -> TicketStatus | None:
    """The status that the column and the document agree on, else None."""
    said = status_of_cell(parse_meta(ticket.body).get("Status", ""))
    return ticket.status if said is ticket.status else None


def _require_step(ticket: Ticket, to: TicketStatus) -> None:
    if to not in VALID_TRANSITIONS.get(ticket.status, set()):
        raise InvalidTransitionError(ticket.id, ticket.status.value, to.value)


def _require_done(ticket: Ticket, to: TicketStatus) -> None:
    if ticket.status is not TicketStatus.DONE:
        raise InvalidTransitionError(ticket.id, ticket.status.value, to.value)


def _replace_list(
    tx: Transaction, table: str, owner: str, column: str, ticket_id: str, entries: Iterable[str]
) -> None:
    tx.execute(f"DELETE FROM {table} WHERE {owner} = ?", (ticket_id,))
    for position, entry in enumerate(entries):
        tx.execute(
            f"INSERT INTO {table} ({owner}, position, {column}) VALUES (?, ?, ?)",
            (ticket_id, position, entry),
        )
