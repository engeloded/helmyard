"""What a restructuring writes into a database, and what it refuses so that every text stays as it
was and the board can still go into files and back."""

from __future__ import annotations

import dataclasses
import io
import json
import sqlite3
from contextlib import closing
from pathlib import Path

import pytest

from sessionbay_tasks import backups, database, document_edit, projects, sqlite_backend as store
from sessionbay_tasks.errors import BoardError, TaskCoreError
from sessionbay_tasks.projects import Registry
from tests.stores import TODAY
from tests.support import COMPONENTS, make_ticket, sqlite_backend
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)
from tests.support_publish import published, run_git  # noqa: F401  (fixtures)
from tests.support_restructure import (
    ACTIVE, add, change, do, everything, ident, look, merge, move, plan, refused, split,
)


@pytest.fixture()
def path(tmp_path) -> Path:
    return tmp_path / "a.db"


@pytest.fixture()
def board(path):
    return sqlite_backend(path, today=TODAY)


def own(board, number: int, text: str, **fields) -> None:
    """A ticket whose document is exactly this text, as an import brings it."""
    columns = {"body": text, **fields}
    with closing(sqlite3.connect(board._database.path)) as connection, connection:
        connection.execute(
            f"UPDATE tickets SET {', '.join(f'{name} = ?' for name in columns)} WHERE id = ?",
            (*columns.values(), ident(number)),
        )


def body(board, number: int) -> str:
    return board.read(ident(number)).body


def dump(path: Path) -> list[str]:
    with closing(sqlite3.connect(path)) as connection:
        return list(connection.iterdump())


# ---------------------------------------------------------------------- letter for letter


def test_what_the_author_wrote_stays(board):
    """A heading unlike the title, a type of two words, a row of their own, and the words."""
    for number in (1, 5, 7, 9):
        add(board, number)
    add(board, 8, 7)
    text = body(board, 8).replace("# DEMO-008: Ticket 8", "# DEMO-008: Another  heading").replace(
        "| Type         | Task                           |", "|Type|Task/Bug|\n| Owner | a  person |"
    ).partition("## Description")[0] + "## Description\n\n    code\n\n\ttabs  and \\| more   \n\n| Field | Value |\n"
    own(board, 8, text)
    do(board, merge(7, into=5))
    after = body(board, 8)
    row = document_edit.meta_row
    assert after == text.replace(row("Depends On", "DEMO-007"), row("Depends On", "DEMO-005")).replace(
        row("Updated", "2026-06-27"), row("Updated", TODAY)
    )
    do(board, change(8, set={"body": "    new code\n\nwords"}))
    assert body(board, 8).startswith("# DEMO-008: Another  heading\n")
    assert "|Type|Task/Bug|\n| Owner | a  person |\n" in body(board, 8)
    assert body(board, 8).endswith("|\n\n## Description\n\n    new code\n\nwords\n")


def test_text_between_the_heading_and_the_fields_stays_and_is_named(board):
    add(board, 1)
    own(board, 1, body(board, 1).replace("\n\n| Field", "\n\nRead me first.\n\n| Field"))
    operation = change(1, set={"body": "new"})
    assert look(board, operation)["notes"] == ["DEMO-001 has text between its heading and its fields, which stays there"]
    do(board, operation)
    assert "\n\nRead me first.\n\n| Field" in body(board, 1)


def test_a_stored_component_stays_when_its_other_name_is_gone(path):
    first = sqlite_backend(path, today=TODAY)
    add(first, 5)
    add(first, 7)
    add(first, 8, 7, component="Auth")
    renamed = dataclasses.replace(COMPONENTS, aliases={**COMPONENTS.aliases, "auth": "Access"})
    later = sqlite_backend(path, today=TODAY, components=renamed)
    assert later.read("8").component == "Access"
    do(later, merge(7, into=5))
    assert "| Component    | Auth  " in body(later, 8)
    with closing(sqlite3.connect(path)) as connection:
        assert connection.execute("SELECT component FROM tickets WHERE id = 'DEMO-008'").fetchone() == ("Auth",)


def test_a_changed_alias_refuses_the_code(path):
    first = sqlite_backend(path, today=TODAY)
    add(first, 1)
    operation = change(1, set={"component": "sso"})
    seen = look(first, operation)["expect"]
    other = dataclasses.replace(COMPONENTS, aliases={**COMPONENTS.aliases, "sso": "Access"})
    answer = sqlite_backend(path, today=TODAY, components=other).restructure(plan(operation), apply=True, expect=seen)
    assert not answer["applied"] and "look again" in answer["problems"][0]


@pytest.mark.parametrize("function, call", [
    ("update_meta", change(1, set={"priority": "P0"})), ("without_blank_ends", change(1, set={"body": "some  words"})),
])
def test_a_writer_that_changes_a_letter_more_is_caught(board, monkeypatch, function, call):
    add(board, 1, body="two  spaces")
    before, write = everything(board), getattr(document_edit, function)
    monkeypatch.setattr(document_edit, function, lambda *args, **more: write(*args, **more).replace("  ", " "))
    answer = board.restructure(plan(call))
    assert not answer["ok"] and "DEMO-001: " in answer["problems"][0], answer
    assert everything(board) == before


def test_a_row_of_that_name_that_the_author_wrote_is_not_written_over(board):
    add(board, 5)
    add(board, 7)
    row = "| Allowed Models | None |"
    own(board, 7, body(board, 7).replace("\n\n## Description", "\n| Replaced By | the new plan |\n\n## Description"))
    assert row not in body(board, 7)
    for operation in (merge(7, into=5), split(7, "close", "A", "B")):
        assert "DEMO-007 has a row 'Replaced By' that somebody wrote" in refused(board, operation)
    assert "Replaced By field 'the new plan' doesn't match the stored value 'None'" in str(board.validate()["errors"])
    # Another write does not make a field of it.
    board.update("7", priority=None, body=None)
    assert board.read("7").replaced_by == () and "the new plan" in body(board, 7)


def test_a_merge_that_passes_the_size_limit_is_refused(board):
    add(board, 5)
    board.update("5", body="x" * (12_288 - 20 - len(body(board, 5)) + len(body(board, 5).partition("## Description\n\n")[2])))
    add(board, 7)
    assert "DEMO-005: ticket file exceeds the 12288-byte cap" in refused(board, merge(7, into=5))


def test_a_ticket_that_is_too_large_already_can_still_change(board):
    add(board, 5, body="x" * 13_000)
    do(board, change(5, set={"priority": "P0"}))


# ---------------------------------------------------------------------- what would hide something


def with_bold(text: str) -> str:
    return text.replace("\n\n| Field", "\n\n**Depends On:** DEMO-001\n\n| Field", 1)


BOLD_ABOVE = "**Depends On:** DEMO-001\n\n## Description\n\nwords"


@pytest.mark.parametrize("text, operation", [
    (with_bold, merge(7, into=5)), (str, change(8, set={"body": BOLD_ABOVE})),
])
def test_a_bold_field_never_hides_a_dependency(board, text, operation):
    for number in (1, 5):
        add(board, number)
    add(board, 7)
    add(board, 8, 7)
    before = text(body(board, 8))
    own(board, 8, before)
    error = refused(board, operation)
    assert "DEMO-008: inline legacy Depends On 'DEMO-001' conflicts with" in error
    assert "DEMO-008: a reader of files would find another depends on" in error
    assert body(board, 8) == before


def test_a_difference_that_was_there_before_does_not_block(board):
    add(board, 1)
    add(board, 8)
    own(board, 8, body(board, 8).replace("\n\n| Field", "\n\n**Effort:** L\n\n| Field", 1))
    answer = board.restructure(plan(change(8, set={"priority": "P0"})))
    assert answer["ok"]
    assert "DEMO-008" in refused(board, change(8, set={"effort": "S"}))


@pytest.mark.parametrize("given, error", [
    (BOLD_ABOVE, "inline legacy Depends On"),
    ("# DEMO-077: Another\n\nwords", "begins with the heading of a ticket"),
    ("words\n\n## Historical detail\n\nThe full historical record is preserved in [the task detail sidecar]"
     f"(../_history/007.md).\n\nDigest: `sha256:{'0' * 64}`.", "historical detail link must target"),
])
def test_a_part_with_a_text_that_would_claim_something_is_refused(board, given, error):
    add(board, 1)
    add(board, 7)
    assert error in refused(board, split(7, "keep", {"title": "A", "body": given}))


def test_a_copied_link_to_a_detail_text_is_refused(board):
    add(board, 7)
    link = (
        "## Historical detail\n\nThe full historical record is preserved in [the task detail sidecar]"
        f"(../_history/008.md).\n\nDigest: `sha256:{'0' * 64}`."
    )
    error = refused(board, split(7, "keep", {"title": "A", "body": link}))
    assert "DEMO-008: historical detail sidecar is missing" in error
    assert "does not fit a detail text" in error


def test_what_only_the_proof_of_an_import_sees_is_refused(board):
    """A bold field that is there twice: one reader takes the last one, and the other refuses."""
    add(board, 7)
    text = "**Effort:** M\n\n**Effort:** M (about)\n\n## Description\n\nwords\n"
    error = refused(board, change(7, set={"body": text}))
    assert "DEMO-007: the bold field effort is there with 'M' and with 'M (about)'" in error


def test_a_further_table_that_two_readers_read_otherwise_is_refused(board, monkeypatch):
    from sessionbay_tasks import import_proof

    add(board, 7, body="words")
    copies = import_proof._Ticket._copies
    monkeypatch.setattr(import_proof._Ticket, "_copies", lambda self, title: (
        copies(self, title), self._proof.copies.append(import_proof.Copy(self._id, "Priority", "P0", "P2"))
        if self._cells["Priority"] == "P0" else None,
    ))
    assert "only one of two readers finds a further Priority" in refused(board, change(7, set={"priority": "P0"}))


def test_a_ticket_without_a_table_is_named(board):
    add(board, 7)
    own(board, 7, "# DEMO-007: Ticket 7\n\nwords\n")
    assert "DEMO-007: its text has no table of its fields" in refused(board, change(7, set={"priority": "P0"}))


def test_lines_for_merged_tickets_go_below_the_ones_there(board):
    for number in (5, 6, 7):
        add(board, number)
    add(board, 8)
    do(board, merge(6, into=5))
    own(board, 5, body(board, 5) + "\n## More\n\nwords\n")
    do(board, merge(7, 8, into=5))
    assert body(board, 5).endswith(
        "\n## Merged tickets\n\n- DEMO-006: Ticket 6\n- DEMO-007: Ticket 7\n- DEMO-008: Ticket 8\n\n## More\n\nwords\n"
    )


def test_a_text_that_ends_inside_code_is_refused(board):
    add(board, 5, body="```\nnever closed")
    add(board, 7)
    assert "a line for the merged tickets cannot be added" in refused(board, merge(7, into=5))


# ---------------------------------------------------------------------- the code


def wide(board) -> None:
    for number in (1, 2, 5, 7):
        add(board, number)
    add(board, 8, 7)
    add(board, 20, members=(7, 1))
    add(board, 21, members=(2,))
    add(board, 30)


MERGE, KEEP = merge(7, into=5), split(7, "keep", "A")


@pytest.mark.parametrize("operation, write", [
    (MERGE, lambda b: b.update("7", body="more")),
    (MERGE, lambda b: b.update("5", updated="2020-01-01")),
    (KEEP, lambda b: b.update("7", body="more")),
    (MERGE, lambda b: add(b, 31, 7)),
    (KEEP, lambda b: b.create_next(make_ticket())),
    (merge(20, into=21), lambda b: b.update("1", body="more")),
    (move(7, to=20), lambda b: b.attach_chunk_members("20", ["7", "2", "1"])),
    (merge(21, into=20), lambda b: b.attach_chunk_members("20", ["1", "7"])),
    (change(1, add={"depends_on": ["DEMO-002"]}), lambda b: b.update("2", body="more")),
    (MERGE, lambda b: b.update("8", priority=None, body="more")),
])
def test_a_write_since_the_look_refuses(board, operation, write):
    wide(board)
    answer = board.restructure(plan(operation))
    if answer["problems"] == ["the plan changes nothing"]:
        pytest.fail("the plan has to change something")
    write(board)
    before = everything(board)
    after = board.restructure(plan(operation), apply=True, expect=answer["expect"])
    assert not after["applied"] and "look again" in after["problems"][0]
    assert everything(board) == before


def test_what_has_nothing_to_do_with_it_does_not_refuse(board):
    wide(board)
    seen = look(board, MERGE)["expect"]
    board.update("30", body="other work")
    board.create_next(make_ticket(title="New"))
    assert board.restructure(plan(MERGE), apply=True, expect=seen)["applied"]


def test_a_code_holds_for_one_plan_project_and_root(tmp_path, board, path):
    wide(board)
    seen = look(board, MERGE)["expect"]
    others = [
        board.restructure(plan(merge(7, 30, into=5)))["expect"],
        board.restructure(plan(MERGE, active=(1,)))["expect"],
    ]
    for changes in ({"name": "other"}, {"root": tmp_path / "elsewhere"}):
        project = dataclasses.replace(board.project, **changes)
        copy = tmp_path / f"{len(others)}.db"
        copy.write_bytes(path.read_bytes())
        copy.chmod(0o600)
        database.Database(copy, project).adopt()
        others.append(store.SqliteBackend(copy, project, today=TODAY).restructure(plan(MERGE))["expect"])
    assert None not in others and len({seen, *others}) == 5


def test_a_ticket_that_got_active_after_the_look_refuses(board):
    wide(board)
    seen = look(board, MERGE)["expect"]
    board.update("7", status=ACTIVE)
    answer = board.restructure(plan(MERGE), apply=True, expect=seen)
    assert answer["needs_active"] == [ident(7)] and not answer["applied"]


# ---------------------------------------------------------------------- all or nothing


@pytest.mark.parametrize("where", ["second ticket", "members", "backup", "queue", "commit"])
def test_an_error_in_the_write_leaves_every_table_as_it_was(board, path, monkeypatch, where):
    wide(board)
    board.before_restructure = lambda: Path("/the/copy")
    seen, before = look(board, MERGE, move(1, to=21))["expect"], dump(path)

    def fail(*_args, **_more):
        raise BoardError("broken")

    if where == "second ticket":
        write, calls = store.SqliteBackend._store, []

        def second(self, *args, **more):
            calls.append(1)
            return fail() if len(calls) == 2 else write(self, *args, **more)

        monkeypatch.setattr(store.SqliteBackend, "_store", second)
    elif where == "members":
        monkeypatch.setattr(store.SqliteBackend, "_raise_revision", fail)
    elif where == "backup":
        board.before_restructure = fail
    elif where == "queue":
        monkeypatch.setattr(store.publication_state, "note_gap", fail)
    else:
        begin = database._undone_on_error
        monkeypatch.setattr(database, "_undone_on_error", lambda connection, statement: _no_commit(begin, connection, statement))
    with pytest.raises(TaskCoreError, match="broken") as found:
        board.restructure(plan(MERGE, move(1, to=21)), apply=True, expect=seen)
    monkeypatch.undo()
    assert dump(path) == before
    assert ("/the/copy" in str(found.value)) == (where != "backup")


def _no_commit(begin, connection, statement):
    from contextlib import contextmanager

    @contextmanager
    def failing():
        with begin(connection, statement):
            yield
            if statement.startswith("BEGIN IMMEDIATE"):
                raise BoardError("broken")

    return failing()


# ---------------------------------------------------------------------- with real settings


def shop_plan(tmp_path, *operations, active=()) -> Path:
    file = tmp_path / "plan.json"
    file.write_text(json.dumps({"operations": list(operations), "active": list(active)}))
    return file


@pytest.fixture()
def till(home, shop, tmp_path):  # noqa: F811
    """A board with its backups, by the command line."""
    home.data_of("project", "add", "shop", "--root", shop, "--database")
    for title in ("One", "Two", "Three"):
        home.data_of("create", "--title", title, *NEW, at=shop)
    home.data_of("update", "3", "--depends-on", "TASK-002", at=shop)
    return home


TILL_MERGE = {"op": "merge", "tickets": ["TASK-002"], "into": "TASK-001"}


def copies(home) -> list[str]:  # noqa: F811
    return sorted(str(one) for one in (home.places.boards / "shop.backups").glob("manual-*.db"))


def test_the_command_from_a_file_and_from_standard_input(till, shop, tmp_path, monkeypatch, capsys):  # noqa: F811
    file = shop_plan(tmp_path, TILL_MERGE)
    seen = till.data_of("restructure", file, at=shop)
    assert seen["ok"] and not seen["applied"] and copies(till) == []
    monkeypatch.setattr("sys.stdin", io.StringIO(file.read_text()))
    assert till.data_of("restructure", "-", at=shop) == seen
    code, answer = till.run("restructure", file, "--apply", "--expect", "x", at=shop)
    assert code == 1 and answer["data"]["problems"] and not answer["data"]["applied"]
    assert "look first" in till.refusal("restructure", file, "--apply", at=shop)
    done = till.data_of("restructure", file, "--apply", "--expect", seen["expect"], at=shop)
    assert done["applied"] and copies(till) == [done["copy_before"]]
    assert "no undo" in done["copy_note"]
    assert till.data_of("read", "2", at=shop)["replaced_by"] == ["TASK-001"]
    assert till.data_of("read", "3", at=shop)["depends_on"] == ["TASK-001"]
    from sessionbay_tasks import cli

    capsys.readouterr()
    assert cli.main(["read", "2"]) == 0
    assert "Replaced By: TASK-001" in capsys.readouterr().out


def test_the_text_of_the_command(till, shop, tmp_path, monkeypatch, capsys):  # noqa: F811
    from sessionbay_tasks import cli

    file = shop_plan(
        tmp_path, TILL_MERGE, {"op": "split", "ticket": "3", "original": "epic", "parts": [{"title": "Part", "name": "p"}]},
        {"op": "change", "tickets": ["1"], "set": {"priority": "P3"}},
    )
    monkeypatch.chdir(shop)
    capsys.readouterr()
    assert cli.main(["restructure", str(file)]) == 0
    said = capsys.readouterr().out
    for line in (
        "New:\n  TASK-004  Part  (@p)", "Closed:\n  TASK-002  Two, replaced by TASK-001",
        "Members:\n  TASK-003  TASK-004", "Nothing was changed\nTo do it: --apply --expect ",
        "  TASK-001  One: priority, body",
    ):
        assert line in said, said
    code = said.rsplit(" ", 1)[1].strip()
    assert cli.main(["restructure", str(file), "--apply", "--expect", code]) == 0
    assert "Done\nThe copy made before: " in capsys.readouterr().out
    assert cli.main(["restructure", str(file)]) == 1
    assert "Problems:\n  operation 1: TASK-002 is Rejected" in capsys.readouterr().out


@pytest.mark.parametrize("text, error", [
    ("{", "Expecting property name"), ('{"operations": [], "operations": []}', "a key twice"), ("[]", "has to be an object"),
])
def test_a_plan_that_is_no_plan(till, shop, tmp_path, text, error):  # noqa: F811
    file = tmp_path / "plan.json"
    file.write_text(text)
    assert error in till.refusal("restructure", file, at=shop)


def test_the_tool_does_the_same(till, shop, tmp_path):  # noqa: F811
    pytest.importorskip("mcp")
    from sessionbay_tasks.mcp_server import TaskTools

    project = Registry.read(till.places).projects["shop"]
    tools = TaskTools(project, lambda: projects.open_backend(project, till.places))

    def call(**args) -> dict:
        return json.loads(tools.call("task_restructure", args)[0].text)

    seen = call(operations=[TILL_MERGE])
    assert seen["ok"] and seen["data"] == till.data_of("restructure", shop_plan(tmp_path, TILL_MERGE), at=shop) | {
        "expect": seen["data"]["expect"]
    }
    wrong = call(operations=[TILL_MERGE], apply=True, expect="x")["data"]
    assert not wrong["ok"] and "look again" in wrong["problems"][0]
    assert "look first" in call(operations=[TILL_MERGE], apply=True)["error"]
    assert "unknown key 'op2'" in call(operations=[{**TILL_MERGE, "op2": 1}])["error"]
    done = call(operations=[TILL_MERGE], apply=True, expect=seen["data"]["expect"])["data"]
    assert done["applied"] and Path(done["copy_before"]).is_file()
    read = json.loads(tools.call("task_read", {"ticket_id": "2"})[0].text)["data"]
    assert read["replaced_by"] == ["TASK-001"]
    assert "replaced_by" not in json.loads(tools.call("task_read", {"ticket_id": "1"})[0].text)["data"]
    refused_one = json.loads(tools.call("task_create", {
        "title": "x", "type": "Task", "priority": "P2", "component": "Till", "effort": "S",
        "depends_on": ["TASK-001, TASK-002"],
    })[0].text)
    assert "TASK-002 was replaced" in refused_one["error"]


def test_when_a_copy_is_made(till, shop, tmp_path):  # noqa: F811
    def apply(*operations) -> dict:
        file = shop_plan(tmp_path, *operations)
        seen = till.data_of("restructure", file, at=shop)
        return till.data_of("restructure", file, "--apply", "--expect", seen["expect"], at=shop)

    one = {"op": "change", "tickets": ["1"], "set": {"priority": "P0"}}
    assert "copy_before" not in apply(one, {**one, "set": {"title": "Again"}}) and copies(till) == []
    code, _answer = till.run("restructure", shop_plan(tmp_path, TILL_MERGE), "--apply", "--expect", "x", at=shop)
    assert code == 1 and copies(till) == []
    for number, operations in enumerate((
        [{**one, "tickets": ["1", "2"], "set": {"priority": "P3"}}],
        [{"op": "split", "ticket": "1", "original": "epic", "parts": [{"title": "A"}, {"title": "B"}]}],
        [{"op": "move", "tickets": ["TASK-005"], "to": "TASK-001", "before": "TASK-004"}],
        [TILL_MERGE | {"into": "3"}],
    ), 1):
        done = apply(*operations)
        assert done["copy_before"] in copies(till) and len(copies(till)) == number


@pytest.mark.parametrize("broken", ["copy", "folder"])
def test_a_copy_that_fails_stops_the_write(till, shop, tmp_path, monkeypatch, broken):  # noqa: F811
    file = shop_plan(tmp_path, TILL_MERGE)
    seen = till.data_of("restructure", file, at=shop)["expect"]

    def fail(*_args, **_more):
        raise OSError("no space left")

    if broken == "copy":
        monkeypatch.setattr(backups.Database, "copy_to", fail)
    else:
        monkeypatch.setattr(backups, "_write_through", fail)
    assert "no space left" in till.refusal("restructure", file, "--apply", "--expect", seen, at=shop)
    assert till.data_of("read", "2", at=shop)["status"] == "Todo"


def test_the_copy_is_the_board_before_and_its_folders_are_written_through(till, shop, tmp_path, monkeypatch):  # noqa: F811
    synced = []
    sync = backups._write_through
    monkeypatch.setattr(backups, "_write_through", lambda folder: (synced.append(folder), sync(folder)))
    file = shop_plan(tmp_path, TILL_MERGE)
    seen = till.data_of("restructure", file, at=shop)["expect"]
    copy = till.data_of("restructure", file, "--apply", "--expect", seen, at=shop)["copy_before"]
    assert synced == [Path(copy).parent, Path(copy).parent.parent] == [
        till.places.boards / "shop.backups", till.places.boards
    ]
    told = till.data_of("project", "restore", "shop", "--backup", copy, at=shop)
    assert told["compared"]["different"] == ["TASK-001", "TASK-002", "TASK-003"]


# ---------------------------------------------------------------------- publishing, restoring, and back


def shop_id(number: int) -> str:
    return f"SHOP-{number:03d}"


def restructured(board) -> None:  # noqa: F811
    """A merge and a split on a published board."""
    for title in ("One", "Two", "Three"):
        board.ticket(title)
    board.home.data_of("update", "3", "--depends-on", shop_id(2), at=board.root)
    operations = {"operations": [
        {"op": "merge", "tickets": ["2"], "into": "1"},
        {"op": "split", "ticket": "3", "original": "close", "parts": [{"title": "A", "name": "a"}, {"title": "B", "depends_on": ["@a"]}]},
    ]}
    backend = board.open()
    seen = backend.restructure(operations)
    assert backend.restructure(operations, apply=True, expect=seen["expect"])["applied"]


def test_it_is_one_change_and_one_commit(published, tmp_path):  # noqa: F811
    published.on()
    published.run_pass()
    before = len(published.log())
    restructured(published)
    assert len({entry.change for entry in published.queue()[-5:]}) == 1
    assert {entry.action for entry in published.queue()[-5:]} == {"restructured"}
    assert published.run_pass() == "current"
    assert len(published.log()) == before + 5  # three tickets, an update and this
    names_there = run_git(published.remote, "show", "--pretty=", "--name-only", "main").stdout.split()
    assert {f"tickets/{shop_id(number)}.md" for number in (1, 2, 3, 4, 5)} <= set(names_there)
    told = json.loads(published.there(f"json/{shop_id(2)}.json"))
    assert told["replaced_by"] == [shop_id(1)]
    assert "replaced_by" not in json.loads(published.there(f"json/{shop_id(1)}.json"))
    assert published.differences(tmp_path / "check") == []


def test_it_waits_while_the_repository_is_away(published, tmp_path):  # noqa: F811
    published.on()
    published.run_pass()
    published.outage()
    restructured(published)
    published.run_pass()
    assert published.queue()
    published.back()
    assert published.run_pass() == "current"
    assert published.differences(tmp_path / "check") == []


@pytest.mark.parametrize("source", ["backup", "repository"])
def test_a_restructured_board_is_restored(published, source):  # noqa: F811
    published.on()
    restructured(published)
    published.run_pass()
    backend = published.open()
    with backend.publication_read() as tx:
        before = [dataclasses.replace(one, revision=0) for one in backend.stored(tx)]
    args = ["--published"]
    if source == "backup":
        args = ["--backup", published.home.data_of("backup", at=published.root)["file"]]
    published.home.data_of("project", "restore", "shop", *args, "--apply")
    backend = published.open()
    with backend.publication_read() as tx:
        assert [dataclasses.replace(one, revision=0) for one in backend.stored(tx)] == before
    assert backend.read("2").replaced_by == (shop_id(1),)
