"""``project import``: rehearse it, make it, and what a cut or another command does to it."""

from __future__ import annotations

import inspect
import json
import os
import shutil
import sqlite3
import sys
from contextlib import closing
from pathlib import Path

import pytest

from sessionbay_tasks import database, git as engine_git, importing, projects
from sessionbay_tasks.errors import ProjectChoiceError
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.model import TicketStatus
from sessionbay_tasks.projects import Registry
from sessionbay_tasks.sqlite_backend import SqliteBackend
from tests.support import AXES, git, make_checkout, make_ticket
from tests.support_import import Shop, board, full  # noqa: F401  (fixtures)
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)


def opened(board):
    """The board as a command has it that has read the settings now."""
    places = board.home.places
    return projects.open_backend(Registry.read(places).projects["shop"], places)


def everything(board) -> dict:
    snapshot = board.run("board-snapshot")
    for ticket in snapshot["tickets"]:
        ticket.pop("revision", None)
    details = {t["id"]: board.home.run("history", t["id"], at=board.root) for t in snapshot["tickets"]}
    return {"snapshot": snapshot, "details": details, "next": board.run("next-number")}


# ---------------------------------------------------------------------- the whole board


def test_the_whole_board_and_the_next_ticket(full):
    before, files = everything(full), {p: p.read_bytes() for p in full.folder.rglob("*") if p.is_file()}

    answer = full.moved()

    assert everything(full) == before
    assert (answer["tickets"], answer["member_lists"], answer["detail_texts"], answer["next_number"]) == (7, 1, 2, 1006)
    assert answer["by_status"] == {"Todo": 3, "In Progress": 1, "Future": 1, "Done": 1, "Rejected": 1}
    assert answer["details_not_named"] == ["TASK-003"]
    assert answer["left_out"] == ["notes.txt"]
    assert answer["commit"] == git(full.root, "rev-parse", "HEAD").strip()
    assert answer["board"] == str(full.database) and answer["problems"] == answer["blocked_by"] == []
    assert full.run("create", "--title", "Next", *NEW)["id"] == "TASK-1006"
    assert {p: p.read_bytes() for p in full.folder.rglob("*") if p.is_file()} == files
    assert git(full.root, "status", "--porcelain") == ""


def test_an_empty_board(board):
    answer = board.moved()

    assert (answer["tickets"], answer["next_number"]) == (0, 1)
    assert board.run("create", "--title", "First", *NEW)["id"] == "TASK-001"


def test_the_answer_as_text(full, capsys):
    from sessionbay_tasks import cli

    os.chdir(full.root)
    capsys.readouterr()
    assert cli.main(["project", "import", "shop"]) == 0
    said = capsys.readouterr().out
    for part in ("can be made", "7 (1 Done, 1 Future", "nothing was changed", "TASK-003", "notes.txt", "start the MCP servers"):
        assert part in said
    full.ticket(3, Status="Future", Priority="P3", Type="Chore")
    assert cli.main(["project", "import", "shop", "--apply"]) == 1
    said = capsys.readouterr().out
    assert "cannot be made" in said and "'Chore'" in said and "clean git working tree" in said


# ---------------------------------------------------------------------- the rehearsal


def test_a_rehearsal_changes_nothing_and_can_be_repeated(full):
    before = full.state()

    one, other = full.move(), full.move()

    assert full.state() == before
    assert one == other and one["ok"] and not one["applied"] and one["board"] == str(full.folder)
    assert full.moved()["fingerprint"] == one["fingerprint"]


def test_another_ticket_gives_another_fingerprint(full):
    first = full.move()["fingerprint"]
    full.ticket(1, Priority="P0", Title="Else")
    full.commit()

    assert full.move()["fingerprint"] != first


def test_what_blocks_a_write_is_told_and_only_stops_the_move(full):
    full.home.settings("shop", full.root, files={"branch": "main"})
    git(full.root, "checkout", "--quiet", "-b", "work")
    full.ticket(1, Priority="P0", Title="Changed")

    answer = full.move()

    assert not answer["ok"] and answer["fingerprint"] and answer["commit"] is None
    assert answer["problems"] == []
    blocked = " ".join(answer["blocked_by"])
    assert "work" in blocked and "clean git working tree" in blocked
    before = full.state()
    assert not full.move("--apply")["applied"] and full.state() == before


# ---------------------------------------------------------------------- the settings


def test_only_two_keys_of_the_settings_change(full):
    raw = {"root": str(full.root), "backend": "files", "files": {"clean": "repository"}, "ids": {"width": 3}, "version": 1}
    full.settings.write_text(json.dumps(raw))
    full.settings.chmod(0o640)

    full.moved()

    after = json.loads(full.settings.read_text())
    assert list(after) == [*raw, "sqlite"]
    assert after == {**raw, "backend": "sqlite", "sqlite": {"path": str(full.database)}}
    assert full.settings.stat().st_mode & 0o777 == 0o640
    assert [p.name for p in full.settings.parent.iterdir()] == ["shop.json"]


def test_a_place_in_the_settings_and_one_that_is_given(full, tmp_path):
    named, given = tmp_path / "named.db", tmp_path / "given.db"
    raw = json.loads(full.settings.read_text()) | {"sqlite": {"path": str(named)}}
    full.settings.write_text(json.dumps(raw))

    assert full.move()["database"] == str(named)
    os.chdir(tmp_path)
    assert full.move("--apply", "--database", "given.db", at=tmp_path)["database"] == str(given)
    assert not named.exists() and full.run("board")["total"] == 7


def test_settings_behind_a_link(full, tmp_path):
    real = tmp_path / "dotfiles" / "shop.json"
    real.parent.mkdir()
    full.settings.rename(real)
    full.settings.symlink_to(real)

    full.moved()
    assert full.settings.is_symlink() and json.loads(real.read_text())["backend"] == "sqlite"
    assert full.move("--undo", "--apply")["applied"]
    assert full.settings.is_symlink() and json.loads(real.read_text())["backend"] == "files"
    assert full.run("create", "--title", "x", *NEW)["id"] == "TASK-1006"


@pytest.mark.parametrize("place", ["tasks/config.json", "config/shop.json"])
def test_settings_in_the_projects_own_repository(full, place):
    """The switch itself would leave an uncommitted change there, and so block a write to files."""
    real = full.root / place
    real.parent.mkdir(exist_ok=True)
    full.settings.rename(real)
    full.settings.symlink_to(real)
    git(full.root, "add", "-A")
    git(full.root, "commit", "--quiet", "-m", "settings")
    before = full.state()

    for apply in ([], ["--apply"]):
        assert "Move it out of there" in full.home.refusal("project", "import", "shop", *apply)
    assert full.state() == before


def test_places_that_are_refused_before_anything_is_made(full, tmp_path):
    other = make_checkout(tmp_path / "other", branch="main")
    taken = tmp_path / "taken.db"
    full.home.settings("other", other, backend="sqlite", sqlite={"path": str(taken)})
    before = full.state()

    for path, reason in (
        (full.root / "x.db", "own folder"), (full.home.config / "x.db", "SessionBay's own folder"),
        (taken, "have the same database"), (tmp_path / "x.sqlite", 'must end in ".db"'),
        ("/", "name the file"),
    ):
        for apply in ([], ["--apply"]):
            assert reason in full.home.refusal("project", "import", "shop", "--database", path, *apply)
    assert full.state() == before


@pytest.mark.parametrize("clean,ignored,works", [("repository", "", False), ("folder", "", True), ("repository", "/data/\n", True)])
def test_sessionbays_boards_inside_the_projects_repository(home, tmp_path, monkeypatch, clean, ignored, works):
    """Allowed for a database, but an uncommitted file there can block a write to files."""
    from tests.support_projects import Home

    repo = make_checkout(tmp_path / "all", branch="main")
    (repo / "service").mkdir()
    (repo / ".gitignore").write_text(ignored + "/config/\n")
    git(repo, "add", "-A")
    git(repo, "commit", "--quiet", "-m", "ignore")
    inside = Home.__new__(Home)
    inside.__dict__.update(home.__dict__)
    inside.data = repo / "data"
    inside.places = projects.Places(home.places.settings, (home.config, inside.data), inside.data / "tasks" / "boards")
    monkeypatch.setenv(projects.OWN_FOLDERS_ENV, os.pathsep.join(map(str, inside.places.own)))
    monkeypatch.setenv(projects.BOARDS_ENV, str(inside.places.boards))
    board = Shop(inside, repo / "service", files={"clean": clean})
    board.ticket(1)
    board.commit()

    if works:
        board.moved()
        assert board.move("--undo", "--apply")["applied"]
        assert board.run("create", "--title", "x", *NEW)["id"] == "TASK-002"
    else:
        assert "would be an uncommitted file" in inside.refusal("project", "import", "shop", "--apply")
        assert not inside.data.exists() or not list(inside.data.rglob("*.db"))


# ---------------------------------------------------------------------- which project


def test_projects_that_cannot_be_moved(home, full, tmp_path):
    assert "there is no project" in home.refusal("project", "import", "nobody")
    bare = make_checkout(tmp_path / "bare", branch="main")
    home.settings("bare", bare)
    assert "there is no board" in home.refusal("project", "import", "bare")
    home.settings("gone", tmp_path / "gone")
    assert "is no folder" in home.refusal("project", "import", "gone")
    assert "--database is for" in home.refusal("project", "import", "shop", "--undo", "--database", "x.db")
    assert "are in files already" in home.refusal("project", "import", "shop", "--undo")
    full.moved()
    assert "in a database already" in home.refusal("project", "import", "shop", "--apply")


def test_from_a_linked_worktree(full, tmp_path):
    linked = tmp_path / "linked"
    git(full.root, "worktree", "add", "--quiet", "-b", "work", str(linked))
    shutil.rmtree(linked / "tasks/todo")

    assert full.move("--apply", at=linked)["tickets"] == 7
    assert full.home.data_of("board", at=linked)["total"] == 7


# ---------------------------------------------------------------------- cuts


def _cut(*_args, **_more):
    raise OSError("cut")


@pytest.mark.parametrize("at", ["fill", "proof", "name", "settings before", "settings rename"])
def test_a_cut_leaves_the_files_and_another_run_completes(full, monkeypatch, at):
    before = everything(full)
    real_link, real_replace = os.link, os.replace
    with monkeypatch.context() as patch:
        if at == "fill":
            patch.setattr(SqliteBackend, "fill", _cut)
        elif at == "proof":
            patch.setattr(importing, "prove", _cut)
        elif at == "name":
            patch.setattr(database.os, "link", lambda a, b: _cut() if str(b).endswith(".db") else real_link(a, b))
        elif at == "settings before":
            patch.setattr(projects, "replace_settings", _cut)
        else:
            patch.setattr(projects.os, "replace", lambda a, b: _cut() if str(b).endswith("shop.json") else real_replace(a, b))
        assert "cut" in full.home.refusal("project", "import", "shop", "--apply")

    assert full.database.exists() is at.startswith("settings")
    assert json.loads(full.settings.read_text()).get("backend", "files") == "files"
    assert [p.name for p in full.settings.parent.iterdir()] == ["shop.json"]
    assert everything(full) == before
    full.moved()
    assert everything(full) == before


# ---------------------------------------------------------------------- a database at the place


@pytest.fixture()
def left(full, monkeypatch):
    """The state after a cut between the database's name and the settings."""
    with monkeypatch.context() as patch:
        patch.setattr(projects, "replace_settings", _cut)
        full.home.refusal("project", "import", "shop", "--apply")
    assert full.database.exists()
    return full


def test_an_equal_one_is_used(left):
    before = left.database.stat().st_ino
    rehearsed = left.move()

    assert any("There is a file" in note for note in rehearsed["notes"])
    assert left.moved()["fingerprint"] == rehearsed["fingerprint"]
    assert left.database.stat().st_ino == before


def _sql(path: Path, *statements: str) -> None:
    with closing(sqlite3.connect(path, isolation_level=None)) as connection:
        for statement in statements:
            connection.execute(statement)


@pytest.mark.parametrize("change,reason", [
    (lambda b: _sql(b.database, "UPDATE tickets SET revision = 2 WHERE id = 'TASK-001'"), "TASK-001 was written"),
    (lambda b: _sql(b.database, "UPDATE tickets SET title = 'x' WHERE id = 'TASK-001'"), "TASK-001: Title is"),
    (lambda b: _sql(b.database, "UPDATE board SET project = 'other'"), "belongs to project other"),
    (lambda b: _sql(b.database, "UPDATE board SET root = '/x'"), "belongs to project shop in /x"),
    (lambda b: b.database.write_bytes(b"something else" * 100), "something else than a board"),
    (lambda b: (b.ticket(8), b.commit()), "TASK-008 is not in the database"),
    (lambda b: b.settings.write_text(json.dumps(
        json.loads(b.settings.read_text()) | {"components": {"aliases": {"till": "Desk"}}})),
     "other values than a new one"),
])
def test_another_one_is_refused_and_left(left, change, reason):
    change(left)
    before = left.state()

    said = left.home.refusal("project", "import", "shop", "--apply")

    assert reason in said and str(left.database) in said and "--database FILE" in said
    assert left.state() == before
    left.moved("--database", str(left.database.with_name("second.db")))


def test_side_files_of_a_lost_one(full):
    full.home.places.boards.mkdir(parents=True)
    side = Path(f"{full.database}-wal")
    side.write_text("last tickets")

    for apply in ([], ["--apply"]):
        assert str(side) in full.home.refusal("project", "import", "shop", *apply)


def test_a_rehearsal_does_not_open_one(full, monkeypatch):
    """Opening one can change it: an empty one of version 1 would be upgraded."""
    from sessionbay_tasks import schema

    with monkeypatch.context() as patch:
        patch.setattr(schema, "STEPS", ())
        project = Registry.read(full.home.places).projects["shop"]
        database.make(full.database, project)
    before = full.state()

    assert full.move()["ok"]
    assert full.state() == before
    assert "is not this board" in full.home.refusal("project", "import", "shop", "--apply")


# ---------------------------------------------------------------------- a write at the wrong moment


def _writes(ticket, other, mapping, contract) -> dict:
    """A call of every method that writes."""
    return {
        "create": lambda b: b.create(make_ticket(7, component="Till")),
        "create_next": lambda b: b.create_next(make_ticket(component="Till")),
        "create_chunk": lambda b: b.create_chunk([ticket], "All", component="Till", labels=("release:v1",)),
        "attach_chunk_members": lambda b: b.attach_chunk_members(other, [ticket]),
        "update": lambda b: b.update(ticket, body="x"),
        "archive": lambda b: b.archive(ticket),
        "reject": lambda b: b.reject(ticket),
        "reopen": lambda b: b.reopen("DEMO-003"),
        "migrate_release_labels": lambda b: b.migrate_release_labels(mapping, dry_run=False, contract_path=contract),
        "migrate_corpus": lambda b: b.migrate_corpus(dry_run=False),
        "reconcile_index": lambda b: b.reconcile_index(dry_run=False),
    }


@pytest.fixture()
def three(store, tmp_path, monkeypatch):
    from sessionbay_tasks.labels import LabelRules

    board = store.make(tmp_path / "board", labels=LabelRules(AXES, None))
    board.create_next(make_ticket())
    board.create_chunk(["1"], "All", component="Till", labels=("release:v1",))
    board.create_next(make_ticket(status=TicketStatus.IN_PROGRESS))
    board.archive("3")
    board.update("1", status=TicketStatus.IN_PROGRESS)
    return board


def _writing(board) -> set[str]:
    return {
        name for name, method in inspect.getmembers(type(board), inspect.isfunction)
        if not name.startswith("_") and "commit" in inspect.signature(method).parameters
    }


def test_every_write_asks_whether_the_settings_still_hold(three, tmp_path):
    mapping = tmp_path / "mapping.json"
    mapping.write_text(json.dumps({"version": 1, "tickets": {"DEMO-001": ["release:v2"]}}))
    calls = _writes("DEMO-001", "DEMO-002", mapping, None)
    names = _writing(three)
    assert names == set(calls) - ({"migrate_corpus", "reconcile_index"} if isinstance(three, SqliteBackend) else set())
    before = three.board_snapshot()

    def changed():
        raise ProjectChoiceError("the settings have changed")

    three.check_settings = changed
    for name in sorted(names):
        with pytest.raises(ProjectChoiceError, match="have changed"):
            calls[name](three)
    assert three.board_snapshot() == before
    three.check_settings = lambda: None
    calls["update"](three)


@pytest.mark.parametrize("way", ["there", "back"])
def test_a_command_that_waited_during_the_move(full, way):
    if way == "back":
        full.moved()
    waiting = opened(full)
    assert isinstance(waiting, FilesBackend if way == "there" else SqliteBackend)
    full.move("--apply", *(["--undo"] if way == "back" else []))
    before = everything(full)
    old = {p: p.read_bytes() for p in full.folder.rglob("*") if p.is_file()}

    with pytest.raises(Exception, match="have changed since|was moved back to files"):
        waiting.update("1", body="written too late")
    with pytest.raises(Exception, match="have changed since|was moved back to files"):
        waiting.create_next(make_ticket())

    assert everything(full) == before
    assert {p: p.read_bytes() for p in full.folder.rglob("*") if p.is_file()} == old


def test_an_mcp_server_that_waited_during_the_move(full):
    pytest.importorskip("mcp")
    from sessionbay_tasks.mcp_server import TaskTools

    places, project = full.home.places, Registry.read(full.home.places).projects["shop"]
    moved = []

    def open_backend():
        backend = projects.open_backend(project, places)
        if not moved:
            moved.append(full.moved())
        return backend

    tools = TaskTools(project, open_backend)
    said = json.loads(tools.call("task_update", {"ticket_id": "1", "body": "written too late"})[0].text)

    assert said["ok"] is False and "have changed" in said["error"]
    assert "too late" not in full.run("read", "1")["body"]


def test_settings_that_change_while_it_begins(full, monkeypatch):
    registering = projects.registering

    def change_before(places):
        raw = json.loads(full.settings.read_text()) | {"files": {"commit_prefix": "else"}}
        full.settings.write_text(json.dumps(raw))
        return registering(places)

    monkeypatch.setattr(projects, "registering", change_before)

    assert "have changed" in full.home.refusal("project", "import", "shop", "--apply")
    assert not full.database.exists()


# ---------------------------------------------------------------------- test labels


@pytest.fixture()
def labelled(full, tmp_path):
    """The names of the tests come from a command that reads the board itself."""
    script = tmp_path / "names.py"
    start = Path(projects.__file__).resolve().parents[1] / "taskctl.py"
    script.write_text(
        "import json, subprocess, sys, pathlib\n"
        f"run = [sys.executable, '-I', '-B', {str(start)!r}, '--json', '--project', 'shop']\n"
        f"held = pathlib.Path({str(tmp_path / 'fails')!r})\n"
        "sys.exit('no names today') if held.exists() else None\n"
        "for more in (['board-snapshot'], ['history', 'TASK-003']):\n"
        "    subprocess.run([*run, *more], check=True, capture_output=True, timeout=20)\n"
        "print(json.dumps({'domains': ['till']}))\n"
    )
    raw = json.loads(full.settings.read_text())
    full.settings.write_text(json.dumps(raw | {
        "test_labels": {"axis": "test", "command": [sys.executable, "-I", str(script)]}
    }))
    full.ticket(1, Priority="P0", Labels="test:till")
    full.commit()
    full.fails = tmp_path / "fails"
    return full


def test_a_command_for_test_names_that_reads_the_board(labelled):
    assert labelled.move()["ok"]
    labelled.moved()


def test_a_command_for_test_names_that_fails(labelled):
    labelled.fails.write_text("")

    before = labelled.state()

    for apply in ([], ["--apply"]):
        assert "no names today" in labelled.home.refusal("project", "import", "shop", *apply)
    assert labelled.state() == before


def test_a_test_label_that_appears_meanwhile(labelled, monkeypatch):
    """Its names would have to be asked for under the lock, where the command would wait forever."""
    labelled.ticket(1, Priority="P0")
    labelled.commit()
    registering = projects.registering

    def label_before(places):
        labelled.ticket(1, Priority="P0", Labels="test:till")
        labelled.commit()
        return registering(places)

    monkeypatch.setattr(projects, "registering", label_before)

    assert "have changed meanwhile" in labelled.home.refusal("project", "import", "shop", "--apply")


def test_a_row_of_the_index_that_nobody_can_place_does_not_stop_it(full):
    """No write to the files can tell whose it is, but the index is not taken along."""
    index = full.folder / "INDEX.md"
    full.run("migrate", "--apply")
    row = next(line for line in index.read_text().splitlines() if line.startswith("| [TASK-001]"))
    index.write_text(index.read_text().replace(row, f"{row}\n{row.replace('.md)', '-old.md)')}"))
    full.commit(index=False)
    code, answer = full.home.run("--project", "shop", "validate")
    assert code != 0 and "2 rows" in json.dumps(answer)
    assert full.move()["ok"]
    full.moved()
    assert full.move("--undo", "--apply")["applied"]


def test_a_note_that_says_none(full):
    made = full.run("create", "--title", "Later", *NEW, "--depends-on", "TASK-001 (a, None, b)")
    full.commit()
    assert full.move()["problems"] == [] and made
