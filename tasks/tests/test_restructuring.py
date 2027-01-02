"""The rules of a restructuring. What is written, and how, is in test_restructure_board.py."""

from __future__ import annotations

import pytest

from sessionbay_tasks.model import Classification, Effort, Priority, TicketType
from tests.stores import TODAY
from tests.support import sqlite_backend
from tests.support_restructure import (
    ACTIVE, DONE, FUTURE, REJECTED, TODO, add, change, do, everything, holds, ident, look, merge, move, names, open_work,
    plan, refused, split, waits,
)


@pytest.fixture()
def board():
    return sqlite_backend(today=TODAY)


def tickets(board) -> dict:
    return {ticket.id: ticket for ticket in board.list(include_archived=True)}


# ---------------------------------------------------------------------- merge


def test_merging_one_ticket(board):
    add(board, 1)
    add(board, 5, 1, body="my words")
    add(board, 7, 2, "outside", title="Seven | pipe")
    add(board, 2)
    add(board, 9, 7)
    add(board, 10, 7, 5)
    add(board, 11, 7, status=DONE, updated="2026-01-01")
    add(board, 12, 1)
    answer = do(board, merge(7, into=5))

    five, seven = board.read("5"), board.read("7")
    assert five.depends_on == (*names(1, 2), "outside")
    assert five.body.endswith("my words\n\n## Merged tickets\n\n- DEMO-007: Seven | pipe\n")
    assert (seven.status, seven.replaced_by, five.replaced_by) == (REJECTED, names(5), ())
    assert "| Replaced By  | DEMO-005 " in seven.body
    assert [waits(board, one) for one in (9, 10, 11, 12)] == [names(5), names(5), names(5), names(1)]
    assert (board.read("9").updated, board.read("11").updated, five.updated) == (TODAY, "2026-01-01", TODAY)
    assert answer["closed"] == [{"id": ident(7), "title": "Seven | pipe", "replaced_by": [ident(5)]}]
    assert [(one["id"], one["fields"]) for one in answer["changed"]] == [
        (ident(5), ["depends_on", "body"]), *((ident(one), ["depends_on"]) for one in (9, 10, 11)),
    ]


def test_merging_several_keeps_the_places_in_every_list(board):
    for number in (1, 2, 3):
        add(board, number)
    add(board, 5, 1, 1 + 1)
    add(board, 6, 3, 2, 7)
    add(board, 7, 5)
    add(board, 9, 7, 3, 5)
    add(board, 10, 6, 3, 7)
    do(board, merge(6, 7, into=5))
    assert waits(board, 5) == names(1, 2, 3)
    assert waits(board, 9) == names(3, 5)
    assert waits(board, 10) == names(5, 3)
    assert waits(board, 6) == names(3, 2, 5)
    assert waits(board, 7) == names(5)


def test_notes_name_what_the_target_does_not_take(board):
    add(board, 5, labels=("release:v1",))
    add(board, 7, priority=Priority.P0, labels=("release:v1", "own"))
    add(board, 8, priority=Priority.P3)
    assert look(board, merge(7, 8, into=5))["notes"] == [
        "DEMO-007 had the priority P0, and DEMO-005 keeps P2", "DEMO-007 had labels that DEMO-005 does not have: own",
    ]


@pytest.mark.parametrize("operation, error", [
    (merge(5, into=5), "DEMO-005 cannot be merged into itself"),
    (merge(4, into=5), "DEMO-004 is Done"),
    (merge(5, into=4), "DEMO-004 is Done"),
    (merge(6, into=5), "an Epic can be merged with Epics only"),
    (merge(99, into=5), "there is no ticket DEMO-099"),
    ({"op": "merge", "tickets": ["DEMO-007", "7"], "into": "5"}, "DEMO-007 is named twice"),
])
def test_what_cannot_be_merged(board, operation, error):
    add(board, 4, status=DONE)
    add(board, 5)
    add(board, 6, epic=True)
    add(board, 7)
    assert refused(board, operation) == f"operation 1: {error}" or error in refused(board, operation)


@pytest.mark.parametrize("entry", ["DEMO-007 (a note)", "demo-007", "7"])
def test_another_spelling_of_a_merged_ticket_is_refused_until_it_is_set_right(board, entry):
    add(board, 5)
    add(board, 7)
    add(board, 9, entry)
    error = refused(board, merge(7, into=5))
    assert ident(9) in error and repr(entry) in error
    do(board, change(9, set={"depends_on": [ident(7)]}), merge(7, into=5))
    assert waits(board, 9) == names(5)


@pytest.mark.parametrize("where", [5, 7, 9])
def test_another_spelling_in_a_list_that_changes_is_refused(board, where):
    add(board, 1)
    strange = "DEMO-001 (a note)"
    add(board, 5, *([strange] if where == 5 else []))
    add(board, 7, *([strange] if where == 7 else []), "outside")
    add(board, 9, 7, *([strange] if where == 9 else []))
    add(board, 10, strange)
    assert ident(where) in (error := refused(board, merge(7, into=5))) and repr(strange) in error
    do(board, change(where, remove={"depends_on": [strange]}), merge(7, into=5))
    assert waits(board, 10) == (strange,)


def test_merging_epics_joins_their_members(board):
    for number in (1, 2, 3, 4):
        add(board, number)
    add(board, 10, epic=True)
    add(board, 11, members=(3, 2, 4))
    board.attach_chunk_members("10", list(names(1, 2, 11)))
    add(board, 12, members=(11, 1, 10))
    add(board, 13, members=(10, 11))
    board.update("13", status=ACTIVE)
    board.archive("13")
    add(board, 14, members=(11,))
    answer = do(board, merge(11, into=10))
    assert holds(board, 10) == names(1, 2, 3, 4)
    assert holds(board, 11) == ()
    assert [holds(board, one) for one in (12, 13, 14)] == [names(1, 10), names(10), names(10)]
    assert answer["members"] == {
        ident(10): list(names(1, 2, 3, 4)), ident(11): [], ident(12): list(names(1, 10)), ident(13): [ident(10)],
        ident(14): [ident(10)],
    }


def test_a_member_twice_in_a_source_comes_once(board):
    for number in (1, 2):
        add(board, number)
    add(board, 10, members=(2,))
    add(board, 11, members=(1, 2, 1))
    do(board, merge(11, into=10))
    assert holds(board, 10) == names(2, 1)


def test_an_epic_never_becomes_its_own_member_over_others(board):
    add(board, 1)
    add(board, 12, members=(1,))
    add(board, 11, members=(12,))
    add(board, 10, members=(11,))
    assert "an Epic would become its own member: DEMO-011 -> DEMO-010 -> DEMO-011" in refused(board, merge(12, into=10))


def test_a_merge_that_makes_a_cycle_is_refused_with_its_path(board):
    add(board, 5)
    add(board, 6, 5)
    add(board, 7, 6)
    assert "a cycle: DEMO-005 -> DEMO-006 -> DEMO-005" in refused(board, merge(7, into=5))


def test_an_old_cycle_does_not_block(board):
    add(board, 1, 2)
    add(board, 2, 1)
    add(board, 5)
    add(board, 7)
    do(board, merge(7, into=5))


# ---------------------------------------------------------------------- split


def test_closing_a_split_ticket(board):
    add(board, 1)
    add(board, 10, 1, "outside", component="Auth", labels=("release:v1", "own"), effort=Effort.L, body="old words")
    add(board, 11, 10)
    add(board, 12, 1, status=DONE, updated="2026-01-01")
    add(board, 20, members=(1, 10, 12))
    answer = do(board, split(
        10, "close", {"name": "api", "title": "The API", "body": "    code first\n\nwords"},
        {"title": "The page", "depends_on": ["@api", ident(12)], "priority": "P0", "labels": ["release:v2"], "type": "Bug"},
    ))
    api, page, original = board.read("21"), board.read("22"), board.read("10")
    assert (api.depends_on, page.depends_on) == ((ident(1), "outside"), (ident(1), "outside", *names(21, 12)))
    assert (api.component, api.labels, api.effort, api.related, api.status) == (
        "Auth", ("release:v1", "own"), Effort.L, ident(10), TODO
    )
    assert (page.priority, page.labels, page.type, api.created) == (Priority.P0, ("release:v2",), TicketType.BUG, TODAY)
    assert api.body.endswith("|\n\n## Description\n\n    code first\n\nwords\n")
    assert (original.status, original.replaced_by, original.depends_on) == (REJECTED, names(21, 22), (ident(1), "outside"))
    assert "old words" in original.body
    assert waits(board, 11) == names(21, 22)
    assert holds(board, 20) == names(1, 21, 22, 12)
    assert answer["created"] == [
        {"id": ident(21), "title": "The API", "name": "api"}, {"id": ident(22), "title": "The page"}
    ]


def test_keeping_a_split_ticket(board):
    add(board, 1)
    add(board, 10, 1, status=FUTURE, updated="2026-01-01")
    add(board, 11, 10)
    add(board, 12, members=(10, 1))
    before = board.read("10")
    do(board, split(10, "keep", "Part"))
    assert board.read("10") == before
    assert (board.read("13").status, waits(board, 13)) == (FUTURE, names(1))
    assert (waits(board, 11), holds(board, 12)) == (names(10, 13), names(10, 13, 1))


def test_an_original_that_becomes_an_epic_waits_for_its_parts(board):
    add(board, 1)
    add(board, 10, 1)
    add(board, 11, 10)
    add(board, 12, members=(10,))
    do(board, split(10, "epic", "One", {"title": "Two", "type": "Feature"}))
    epic = board.read("10")
    assert (epic.type, epic.depends_on, holds(board, 10)) == (TicketType.EPIC, names(1, 13, 14), names(13, 14))
    assert (waits(board, 11), holds(board, 12)) == (names(10), names(10))
    # Closed first, it frees nobody, also not one that came later.
    board.update("10", status=ACTIVE)
    board.archive("10")
    add(board, 30, 10)
    for waiting in (11, 30):
        assert set(names(13, 14)) <= open_work(tickets(board), ident(waiting))


def test_splitting_an_epic_with_its_members(board):
    for number in (1, 2, 3, 4):
        add(board, number)
    add(board, 10, members=(1, 2, 3, 4))
    add(board, 11, members=(10,))
    do(board, split(10, "keep", {"title": "Half", "members": [ident(4), ident(2)]}))
    assert (holds(board, 10), holds(board, 12), holds(board, 11)) == (names(1, 3), names(4, 2), names(10, 12))
    do(board, split(10, "close", {"title": "A", "members": [ident(3)]}, {"title": "B", "members": [ident(1)]}))
    assert (holds(board, 10), holds(board, 13), holds(board, 14)) == ((), names(3), names(1))
    assert holds(board, 11) == names(13, 14, 12)
    assert board.read("13").type is TicketType.EPIC


@pytest.mark.parametrize("parts, error", [
    ([{"title": "A", "members": [ident(1)]}, {"title": "B", "members": [ident(1)]}], "DEMO-001 is given to two parts"),
    ([{"title": "A", "members": [ident(3)]}, "B"], "DEMO-003 is no member of DEMO-010"),
    ([{"title": "A", "members": [ident(1)]}, "B"], "every member has to go to a part: DEMO-002"),
    ([{"title": "A", "type": "Task"}, "B"], "the parts of an Epic are Epics"),
    ([{"title": "A", "name": "x"}, {"title": "B", "name": "x"}], "two parts have the name x"),
    ([{"title": "A", "depends_on": ["@y"]}, "B"], "no part was named @y"),
    ([{"title": "A", "depends_on": ["DEMO-010"]}, "B"], "cannot depend on DEMO-010"),
    ([{"title": "A", "depends_on": ["3"]}, "B"], "depends_on takes ids like DEMO-NNN"),
    ([{"title": "A", "labels": ["release:v1", "release:v2"]}, "B"], "invalid release labels"),
    ([{"title": "A", "body": "**Effort:** S\n\n## Description\n\nx"}, "B"], "'**Effort:**' above its first section"),
])
def test_what_an_epic_cannot_be_split_into(board, parts, error):
    for number in (1, 2, 3):
        add(board, number)
    add(board, 10, members=(1, 2))
    if not any("members" in part for part in parts):
        first, second = (part if isinstance(part, dict) else {"title": part} for part in parts)
        parts = {"members": [ident(1)], **first}, {"members": [ident(2)], **second}
    assert error in refused(board, split(10, "close", *parts))


def test_further_things_that_cannot_be_split(board):
    add(board, 1)
    add(board, 2, status=DONE)
    add(board, 10, members=(1,))
    assert "is an Epic already" in refused(board, split(10, "epic", "A"))
    assert "is Done" in refused(board, split(2, "keep", "A"))
    assert "its parts cannot have members" in refused(board, split(1, "keep", {"title": "A", "members": [ident(2)]}))
    assert "a cycle" in refused(board, split(
        1, "close", {"title": "A", "name": "a", "depends_on": ["@b"]}, {"title": "B", "name": "b", "depends_on": ["@a"]}
    ))
    assert "a cycle" in refused(board, split(1, "epic", {"title": "A", "depends_on": [ident(1)]}))


@pytest.mark.parametrize("entry", ["DEMO-012", "12", "DEMO-012 (soon)"])
def test_a_part_never_fills_a_number_that_somebody_waits_for(board, entry):
    add(board, 10)
    add(board, 11, entry)
    assert f"DEMO-011 already names {entry!r}" in refused(board, split(10, "keep", "A"))


# ---------------------------------------------------------------------- who waits


@pytest.mark.parametrize("operations", [
    [merge(7, into=5)], [merge(7, 8, into=5)], [split(7, "close", "A", "B")], [split(7, "keep", "A", "B")],
    [split(7, "epic", "A", "B")], [merge(7, into=8), split(8, "close", "A", "B")],
    [split(7, "keep", {"title": "A", "name": "a"}), {"op": "merge", "tickets": ["@a"], "into": ident(5)}],
    [move(7, 8, to=20)], [split(7, "epic", {"title": "A", "name": "a"}, "B"), move("@a", to=20)],
])
def test_whoever_waits_goes_on_waiting(board, operations):
    for number in (1, 2, 3):
        add(board, number)
    add(board, 4, 2, status=DONE)
    add(board, 5, 1)
    add(board, 7, 4, "1 (outside)")
    add(board, 8, 3)
    add(board, 9, 7, 8)
    add(board, 10, 9, status=DONE)
    add(board, 11, 10)
    add(board, 12, 7, "1 (outside)")
    add(board, 20, members=(1,))
    before = tickets(board)
    do(board, *operations)
    after = tickets(board)
    for waiting in names(9, 11, 12):
        for work in open_work(before, waiting):
            now = after[work]
            wanted = set(now.replaced_by) if now.replaced_by else {work}
            assert wanted <= open_work(after, waiting), (waiting, work)
    assert "1 (outside)" in after[ident(12)].depends_on
    assert not any(after[named].replaced_by for one in after.values() for named in one.depends_on if named in after)


def test_a_target_that_waited_only_for_its_source_is_ready(board):
    add(board, 1)
    add(board, 5, 7)
    add(board, 7)
    do(board, merge(7, into=5))
    assert waits(board, 5) == () and not board.is_blocked("5")["blocked"]


# ---------------------------------------------------------------------- move


@pytest.fixture()
def epics(board):
    for number in (1, 2, 3, 4):
        add(board, number)
    add(board, 10, members=(1, 2, 3))
    add(board, 11, members=(3, 4))
    add(board, 12, members=(2, 1))
    board.update("12", status=ACTIVE)
    board.archive("12")
    return board


@pytest.mark.parametrize("operation, lists", [
    (move(1, to=11), [(2, 3), (3, 4, 1), (2, 1)]),
    (move(2, 1, to=11, before=4), [(3,), (3, 2, 1, 4), (2, 1)]),
    (move(3, 1, to=10, before=2), [(3, 1, 2), (4,), (2, 1)]),
    (move(3, to=10), [(1, 2, 3), (4,), (2, 1)]),
    (move(3, to=None), [(1, 2), (4,), (2, 1)]),
    (move(3, 4, to=None), [(1, 2), (), (2, 1)]),
    (move(3, to=None, from_=11), [(1, 2, 3), (4,), (2, 1)]),
    (move(3, to=10, from_=11, before=1), [(3, 1, 2), (4,), (2, 1)]),
    (move(2, to=11, from_=12), [(1, 2, 3), (3, 4, 2), (1,)]),
])
def test_moving(epics, operation, lists):
    dates = epics.read("10").updated
    do(epics, operation)
    assert [holds(epics, one) for one in (10, 11, 12)] == [names(*listed) for listed in lists]
    assert epics.read("10").updated == dates


@pytest.mark.parametrize("operation, error", [
    (move(10, to=10), "cannot become its own member"),
    (move(1, to=12), "DEMO-012 is Done"),
    (move(1, to=2), "DEMO-002 is no Epic"),
    (move(1, to=11, from_=11), "DEMO-001 is no member of DEMO-011"),
    (move(1, to=11, before=2), "DEMO-002 is none of the members of DEMO-011"),
    (move(1, to=11, before=1), "DEMO-001 is none of the members of DEMO-011"),
    (move(12, to=None), "DEMO-012 is in no unfinished Epic"),
    (move(4, to=11), "the plan changes nothing"),
])
def test_what_cannot_be_moved(epics, operation, error):
    assert error in refused(epics, operation)


def test_moving_an_epic_into_its_own_member_is_refused(epics):
    do(epics, move(11, to=10))
    assert "its own member" in refused(epics, move(10, to=11))


# ---------------------------------------------------------------------- change


@pytest.mark.parametrize("what, field, value", [
    ({"set": {"status": "In Progress"}}, "status", ACTIVE),
    ({"set": {"priority": "P0"}}, "priority", Priority.P0),
    ({"set": {"component": "sso"}}, "component", "Auth"),
    ({"set": {"classification": "stability"}}, "classification", Classification.STABILITY),
    ({"set": {"effort": "S"}}, "effort", Effort.S),
    ({"set": {"type": "Bug"}}, "type", TicketType.BUG),
    ({"set": {"related": "a | b"}}, "related", "a | b"),
    ({"set": {"labels": ["release:v2"]}}, "labels", ("release:v2",)),
    ({"set": {"allowed_models": []}}, "allowed_models", ()),
    ({"set": {"depends_on": ["outside", "DEMO-003"]}}, "depends_on", ("outside", "DEMO-003")),
    ({"add": {"labels": ["more"]}}, "labels", ("release:v1", "own", "more")),
    ({"add": {"allowed_models": ["b"], "labels": ["more"]}}, "allowed_models", ("a", "b")),
    ({"remove": {"labels": ["own", "absent"]}}, "labels", ("release:v1",)),
    ({"add": {"depends_on": ["DEMO-004"]}, "remove": {"depends_on": ["DEMO-003"]}}, "depends_on", ("outside", "DEMO-004")),
])
def test_changing_many_at_once(board, what, field, value):
    add(board, 3)
    add(board, 4)
    for number in (1, 2):
        one = add(board, number, 3, "outside", labels=("release:v1", "own"))
        board.update(one.id, allowed_models=["a"], updated="2026-01-01")
    do(board, change(1, 2, **what))
    for number in (1, 2):
        assert getattr(board.read(ident(number)), field) == value
        assert board.read(ident(number)).updated == TODAY


def test_a_new_title_and_body_keep_the_rest_of_the_document(board):
    add(board, 1, body="old")
    do(board, change(1, set={"title": "New | title", "body": "\n\n  new\r\nwords\n\n"}))
    one = board.read("1")
    assert one.title == "New | title"
    assert one.body.startswith("# DEMO-001: New \\| title\n")
    assert one.body.endswith("|\n\n## Description\n\n  new\nwords\n")


@pytest.mark.parametrize("what, error", [
    ({"set": {"status": "Done"}}, "DEMO-002 cannot go from Todo to Done"),
    ({"set": {"labels": ["release:v1", "release:v2"]}}, "invalid release labels"),
    ({"remove": {"labels": ["release:v1"]}}, "invalid release labels"),
    ({"set": {"depends_on": ["DEMO-002"]}}, "DEMO-002 cannot depend on itself"),
    ({"set": {"depends_on": ["DEMO-099"]}}, "there is no ticket DEMO-099"),
    ({"set": {"depends_on": ["something"]}}, "depends_on takes ids"),
    ({"set": {"type": "Task"}}, "DEMO-010 has members"),
])
def test_one_wrong_ticket_refuses_all(board, what, error):
    add(board, 1, status=ACTIVE)
    add(board, 2)
    add(board, 10, members=(2,))
    board.update("10", status=ACTIVE)
    assert error in refused(board, change(1, 10, 2, **what), active=(1, 10))


# ---------------------------------------------------------------------- active work


@pytest.mark.parametrize("active, operation", [
    (7, merge(7, into=5)), (5, merge(7, into=5)), (9, merge(7, into=5)), (20, merge(7, into=5)),
    (7, split(7, "keep", "A")), (7, split(7, "epic", "A")), (9, split(7, "close", "A", "B")),
    (1, move(1, to=21)), (1, move(1, to=20, before=7)), (20, move(1, to=21)), (21, move(1, to=21)),
    (1, change(1, set={"priority": "P0"})), (1, merge(20, into=21)), (2, merge(20, into=21)), (21, merge(20, into=21)),
    (1, split(20, "keep", {"title": "A", "members": [ident(1)]})),
])
def test_active_work_has_to_be_named(board, active, operation):
    for number in (1, 2, 5, 7):
        add(board, number)
    add(board, 9, 7)
    add(board, 20, members=(7, 1, 2))
    add(board, 21, members=(2,))
    add(board, 30)
    assert look(board, operation)["needs_active"] == []
    board.update(ident(active), status=ACTIVE)
    board.update("30", status=ACTIVE)
    answer = board.restructure(plan(operation))
    assert answer["needs_active"] == [ident(active)]
    assert answer["problems"] == [f"in progress, and not named in active: {ident(active)}"]
    do(board, operation, active=(active,))


def test_an_earlier_closed_ticket_that_gets_another_redirect_is_no_active_work(board):
    for number in (5, 7, 8):
        add(board, number)
    do(board, merge(7, into=5))
    do(board, merge(5, into=8))
    assert board.read("7").replaced_by == names(8)


# ---------------------------------------------------------------------- the redirect


@pytest.mark.parametrize("second, places", [
    (merge(5, into=8), (8,)), (split(5, "close", "A", "B"), (10, 11)), (split(5, "keep", "A"), (5, 10)),
    (split(5, "epic", "A"), (5,)),
])
def test_an_old_id_always_leads_to_where_the_work_is_now(board, second, places):
    for number in (5, 8):
        add(board, number)
    add(board, 7)
    add(board, 9, 7)
    do(board, merge(7, into=5))
    do(board, second)
    assert board.read("7").replaced_by == names(*places)


def test_a_closed_ticket_that_waited_for_a_later_one_follows_too(board):
    for number in (5, 6, 8):
        add(board, number)
    add(board, 7, 6)
    do(board, merge(7, into=5))
    do(board, merge(6, into=8))
    assert waits(board, 7) == names(8)


def test_several_operations_in_one_plan(board):
    for number in (1, 2, 3):
        add(board, number)
    add(board, 4, 3)
    add(board, 20, members=(1, 2, 3))
    answer = do(
        board, merge(2, into=1), split(3, "close", {"title": "A", "name": "a"}, "B"), move("@a", to=20, before=1),
        {"op": "change", "tickets": ["@a", ident(1)], "set": {"priority": "P0"}},
    )
    assert holds(board, 20) == names(21, 1, 22)
    assert waits(board, 4) == names(21, 22)
    assert [board.read(ident(one)).priority for one in (21, 1, 22)] == [Priority.P0, Priority.P0, Priority.P2]
    assert set(everything(board)) == {*names(1, 2, 3, 4, 20, 21, 22)}
    assert [one["id"] for one in answer["closed"]] == list(names(2, 3))


# ---------------------------------------------------------------------- reading the plan


@pytest.mark.parametrize("given, error", [
    ([], "the plan: has to be an object"),
    ({}, "the plan: operations is missing"),
    ({"operations": []}, "at least one operation"),
    ({"operations": [{}], "x": 1}, "the plan: unknown key 'x'"),
    ({"operations": [{"op": "drop"}]}, "operation 1: op has to be one of merge, split, move, change"),
    ({"operations": [{"op": ["merge"]}]}, "operation 1: op has to be one of"),
    (plan(merge(1, into=2), {**merge(1, into=2), "force": True}), "operation 2: unknown key 'force'"),
    (plan(merge(into=2)), "operation 1: tickets: has to be a list that is not empty"),
    (plan({"op": "merge", "tickets": "1", "into": "2"}), "tickets: has to be a list"),
    (plan({"op": "merge", "tickets": [1], "into": "2"}), "has to be a text that is not empty"),
    (plan({"op": "merge", "tickets": ["1", "1"], "into": "2"}), "an entry is there twice"),
    (plan(split(1, "close", "A")), "at least two parts"),
    (plan(split(1, "drop", "A")), "original: has to be one of close, keep, epic"),
    (plan(split(1, "keep", {"body": "x"})), "operation 1, part 1: title is missing"),
    (plan(split(1, "keep", {"title": "A", "name": "a b"})), "name can have letters"),
    (plan(split(1, "keep", {"title": "A", "status": "Done"})), "unknown key 'status'"),
    (plan({"op": "move", "tickets": ["1"]}), "operation 1: to is missing"),
    (plan(move(1, to=None, before=2)), "before needs an Epic in to"),
    (plan(change(1)), "it changes nothing"),
    (plan(change(1, set={})), "set is empty"),
    (plan(change(1, set={"priority": "P9"})), "set: priority: has to be one of P0, P1, P2, P3"),
    (plan(change(1, set={"priority": None})), "has to be one of"),
    (plan(change(1, set={"id": "x"})), "unknown key 'id'"),
    (plan(change(1, add={"title": ["x"]})), "unknown key 'title'"),
    (plan(change(1, set={"labels": ["a"]}, add={"labels": ["b"]})), "labels is in set"),
    (plan(change(1, 2, set={"title": "x"})), "title can be set for one ticket only"),
    (plan(change(1, set={"body": " \n"})), "has to be a text that is not empty"),
    (plan(change(1, set={"title": "\ud800"})), "half a character"),
])
def test_a_plan_is_read_strictly(board, given, error):
    add(board, 1)
    add(board, 2)
    with pytest.raises(ValueError) as found:
        board.restructure(given)
    assert error in str(found.value)


def test_unknown_active_tickets_are_refused(board):
    add(board, 1)
    assert refused(board, change(1, set={"priority": "P0"}), active=(9,)) == "active: there is no ticket DEMO-009"
