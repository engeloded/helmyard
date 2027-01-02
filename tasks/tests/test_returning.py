"""``project import --undo --write``: back to files after writes to the database."""

from __future__ import annotations

import json
import re

import pytest

from sessionbay_tasks import projects
from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.projects import Registry
from tests.support import git, make_ticket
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


def test_there_and_back_with_redirects(full):
    """From files into a database, restructured, back to files, and into a new database."""
    full.moved()
    operations = {"operations": [
        {"op": "merge", "tickets": ["3"], "into": "1"},
        {"op": "split", "ticket": "1", "original": "keep", "parts": [{"title": "New part", "body": "words"}]},
    ], "active": ["TASK-002"]}
    file = full.root.parent / "plan.json"
    file.write_text(json.dumps(operations))
    seen = full.run("restructure", file)
    assert full.run("restructure", file, "--apply", "--expect", seen["expect"])["applied"]
    numbers = [int(one["id"].partition("-")[2]) for one in full.run("list", "--include-archived")]
    before = {number: full.run("read", str(number)) for number in numbers}
    assert before[3]["replaced_by"] == ["TASK-001", "TASK-1006"]

    def same() -> bool:
        return all(
            {key: value for key, value in one.items() if key != "revision"}
            == {key: value for key, value in full.run("read", str(number)).items() if key != "revision"}
            for number, one in before.items()
        )

    done = full.move("--undo", "--write", "--apply")
    assert done["applied"], done
    assert same() and full.run("validate")["ok"]
    new = full.root.parent / "home" / "again.db"
    told = full.move("--apply", "--database", str(new))
    assert told["applied"], told
    assert same()


def test_import_and_way_back_still_take_what_they_took(full):
    """A dependency with a note, and a ticket above a size limit, are no matter of a way back."""
    full.ticket(8, Depends_On="TASK-001")
    full.commit()
    full.moved()
    # No command writes such a note any more; a board from before can hold one.
    noted = make_ticket(depends_on=("TASK-001 (a note)",))
    projects.open_backend(Registry.read(full.home.places).projects["shop"], full.home.places).create_next(noted)
    full.run("create", "--title", "long", *NEW, "--body", "x" * 13_000)
    assert full.move("--undo", "--write", "--apply")["applied"]
    assert full.run("read", "1006")["depends_on"] == ["TASK-001 (a note)"]
    assert "x" * 13_000 in full.run("read", "1007")["body"]


def test_a_ticket_that_the_database_never_had_stops_the_way_back(moved):
    """Such as one that came with another branch, after the move."""
    written(moved)
    new = moved.ticket(2000, Status="Todo", Created="2020-01-01")
    twin = moved.folder / "todo/TASK-1006-P2-another-of-this-number.md"
    twin.write_text(new.read_text().replace("TASK-2000", "TASK-1006"))
    readme = moved.folder / "_history/README.md"
    readme.write_text("About these texts.\n")
    moved.commit()
    told = moved.move("--undo", "--write", "--apply")
    assert not told["applied"] and new.is_file() and twin.is_file()
    for path in (new, twin):
        name = path.relative_to(moved.folder).as_posix()
        assert any(one.startswith(f"{name}: ") for one in told["problems"])
    assert new.relative_to(moved.folder).as_posix() in told["removed_files"]
    git(moved.root, "rm", "--quiet", str(new), str(twin))
    git(moved.root, "commit", "--quiet", "-m", "no more")
    told = moved.move("--undo", "--write")
    assert told["ok"] and told["removed"] == len(told["removed_files"]) and "_history/README.md" not in told["removed_files"]
    assert moved.move("--undo", "--write", "--apply")["applied"] and readme.read_text() == "About these texts.\n"
