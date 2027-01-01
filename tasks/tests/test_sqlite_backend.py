"""What only the store in a database has. What every store has is in ``test_every_store*.py``."""

from __future__ import annotations

import dataclasses
import json
import sqlite3
import threading
from contextlib import closing
from pathlib import Path

import pytest

from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.labels import LabelRules
from sessionbay_tasks.model import Priority, TicketStatus, TicketType
from sessionbay_tasks.sqlite_backend import SqliteBackend
from tests.stores import TODAY, filled_from, new, put
from tests.support import (
    AXES,
    CONTRACT,
    files_backend,
    make_ticket,
    render_history_reference,
    render_ticket,
    sqlite_backend,
    write_ticket_file,
)
from tests.test_every_store_release import write_contract


class TestSqliteNoCouplingToDocs:
    def test_no_docs_tasks_import(self):
        import ast
        import inspect
        import sessionbay_tasks.sqlite_backend as mod

        src = inspect.getsource(mod)
        tree = ast.parse(src)

        # These symbols must NOT appear in TOP-LEVEL imports (module scope).
        # A lazy import inside a function body (like get_backend() does) is
        # intentional and out of scope for this check.
        forbidden_top_level_imports = {
            "parse_ticket_file",
            "_git_branch",
            "_git_is_dirty",
            "_git_merge_in_progress",
            "CANONICAL_BRANCH",
            "FilesBackend",
        }

        # Collect top-level import nodes only (direct children of the module).
        for node in tree.body:
            if isinstance(node, ast.Import):
                for alias in node.names:
                    assert alias.name not in forbidden_top_level_imports, (
                        f"SqliteBackend has forbidden top-level import: {alias.name!r}"
                    )
            if isinstance(node, ast.ImportFrom):
                module = node.module or ""
                assert "files_backend" not in module, (
                    f"SqliteBackend has top-level import from files_backend: {module!r}"
                )
                for alias in node.names:
                    assert alias.name not in forbidden_top_level_imports, (
                        f"SqliteBackend has forbidden top-level import: {alias.name!r}"
                    )

        # The sqlite_backend module must NOT import fcntl at any level
        # (advisory flock is a files-backend concern only).
        assert "fcntl" not in src, "SqliteBackend must not use fcntl (files-backend concern)"

    def test_works_without_tasks_dir(self, tmp_path: Path):
        db = tmp_path / "tasks.db"
        sb = sqlite_backend(db_path=str(db), today="2026-06-27")
        t = make_ticket(number=1, title="standalone")
        sb.create(t)
        assert sb.read("DEMO-001").title == "standalone"


# ---------------------------------------------------------------------- columns and document


@pytest.fixture()
def one(tmp_path) -> SqliteBackend:
    board = sqlite_backend(tmp_path / "a.db", today=TODAY)
    new(board, title="One")
    return board


def by_hand(board: SqliteBackend, statement: str) -> None:
    with closing(sqlite3.connect(board._database.path, isolation_level=None)) as connection:
        connection.execute(statement)


@pytest.mark.parametrize("change, error", [
    ("title = 'Two'", "Title field 'One' doesn't match the stored value 'Two'"),
    ("type = 'Bug'", "Type field 'Task' doesn't match the stored value 'Bug'"),
    ("priority = 'P0'", "Priority field 'P2' doesn't match the stored value 'P0'"),
    ("status = 'Done'", "Status field 'Todo' doesn't match the stored value 'Done'"),
    ("component = 'Other'", "Component field 'Testing' doesn't match the stored value 'Other'"),
    ("created = '2020-01-01'", "Created field '2026-06-27' doesn't match the stored value '2020-01-01'"),
    ("effort = 'S'", "Effort field 'M' doesn't match the stored value 'S'"),
    ("related = 'x'", "Related field 'None' doesn't match the stored value 'x'"),
    ("classification = 'tech_debt'", "Classification field 'other' doesn't match the stored value 'tech_debt'"),
])
def test_validate_finds_a_column_that_differs_from_its_cell(one, change, error):
    assert one.validate()["errors"] == []
    by_hand(one, f"UPDATE tickets SET {change}")
    assert one.validate()["errors"] == [f"DEMO-001: {error}"]


def test_validate_finds_a_list_that_differs_from_its_cell(one):
    by_hand(one, "UPDATE ticket_labels SET label = 'release:v2'")
    assert one.validate()["errors"] == [
        "DEMO-001: Labels field 'release:v1' doesn't match the stored value 'release:v2'"
    ]


@pytest.mark.parametrize("field, old, cell", [
    ("Status", "Todo", "Finished"), ("Priority", "P2", "P9"), ("Type", "Task", "Chore"),
    ("Effort", "M", "XL"), ("Classification", "other", "own"),
])
def test_validate_does_not_fall_back_for_an_unknown_word(one, field, old, cell):
    """A reader takes a default for it, and so would find nothing."""
    by_hand(one, f"UPDATE tickets SET body = REPLACE(body, '| {old} ', '| {cell} ')")
    assert one.validate()["errors"] == [f"DEMO-001: {field} field '{cell}' doesn't match the stored value '{old}'"]


def test_validate_takes_the_old_spelling_of_a_type(one):
    by_hand(one, "UPDATE tickets SET body = REPLACE(body, '| Task ', '| Task/Bug ')")
    assert "| Task/Bug " in one.read("1").body and one.validate()["errors"] == []


def test_a_status_that_the_document_denies_is_not_verified(tmp_path):
    board = sqlite_backend(tmp_path / "a.db", labels=LabelRules(AXES, tmp_path / CONTRACT))
    write_contract(tmp_path)
    new(board, status=TicketStatus.TODO, labels=("release:v1", "capability:signin", "role:outcome"))
    by_hand(board, "UPDATE tickets SET status = 'Done'")
    report = board.release_completeness(tmp_path / CONTRACT)
    anchor = report["coverage"][0]["anchors"][0]
    assert (anchor["status"], anchor["status_verified"], anchor["terminal_ok"]) == ("Done", False, False)
    assert "outcomes:DEMO-001:unverifiable-status" in report["coverage"][0]["missing"]


def test_bold_fields_in_the_text_do_not_override_a_field(one):
    one.update("1", body="**Priority:** P0\n\n## Description\n\nx")
    assert one.read("1").priority is Priority.P2
    assert "inline legacy Priority 'P0' conflicts" in one.validate()["errors"][0]
    one.update("1", priority=Priority.P1)
    assert one.read("1").priority is Priority.P1


def test_a_write_answers_with_what_is_stored(one):
    made = new(one, title=" a\nb ", labels=("release:v1", "x,y"))
    assert made == one.read(made.id) and made.title == "a b"
    for change in (
        lambda: one.update("1", body="new"), lambda: one.update("1", component="sso"),
        lambda: one.reject("1"),
    ):
        assert change() == one.read("1")
    epic = one.create_chunk(["1"], "E", component="T", labels=("release:v1",))
    assert epic == one.read(epic.id)
    assert one.attach_chunk_members(epic.id, ["2"]) == one.read(epic.id)


def test_labels_by_a_mapping_raise_only_the_changed_revisions(one, tmp_path):
    new(one)
    mapping = tmp_path / "labels.json"
    mapping.write_text(json.dumps({"version": 1, "tickets": {"DEMO-001": ["release:v2"]}}))
    before = [one.read(n).revision for n in "12"]
    one.migrate_release_labels(mapping, dry_run=False)
    after = [one.read(n).revision for n in "12"]
    assert after[0] != before[0] and after[1] == before[1]


def test_two_writers_on_one_connection():
    """A board in memory has a single one, which its own lock keeps for one writer."""
    board, answers = sqlite_backend(":memory:"), []

    def write(number: int) -> None:
        try:
            answers.append(board.create(make_ticket(number)).id)
        except Exception as exc:
            answers.append(repr(exc))

    with board._database.write() as tx:
        threads = [threading.Thread(target=write, args=(number,), daemon=True) for number in (1, 2)]
        for thread in threads:
            thread.start()
        threads[0].join(0.2)
        assert answers == [] and tx.execute("SELECT 1 FROM tickets").fetchone() is None
    for thread in threads:
        thread.join(30)
    assert sorted(answers) == [ticket.id for ticket in board.list()] == ["DEMO-001", "DEMO-002"]


# ---------------------------------------------------------------------- one state


def test_a_write_between_two_reads_of_the_snapshot_is_not_in_it(one, monkeypatch):
    put(one, dataclasses.replace(make_ticket(2), type=TicketType.EPIC))
    one.attach_chunk_members("2", ["1"])
    before = one.board_snapshot()
    other, read = sqlite_backend(one._database.path), SqliteBackend._all_members

    def after_a_write(tx):
        other.reject("1")
        other.attach_chunk_members("2", ["2"])
        return read(tx)

    with monkeypatch.context() as patch:
        patch.setattr(SqliteBackend, "_all_members", staticmethod(after_a_write))
        assert one.board_snapshot() == before
    assert one.board_snapshot()["chunk_members"] == {"DEMO-002": ["DEMO-002"]}


def test_a_reader_during_an_open_write_sees_the_state_before_it(one):
    before, other = one.board_snapshot(), sqlite_backend(one._database.path)
    with one._database.write() as tx:
        one._store(tx, dataclasses.replace(one._one(tx, "1"), title="Later"))
        assert other.board_snapshot() == before
    assert other.read("1").title == "Later"


# ---------------------------------------------------------------------- filling a board


@pytest.mark.parametrize("make", [
    lambda board: new(board, title="Next"),
    lambda board: board.create_chunk([board.list()[0].id], "Next", component="T", labels=("release:v1",)),
])
def test_the_number_after_a_very_large_one(tmp_path, make):
    """Larger than a whole number of the database, whose own maximum would stop short of it."""
    board, last = sqlite_backend(tmp_path / "a.db"), 2**63
    ticket = make_ticket(last, title="Kept")
    ticket = dataclasses.replace(ticket, body=render_ticket(ticket))
    board.fill([ticket], {}, {ticket.id: "the text"})
    assert make(board).number == last + 1
    assert board.read(ticket.id).title == "Kept" and len(board.list()) == 2


def test_a_new_ticket_never_replaces_one(one, monkeypatch):
    monkeypatch.setattr(SqliteBackend, "next_number_in", lambda self, tx: 1)
    with pytest.raises(BoardError):
        new(one, title="Two")
    assert one.read("1").title == "One"


def documented(number: int, **fields):
    ticket = make_ticket(number, **fields)
    return dataclasses.replace(ticket, body=render_ticket(ticket, body_is_document=False))


def test_fill_keeps_a_whole_board_exactly(tmp_path):
    detail = "# DEMO-002: T\r\n\n| Ticket | DEMO-002 |\n"
    tickets = [
        documented(7, title="Late", created="2020-01-01", updated="2020-02-02", labels=()),
        dataclasses.replace(documented(2, depends_on=("DEMO-999", "free text")), allowed_models=("b", "a", "b")),
        dataclasses.replace(make_ticket(1000, status=TicketStatus.DONE), body="no document \r\n at all"),
    ]
    board = sqlite_backend(tmp_path / "a.db", today=TODAY)
    board.fill(tickets, {"DEMO-007": ["DEMO-1000", "DEMO-002", "DEMO-002"]}, {"DEMO-002": detail})

    found = [dataclasses.replace(ticket, revision=None) for ticket in board.list(include_archived=True)]
    assert found == [tickets[1], tickets[0], tickets[2]]
    assert board.chunk_members("7") == ["DEMO-1000", "DEMO-002", "DEMO-002"]
    assert (board.history("2").text, board.history("2").linked) == (detail, False)
    assert new(board).id == "DEMO-1001"


def cut_off():
    yield documented(1)
    raise OSError("cut off")


def renamed(ticket_id: str):
    return lambda: [documented(1), dataclasses.replace(documented(2), id=ticket_id)]


@pytest.mark.parametrize("tickets, members, details, reason", [
    (renamed("DEMO-2"), {}, {}, "'DEMO-2' is not in the form"),
    (renamed("DEMO-0002"), {}, {}, "'DEMO-0002' is not"),
    (renamed("demo-002"), {}, {}, "'demo-002' is not"),
    (renamed("OTHER-002"), {}, {}, "'OTHER-002' is not"),
    (renamed("DEMO-001"), {}, {}, "there twice"),
    (lambda: [documented(1)], {"DEMO-005": ["DEMO-001"]}, {}, "no ticket: DEMO-005"),
    (lambda: [documented(1)], {}, {"DEMO-006": "x"}, "no ticket: DEMO-006"),
    (cut_off, {}, {}, "cut off"),
])
def test_fill_is_all_or_nothing(tmp_path, tickets, members, details, reason):
    board = sqlite_backend(tmp_path / "a.db")
    with pytest.raises((ValueError, OSError), match=reason):
        board.fill(tickets(), members, details)
    assert board.list(include_archived=True) == []
    board.fill([documented(1)], {}, {})
    assert board.next_number() == 2


def test_fill_refuses_a_board_with_tickets(one):
    before = one.board_snapshot()
    with pytest.raises(BoardError, match="only an empty board"):
        one.fill([documented(5)], {}, {})
    assert one.board_snapshot() == before


def test_a_board_of_files_fits_into_a_database(tasks_dir, checkout, tmp_path):
    long = "# DEMO-002: L\n\n| Ticket | DEMO-002 |\n\nlong\n"
    write_ticket_file(tasks_dir, documented(1, status=TicketStatus.DONE))
    write_ticket_file(tasks_dir, documented(2, body=render_history_reference("DEMO-002", long)))
    (tasks_dir / "_history").mkdir()
    (tasks_dir / "_history" / "002.md").write_text(long)
    files = files_backend(tasks_dir, checkout=checkout, today=TODAY)
    files.create_chunk(["2", "1"], "E", component="T", labels=("release:v1",), commit=False)

    filled = filled_from(files, tmp_path / "a.db")

    snapshot = filled.board_snapshot()
    snapshot["tickets"] = [dataclasses.replace(ticket, revision=None) for ticket in snapshot["tickets"]]
    assert snapshot == files.board_snapshot()
    assert filled.history("2") == files.history("2")
    assert filled.validate()["errors"] == []
