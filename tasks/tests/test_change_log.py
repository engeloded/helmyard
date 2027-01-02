"""What a database notes of each change, for a ticket's history."""

from __future__ import annotations

import sqlite3

import pytest

from sessionbay_tasks import change_log, schema
from sessionbay_tasks.model import Priority, TicketStatus
from tests.support import make_ticket, sqlite_backend
from tests.support_restructure import add, change, do, ident, merge, move, split
from tests.support_projects import home, shop  # noqa: F401  (fixtures)
from tests.test_database import NOW, create, older_engine, sql


@pytest.fixture()
def board(tmp_path):
    return sqlite_backend(tmp_path / "a.db")


def rows(board, number: int) -> list[tuple[str, str, str]]:
    return [(one["field"], one["old"], one["new"]) for one in board.log(ident(number))["changes"]]


def test_a_new_ticket_is_known_from_its_start(board):
    add(board, 1)
    log = board.log("1")
    assert (log["ticket_id"], log["since"], log["truncated"]) == (ident(1), None, False)
    assert [(one["action"], one["field"]) for one in log["changes"]] == [("created", "created")]
    assert log["changes"][0]["at"].endswith("Z")


def test_each_field_and_each_entry_is_told_newest_first(board):
    add(board, 1, labels=("release:v1", "a", "b"))
    add(board, 2)
    board.update("1", priority=Priority.P0, labels=["release:v1", "b", "c"], depends_on=[ident(2)])
    board.update("1", labels=["c", "release:v1", "b"])
    board.update("1", body="## Description\n\nA secret")
    board.update("1", status=TicketStatus.IN_PROGRESS)
    board.archive("1")
    board.reopen("1")
    assert rows(board, 1) == [
        ("status", "Done", "In Progress"), ("status", "In Progress", "Done"), ("status", "Todo", "In Progress"),
        ("body", "", ""), ("labels", "", ""),
        ("priority", "P2", "P0"), ("depends_on", "", ident(2)), ("labels", "a", ""), ("labels", "", "c"),
        ("created", "", ""),
    ]
    assert "secret" not in str(board.log("1"))


def test_a_write_that_changes_nothing_is_not_told(board):
    add(board, 1)
    board.update("1", priority=board.read("1").priority)
    assert rows(board, 1) == [("created", "", "")]


def test_members_are_told_at_their_epic(board):
    for number in (1, 2, 3):
        add(board, number)
    add(board, 9, members=(1, 2))
    assert rows(board, 9) == [("members", "", ident(1)), ("members", "", ident(2)), ("created", "", "")]
    do(board, move(3, to=9, before=1))
    do(board, move(3, to=9))
    assert rows(board, 9)[:2] == [("members", "", ""), ("members", "", ident(3))]
    epic = board.create_chunk([ident(1)], "New", component="Testing", labels=("release:v1",))
    assert [one["field"] for one in board.log(epic.id)["changes"]] == ["created"]


def test_a_restructuring_is_told_at_every_ticket_it_changed(board):
    for number in (1, 2, 4):
        add(board, number)
    add(board, 3, 1)
    do(board, merge(1, into=2), split(4, "close", "A", "B"))
    assert rows(board, 1)[:2] == [("status", "Todo", "Rejected"), ("replaced_by", "", ident(2))]
    assert rows(board, 2)[0] == ("body", "", "")
    assert rows(board, 3)[:2] == [("depends_on", ident(1), ""), ("depends_on", "", ident(2))]
    assert rows(board, 5) == [("created", "", "")]


def test_what_fails_is_not_told(board):
    add(board, 1)
    with pytest.raises(ValueError):
        board.update("1", depends_on=[ident(1)])
    assert rows(board, 1) == [("created", "", "")]


def test_only_the_newest_are_given(board, monkeypatch):
    add(board, 1)
    monkeypatch.setattr(change_log, "NEWEST", 2)
    for priority in (Priority.P0, Priority.P1, Priority.P3):
        board.update("1", priority=priority)
    log = board.log("1")
    assert ([one["new"] for one in log["changes"]], log["truncated"], log["since"]) == (["P3", "P1"], True, None)


def test_an_older_board_notes_from_its_upgrade_on(tmp_path):
    path = tmp_path / "a.db"
    with pytest.MonkeyPatch.context() as patch:
        older_engine(patch, NOW[:3])
        sqlite_backend(path).create_next(make_ticket())
    board = sqlite_backend(path)
    log = board.log("1")
    assert log["changes"] == [] and log["since"].endswith("Z") and "T" in log["since"]
    board.update("1", priority=Priority.P0)
    assert rows(board, 1) == [("priority", "P2", "P0")] and board.log("1")["since"] == log["since"]
    assert sql(path, "PRAGMA user_version")[0][0] == schema.version() == 5


def test_the_log_comes_back_with_a_backup(home, shop):
    home.data_of("project", "add", "shop", "--root", shop, "--database")
    create(home, shop)
    home.data_of("update", "1", "--priority", "P0", at=shop)
    before = home.data_of("log", "1", at=shop)
    assert [one["field"] for one in before["changes"]] == ["priority", "created"]
    file = home.data_of("backup", at=shop)["file"]
    home.data_of("update", "1", "--priority", "P3", at=shop)
    home.data_of("project", "restore", "shop", "--backup", file, "--apply")
    assert home.data_of("log", "1", at=shop) == before
    home.data_of("update", "1", "--priority", "P3", at=shop)
    assert len(home.data_of("log", "1", at=shop)["changes"]) == 3


def test_a_lost_log_row_is_noticed_by_the_restore(home, shop, monkeypatch):
    home.data_of("project", "add", "shop", "--root", shop, "--database")
    create(home, shop)
    file = home.data_of("backup", at=shop)["file"]
    monkeypatch.setattr(change_log, "take", lambda tx, log: None)
    assert "another log of changes" in home.refusal("project", "restore", "shop", "--backup", file)
