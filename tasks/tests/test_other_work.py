"""What somebody else has in the project is not lost, changed or committed, and a board that
does not fit its settings is refused instead of taken for an empty one."""

from __future__ import annotations

import json
import os
import sqlite3

import pytest

from sessionbay_tasks import git as engine_git, projects
from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.projects import PROJECT_ENV
from tests.support import make_checkout
from tests.support_projects import NEW, commits, git, home, shop, status  # noqa: F401  (fixtures)

FIRST = "todo/TASK-001-P2-a-ticket.md"


def _create(home, board, title="A ticket"):
    return home.data_of("create", "--title", title, *NEW, at=board)


@pytest.fixture()
def board(home, shop):
    home.data_of("project", "add", "shop", "--root", shop)
    _create(home, shop)
    return shop


def _commit_all(board):
    git(board, "add", "-A")
    git(board, "commit", "--quiet", "-m", "by hand")


# ---------------------------------------------------------------------- Git


def test_untracked_files_count_also_when_the_user_hides_them(home, board):
    git(board, "config", "status.showUntrackedFiles", "no")
    draft = board / "tasks/archived" / FIRST.split("/")[1]
    draft.parent.mkdir()
    draft.write_text("my draft")

    assert "clean git working tree" in home.refusal("reject", "1", at=board)
    assert draft.read_text() == "my draft"


def test_an_edit_during_the_write_is_not_committed(home, board, monkeypatch):
    other, staged = board / "tasks" / FIRST, engine_git.staged

    def edit_meanwhile(*args):
        found = staged(*args)
        with other.open("a") as file:
            file.write("\nmine\n")
        return found

    monkeypatch.setattr(engine_git, "staged", edit_meanwhile)
    _create(home, board, "Second")

    assert FIRST not in git(board, "show", "--name-only", "--pretty=", "HEAD")
    assert other.read_text().endswith("\nmine\n")


def test_a_file_that_appears_during_the_write_is_neither_staged_nor_committed(home, board, monkeypatch):
    commit = engine_git.commit

    def appear(*args):
        (board / "tasks/backup.txt").write_text("mine")
        return commit(*args)

    monkeypatch.setattr(engine_git, "commit", appear)
    _create(home, board, "Second")

    assert status(board) == ["?? tasks/backup.txt"]


# ---------------------------------------------------------------------- numbers


def test_a_ticket_that_cannot_be_read_keeps_its_number(home, board, tmp_path):
    first = board / "tasks" / FIRST
    os.link(first, tmp_path / "backup")
    text = first.read_text()

    assert _create(home, board)["id"] == "TASK-002"
    assert first.read_text() == text


@pytest.mark.parametrize("before,after", [(3, 5), (5, 3)])
def test_another_width_does_not_start_again(home, shop, before, after):
    home.settings("shop", shop, ids={"width": before})
    home.data_of("project", "init", "shop")
    _create(home, shop)
    home.settings("shop", shop, ids={"width": after})

    for command in (["list"], ["create", "--title", "x", *NEW], ["read", "1"]):
        assert "ids.width" in home.refusal(*command, at=shop)
    assert len(commits(shop)) == 3


# ---------------------------------------------------------------------- the board's folder


@pytest.mark.parametrize("name", ["todo", "chunks", "_history", "archived"])
def test_no_part_of_the_board_may_be_a_link(home, board, tmp_path, name):
    inside, outside = board / "tasks" / name, tmp_path / "shared"
    if inside.exists():
        inside.rename(outside)
    else:
        outside.mkdir()
    inside.symlink_to(outside)
    _commit_all(board)
    before = sorted(p.name for p in outside.iterdir())

    assert "link" in home.refusal("reject", "1", "--no-commit", at=board)
    assert sorted(p.name for p in outside.iterdir()) == before


def test_making_a_board_leaves_a_file_that_it_did_not_write(home, board):
    draft = board / ".tasks.taskctl-tmp/INDEX.md"
    draft.parent.mkdir()
    draft.write_text("my draft")

    assert home.data_of("project", "init", "shop")["tickets"] == 1
    assert draft.read_text() == "my draft"


def test_a_folder_with_other_files_is_no_board(home, board):
    git(board, "rm", "-rq", "tasks")
    (board / "tasks").mkdir()
    (board / "tasks/README.md").write_text("about tasks")
    _commit_all(board)

    for command in (["list"], ["create", "--title", "x", *NEW]):
        assert "there is no board" in home.refusal(*command, at=board)
    assert "holds something else" in home.refusal("project", "init", "shop")


# ---------------------------------------------------------------------- migration


def _epic_with_its_number_taken(home, board, kind="Task"):
    home.data_of("chunk-create", "--members", "1", "--title", "All", "--component", "Till", at=board)
    epic = next((board / "tasks/todo").glob("TASK-002-*"))
    other = board / "tasks/archived/TASK-002-P2-older.md"
    other.parent.mkdir(exist_ok=True)
    text = epic.read_text().replace("| Todo |", "| Done |")
    other.write_text("\n".join(
        f"| Type | {kind} |" if line.startswith("| Type") else line for line in text.split("\n")
    ))
    _commit_all(board)


def test_a_renumbered_epic_keeps_its_members(home, board):
    _epic_with_its_number_taken(home, board)

    home.data_of("migrate", "--apply", at=board)

    assert home.data_of("read", "3", at=board)["type"] == "Epic"
    assert home.data_of("chunk-members", "3", at=board)["members"] == ["TASK-001"]
    assert home.data_of("chunk-members", "2", at=board)["members"] == []
    assert json.loads((board / "tasks/chunks/TASK-003.json").read_text())["epic_id"] == "TASK-003"
    assert status(board) == []


def test_members_that_could_be_of_two_epics_stop_the_migration(home, board):
    _epic_with_its_number_taken(home, board, kind="Epic")
    before = commits(board)

    assert "chunks/TASK-002.json" in home.refusal("migrate", "--apply", at=board)
    assert (commits(board), status(board)) == (before, [])


# ---------------------------------------------------------------------- choice and SQLite


def test_an_empty_name_is_no_choice(home, board, tmp_path, monkeypatch):
    home.data_of("project", "add", "other", "--root", make_checkout(tmp_path / "other", branch="main"))
    monkeypatch.setenv(PROJECT_ENV, "other")

    for option in (["--project="], ["--project", ""]):
        assert "there is no project ''" in home.refusal(*option, "create", "--title", "x", *NEW, at=board)


@pytest.mark.parametrize("table", ["notes (text)", "tickets (seat, price)",
    "tickets (id INTEGER PRIMARY KEY, title, type, priority, status, body, component)"])
def test_another_programs_database_stays_as_it_is(home, shop, tmp_path, table):
    path = tmp_path / "a.db"
    with sqlite3.connect(path) as database:
        database.execute(f"CREATE TABLE {table}")
    database.close()
    path.chmod(0o600)
    before = path.read_bytes()
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(path)})

    code, answer = home.run("project", "check", "shop")
    assert code == 1 and "something else than a board" in json.dumps(answer)
    for command in (["project", "init", "shop"], ["list"]):
        assert "something else than a board" in home.refusal(*command, at=shop)
    assert path.read_bytes() == before


def test_a_file_that_is_no_database(home, shop, tmp_path):
    path = tmp_path / "a.db"
    path.write_text("my notes, which are long enough to be read as a header " * 9)
    path.chmod(0o600)
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(path)})
    before = path.read_bytes()

    assert "something else than a board" in home.refusal("project", "init", "shop")
    assert path.read_bytes() == before


def test_sqlite_checks_labels_with_the_contract_too(home, shop, tmp_path):
    (shop / "contract.json").write_text(json.dumps({"version": 1, "foods": ["orange"]}))
    home.settings(
        "shop", shop, backend="sqlite", sqlite={"path": str(tmp_path / "a.db")},
        labels={"contract": "contract.json", "axes": [{"name": "food", "contract_key": "foods"}]},
    )
    home.data_of("project", "init", "shop")

    assert "apple" in home.refusal("create", "--title", "x", *NEW, "--labels", "food:apple", at=shop)
    home.data_of("create", "--title", "x", *NEW, "--labels", "food:orange", at=shop)


# ---------------------------------------------------------------------- narrower cases


def test_an_open_board_sees_a_folder_that_became_a_link(home, board, tmp_path):
    """The MCP server keeps its board open."""
    registry = projects.Registry.read(home.places)
    backend = projects.open_backend(registry.projects["shop"], home.places)
    backend.read("1")
    (board / "tasks/todo").rename(tmp_path / "shared")
    (board / "tasks/todo").symlink_to(tmp_path / "shared")
    _commit_all(board)

    with pytest.raises(BoardError, match="link"):
        backend.reject("1", commit=False)
    assert [p.name for p in (tmp_path / "shared").iterdir()] == [FIRST.split("/")[1]]


def test_a_file_in_the_place_of_a_temporary_one_stays(home, board, tmp_path):
    (tmp_path / "draft").write_text("my draft")
    (board / ".gitignore").write_text(".*.taskctl-tmp\n")
    link = board / f"tasks/archived/.{FIRST.split('/')[1]}.taskctl-tmp"
    link.parent.mkdir()
    link.symlink_to(tmp_path / "draft")
    _commit_all(board)

    assert "taskctl-tmp" in home.refusal("reject", "1", at=board)
    assert (tmp_path / "draft").read_text() == "my draft" and link.is_symlink()
    assert (board / "tasks" / FIRST).exists() and status(board) == []


def test_a_board_that_is_there_leaves_even_the_beginning_of_an_index(home, board):
    draft = board / ".tasks.taskctl-tmp/INDEX.md"
    draft.parent.mkdir()
    draft.write_text("# Task")

    assert home.data_of("project", "init", "shop")["made"] is False
    assert draft.read_text() == "# Task"


def test_a_renumbered_epic_keeps_the_date_of_its_members(home, board):
    _epic_with_its_number_taken(home, board)
    old = board / "tasks/chunks/TASK-002.json"
    old.write_text(json.dumps({**json.loads(old.read_text()), "created_at": "2025-02-01"}))
    _commit_all(board)

    home.data_of("migrate", "--apply", at=board)

    assert json.loads((board / "tasks/chunks/TASK-003.json").read_text()) == {
        "epic_id": "TASK-003", "members": ["TASK-001"], "created_at": "2025-02-01",
    }


def test_a_renumbered_epic_does_not_replace_another_list(home, board):
    _epic_with_its_number_taken(home, board)
    (board / "tasks/chunks/TASK-003.json").write_text('{"members": ["TASK-002"]}')
    _commit_all(board)
    before = commits(board)

    assert "chunks/TASK-003.json" in home.refusal("migrate", "--apply", at=board)
    assert (commits(board), status(board)) == (before, [])


def test_an_epic_with_members_is_not_merged_into_a_task(home, board):
    _epic_with_its_number_taken(home, board)
    next((board / "tasks/todo").glob("TASK-002-*")).rename(board / "tasks/todo/old-epic.md")
    _commit_all(board)
    before = commits(board)

    assert "chunks/TASK-002.json" in home.refusal("migrate", "--apply", at=board)
    assert (commits(board), status(board)) == (before, [])
