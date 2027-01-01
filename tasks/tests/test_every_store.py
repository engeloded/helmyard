"""Writes, for a board in every store. See :mod:`tests.stores`."""

from __future__ import annotations

import dataclasses
import json
import sys
import threading

import pytest

from sessionbay_tasks.catalog import CatalogError, TestLabelRule
from sessionbay_tasks.errors import InvalidTransitionError, NotAnEpicError, TicketNotFound
from sessionbay_tasks.labels import LabelRules
from sessionbay_tasks.model import Classification, Effort, Priority, Ticket, TicketStatus, TicketType
from tests.stores import TODAY, new, put
from tests.support import AXES, label_command, make_ticket, render_ticket


def document(ticket: Ticket, text: str) -> str:
    """The document that *text* below the ticket's table makes."""
    return render_ticket(dataclasses.replace(ticket, body=text), body_is_document=False)


# ---------------------------------------------------------------------- the text


TEMPLATE_SECTIONS = ("Description", "Motivation", "Acceptance Criteria", "Implementation Notes", "Test Plan")


def test_a_ticket_without_a_text_gets_the_template(board):
    body = board.read(new(board, title="One").id).body
    assert body.startswith("# DEMO-001: One\n\n| Field ")
    assert [line[3:] for line in body.splitlines() if line.startswith("## ")] == list(TEMPLATE_SECTIONS)


@pytest.mark.parametrize("text, below_the_table", [
    ("plain\nwords", "## Description\n\nplain\nwords\n"),
    ("## Description\n\nhey\n\n## More\n\nx", "## Description\n\nhey\n\n## More\n\nx\n"),
    ("# DEMO-001: Other\n\nwords", "## Description\n\nwords\n"),
    ("a\r\nb\rc", "## Description\n\na\nb\nc\n"),
])
def test_the_body_is_the_whole_document(board, text, below_the_table):
    ticket = board.read(new(board, title="One", body=text).id)
    assert ticket.body == document(ticket, text.replace("\r\n", "\n").replace("\r", "\n"))
    assert ticket.body.endswith(f"|\n\n{below_the_table}")
    assert ticket.body.count("| Ticket ") == 1


def test_old_line_ends_are_no_line_ends_until_the_text_is_read(board):
    """So a heading between them is not seen when the document is made, in every store."""
    text, below_the_table = "a\r## Description\rb", "|\n\n## Description\n\na\n## Description\nb\n"
    one = new(board, body=text).id
    assert board.read(one).body.endswith(below_the_table)
    board.update(one, body="other")
    board.update(one, body=text)
    assert board.read(one).body.endswith(below_the_table)


def test_a_change_of_nothing_changes_only_the_date(board):
    before = board.read(new(board, body="kept", labels=("release:v1", "own"), updated="2025-01-02").id)
    board.update(before.id)
    after = board.read(before.id)
    assert (before.updated, after.updated) == ("2025-01-02", TODAY)
    assert after == dataclasses.replace(
        before, updated=TODAY, body=before.body.replace("2025-01-02", TODAY), revision=after.revision
    )


def test_a_given_text_is_text_even_if_it_is_a_document(board):
    made = new(board, title="One", body="first")
    whole = board.read(made.id).body
    board.update(made.id, body=whole)
    assert board.read(made.id).body.count("| Ticket ") == 2


def test_every_change_is_in_the_document(board):
    one = new(board, title="One", body="kept words").id
    new(board, title="Two")
    for change in (
        lambda: board.update(one, status=TicketStatus.IN_PROGRESS),
        lambda: board.update(one, depends_on=("DEMO-002",)),
        lambda: board.update(one, labels=("release:v2", "free")),
        lambda: board.update(one, allowed_models=("b", "a")),
        lambda: board.update(one, component="sso"),
        lambda: board.archive(one),
        lambda: board.reopen(one),
        lambda: board.reject(one),
    ):
        change()
        ticket = board.read(one)
        assert ticket.body == document(ticket, "kept words")
        assert ticket.updated == TODAY


@pytest.mark.parametrize("text", ["other words", ""])
def test_a_new_text_replaces_the_old_one(board, text):
    one = new(board, body="old words").id
    board.update(one, body=text)
    ticket = board.read(one)
    assert ticket.body == document(ticket, text) and "old words" not in ticket.body


def test_an_epic_lists_its_members_and_attaching_leaves_its_text(board):
    new(board, title="One | pipe")
    new(board, title="Two")
    epic = board.create_chunk(["1", "2"], "All", component="sso", labels=("release:v1",))
    text = board.read(epic.id).body
    assert "| G1 | DEMO-001 | P2 | One \\| pipe |" in text and text.count("| Ticket ") == 2
    board.attach_chunk_members(epic.id, ["2"])
    assert board.read(epic.id).body == text
    board.update(epic.id, status=TicketStatus.IN_PROGRESS)
    assert "| G2 | DEMO-002 | P2 | Two |" in board.read(epic.id).body


# ---------------------------------------------------------------------- the fields


@pytest.mark.parametrize("given, kept", [
    ({"title": " two\nlines\r\nhere "}, {"title": "two lines here"}),
    ({"title": "a | b\\c \\"}, {"title": "a | b\\c \\"}),
    ({"title": "", "component": "", "related": ""}, {"title": "", "component": "", "related": ""}),
    ({"related": "x | y\nz"}, {"related": "x | y z"}),
    ({"labels": ("release:v1", "x,y", "None")}, {"labels": ("release:v1", "x", "y")}),
    ({"depends_on": ("DEMO-009 (a note)", "free text", "None")}, {"depends_on": ("DEMO-009 (a note)", "free text")}),
    ({"depends_on": ("DEMO-009", "DEMO-009")}, {"depends_on": ("DEMO-009", "DEMO-009")}),
])
def test_fields_come_back_as_a_table_holds_them(board, given, kept):
    ticket = board.read(new(board, **given).id)
    assert {name: getattr(ticket, name) for name in kept} == kept


def test_models_keep_their_order_and_doubles(board):
    one = new(board).id
    board.update(one, allowed_models=("b", "a", "b"))
    assert board.read(one).allowed_models == ("b", "a", "b")
    board.update(one, allowed_models=())
    assert board.read(one).allowed_models == ()


def test_an_epic_has_its_type(board):
    new(board)
    assert board.create_chunk(["1"], "All", component="T", labels=("release:v1",)).type is TicketType.EPIC


def test_all_fields_come_back(board):
    given = dataclasses.replace(
        make_ticket(
            number=10, title="All", status=TicketStatus.IN_PROGRESS, priority=Priority.P0,
            component="ordering", effort=Effort.L, depends_on=("DEMO-001", "DEMO-002"),
            related="IDEA-001", created="2025-01-02", updated="2025-03-04",
            labels=("release:v1", "billing"),
        ),
        type=TicketType.BUG, classification=Classification.TECH_DEBT, allowed_models=("b", "a"),
    )
    put(board, given)
    ticket = board.read("10")
    assert ticket == dataclasses.replace(
        given, component="Orders", body=ticket.body, revision=ticket.revision
    )


# ---------------------------------------------------------------------- numbers and dates


def test_new_tickets_are_numbered_and_dated(board):
    first = board.create_next(make_ticket(number=999, created="", updated=""))
    assert (first.id, first.created, first.updated) == ("DEMO-001", TODAY, TODAY)
    assert new(board, number=1).id == "DEMO-002"
    dated = board.read(new(board, created="2025-01-02", updated="2025-03-04").id)
    assert (dated.id, dated.created, dated.updated) == ("DEMO-003", "2025-01-02", "2025-03-04")


def test_a_number_is_not_given_twice(board):
    put(board, make_ticket(number=1, title="Kept"))
    with pytest.raises(ValueError, match="already exists"):
        put(board, make_ticket(number=1, title="Lost"))
    assert board.read("1").title == "Kept"


def test_threads_get_numbers_of_their_own(board):
    ids: list[str] = []
    threads = [threading.Thread(target=lambda: ids.append(new(board).id)) for _ in range(4)]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join(30)
    assert sorted(ids) == ["DEMO-001", "DEMO-002", "DEMO-003", "DEMO-004"]


# ---------------------------------------------------------------------- status

TODO, DOING, FUTURE = TicketStatus.TODO, TicketStatus.IN_PROGRESS, TicketStatus.FUTURE
DONE, REJECTED = TicketStatus.DONE, TicketStatus.REJECTED
#: The steps that a ticket may take, written out and not taken from the engine.
STEPS = {
    TODO: {DOING, FUTURE, REJECTED},
    DOING: {TODO, FUTURE, DONE, REJECTED},
    FUTURE: {TODO, DOING, REJECTED},
    DONE: set(),
    REJECTED: set(),
}


@pytest.mark.parametrize("now", TicketStatus)
def test_only_the_allowed_steps(board, now):
    for number, to in enumerate(TicketStatus, 1):
        put(board, make_ticket(number=number, status=now))
        if to is now or to in STEPS[now]:
            assert board.update(str(number), status=to).status is to
            assert board.read(str(number)).status is to
        else:
            with pytest.raises(InvalidTransitionError):
                board.update(str(number), status=to)
            assert board.read(str(number)).status is now


@pytest.mark.parametrize("command, to, starts", [
    ("archive", DONE, {DOING}), ("reopen", DOING, {DONE}), ("reject", REJECTED, {TODO, DOING, FUTURE}),
])
def test_the_named_steps(board, command, to, starts):
    for number, now in enumerate(TicketStatus, 1):
        put(board, make_ticket(number=number, status=now, updated="2025-01-01"))
        if now in starts:
            assert getattr(board, command)(str(number)).status is to
            after = board.read(str(number))
            assert (after.status, after.updated) == (to, TODAY)
        else:
            with pytest.raises(InvalidTransitionError):
                getattr(board, command)(str(number))
            assert board.read(str(number)).status is now


@pytest.mark.parametrize("status", [DONE, REJECTED])
def test_a_finished_ticket_can_still_be_changed(board, status):
    put(board, make_ticket(status=status))
    board.update("1", component="Stock", body="later words")
    ticket = board.read("1")
    assert (ticket.status, ticket.component) == (status, "Stock")
    assert "later words" in ticket.body


def test_what_is_not_there(board):
    new(board)
    for use in (
        lambda: board.read("9"),
        lambda: board.update("9", body="x"),
        lambda: board.archive("9"),
        lambda: board.reopen("9"),
        lambda: board.reject("9"),
        lambda: board.chunk_members("9"),
        lambda: board.attach_chunk_members("9", ["1"]),
        lambda: board.history("9"),
        lambda: board.deps("9"),
        lambda: board.graph(roots=["1", "9"]),
        lambda: board.closure("9"),
        lambda: board.is_blocked("9"),
    ):
        with pytest.raises(TicketNotFound):
            use()


# ---------------------------------------------------------------------- dependencies


def everything(board) -> dict:
    return board.board_snapshot()


@pytest.fixture()
def three(board):
    """Three tickets, the last depends on the first."""
    put(board, make_ticket(number=1), make_ticket(number=2), make_ticket(number=3, depends_on=("DEMO-001",)))
    return board


@pytest.mark.parametrize("ticket, wanted", [
    ("3", ("not-a-ticket",)),
    ("3", ("demo-002", "DEMO-002")),
    ("3", ("DEMO-002", "")),
    ("3", ("DEMO-999",)),
    ("3", ("DEMO-003",)),
    ("1", ("DEMO-003",)),
], ids=["no id", "twice", "empty", "unknown", "itself", "cycle of two"])
def test_dependencies_that_are_refused_change_nothing(three, ticket, wanted):
    before = everything(three)
    with pytest.raises(ValueError):
        three.update(ticket, depends_on=wanted, status=TicketStatus.IN_PROGRESS)
    assert everything(three) == before


def test_a_cycle_of_three_is_refused(three):
    three.update("2", depends_on=("DEMO-003",))
    before = everything(three)
    with pytest.raises(ValueError, match="cycle"):
        three.update("1", depends_on=("DEMO-002",))
    assert everything(three) == before


@pytest.mark.parametrize("change", [{"depends_on": ("DEMO-001",)}, {"priority": Priority.P0}])
def test_an_unknown_one_elsewhere_stops_a_change_of_the_graph(board, change):
    put(board, make_ticket(number=1, depends_on=("DEMO-999",)), make_ticket(number=2))
    before = everything(board)
    with pytest.raises(ValueError, match="existing dependency is unknown: DEMO-999"):
        board.update("2", **change)
    assert everything(board) == before
    assert board.update("2", component="Stock").component == "Stock"


def test_dependencies_are_replaced_left_and_cleared(three):
    three.update("3", depends_on=("demo-002",))
    assert three.read("3").depends_on == ("DEMO-002",)
    three.update("3", body="x")
    assert three.read("3").depends_on == ("DEMO-002",)
    assert three.is_blocked("3")["blocked_by"] == [{"id": "DEMO-002", "status": "Todo"}]
    three.update("3", depends_on=())
    assert three.read("3").depends_on == ()
    assert three.graph(roots=["3"])["edges"] == [] and not three.is_blocked("3")["blocked"]


@pytest.mark.parametrize("priority", Priority)
def test_several_fields_at_once(three, priority):
    three.update("3", status=TicketStatus.IN_PROGRESS, priority=priority, depends_on=("demo-002",))
    ticket = three.read("3")
    assert (ticket.status, ticket.priority) == (TicketStatus.IN_PROGRESS, priority)
    assert ticket.depends_on == ("DEMO-002",)
    assert three.validate()["errors"] == []


def test_a_priority_that_is_no_priority(three):
    before = everything(three)
    with pytest.raises(ValueError):
        three.update("3", priority="P0")
    assert everything(three) == before


# ---------------------------------------------------------------------- labels


@pytest.mark.parametrize("labels, reason", [
    (("free",), "release"),
    (("release:v1", "release:v2"), "release"),
    (("release:v9",), "v9"),
    (("release:untriaged",), "reserved for migration only"),
])
def test_labels_that_are_refused(board, labels, reason):
    with pytest.raises(ValueError, match=reason):
        new(board, labels=labels)
    assert board.next_number() == 1
    new(board)
    with pytest.raises(ValueError, match=reason):
        board.update("1", labels=labels)
    assert board.read("1").labels == ("release:v1",)


def test_labels_are_written_in_one_form(board):
    new(board, labels=("Release:V1", "Own Words"))
    assert board.read("1").labels == ("release:v1", "Own Words")
    board.update("1", labels=("RELEASE:v2", "a"), classification=Classification.STABILITY)
    board.update("1", body="text")
    ticket = board.read("1")
    assert (ticket.labels, ticket.classification) == (("release:v2", "a"), Classification.STABILITY)


def test_labels_of_the_contract(store, tmp_path):
    contract = tmp_path / "contract.json"
    contract.write_text(json.dumps({"version": 1, "providers": ["nova"]}))
    board = store.make(tmp_path / "board", labels=LabelRules(AXES, contract), release=None)
    assert new(board, labels=("release:v1", "Provider:Nova")).labels == ("release:v1", "provider:nova")
    with pytest.raises(ValueError, match="provider"):
        new(board, labels=("release:v1", "provider:other"))


@pytest.mark.parametrize("command", ["works", "missing", "fails"])
def test_labels_of_tests(store, tmp_path, command):
    rule = {
        "works": lambda: label_command(tmp_path),
        "missing": lambda: TestLabelRule("test", None),
        "fails": lambda: TestLabelRule("test", (sys.executable, "-I", "-c", "raise SystemExit(3)")),
    }[command]()
    board = store.make(
        tmp_path / "board", labels=LabelRules(AXES, None), release=None, test_labels=rule
    )
    if command == "works":
        new(board, labels=("release:v1", "test:auth"))
        assert board.validate()["errors"] == []
    refusal = CatalogError if command == "fails" else ValueError
    with pytest.raises(refusal):
        new(board, labels=("release:v1", "test:unknown"))
    assert len(board.list()) == (1 if command == "works" else 0)


# ---------------------------------------------------------------------- Epics


@pytest.fixture()
def bundled(board):
    """Three tickets, and an Epic without members."""
    put(board, *(make_ticket(number=n, title=f"T{n}") for n in (1, 2, 3)))
    put(board, dataclasses.replace(make_ticket(number=4, title="By hand"), type=TicketType.EPIC))
    return board


def chunk(board, members, **more) -> Ticket:
    return board.create_chunk(members, "All", component="ordering", labels=("release:v1",), **more)


@pytest.mark.parametrize("given, kept", [
    (["DEMO-003", "DEMO-001", "DEMO-002"], ["DEMO-003", "DEMO-001", "DEMO-002"]),
    (["1", "demo-002"], ["DEMO-001", "DEMO-002"]),
    (["1", "DEMO-001"], ["DEMO-001", "DEMO-001"]),
])
def test_members_keep_order_and_doubles(store, bundled, given, kept):
    epic = chunk(bundled, given, classification=Classification.NEW_FEATURE, allowed_models=("b", "a"))
    again = store.again(bundled)
    assert again.chunk_members(epic.id) == kept
    ticket = again.read(epic.id)
    assert (ticket.id, ticket.component, ticket.depends_on) == ("DEMO-005", "Orders", ())
    assert (ticket.classification, ticket.allowed_models) == (Classification.NEW_FEATURE, ("b", "a"))
    again.attach_chunk_members("4", given)
    assert again.chunk_members("4") == kept


def test_members_that_are_refused(bundled):
    before = everything(bundled)
    for members, reason in (([], ValueError), (["1", "77"], TicketNotFound)):
        with pytest.raises(reason):
            chunk(bundled, members)
        with pytest.raises(reason):
            bundled.attach_chunk_members("4", members)
    with pytest.raises(NotAnEpicError):
        bundled.attach_chunk_members("1", ["2"])
    assert everything(bundled) == before


def test_members_are_replaced_and_stay_when_finished(bundled):
    assert bundled.chunk_members("4") == bundled.chunk_members("1") == []
    bundled.attach_chunk_members("4", ["1"])
    bundled.attach_chunk_members("4", ["2", "3"])
    bundled.reject("2")
    assert bundled.chunk_members("4") == ["DEMO-002", "DEMO-003"]
    assert bundled.read("4").title == "By hand"
