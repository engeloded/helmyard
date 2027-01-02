"""``project import --undo --write``: back to files after writes to the database."""

from __future__ import annotations

import json
import re

import pytest

from sessionbay_tasks import change_log, cli, projects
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


@pytest.mark.parametrize("name", ["_history/INDEX.md", "chunks/INDEX.md"])
def test_an_index_of_somebody_elses_is_not_removed(moved, name):
    """Only the one of the board is the engine's. Among the lists of members it stops the readers."""
    written(moved)
    moved.write(name, "Mine.\n")
    moved.commit(index=False)
    told = moved.move("--undo", "--write", "--apply")
    assert name not in told["removed_files"] and (moved.folder / name).read_text() == "Mine.\n"
    assert told["applied"] is (name == "_history/INDEX.md"), told["problems"]


def refuses(moved, *paths) -> dict:
    """Both the look and --apply name exactly these files, and nothing changes."""
    moved.commit(index=False)
    before = {path: path.read_bytes() for path in paths}
    for more in ((), ("--apply",)):
        told = moved.move("--undo", "--write", *more)
        assert not told["ok"] and not told["applied"] and backend_of(moved) == "sqlite"
        for path in paths:
            name = path.relative_to(moved.folder).as_posix()
            assert sum(one.startswith(f"{name}: holds neither") for one in told["problems"]) == 1, told["problems"]
        assert sum(": holds neither" in one for one in told["problems"]) == len(paths)
    assert {path: path.read_bytes() for path in paths} == before
    return told


def test_files_that_were_changed_after_the_move_refuse_it_by_name(moved):
    """Each kind of them, whether the database has changed the ticket too or not."""
    written(moved)
    paths = [
        moved.folder / "todo/TASK-001-P0-a-ticket.md", moved.folder / "future/TASK-003-P3-a-ticket.md",
        *sorted((moved.folder / "_history").glob("*.md"))[:1],
    ]
    paths = [path for path in paths if path.is_file()]
    assert len(paths) >= 2
    for path in paths:
        path.write_text(path.read_text() + "\nA word of another branch.\n")
    members = next((moved.folder / "chunks").glob("*.json"))
    content = json.loads(members.read_text())
    members.write_text(json.dumps({**content, "members": content["members"][:-1]}))
    refuses(moved, *paths, members)
    for path in (*paths, members):
        git(moved.root, "rm", "--quiet", str(path))
    git(moved.root, "commit", "--quiet", "-m", "no more")
    assert moved.move("--undo", "--write", "--apply")["applied"]


def test_another_ticket_with_the_same_number_and_day_refuses_it(moved):
    """Both checkouts gave the number on one day."""
    made = moved.run("create", "--title", "Ours", *NEW)
    theirs = moved.ticket(int(made["id"].partition("-")[2]), slug="theirs", Created=made["created"], Title="Theirs")
    refuses(moved, theirs)


def test_a_list_of_members_that_the_database_never_had_refuses_it(moved):
    """For a ticket that it has."""
    written(moved)
    members = moved.members(1, "TASK-003")
    refuses(moved, members)


def test_a_detail_text_that_the_database_never_had_refuses_it(moved):
    written(moved)
    moved.detail(1)
    refuses(moved, moved.folder / "_history/001.md")


def test_a_list_that_the_database_emptied_goes(moved):
    """It was moved into the database, so nothing of anybody else is lost."""
    members = moved.folder / "chunks/TASK-004.json"
    assert members.is_file()
    epic = moved.run("create", "--title", "All", *[{"Task": "Epic"}.get(word, word) for word in NEW])["id"]
    plan = moved.root.parent / "plan.json"
    plan.write_text(json.dumps({"operations": [{"op": "merge", "tickets": ["4"], "into": epic}], "active": ["TASK-002"]}))
    seen = moved.run("restructure", plan)
    assert seen["ok"], seen
    moved.run("restructure", plan, "--apply", "--expect", seen["expect"])
    told = moved.move("--undo", "--write", "--apply")
    assert told["applied"] and "chunks/TASK-004.json" in told["removed_files"] and not members.exists()


def test_the_look_names_the_files_that_get_another_text(moved, capsys):
    moved.run("update", "3", "--component", "ui")
    told = moved.move("--undo", "--write")
    assert told["ok"] and told["replaced_files"] == ["INDEX.md", "future/TASK-003-P3-a-ticket.md"]
    assert cli.main(["project", "import", "shop", "--undo", "--write"]) == cli.EXIT_OK
    assert "Files that get another text" in capsys.readouterr().out


@pytest.mark.parametrize("name", ["chunks/README.md", "todo/README.md"])
def test_a_file_that_stays_and_stops_the_readers_refuses_it(moved, name):
    """The proof is made with every file that stays."""
    written(moved)
    moved.write(name, "About this folder.\n")
    moved.commit(index=False)
    told = moved.move("--undo", "--write", "--apply")
    assert not told["applied"] and any(name.rpartition("/")[2] in one for one in told["problems"]), told["problems"]


def test_writes_after_a_cut_way_back_do_not_make_its_files_strange(moved, monkeypatch):
    written(moved)

    def fail(*_args):
        raise BoardError("no space")

    with monkeypatch.context() as patch:
        patch.setattr(projects, "replace_settings", fail)
        moved.home.refusal("project", "import", "shop", "--undo", "--write", "--apply")
    moved.run("update", "3", "--component", "ui")
    assert moved.move("--undo", "--write", "--apply")["applied"]


def test_a_database_that_was_filled_before_files_were_noted_says_so(moved, monkeypatch):
    moved.run("update", "3", "--component", "ui")
    monkeypatch.setattr(change_log, "noted_files", lambda _tx: {})
    told = moved.move("--undo", "--write")
    assert not told["ok"] and "does not tell which files" in told["problems"][1]
    assert told["problems"][0].startswith("future/TASK-003-P3-a-ticket.md: ")


def test_the_noted_files_are_no_changes_of_a_ticket(moved):
    assert moved.run("log", "3")["changes"] == []
