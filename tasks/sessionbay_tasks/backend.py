"""What every store of tickets can do, and the checks that are the same for all."""

from __future__ import annotations

import dataclasses
from abc import ABC, abstractmethod
from collections.abc import Callable, Iterator, Mapping
from contextlib import contextmanager, suppress
from typing import TYPE_CHECKING, Optional, Sequence

from sessionbay_tasks import filters, graph as graph_mod
from sessionbay_tasks.catalog import TestCatalog, read_catalog, read_expression
from sessionbay_tasks.contract import load_contract
from sessionbay_tasks.errors import CatalogError, RestructuringRefused, TaskCoreError, TicketNotFound
from sessionbay_tasks.history import (
    HistoryContractError,
    check_detail,
    check_linked_detail,
    parse_history_reference,
)
from sessionbay_tasks.labels import EnforcementMode, LabelFilter, Vocabulary
from sessionbay_tasks.model import (
    TERMINAL_STATUSES,
    Classification,
    Effort,
    Priority,
    Ticket,
    TicketStatus,
    TicketType,
)
from sessionbay_tasks.settings import Project

if TYPE_CHECKING:
    from sessionbay_tasks.restructure_result import Board, Result

LOOK_AGAIN = "the board, its settings or the plan are not as they were at the look. Nothing was changed: look again"


@dataclasses.dataclass(frozen=True)
class Detail:
    """The long text of a shortened ticket, None if it has none. *linked* tells whether the
    ticket's own text names it."""

    ticket_id: str
    text: str | None
    linked: bool


class TaskBackend(ABC):
    """The tickets of one project.

    A store reads its tickets and writes them. What follows from the tickets is worked out only
    here, so that every store gives the same answer.

    A backend is the only writer of its store. Each write holds the store's lock for all it
    does: check, read the tickets anew, take the next number, write. Reads take no lock.

    A write on a ticket that is there takes ``if_revision``, the revision that the caller has
    read. If the ticket has another by now, nothing is written. A board of files counts none and
    refuses it.

    Every write takes ``commit``. On a board of files it commits the change, so that the next
    write finds a clean tree; without it, several writes can go into one commit of the
    caller's. A database ignores it.
    """

    project: Project
    #: False while the project's command must not be run.
    _may_ask = True
    #: None outside of :meth:`_one_test_catalog`, inside a list with at most one catalog, or
    #: with the error of the project's command.
    _pinned_catalog: list[TestCatalog | CatalogError] | None = None
    #: Raises when the settings are no longer those that this board was opened with. Every write
    #: calls it when it has the store's lock: while it waited, the tickets may have been moved
    #: into another store, and one written to this one would be lost.
    check_settings: Callable[[], None] = staticmethod(lambda: None)

    # ------------------------------------------------------------------ reads

    @abstractmethod
    def read(self, ticket_id: str) -> Ticket:
        """Return the ticket for *ticket_id* (e.g. "TASK-042").

        Raises KeyError if the ticket is not found.
        """

    @abstractmethod
    def _tickets(self, *, include_archived: bool, complete: bool = False) -> list[Ticket]:
        """All tickets as one state, by priority and number. With *complete* one that cannot be
        read is an error; without it, it is left out."""

    def list(
        self,
        *,
        include_archived: bool = False,
        status: Optional[TicketStatus] = None,
        priority: Optional[Priority] = None,
        component: Optional[str] = None,
        type: Optional[TicketType] = None,
        effort: Optional[Effort] = None,
        depends_on: Optional[str] = None,
        classification: Optional[Classification] = None,
        labels: Optional[Sequence[str]] = None,
        label_filter: Optional[LabelFilter] = None,
    ) -> list[Ticket]:
        """Return tickets matching the given filters.

        When *include_archived* is False (default), Done and Rejected tickets
        are excluded.  When True all statuses are returned.

        *labels* (a sequence) matches tickets that carry ALL of the given
        labels (AND semantics) — empty/None matches every ticket.

        *label_filter* matches any requested value within an axis and every
        requested axis.
        """
        # A caller may take the answer for the whole board, so one unreadable ticket fails it.
        return filters.matching(
            self.project, self._tickets(include_archived=include_archived, complete=True),
            status=status, priority=priority, component=component, type=type, effort=effort,
            depends_on=depends_on, classification=classification, labels=labels,
            label_filter=label_filter,
        )

    def search(self, term: str, *, include_archived: bool = True) -> list[Ticket]:
        """Full-text search over ticket bodies and titles.

        Can also be called to filter by a structured field value (the caller
        is responsible for interpreting the term).  Returns all tickets whose
        body or title contains *term* (case-insensitive).
        """
        return filters.holding(self._tickets(include_archived=include_archived), term)

    def deps(self, ticket_id: str) -> dict[str, list[Ticket]]:
        """Return dependency information for *ticket_id*.

        Returns a mapping with keys:
          ``"depends_on"``  — tickets this ticket depends on
          ``"depended_on_by"`` — tickets that depend on this ticket

        A dependency on something that is no ticket of this board is left out.
        """
        canonical = self.project.ids.canonical(ticket_id)
        tickets = self._tickets(include_archived=True)
        target = next((t for t in tickets if t.id == canonical), None)
        if target is None:
            raise TicketNotFound(canonical)
        return {
            "depends_on": [t for t in tickets if t.id in self._waits_for(target)],
            "depended_on_by": [t for t in tickets if canonical in self._waits_for(t)],
        }

    def _waits_for(self, ticket: Ticket) -> set[str]:
        return {graph_mod.meant(self.project.ids, entry) for entry in ticket.depends_on}

    def _tickets_with(self, roots: Sequence[str]) -> dict[str, Ticket]:
        """All tickets by id. Every root must be one of them."""
        tickets = {t.id: t for t in self._tickets(include_archived=True)}
        for root in roots:
            canonical = graph_mod.canonical_root(self.project.ids, root)
            if canonical not in tickets:
                raise TicketNotFound(canonical)
        return tickets

    def graph(
        self,
        *,
        roots: Optional[list[str]] = None,
        direction: str = "both",
    ) -> dict:
        """Return the dependency (sub)graph as plain serialisable data.

        Result shape::

            {"nodes": [Ticket, ...], "edges": [{"from": "TASK-001", "to": "TASK-002"}, ...]}

        Edge convention: ``{from: A, to: B}`` means *A depends on B*
        (``A.depends_on`` contains ``B``).

        *roots*     — when ``None`` the WHOLE board is returned.  When a list
                      of ids is supplied, the result is the transitive closure
                      reachable from those roots (in *direction*).
        *direction* — ``"depends_on"`` (forward: what the roots depend on,
                      transitively), ``"depended_on_by"`` (reverse: what
                      transitively depends on the roots), or ``"both"`` (the
                      full connected component the roots live in).

        A cycle and an id that references no ticket are tolerated.  The walk itself is in
        :mod:`sessionbay_tasks.graph`.
        """
        tickets = self._tickets_with(roots or ())
        return graph_mod.build_graph(self.project.ids, tickets, roots=roots, direction=direction)

    def closure(self, ticket_id: str, *, direction: str = "both") -> dict:
        """Transitive closure reachable from *ticket_id*.

        Thin convenience over :meth:`graph` with ``roots=[ticket_id]``.
        *direction* is ``"both"`` | ``"depends_on"`` | ``"depended_on_by"``.
        """
        tickets = self._tickets_with([ticket_id])
        return graph_mod.closure(self.project.ids, tickets, ticket_id, direction=direction)

    def is_blocked(self, ticket_id: str) -> dict:
        """Resolve the dispatchability policy for *ticket_id*.

        Layers over :meth:`closure` (``direction="depends_on"``) — no parallel
        graph.  Returns ``{"blocked": bool, "blocked_by": [{"id": "TASK-NNN",
        "status": "..."}, ...]}`` where ``blocked`` is True iff ANY transitive
        dependency is NOT ``Done``.  ``Rejected`` deps BLOCK (abandoned ≠
        satisfied) and surface distinctly via the ``status`` field so the UI
        can render "blocked by TASK-YYY (rejected)".

        The root itself is excluded from ``blocked_by``.  ``blocked_by`` is
        sorted by id for deterministic output across backends.  Raises
        ``TicketNotFound`` if *ticket_id* does not exist.
        """
        return graph_mod.is_blocked(self.project.ids, self._tickets_with([ticket_id]), ticket_id)

    @abstractmethod
    def _chunks(self) -> tuple[list[Ticket], dict[str, list[str]], dict[str, str]]:
        """All tickets, the members of each Epic that has some, and what is wrong with a list of
        members that cannot be read, by Epic. All of one state."""

    def board_snapshot(self) -> dict[str, object]:
        """The whole board as one state. ``blocked_by`` and ``chunk_members`` hold only
        tickets that have some; ``chunk_errors`` names each Epic whose list of members cannot
        be read, so that one bad file does not hide the board."""
        tickets, members, errors = self._chunks()
        return {
            "tickets": tickets,
            "blocked_by": graph_mod.blocked_board(self.project.ids, {t.id: t for t in tickets}),
            "chunk_members": members,
            "chunk_errors": errors,
        }

    @abstractmethod
    def _with_detail(self, ticket_id: str) -> tuple[Ticket, str | None]:
        """The ticket and its detail text as it is stored, of one state."""

    def history(self, ticket_id: str) -> Detail:
        """The long text of a ticket that was shortened, checked. One that the ticket's text no
        longer names, as after a new body, is still there."""
        ids = self.project.ids
        try:
            ticket, text = self._with_detail(ticket_id)
            reference = parse_history_reference(ids, ticket.id, ticket.body)
            if reference is not None:
                check_linked_detail(ids, ticket.id, reference, text)
            elif text is not None:
                check_detail(ids, ticket.id, text)
        except HistoryContractError as exc:
            raise TaskCoreError(f"{ids.canonical(ticket_id)}: {exc}") from exc
        return Detail(ticket.id, text, reference is not None)

    @abstractmethod
    def next_number(self) -> int:
        """Return the next sequential ticket number (max existing + 1).

        Must be computed atomically under the write lock so two concurrent
        writers cannot derive the same number.
        """

    # ------------------------------------------------------------------ writes

    def _vocabulary_for(self, labels: Sequence[str]) -> Optional[Vocabulary]:
        """The contract's values, when one of *labels* needs them."""
        rules = self.project.labels
        if rules.contract is None or not rules.needs_contract(labels):
            return None
        return load_contract(rules.contract, rules, self.project.release, self.project.ids)[1]

    def _test_catalog_for(self, labels: Sequence[str]) -> Optional[TestCatalog]:
        """The project's test names, when one of *labels* is a test label. None when the
        settings give no command that prints them."""
        rule = self.project.test_labels
        if rule is None or not self.needs_test_names(labels):
            return None
        if self._pinned_catalog is None:
            return read_catalog(rule, self.project.root)
        if not self._pinned_catalog:
            if not self._may_ask:
                raise TaskCoreError(LOOK_AGAIN)
            try:
                self._pinned_catalog.append(read_catalog(rule, self.project.root))
            except CatalogError as exc:
                self._pinned_catalog.append(exc)
        found = self._pinned_catalog[0]
        if isinstance(found, CatalogError):
            raise found
        return found

    @contextmanager
    def _one_test_catalog(self) -> Iterator[None]:
        """Ask for the test names at most once in here, so that a check of the whole board
        runs the project's command once and holds all tickets to the same names."""
        if self._pinned_catalog is not None:
            yield
            return
        self._pinned_catalog = []
        try:
            yield
        finally:
            self._pinned_catalog = None

    @contextmanager
    def asked_for_test_names(self, labels: Sequence[str]) -> Iterator[None]:
        """Run the project's command for *labels* now, for a check inside that comes under a
        lock: the command may read the board itself. If it fails, that check tells it."""
        with self._one_test_catalog():
            with suppress(CatalogError):
                self._test_catalog_for(labels)
            yield

    def needs_test_names(self, labels: Sequence[str]) -> bool:
        """Whether a check of *labels* runs the project's command."""
        rule = self.project.test_labels
        return rule is not None and bool(rule.command) and bool(rule.atoms(labels))

    def _test_label_errors(self, labels: Sequence[str]) -> list[str]:
        rule = self.project.test_labels
        return rule.errors(labels, self._test_catalog_for(labels)) if rule is not None else []

    def _checked_labels(self, ticket: Ticket) -> Ticket:
        """Check the labels of a new ticket, or a replaced set, and return the ticket with
        their normal form. The result is what must be stored."""
        rules = self.project.labels
        vocabulary = self._vocabulary_for(ticket.labels)
        errors = rules.write_errors(ticket.labels, vocabulary)
        if errors:
            raise ValueError("invalid release labels: " + "; ".join(errors))
        canonical = rules.canonical(ticket.labels, vocabulary)
        test_errors = self._test_label_errors(canonical)
        if test_errors:
            raise ValueError("invalid test labels: " + "; ".join(test_errors))
        return dataclasses.replace(ticket, labels=canonical)

    def resolve_test_labels(self, ticket_id: str) -> dict:
        """What to give the project's test runner for the ticket's test labels.

        The labels are checked again, as the tests may have changed since. With ``errors`` the
        expression is empty and must not be read as "run everything".
        """
        rule = self.project.test_labels
        labels = self.read(ticket_id).labels
        atoms = rule.atoms(labels) if rule is not None else ()
        errors = self._test_label_errors(labels) if atoms else []
        expression = (
            read_expression(rule, self.project.root, atoms) if atoms and not errors else ""
        )
        return {
            "ticket_id": ticket_id,
            "atoms": list(atoms),
            "marker_expr": expression,
            "errors": errors,
        }

    @abstractmethod
    def create(self, ticket: Ticket, *, commit: bool = True) -> Ticket:
        """Persist a new ticket and return it (potentially with server-assigned fields).

        The caller must supply a ``Ticket`` with all required fields set.
        ``ticket.id`` MUST be the canonical form.

        When *commit* (default) the write is committed to the store's git tree
        (FilesBackend); ignored by non-git backends.
        """

    @abstractmethod
    def create_next(self, ticket: Ticket, *, commit: bool = True) -> Ticket:
        """Mint the next ticket number and persist *ticket* with it, ATOMICALLY.

        This is the collision-safe creation entry point the CLI and MCP server
        MUST use: ``next_number()`` is computed and the write is performed under a
        SINGLE write-lock acquisition, so two concurrent writers can never derive
        the same number (the failure mode of calling ``next_number()`` then
        ``create()`` as two separate lock acquisitions).

        *ticket*'s ``id`` is IGNORED and overwritten with the freshly-minted
        id; every other field is used as supplied. Returns the persisted
        ticket (with its assigned id and any server-filled fields).
        """

    @abstractmethod
    def update(self, ticket_id: str, *, body: Optional[str] = None,
               status: Optional[TicketStatus] = None,
               priority: Optional[Priority] = None,
               depends_on: Optional[Sequence[str]] = None,
               updated: Optional[str] = None,
               component: Optional[str] = None,
               classification: Optional[Classification] = None,
               labels: Optional[Sequence[str]] = None,
               allowed_models: Optional[Sequence[str]] = None,
               commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        """Update mutable fields of an existing ticket and return the new state.

        Only the fields passed as keyword arguments are changed; others are
        preserved from the current stored value (re-read immediately before
        the write under the lock).
        """

    @abstractmethod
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
        """Create a ``type=Epic`` 'chunk' ticket bundling *member_ids*.

        The Epic body is a synthesized scope table of the members (mirrors the
        human-authored Epic convention).  Members are read to validate they
        exist and to populate the scope table; the Epic is created through the
        single-writer path.  Returns the created Epic.

        Membership (the ordered *member_ids* list) is persisted to a sidecar
        in the SAME locked transaction; the synthesized body is a projection
        of it (single producer).  Use :meth:`chunk_members` to read membership
        back — never parse the body.

        Raises ``TicketNotFound`` if any member id is unknown.
        """

    @abstractmethod
    def attach_chunk_members(
        self,
        epic_id: str,
        member_ids: list[str],
        *,
        commit: bool = True,
        if_revision: Optional[str] = None,
    ) -> Ticket:
        """Backfill chunk membership onto an EXISTING ``type=Epic`` ticket.

        Sibling of :meth:`create_chunk`, sharing the same persistence
        primitive (not a second write path) but targeting an existing Epic
        instead of minting one — for backfilling a prose-only bundling
        decision made before the sidecar existed.

        Raises ``TicketNotFound`` if *epic_id* or any member id is unknown,
        ``NotAnEpicError`` if *epic_id* is not ``type=Epic``, ``ValueError``
        if *member_ids* is empty. Idempotent: overwrites existing membership;
        never rewrites the Epic's body (unlike ``create_chunk``).
        """

    @abstractmethod
    def chunk_members(self, ticket_id: str) -> list[str]:
        """Return the member ids of chunk Epic *ticket_id* from the sidecar.

        Reads the persisted membership sidecar directly (never the synthesized
        body), so the body remains a regenerable projection of the membership.
        Returns ``[]`` for an Epic with no persisted membership (a
        hand-authored or pre-sidecar Epic); raises ``TicketNotFound`` if the
        ticket itself does not exist.

        Order is the dispatch order captured at :meth:`create_chunk` time.
        """

    @abstractmethod
    def archive(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        """Mark the ticket as Done and move it to the archived directory."""

    @abstractmethod
    def reopen(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        """Reopen a Done ticket as In Progress.

        This is the sole intentional exception to the normal terminal-state
        transition table. Rejected tickets remain terminal.
        """

    @abstractmethod
    def reject(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        """Mark the ticket as Rejected and move it to the archived directory."""

    def restructure(self, plan: dict, *, apply: bool = False, expect: Optional[str] = None) -> dict:
        """Merge, split, move and change tickets in one step, or tell what would happen. The
        rules are in :mod:`sessionbay_tasks.restructuring`.

        Nothing is changed without *apply*, which needs as *expect* the code that the look gave.
        The plan is worked out again under the store's lock, and only written if that gives the
        same code: then every ticket is as it was at the look."""
        from sessionbay_tasks import restructuring, restructure_plan

        request = restructure_plan.read_plan(plan)
        if apply and not expect:
            raise ValueError("look first: without --apply the plan gives the code that --expect needs")

        def work(board: Board) -> Result:
            result = restructuring.work_out(self.project, board, request, self._checked_labels)
            return result if result.problems else result.with_problems(self._cannot_hold(result))

        def work_again(board: Board) -> Result:
            with self._no_new_command():
                result = work(board)
            if not result.problems and result.code() != expect:
                result = result.with_problems([LOOK_AGAIN])
            if result.problems:
                raise RestructuringRefused(result.answer())
            return result

        # Once before the lock too: that says early what is wrong, and runs the project's command.
        with self._one_test_catalog():
            looked = work(self._whole_board())
            if not apply or looked.problems:
                return looked.answer()
            try:
                result, more = self._write_restructured(work_again)
            except RestructuringRefused as exc:
                return exc.answer
        return {**result.answer(), "applied": True, **more}

    @abstractmethod
    def _whole_board(self) -> Board:
        """One state of everything, for a look."""

    def _cannot_hold(self, result: Result) -> list[str]:
        """What keeps this store from holding the result."""
        return []

    @abstractmethod
    def _write_restructured(self, work: Callable[[Board], Result]) -> tuple[Result, dict]:
        """Write what *work* gives for the board as it is under the lock, all of it or nothing,
        and what the answer has to tell besides."""

    @contextmanager
    def _no_new_command(self) -> Iterator[None]:
        """In here the project's command for test names is not run: the store's lock is held, and
        the command may read the board."""
        self._may_ask = False
        try:
            yield
        finally:
            self._may_ask = True

    # ------------------------------------------------------------------ aggregation / validation

    def board(self) -> dict:
        """Aggregate ticket counts + groupings across the whole board.

        Backend-agnostic: built entirely on ``list(include_archived=True)``, so
        every ``TaskBackend`` implementation gets identical aggregation
        semantics for free.  Finished and rejected tickets count as ``Archived``.
        Returns::

            {
                "total": int,
                "by_status": {status_value: count, ...},
                "by_priority": {priority_value: count, ...},
                "by_component": {component: count, ...},
                "by_effort": {effort_value: count, ...},
            }
        """
        tickets = self.list(include_archived=True)
        by_status: dict[str, int] = {}
        by_priority: dict[str, int] = {}
        by_component: dict[str, int] = {}
        by_effort: dict[str, int] = {}
        for t in tickets:
            status = "Archived" if t.status in TERMINAL_STATUSES else t.status.value
            by_status[status] = by_status.get(status, 0) + 1
            by_priority[t.priority.value] = by_priority.get(t.priority.value, 0) + 1
            by_component[t.component] = by_component.get(t.component, 0) + 1
            by_effort[t.effort.value] = by_effort.get(t.effort.value, 0) + 1
        return {
            "total": len(tickets),
            "by_status": by_status,
            "by_priority": by_priority,
            "by_component": by_component,
            "by_effort": by_effort,
        }

    def release_rollup(self) -> dict[str, object]:
        """How many tickets have each value of each label axis."""
        return self.project.labels.rollup(self.list(include_archived=True))

    def validate(
        self,
        *,
        prescanned: Optional[list[Ticket]] = None,
        check_required_fields: bool = True,
        check_labels: bool = True,
        enforcement_mode: EnforcementMode = EnforcementMode.LEGACY_READ_NEW_WRITE,
    ) -> dict:
        """Check what holds for every store: no id twice, no dependency on a ticket that is
        not there, no empty field, and the labels.

        A backend that has read its tickets already gives them as *prescanned*. One that
        checks fields or labels itself by stricter means turns the check here off, so that a
        fault is reported once.

        ``ok`` means that there are no errors. A warning is a ticket without its required
        label, from before the project had one; *enforcement_mode* makes it an error.
        """
        errors: list[str] = []
        warnings: list[str] = []
        tickets = (
            prescanned if prescanned is not None
            else self.list(include_archived=True)
        )
        all_ids = {t.id: t for t in tickets}
        seen_ids: set[str] = set()

        for t in tickets:
            if t.id in seen_ids:
                errors.append(f"{t.id}: duplicate ticket id")
            seen_ids.add(t.id)

            for dep in t.depends_on:
                on = all_ids.get(graph_mod.meant(self.project.ids, dep))
                if dep.startswith(f"{self.project.ids.prefix}-") and on is None:
                    errors.append(f"{t.id}: depends on {dep} which doesn't exist")
                elif on is not None and on.replaced_by:
                    errors.append(f"{t.id}: depends on {dep}, which was replaced by {', '.join(on.replaced_by)}")
            errors.extend(f"{t.id}: {error}" for error in _redirect_errors(t, all_ids))

            if check_required_fields:
                for field_name, value in (
                    ("title", t.title),
                    ("component", t.component),
                    ("created", t.created),
                    ("updated", t.updated),
                ):
                    if not value or not value.strip():
                        errors.append(f"{t.id}: missing required field '{field_name}'")
            if check_labels:
                label_errors, label_warnings = self.project.labels.errors(
                    t.labels, enforcement_mode
                )
                errors.extend(f"{t.id}: {error}" for error in label_errors)
                warnings.extend(f"{t.id}: {warning}" for warning in label_warnings)
            # Never turned off: no caller checks these by other means.
            errors.extend(f"{t.id}: {error}" for error in self._test_label_errors(t.labels))

        return {
            "errors": errors,
            "warnings": warnings,
            "ticket_count": len(tickets),
            "ok": not errors,
        }


def _redirect_errors(ticket: Ticket, tickets: Mapping[str, Ticket]) -> Iterator[str]:
    if ticket.replaced_by and ticket.status is not TicketStatus.REJECTED:
        yield f"is replaced by another ticket, and its status is {ticket.status.value}"
    for named in ticket.replaced_by:
        if named == ticket.id:
            yield "is replaced by itself"
        elif named not in tickets:
            yield f"is replaced by {named} which doesn't exist"
