"""A dependency with a note, like ``TASK-001 (when merged)``: everywhere it is the ticket that it names."""

from __future__ import annotations

import dataclasses
import json

import pytest

from sessionbay_tasks import cli, import_proof
from sessionbay_tasks.model import Priority, TicketStatus
from sessionbay_tasks.ticket_file import dependency_parts, split_dependencies
from sessionbay_tasks.update_validation import checked_dependencies
from tests.support import IDS, make_ticket, use_opened, write_ticket_file
from tests.support_import import board as shop_board  # noqa: F401  (fixture)
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)
from tests.support_restructure import add, change, do, ident, names, refused, waits

WANTED = ("--type", "Task", "--priority", "P2", "--component", "Testing", "--effort", "S", "--labels", "release:v1")


@pytest.mark.parametrize("text, parts", [
    ("A-1, A-2", ["A-1", "A-2"]),
    ("A-1 (a, b), A-2", ["A-1 (a, b)", "A-2"]),
    ("A-2 (needs, A-1 (later)), A-3", ["A-2 (needs, A-1 (later))", "A-3"]),
    ("A-1 (open, A-2", ["A-1 (open", "A-2"]),
    ("A-1 (open, A-2 (b, c)", ["A-1 (open", "A-2 (b, c)"]),
    ("A-1), A-2 (b", ["A-1)", "A-2 (b"]),
    ("A-1,, ", ["A-1", "", ""]),
    ("", [""]),
])
def test_only_commas_between_entries_separate(text, parts):
    assert dependency_parts(text) == parts
    # The proof of an import has a reader of its own.
    assert [part.strip() for part in import_proof._parts("Depends On", text)] == parts


def test_validate_reads_the_id_without_its_note(board):
    add(board, 1)
    add(board, 2, "DEMO-001 (when merged)")
    assert board.validate()["errors"] == []
    add(board, 3, "DEMO-099 (gone)")
    assert board.validate()["errors"] == ["DEMO-003: depends on DEMO-099 (gone) which doesn't exist"]


def test_the_reads_find_it(board):
    add(board, 1)
    add(board, 2, "DEMO-001 (a, b)")
    assert [t.id for t in board.deps("1")["depended_on_by"]] == [ident(2)]
    assert [t.id for t in board.deps("2")["depends_on"]] == [ident(1)]
    assert [t.id for t in board.list(depends_on="demo-001")] == [ident(2)]


def test_a_board_with_notes_moves_there_and_back_and_there_again(shop_board):
    shop_board.ticket(1)
    shop_board.ticket(2, Depends_On="TASK-001 (when merged, or (later)), the printer")
    shop_board.commit()
    assert shop_board.run("validate")["ok"]
    shop_board.moved()
    assert shop_board.run("validate")["ok"]
    wanted = ["TASK-001 (when merged, or (later))", "the printer"]
    assert shop_board.run("read", "2")["depends_on"] == wanted
    assert shop_board.move("--undo", "--apply")["applied"]
    shop_board.moved()
    shop_board.run("create", "--title", "x", *NEW, "--depends-on", "TASK-001 (one, two), TASK-002")
    assert shop_board.run("validate")["ok"]
    assert shop_board.move("--undo", "--write", "--apply")["applied"]
    assert shop_board.run("read", "3")["depends_on"] == ["TASK-001 (one, two)", "TASK-002"]
    shop_board.moved("--database", str(shop_board.database.with_name("second.db")))
    assert shop_board.run("read", "2")["depends_on"] == wanted


def test_an_id_that_two_files_have_is_told_of_a_note_too(shop_board):
    shop_board.ticket(1)
    shop_board.ticket(1, slug="twin")
    shop_board.ticket(2, Depends_On="TASK-001 (which one)")
    shop_board.commit()
    assert "Depends On of TASK-002" in shop_board.problems()


def test_a_migration_keeps_the_note():
    given = ("DEMO-001 (a, b)", "DEMO-001", "soon")
    assert split_dependencies(IDS, given, {"DEMO-001"}) == (["DEMO-001 (a, b)"], ["DEMO-001", "soon"])


@pytest.mark.parametrize("note", ["(a, b)", "(needs, DEMO-003 (later))", "(a) (b)", "(a | b, \\ c)"])
def test_a_note_with_commas_is_read_back_as_it_was_given(board, monkeypatch, capsys, note):
    use_opened(monkeypatch, board)
    for number in (1, 2):
        add(board, number)
    entry = f"DEMO-001 {note}"
    assert cli.main(["--json", "create", "--title", "x", *WANTED, "--depends-on", f"{entry}, DEMO-002"]) == cli.EXIT_OK
    capsys.readouterr()
    assert board.read("3").depends_on == (entry, "DEMO-002")
    assert cli.main(["--json", "update", "3", "--depends-on", f"DEMO-002,{entry}"]) == cli.EXIT_OK
    assert json.loads(capsys.readouterr().out)["data"]["depends_on"] == ["DEMO-002", entry]
    board.update("3", depends_on=(entry,))
    board.update("3", priority=Priority.P0)
    assert board.read("3").depends_on == (entry,)
    assert board.validate()["errors"] == []


@pytest.mark.parametrize("entry", [
    "DEMO-001 (a", "DEMO-001 (a, (b)", "DEMO-001 (a)) (b)", "DEMO-001 (a), (b)", "DEMO-001 (a) b", "DEMO-001, DEMO-002",
])
def test_an_entry_that_would_be_read_as_another_is_refused(board, entry):
    for number in (1, 2, 3):
        add(board, number)
    with pytest.raises(ValueError, match="invalid dependency id"):
        board.update("3", depends_on=(entry,))


def test_an_old_half_note_does_not_take_a_new_entry_in(opened, tmp_path, checkout):
    folder = tmp_path / "files"
    write_ticket_file(folder, make_ticket(1))
    write_ticket_file(folder, make_ticket(2, depends_on=("see (it", "soon")))
    write_ticket_file(folder, make_ticket(3, depends_on=("that)",)))
    board = opened(folder, checkout=checkout)
    board.update("2", depends_on=("see (it", "DEMO-001 (x)", "soon"))
    assert board.read("2").depends_on == ("see (it", "DEMO-001 (x)", "soon")


def test_a_new_entry_between_two_old_halves_is_refused():
    with pytest.raises(ValueError, match="part of another entry"):
        checked_dependencies(IDS, ("see (it", "DEMO-001 (x)", "that)"), {"DEMO-001"}.__contains__, already=("see (it", "that)"))


def test_a_note_on_several_lines_becomes_one(board):
    add(board, 1)
    add(board, 2)
    assert board.update("2", depends_on=("DEMO-001 (one\n two)",)).depends_on == ("DEMO-001 (one two)",)
    assert board.read("2").depends_on == ("DEMO-001 (one two)",)


def test_a_note_in_an_old_cycle_is_no_new_one(opened, tmp_path, checkout):
    folder = tmp_path / "files"
    write_ticket_file(folder, make_ticket(1, depends_on=("DEMO-002",)))
    write_ticket_file(folder, make_ticket(2, depends_on=("DEMO-001",)))
    board = opened(folder, checkout=checkout)
    board.update("1", depends_on=("DEMO-002 (for now)",))
    assert board.read("1").depends_on == ("DEMO-002 (for now)",)


def test_a_note_can_be_added_to_a_replaced_dependency_that_is_there(opened, tmp_path, checkout):
    folder = tmp_path / "files"
    write_ticket_file(folder, dataclasses.replace(
        make_ticket(1, status=TicketStatus.REJECTED), replaced_by=("DEMO-003",)))
    write_ticket_file(folder, make_ticket(2, depends_on=("DEMO-001",)))
    write_ticket_file(folder, make_ticket(3))
    board = opened(folder, checkout=checkout)
    board.update("2", depends_on=("DEMO-001 (old)",))
    assert any("depends on DEMO-001 (old), which was replaced by DEMO-003" in error for error in board.validate()["errors"])
    with pytest.raises(ValueError, match="was replaced"):
        board.update("3", depends_on=("DEMO-001 (new)",))


@pytest.mark.parametrize("given", [
    ("DEMO-002", "DEMO-002"), ("DEMO-002", "DEMO-002 (again)"), ("DEMO-002 (again)", "DEMO-002"),
])
def test_a_change_adds_no_duplicate(board, given):
    add(board, 2)
    add(board, 3, 2)
    with pytest.raises(ValueError, match="duplicate dependency: DEMO-002"):
        board.update("3", depends_on=given)


def test_an_old_duplicate_may_stay_or_shrink(opened, tmp_path, checkout):
    folder = tmp_path / "files"
    for number in (1, 2):
        write_ticket_file(folder, make_ticket(number))
    write_ticket_file(folder, make_ticket(3, depends_on=("DEMO-002", "DEMO-002 (b)", "DEMO-002 (c)")))
    board = opened(folder, checkout=checkout)
    board.update("3", depends_on=("DEMO-002", "DEMO-002 (b)", "DEMO-002 (c)", "DEMO-001"))
    with pytest.raises(ValueError, match="duplicate"):
        board.update("3", depends_on=("DEMO-002", "DEMO-002", "DEMO-002 (b)", "DEMO-002 (c)"))
    board.update("3", depends_on=("DEMO-002", "DEMO-002 (c)"))
    board.update("3", depends_on=("DEMO-002 (c)",))


def test_a_restructuring_knows_the_ticket_of_a_note(board):
    for number in (1, 2):
        add(board, number)
    add(board, 3, "DEMO-001 (a, b)", 2)
    do(board, change(3, add={"depends_on": [ident(1)]}, set={"priority": "P0"}))
    assert waits(board, 3) == ("DEMO-001 (a, b)", ident(2))
    assert "twice" in refused(board, change(3, set={"depends_on": ["DEMO-001 (a, b)", ident(1)]}))
    do(board, change(3, set={"depends_on": ["DEMO-001 (a, b)"]}))
    assert waits(board, 3) == ("DEMO-001 (a, b)",)
    do(board, change(3, remove={"depends_on": [ident(1)]}))
    assert waits(board, 3) == names()
