"""``project import --undo``: back to the files, while they still hold everything."""

from __future__ import annotations

import json
import shutil
import sqlite3
from contextlib import closing

import pytest

from sessionbay_tasks import database, projects
from tests.support import git, make_checkout
from tests.support_import import board, document, full  # noqa: F401  (fixtures)
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)
from tests.support_publish import make_remote, run_git
from tests.test_import import everything


def backend_of(board) -> str:
    return json.loads(board.settings.read_text()).get("backend", "files")


def test_there_and_back_and_there_again(full):
    before = everything(full)
    first = full.moved()
    settings = full.settings.read_text()

    preview = full.move("--undo")
    assert "--apply" in preview["notes"][-1]
    assert preview["ok"] and not preview["applied"] and preview["board"] == str(full.database)
    assert full.settings.read_text() == settings

    back = full.move("--undo", "--apply")
    assert back["applied"] and back["board"] == str(full.folder) and back["tickets"] == 7
    assert any(str(full.database) in note for note in back["notes"])
    assert backend_of(full) == "files" and everything(full) == before

    inode = full.database.stat().st_ino
    again = full.moved()
    assert again["fingerprint"] == first["fingerprint"] and full.database.stat().st_ino == inode
    assert everything(full) == before
    assert full.run("create", "--title", "x", *NEW)["id"] == "TASK-1006"


def test_a_write_to_files_works_after_the_way_back(full):
    full.moved()
    full.move("--undo", "--apply")

    assert full.run("create", "--title", "x", *NEW)["id"] == "TASK-1006"
    assert list(full.folder.glob("todo/TASK-1006-*"))
    assert git(full.root, "status", "--porcelain") == ""
    said = full.home.refusal("project", "import", "shop", "--apply")
    assert "TASK-1006 is not in the database" in said and "--database FILE" in said


@pytest.mark.parametrize("writes,ticket", [
    ([("update", "1", "--priority", "P3")], "TASK-001"),
    ([("update", "1", "--priority", "P3"), ("update", "1", "--priority", "P0")], "TASK-001"),
    ([("chunk-attach-members", "4", "--members", "TASK-002,TASK-005")], "TASK-004"),
    ([("create", "--title", "x", *NEW)], "TASK-1006"),
    ([("archive", "2")], "TASK-002"),
])
def test_after_a_write_in_the_database(full, writes, ticket):
    full.ticket(2, Status="In Progress")  # with a free text as dependency no ticket can be updated
    full.commit()
    full.moved()
    for write in writes:
        full.run(*write)
    before, board_before = full.settings.read_text(), everything(full)

    for apply in ([], ["--apply"]):
        answer = full.move("--undo", *apply)
        assert not answer["ok"] and not answer["applied"]
        assert any(ticket in problem for problem in answer["problems"]), answer["problems"]
        assert answer["notes"] == ["Nothing was changed"]
    assert full.settings.read_text() == before and everything(full) == board_before


@pytest.mark.parametrize("change", ["text", "gone", "new", "folder", "beside"])
def test_after_a_change_in_the_files(full, change):
    full.moved()
    path = full.folder / "future/TASK-003-P3-a-ticket.md"
    if change == "text":
        path.write_text(path.read_text().replace("Text.", "Other."))
    elif change == "gone":
        path.unlink()
    elif change == "new":
        full.ticket(8)
    elif change == "beside":
        full.write("todo/TASK-003-P3-second.md", path.read_text())
    else:
        shutil.rmtree(full.folder)
    if change != "folder":
        full.commit()
    settings = full.settings.read_text()

    for apply in ([], ["--apply"]):
        code, answer = full.home.run("project", "import", "shop", "--undo", *apply)
        assert code == 1 and (not answer["ok"] or answer["data"]["problems"])
    assert full.settings.read_text() == settings
    assert full.run("board")["total"] == 7


def test_a_ticket_that_only_another_commit_has(full):
    """A sparse checkout hides it, and its number would be given again."""
    git(full.root, "checkout", "--quiet", "-b", "later")
    full.ticket(1006)
    full.commit()
    git(full.root, "checkout", "--quiet", "main")
    full.moved()
    git(full.root, "sparse-checkout", "set", "--no-cone", "/*", "!/tasks/todo/TASK-1006*")
    git(full.root, "checkout", "--quiet", "later")
    assert git(full.root, "status", "--porcelain") == ""

    for apply in ([], ["--apply"]):
        answer = full.move("--undo", *apply)
        assert not answer["applied"] and "TASK-1006" in " ".join(answer["problems"])
    assert backend_of(full) == "sqlite"


@pytest.mark.parametrize("folder", ["backlog", "todo/old", "_history"])
def test_a_ticket_of_another_commit_where_no_command_looks(full, folder):
    full.moved()
    full.write(f"{folder}/TASK-1006-P2-later.md", document(1006))
    full.commit()

    for apply in ([], ["--apply"]):
        answer = full.move("--undo", *apply)
        assert not answer["applied"] and f"{folder}/TASK-1006-P2-later.md" in " ".join(answer["problems"])


def test_all_problems_of_the_files_are_told(full):
    full.moved()
    full.write("todo/TASK-0009-P2-x.md", "x")
    full.write("todo/TASK-001-P2-second.md", "x")
    full.commit()

    said = " ".join(full.move("--undo")["problems"])
    assert "ids.width" in said and "TASK-001: is the id of 2 files" in said


def test_a_stray_file_since_the_import_does_not_hide_a_ticket(full):
    full.moved()
    full.write("todo/TASK-003-notes.txt", "x")
    full.commit()

    assert full.move("--undo", "--apply")["applied"]
    assert full.run("read", "3")["title"] == "Ticket 3"


def test_what_blocks_a_write_to_files_stops_it(full):
    full.moved()
    full.ticket(3, Status="Future", Priority="P3", Type="Feature", Effort="L", Classification="tech_debt")
    (full.root / "tasks/x.md").write_text("x")

    answer = full.move("--undo", "--apply")
    assert not answer["applied"] and "clean git working tree" in " ".join(answer["blocked_by"])
    assert backend_of(full) == "sqlite"


def test_after_an_alias_of_a_component_was_added(full):
    full.moved()
    raw = json.loads(full.settings.read_text())
    full.settings.write_text(json.dumps(raw | {"components": {"aliases": {"till": "Desk", "ui": "UI"}}}))

    assert full.move("--undo", "--apply")["applied"]


def test_a_project_that_never_had_files(home, shop):
    home.data_of("project", "add", "shop", "--root", shop, "--database")

    for apply in ([], ["--apply"]):
        assert home.run("project", "import", "shop", "--undo", *apply)[0] == 1
    assert home.data_of("board", at=shop)["total"] == 0


# ---------------------------------------------------------------------- the database that was left


def test_the_one_that_was_left_is_refused_to_all_others(full, tmp_path):
    full.moved()
    moved = full.settings.read_text()
    full.move("--undo", "--apply")
    files = full.settings.read_text()

    full.settings.write_text(moved)
    assert "was moved back to files" in full.home.refusal("board", at=full.root)
    assert "was moved back to files" in full.home.refusal("project", "import", "shop", "--undo", "--apply")
    full.settings.write_text(files)

    other = make_checkout(tmp_path / "other", branch="main")
    full.home.settings("other", other, backend="sqlite", sqlite={"path": str(full.database)})
    assert "shop, moved back to files" in full.home.refusal("board", at=other)


def test_only_the_owners_word_takes_it_for_a_board_again(full):
    full.moved()
    moved = full.settings.read_text()
    full.move("--undo", "--apply")
    full.settings.write_text(moved)

    assert full.home.data_of("project", "init", "shop", "--adopt")["tickets"] == 7
    assert full.run("board")["total"] == 7


def test_the_mark_of_another_root_is_not_taken(full):
    full.moved()
    full.move("--undo", "--apply")
    with closing(sqlite3.connect(full.database, isolation_level=None)) as connection:
        connection.execute("UPDATE board SET root = '/elsewhere'")

    assert "/elsewhere" in full.home.refusal("project", "import", "shop", "--apply")


# ---------------------------------------------------------------------- cuts


@pytest.mark.parametrize("at", ["before the settings", "before the mark"])
def test_a_cut_on_the_way_back(full, monkeypatch, at):
    before = everything(full)
    full.moved()
    replace = projects.replace_settings

    def cut(*args):
        if at == "before the mark":
            replace(*args)
        raise OSError("cut")

    with monkeypatch.context() as patch:
        patch.setattr(projects, "replace_settings", cut)
        assert "cut" in full.home.refusal("project", "import", "shop", "--undo", "--apply")

    assert backend_of(full) == ("sqlite" if at == "before the settings" else "files")
    assert everything(full) == before
    if at == "before the settings":
        assert full.move("--undo", "--apply")["applied"]
    full.moved()
    assert everything(full) == before


def test_a_cut_while_a_marked_one_is_taken_again(full, monkeypatch):
    before = everything(full)
    full.moved()
    full.move("--undo", "--apply")

    def cut(*_args):
        raise OSError("cut")

    with monkeypatch.context() as patch:
        patch.setattr(projects, "replace_settings", cut)
        full.home.refusal("project", "import", "shop", "--apply")

    assert backend_of(full) == "files" and everything(full) == before
    full.moved()
    assert everything(full) == before


# ---------------------------------------------------------------------- publishing


@pytest.mark.parametrize("cut", [False, True])
def test_the_word_to_publish_ends_with_the_way_back(full, monkeypatch, cut):
    """The same files give the same database again, but where it is sent needs a new word."""
    monkeypatch.setattr(projects.publish_process, "supervised", lambda work, **_more: work())
    monkeypatch.setattr(projects.publish_process, "start", lambda _name: None)
    full.moved()
    remote = full.home.folder / "remote.git"
    make_remote(remote)
    words = ("project", "publish", "shop", "--remote", remote, "--onto")
    full.home.data_of(*words, "none", "--private", "--apply")
    tip = run_git(remote, "rev-parse", "main").stdout.strip()
    if cut:  # the settings say so already, and the database has no mark
        with monkeypatch.context() as patch:
            patch.setattr(database, "mark_moved_back", lambda *_args: None)
            patch.setattr(database, "_forget_acceptance", lambda *_args: None, raising=False)
            assert full.move("--undo", "--apply")["applied"]
    else:
        assert full.move("--undo", "--apply")["applied"]
    full.moved()

    full.run("create", "--title", "secret", *NEW)
    code, answer = full.home.run("--project", "shop", "publish")
    assert code == 1 and answer["data"]["state"] == "stopped" and "not accepted" in answer["data"]["reason"]
    assert run_git(remote, "rev-parse", "main").stdout.strip() == tip

    assert "--private" in full.home.refusal(*words, tip, "--apply")
    assert full.home.data_of(*words, tip, "--private", "--apply")["publication"]["state"] == "current"
