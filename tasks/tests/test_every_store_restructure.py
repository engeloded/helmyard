"""One restructuring with all four operations, and the redirect, for a board in every store."""

from __future__ import annotations

import dataclasses

import pytest

from sessionbay_tasks.model import TicketStatus
from tests.stores import STORES, TODAY, filled_from
from tests.support import make_ticket, sqlite_backend
from tests.support_restructure import (
    ACTIVE, DONE, add, change, do, everything, holds, ident, look, merge, move, names, plan, refused, split, waits,
)


def fill(board) -> None:
    for number in (1, 2, 3):
        add(board, number)
    add(board, 5, 1, body="five")
    add(board, 7, 2, "outside")
    add(board, 8, 7, 3)
    add(board, 9, 7, status=DONE, updated="2026-01-01")
    add(board, 10, 8, body="ten")
    add(board, 20, members=(7, 8, 1))
    add(board, 21, members=(9, 2))


ALL = (
    merge(7, into=5),
    split(8, "close", {"name": "a", "title": "Part A", "body": "first"}, {"title": "Part B", "depends_on": ["@a"]}),
    split(10, "epic", "Part C"),
    move("@a", 2, to=20, before=1),
    change(1, 3, set={"priority": "P0", "status": "In Progress"}, add={"labels": ["own"]}),
    change(5, set={"title": "A new name"}),
)


def test_a_plan_of_all_operations_gives_the_same_board_in_every_store(tmp_path):
    boards = []
    for store in STORES.values():
        board = store.make(tmp_path / store.name)
        fill(board)
        do(board, *ALL)
        boards.append({key: (ticket, members) for key, (ticket, _revision, members) in everything(board).items()})
        again = store.again(board)
        assert {key: one[0] for key, one in everything(again).items()} == {key: one[0] for key, one in boards[-1].items()}
    assert boards[0] == boards[1]
    after = boards[0]
    assert after[ident(5)][0].depends_on == (*names(1, 2), "outside")
    assert after[ident(8)][0].replaced_by == names(22, 23)
    assert after[ident(20)][1] == (*names(5, 23, 22, 2, 1),)
    assert after[ident(21)][1] == names(9)
    assert after[ident(10)][1] == names(24)
    assert after[ident(9)][0].updated == "2026-01-01"


def test_what_the_look_tells_is_what_happens(board):
    fill(board)
    seen = look(board, *ALL)
    assert board.read("7").status is TicketStatus.TODO
    done = do(board, *ALL)
    assert {**done, "applied": False, "expect": seen["expect"]}.items() >= {**seen}.items()


def test_the_last_operation_that_fails_refuses_all(board):
    fill(board)
    assert refused(board, *ALL, merge(99, into=5)) == "operation 7: there is no ticket DEMO-099"


def test_nothing_is_written_without_the_code_of_the_look(board):
    fill(board)
    before = everything(board)
    with pytest.raises(ValueError, match="look first"):
        board.restructure(plan(*ALL), apply=True)
    answer = board.restructure(plan(*ALL), apply=True, expect="0" * 16)
    assert (answer["ok"], answer["applied"]) == (False, False)
    assert "look again" in answer["problems"][0]
    assert everything(board) == before


def test_a_replaced_ticket_cannot_be_depended_on_anew(board):
    fill(board)
    do(board, merge(7, into=5), split(8, "close", "A", "B"))
    for given in (["DEMO-008"], ["8"], ["DEMO-001, DEMO-008"]):
        with pytest.raises(ValueError, match="DEMO-008 was replaced: depend on DEMO-022, DEMO-023"):
            board.create_next(make_ticket(depends_on=tuple(given)))
    with pytest.raises(ValueError, match="DEMO-007 was replaced: depend on DEMO-005"):
        board.update("3", depends_on=["DEMO-007"])
    with pytest.raises(ValueError, match="DEMO-007 was replaced"):
        board.create(make_ticket(50, depends_on=("DEMO-007",)))
    assert "DEMO-007 was replaced" in refused(board, change(3, add={"depends_on": ["DEMO-007"]}))
    board.create_next(make_ticket(depends_on=("DEMO-099", "outside")))
    assert waits(board, 24) == ("DEMO-099", "outside")


def test_only_a_replaced_ticket_shows_the_field(board):
    add(board, 5)
    add(board, 7)
    assert "Replaced By" not in board.read("7").body
    do(board, merge(7, into=5))
    assert "| Replaced By  | DEMO-005 " in board.read("7").body
    assert "Replaced By" not in board.read("5").body
    # Another write keeps it.
    board.update("7", classification=None, body="other words")
    assert board.read("7").replaced_by == names(5)


def test_validate_tells_of_a_wrong_redirect(board):
    add(board, 5)
    one = make_ticket(7, depends_on=())
    board.create(dataclasses.replace(one, replaced_by=("DEMO-007", "DEMO-099")))
    board.create(dataclasses.replace(make_ticket(8), depends_on=()))
    board.create(dataclasses.replace(make_ticket(9), status=DONE, replaced_by=names(5)))
    errors = board.validate()["errors"]
    for error in (
        "DEMO-007: is replaced by itself", "DEMO-007: is replaced by DEMO-099 which doesn't exist",
        "DEMO-007: is replaced by another ticket, and its status is Todo",
        "DEMO-009: is replaced by another ticket, and its status is Done",
    ):
        assert error in errors


def test_a_board_of_files_with_redirects_moves_into_a_database(tmp_path):
    files = STORES["files"].make(tmp_path / "board")
    fill(files)
    do(files, *ALL)
    database = filled_from(files, tmp_path / "filled.db")
    assert database.list(include_archived=True) == files.list(include_archived=True)
    assert database.validate()["errors"] == files.validate()["errors"] == []


def test_the_project_command_for_test_names_is_not_run_under_the_lock(board, monkeypatch):
    """What it would be asked for only then is another board than the one that was looked at."""
    add(board, 1)
    monkeypatch.setattr(type(board), "needs_test_names", lambda _self, _labels: not board._may_ask)
    monkeypatch.setattr(type(board), "_checked_labels", lambda self, ticket: (self._test_catalog_for(ticket.labels), ticket)[1])
    project = dataclasses.replace(board.project, test_labels=object())
    board.project = project
    changed = plan(change(1, set={"labels": ["release:v2"]}))
    seen = board.restructure(changed)["expect"]
    with pytest.raises(Exception, match="look again"):
        board.restructure(changed, apply=True, expect=seen)
    assert board.read("1").labels == ("release:v1",)


def test_the_board_of_another_day(board):
    """A look before midnight holds after it, and a part made then has the new date."""
    fill(board)
    operations = (split(8, "close", "A", "B"), merge(7, into=5))
    seen = look(board, *operations)["expect"]
    board._today = "2026-12-27"
    answer = board.restructure(plan(*operations), apply=True, expect=seen)
    assert answer["applied"]
    assert {board.read(ident(one)).updated for one in (5, 7, 8, 22, 23)} == {"2026-12-27"} != {TODAY}


def test_active_work_that_was_named_and_then_changed_refuses(board):
    fill(board)
    board.update("7", status=ACTIVE)
    seen = look(board, move(7, to=21), active=(7,))["expect"]
    board.update("7", body="more words")
    answer = board.restructure(plan(move(7, to=21), active=(7,)), apply=True, expect=seen)
    assert not answer["applied"] and "look again" in answer["problems"][0]
    assert holds(board, 20) == names(7, 8, 1)


def test_boards_have_codes_of_their_own(tmp_path):
    first, second = (sqlite_backend(tmp_path / f"{name}.db", today=TODAY) for name in "ab")
    for board in (first, second):
        add(board, 1)
    operation = change(1, set={"priority": "P0"})
    assert look(first, operation)["expect"] != look(second, operation)["expect"]


@pytest.mark.parametrize("entry", ["own, release:v2", " own", "None", "own\nmore", "own,"])
@pytest.mark.parametrize("name", ["labels", "allowed_models"])
def test_an_entry_that_would_be_read_as_others_is_refused(board, name, entry):
    """Else two labels in one would pass the rule for labels, and be two once they are written."""
    add(board, 1, labels=("release:v1",))
    before = everything(board)
    for operation in (
        change(1, add={name: [entry]}), change(1, set={name: [entry]}), split(1, "keep", {"title": "A", name: [entry]}),
    ):
        with pytest.raises(ValueError, match="is not one entry"):
            board.restructure(plan(operation))
    assert everything(board) == before
