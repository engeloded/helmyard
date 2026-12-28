"""``project import --undo --write``: back to files after writes to the database."""

from __future__ import annotations

import json
import re

import pytest

from helmyard_tasks import projects
from helmyard_tasks.errors import BoardError
from tests.support import git
from tests.support_import import board, document, full  # noqa: F401  (fixtures)
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)
from tests.test_import import everything


def backend_of(board) -> str:
    return json.loads(board.settings.read_text()).get("backend", "files")


def written(full) -> None:
    """Writes of every kind."""
    full.run("update", "1", "--priority", "P3", "--component", "ui")
    full.run("archive", "2")
    full.run("chunk-attach-members", "4", "--members", "TASK-007")
    full.run("create", "--title", "New | one", *NEW)


@pytest.fixture()
def moved(full):
    full.ticket(2, Status="In Progress")
    full.ticket(4, Status="Todo", Type="Epic", Priority="P1")
    (full.folder / "archived/TASK-004-P1-a-ticket.md").unlink()
    full.commit()
    full.moved()
    return full


def test_after_writes(moved):
    written(moved)
    snapshot = moved.run("board-snapshot")
    tickets = {number: moved.run("read", str(number)) for number in (1, 2, 3, 4, 5, 7, 1005, 1006)}
    before, settings = everything(moved), moved.settings.read_text()

    told = moved.move("--undo", "--write")
    assert told["ok"] and not told["applied"] and told["tickets"] == 8
    assert everything(moved) == before and moved.settings.read_text() == settings

    done = moved.move("--undo", "--write", "--apply")
    assert done["applied"] and backend_of(moved) == "files"
    assert git(moved.root, "status", "--porcelain") == ""
    assert git(moved.root, "log", "-1", "--format=%s").strip() == "tasks: write the board from its database"
    for number, ticket in tickets.items():
        found = moved.run("read", str(number))
        assert {key: value for key, value in ticket.items() if key != "revision"} == found
    assert [one["id"] for one in moved.run("board-snapshot")["tickets"]] == [one["id"] for one in snapshot["tickets"]]
    assert moved.run("chunk-members", "4")["members"][-1] == "TASK-007"
    assert moved.run("validate")["errors"] == []
    # What nobody changed keeps its file and name.
    assert (moved.folder / "future/TASK-003-P3-a-ticket.md").is_file()
    assert moved.run("create", "--title", "x", *NEW)["id"] == "TASK-1007"


def test_without_any_files_left(moved):
    written(moved)
    git(moved.root, "rm", "-r", "--quiet", "tasks")
    git(moved.root, "commit", "--quiet", "-m", "gone")
    assert moved.move("--undo", "--write", "--apply")["applied"]
    assert moved.run("board")["total"] == 8 and git(moved.root, "status", "--porcelain") == ""


def test_an_uncommitted_file_is_not_overwritten(moved):
    written(moved)
    path = moved.folder / "future/TASK-003-P3-a-ticket.md"
    path.write_text("mine")
    answer = moved.move("--undo", "--write", "--apply")
    assert not answer["applied"] and answer["blocked_by"] and path.read_text() == "mine"
    assert backend_of(moved) == "sqlite"


def test_a_commit_that_fails_leaves_all_as_it_was(moved):
    written(moved)
    before = everything(moved)
    hook = moved.root / ".git/hooks/pre-commit"
    hook.parent.mkdir(exist_ok=True)
    hook.write_text("#!/bin/sh\nexit 1\n")
    hook.chmod(0o755)
    moved.home.refusal("project", "import", "shop", "--undo", "--write", "--apply")
    hook.unlink()
    assert everything(moved) == before and backend_of(moved) == "sqlite"
    assert moved.run("board")["total"] == 8


def test_run_again_after_the_settings_could_not_be_written(moved, monkeypatch):
    written(moved)

    def fail(*_args):
        raise BoardError("no space")

    with monkeypatch.context() as patch:
        patch.setattr(projects, "replace_settings", fail)
        said = moved.home.refusal("project", "import", "shop", "--undo", "--write", "--apply")
    assert "written and committed" in said and moved.run("board")["total"] == 8
    assert moved.move("--undo", "--write", "--apply")["applied"] and backend_of(moved) == "files"


def test_write_goes_with_undo(moved):
    assert "--undo" in moved.home.refusal("project", "import", "shop", "--write")


def test_what_nobody_changed_stays_and_the_index_leads_to_it(moved):
    path = moved.folder / "future/TASK-003-P3-a-ticket.md"
    moved.run("create", "--title", "New", *NEW)
    moved.move("--undo", "--write", "--apply")
    path.write_bytes(path.read_bytes().replace(b"\n", b"\r\n"))
    git(moved.root, "-c", "core.autocrlf=false", "commit", "--quiet", "-am", "line ends")
    before = path.read_bytes()
    moved.move("--apply", "--database", str(moved.database.with_name("second.db")))
    moved.run("create", "--title", "Newer", *NEW)
    assert moved.move("--undo", "--write", "--apply")["applied"]

    assert path.read_bytes() == before and b"\r\n" in before
    links = re.findall(r"^\| \[TASK-\d+\]\(([^)]+)\)", (moved.folder / "INDEX.md").read_text(), flags=re.MULTILINE)
    assert len(links) == 9 and all((moved.folder / link).is_file() for link in links)
