"""Tests for the Ticket model and enumerations."""

from __future__ import annotations

import dataclasses

import pytest

from sessionbay_tasks.model import (
    Effort,
    Priority,
    TERMINAL_STATUSES,
    Ticket,
    TicketStatus,
    TicketType,
    VALID_TRANSITIONS,
)


def make_ticket(**overrides) -> Ticket:
    defaults = dict(
        id="DEMO-001",
        title="A test ticket",
        type=TicketType.TASK,
        priority=Priority.P2,
        status=TicketStatus.TODO,
        component="Testing",
        created="2026-06-27",
        updated="2026-06-27",
        depends_on=(),
        effort=Effort.M,
        related="None",
        body="",
    )
    defaults.update(overrides)
    return Ticket(**defaults)


class TestTicketImmutability:
    def test_ticket_is_frozen(self):
        t = make_ticket()
        with pytest.raises((dataclasses.FrozenInstanceError, AttributeError)):
            t.title = "mutated"  # type: ignore[misc]

    def test_with_status_returns_new_instance(self):
        t = make_ticket(status=TicketStatus.TODO)
        t2 = t.with_status(TicketStatus.IN_PROGRESS)
        assert t.status == TicketStatus.TODO
        assert t2.status == TicketStatus.IN_PROGRESS
        assert t is not t2

    def test_with_body_returns_new_instance(self):
        t = make_ticket(body="old")
        t2 = t.with_body("new")
        assert t.body == "old"
        assert t2.body == "new"


class TestTicketNumber:
    def test_number_parsed_from_id(self):
        t = make_ticket(id="DEMO-042")
        assert t.number == 42

    def test_number_zero_padded(self):
        t = make_ticket(id="DEMO-001")
        assert t.number == 1


class TestTicketStatus:
    def test_to_dir(self):
        assert TicketStatus.TODO.to_dir() == "todo"
        assert TicketStatus.IN_PROGRESS.to_dir() == "in-progress"
        assert TicketStatus.FUTURE.to_dir() == "future"
        assert TicketStatus.DONE.to_dir() == "archived"
        assert TicketStatus.REJECTED.to_dir() == "archived"

    def test_from_dir(self):
        assert TicketStatus.from_dir("todo") == TicketStatus.TODO
        assert TicketStatus.from_dir("in-progress") == TicketStatus.IN_PROGRESS
        assert TicketStatus.from_dir("future") == TicketStatus.FUTURE
        assert TicketStatus.from_dir("archived") == TicketStatus.DONE  # default


class TestValidTransitions:
    def test_todo_can_go_to_in_progress(self):
        assert TicketStatus.IN_PROGRESS in VALID_TRANSITIONS[TicketStatus.TODO]

    def test_done_has_no_transitions(self):
        assert len(VALID_TRANSITIONS[TicketStatus.DONE]) == 0

    def test_rejected_has_no_transitions(self):
        assert len(VALID_TRANSITIONS[TicketStatus.REJECTED]) == 0

    def test_in_progress_can_reach_done(self):
        assert TicketStatus.DONE in VALID_TRANSITIONS[TicketStatus.IN_PROGRESS]

    def test_in_progress_can_be_rejected(self):
        assert TicketStatus.REJECTED in VALID_TRANSITIONS[TicketStatus.IN_PROGRESS]


def test_canonical_row_key_agrees_with_ticket_number():
    """The INDEX projection sorts by ``(number, id)``; the repair recovers that
    key from an id alone.  A divergence would misplace every restored row with
    nothing failing, so the two derivations are pinned together."""
    from tests.support import row_key

    for ticket_id in ("DEMO-001", "DEMO-042", "DEMO-655", "DEMO-1000"):
        ticket = make_ticket(id=ticket_id)
        assert row_key(ticket.id) == (ticket.number, ticket.id)


class TestTerminalStatuses:
    """The named set must keep agreeing with both facts it stands for, so adding
    a status can never leave it silently stale."""

    def test_matches_the_statuses_with_no_outgoing_transition(self):
        assert TERMINAL_STATUSES == {
            status for status, targets in VALID_TRANSITIONS.items() if not targets
        }

    def test_matches_the_statuses_homed_in_the_archived_directory(self):
        assert TERMINAL_STATUSES == {
            status for status in TicketStatus if status.to_dir() == "archived"
        }
