"""One database for a project: where it may be, whose it is, its versions and revisions."""

from __future__ import annotations

import dataclasses
import io
import json
import multiprocessing
import os
import shutil
import sqlite3
import stat
from contextlib import closing, redirect_stderr, redirect_stdout
from pathlib import Path

import pytest

from sessionbay_tasks import cli, database, projects, publication_state, schema, sqlite_backend as sqlite_store
from sessionbay_tasks.errors import BoardError, RevisionConflictError, RevisionUnsupportedError
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.projects import Registry
from sessionbay_tasks.sqlite_backend import SqliteBackend
from tests.support import files_backend, make_checkout, make_ticket, sqlite_backend, write_ticket_file
from tests.support_projects import NEW, commits, git, home, shop  # noqa: F401  (fixtures)

SPAWN = multiprocessing.get_context("spawn")


def add(home, root: Path, *more: str, name: str = "shop") -> dict:
    return home.data_of("project", "add", name, "--root", root, "--database", *more)


def create(home, at: Path, title: str = "One") -> dict:
    return home.data_of("create", "--title", title, *NEW, at=at)


def mode(path: Path) -> int:
    return stat.S_IMODE(path.stat().st_mode)


def sql(path: Path, *statements: str) -> list:
    with closing(sqlite3.connect(path, isolation_level=None)) as connection:
        return [connection.execute(statement).fetchall() for statement in statements][-1]


# ---------------------------------------------------------------------- making one


def test_add_makes_it_in_the_data_folder_and_writes_down_where(home, shop):
    made = add(home, shop)

    path = home.places.boards / "shop.db"
    assert made["board"] == str(path) and "tickets" not in made
    settings = json.loads(home.places.file("shop").read_text())
    assert settings["sqlite"] == {"path": str(path)}
    assert create(home, shop)["id"] == "TASK-001"
    assert len(commits(shop)) == 1
    assert [file.name for file in home.places.boards.glob("*.db*")] == ["shop.db"]


def test_the_settings_alone_say_where_it_is(home, shop, tmp_path, monkeypatch):
    add(home, shop)
    create(home, shop)
    monkeypatch.setenv(projects.BOARDS_ENV, str(tmp_path / "elsewhere"))
    monkeypatch.setenv(projects.OWN_FOLDERS_ENV, str(tmp_path / "elsewhere"))

    assert len(home.data_of("list", at=shop)) == 1
    assert not (tmp_path / "elsewhere").exists()


def test_a_place_of_the_users_choice(home, shop, tmp_path):
    (tmp_path / "open").mkdir(mode=0o755)
    made = home.data_of(
        "project", "add", "shop", "--root", shop, "--database", "open/new/deep/a.db", at=tmp_path
    )

    path = tmp_path / "open" / "new" / "deep" / "a.db"
    assert made["board"] == str(path)
    assert (mode(path), mode(path.parent), mode(path.parent.parent)) == (0o600, 0o700, 0o700)
    assert mode(tmp_path / "open") == 0o755


def test_side_files_are_private_too(home, shop):
    old = os.umask(0o022)
    try:
        add(home, shop)
        path = home.places.boards / "shop.db"
        backend = SqliteBackend(path, Registry.read(home.places).projects["shop"])
        with backend._database.write() as tx:
            tx.execute("UPDATE board SET width = width")
            sides = [Path(f"{path}{suffix}") for suffix in ("-wal", "-shm")]
            assert [mode(side) for side in (path, *sides)] == [0o600] * 3
    finally:
        os.umask(old)


def test_init_completes_what_add_began_and_can_run_again(home, shop, monkeypatch):
    def cut(*_args):
        raise OSError("no space left")

    with monkeypatch.context() as patch:
        patch.setattr(database.os, "link", _link_but_not_databases(cut))
        assert "project init shop" in home.refusal("project", "add", "shop", "--root", shop, "--database")
    assert list(home.places.boards.iterdir()) == []
    assert "project init shop" in home.refusal("list", at=shop)
    # As a cut in the middle leaves it.
    half = home.places.boards / ".shop.db.new-abcd1234.tmp"
    half.write_text("half")

    assert home.data_of("project", "init", "shop")["made"] is True
    assert half.read_text() == "half"  # by its name alone it could be the user's
    create(home, shop)
    again = home.data_of("project", "init", "shop")
    assert (again["made"], again["tickets"]) == (False, 1)


def _link_but_not_databases(instead):
    link = os.link
    return lambda source, target: instead() if str(target).endswith(".db") else link(source, target)


def test_a_purge_of_the_settings_leaves_a_board_that_the_same_project_gets_back(home, shop, tmp_path):
    add(home, shop)
    create(home, shop)
    home.places.file("shop").unlink()

    # Another one of the same name must not get the tickets by accident.
    other = make_checkout(tmp_path / "other", branch="main")
    assert "--adopt" in home.refusal("project", "add", "shop", "--root", other, "--database")
    assert not home.places.file("shop").exists()

    assert add(home, shop)["tickets"] == 1
    assert len(home.data_of("list", at=shop)) == 1


def test_a_project_that_moved_or_has_another_name_adopts_its_board(home, shop, tmp_path):
    add(home, shop)
    create(home, shop)
    moved = tmp_path / "moved"
    shop.rename(moved)
    settings = json.loads(home.places.file("shop").read_text()) | {"root": str(moved)}
    home.places.file("shop").unlink()
    home.places.file("store").write_text(json.dumps(settings))

    assert "--adopt" in home.refusal("list", at=moved)
    assert "--adopt" in home.refusal("project", "init", "store")
    assert home.data_of("project", "init", "store", "--adopt")["tickets"] == 1
    assert len(home.data_of("list", at=moved)) == 1


def test_adopt_needs_a_database_that_fits(home, shop, tmp_path):
    assert "no board to adopt" in home.refusal(
        "project", "add", "shop", "--root", shop, "--database", "--adopt"
    )
    assert "only a database" in home.refusal("project", "add", "shop", "--root", shop, "--adopt")
    add(home, shop)
    home.places.file("shop").unlink()
    assert "prefix" in home.refusal(
        "project", "add", "shop", "--root", shop, "--database", "--prefix", "SHOP", "--adopt"
    )
    assert not home.places.file("shop").exists()


@pytest.mark.parametrize("suffix", ["-wal", "-shm", "-journal"])
def test_side_files_of_a_lost_database_are_not_given_to_a_new_one(home, shop, suffix):
    home.places.boards.mkdir(parents=True)
    left = home.places.boards / f"shop.db{suffix}"
    left.write_text("last tickets")

    assert str(left) in home.refusal("project", "add", "shop", "--root", shop, "--database")
    assert left.read_text() == "last tickets"
    assert not home.places.file("shop").exists()


def test_tickets_in_files_are_not_hidden_behind_an_empty_database(home, shop):
    write_ticket_file(shop / "tasks", _task_ticket())

    assert "holds tickets" in home.refusal("project", "add", "shop", "--root", shop, "--database")
    assert not home.places.boards.exists()


@pytest.mark.parametrize("closed", ["tasks", "tasks/todo"])
def test_tickets_that_cannot_be_seen_are_not_taken_for_none(home, shop, closed):
    write_ticket_file(shop / "tasks", _task_ticket())
    home.settings("later", shop, backend="sqlite", sqlite={"path": str(home.places.boards / "later.db")})
    (shop / closed).chmod(0o100)
    try:
        assert "holds tickets" in home.refusal("project", "init", "later")
        home.places.file("later").unlink()
        assert "holds tickets" in home.refusal("project", "add", "shop", "--root", shop, "--database")
    finally:
        (shop / closed).chmod(0o700)
    assert not home.places.boards.exists() and not home.places.file("shop").exists()


def test_making_one_leaves_other_boards_beside_it(home, shop, tmp_path):
    other = make_checkout(tmp_path / "other", branch="main")
    add(home, other, str(tmp_path / ".shop.db.new-backup12.db"), name="other")
    create(home, other)
    kept = tmp_path / ".shop.db.new-20261226.tmp"
    kept.write_text("mine")

    add(home, shop, str(tmp_path / "shop.db"))

    assert len(home.data_of("list", at=other)) == 1 and kept.read_text() == "mine"


def test_the_path_means_what_the_system_takes_it_for(home, shop, tmp_path):
    (tmp_path / "store" / "deep").mkdir(parents=True)
    (tmp_path / "link").symlink_to(tmp_path / "store" / "deep")
    add(home, shop, str(tmp_path / "store" / "shop.db"))
    create(home, shop)
    home.places.file("shop").unlink()

    again = home.data_of(
        "project", "add", "shop", "--root", shop, "--database", "link/../shop.db", at=tmp_path
    )

    assert (again["board"], again["tickets"]) == (str(tmp_path / "store" / "shop.db"), 1)
    assert not (tmp_path / "shop.db").exists()


def test_a_board_gets_its_name_only_when_the_file_alone_holds_it(tmp_path, monkeypatch):
    path, project = tmp_path / "a.db", sqlite_backend().project
    fill, readers = database._fill, []

    def with_a_reader(connection, project):
        fill(connection, project)
        name = connection.execute("PRAGMA database_list").fetchone()["file"]
        readers.append(sqlite3.connect(name, isolation_level=None))
        readers[0].execute("BEGIN")
        readers[0].execute("SELECT * FROM board").fetchall()

    with monkeypatch.context() as patch:
        patch.setattr(database, "_fill", with_a_reader)
        patch.setattr(database, "BUSY_SECONDS", 0.05)
        with pytest.raises(BoardError):
            database.make(path, project)
    readers[0].close()
    assert list(tmp_path.iterdir()) == []

    assert database.make(path, project) is True
    assert SqliteBackend(path, project).list() == []


def test_a_second_name_of_a_board_is_refused(home, shop, tmp_path):
    add(home, shop, str(tmp_path / "a.db"))
    create(home, shop)
    os.link(tmp_path / "a.db", tmp_path / "b.db")
    other = make_checkout(tmp_path / "other", branch="main")

    for adopt in ([], ["--adopt"]):
        refusal = home.refusal(
            "project", "add", "other", "--root", other, "--database", tmp_path / "b.db", *adopt
        )
        assert "same database" in refusal
    assert "second name" in home.refusal("list", at=shop)
    (tmp_path / "b.db").unlink()
    assert len(home.data_of("list", at=shop)) == 1


def test_a_cut_between_the_two_names_of_a_new_board(home, shop):
    add(home, shop)
    boards = home.places.boards
    os.link(boards / "shop.db", boards / ".shop.db.new-abcd1234.tmp")

    create(home, shop)
    assert [file.name for file in boards.glob("*.db*")] == ["shop.db"]


def _task_ticket():
    return dataclasses.replace(make_ticket(), id="TASK-001")


def test_what_is_there_already_is_left_alone(home, shop, tmp_path):
    empty = tmp_path / "empty.db"
    empty.touch(mode=0o600)
    assert "something else" in home.refusal("project", "add", "shop", "--root", shop, "--database", empty)
    assert empty.read_bytes() == b""
    assert "must end in" in home.refusal(
        "project", "add", "shop", "--root", shop, "--database", tmp_path / "a.db-wal"
    )
    closed = tmp_path / "closed"
    closed.mkdir(mode=0o500)
    refusal = home.refusal("project", "add", "shop", "--root", shop, "--database", closed / "a.db")
    assert "Permission denied" in refusal
    assert list(closed.iterdir()) == []


def _add_process(environment, arguments, barrier, out) -> None:
    os.environ.update(environment)
    barrier.wait(30)
    said = io.StringIO()
    with redirect_stderr(said), redirect_stdout(said):
        code = cli.main(["project", "add", *arguments])
    out.put((code, said.getvalue()))


@pytest.mark.parametrize("names", [("shop", "shop"), ("shop", "store")])
def test_two_at_once_make_one_project(home, shop, names):
    environment = {
        name: os.environ[name]
        for name in (projects.SETTINGS_ENV, projects.OWN_FOLDERS_ENV, projects.BOARDS_ENV)
    }
    barrier, out = SPAWN.Barrier(2), SPAWN.Queue()
    processes = [
        SPAWN.Process(target=_add_process, args=(
            environment, [name, "--root", str(shop), "--database"], barrier, out
        ))
        for name in names
    ]
    for process in processes:
        process.start()
    codes = sorted(out.get(timeout=60)[0] for _ in processes)
    for process in processes:
        process.join(30)

    assert codes == [0, 1]
    assert len(list(home.places.settings.glob("*.json"))) == 1
    assert len(list(home.places.boards.iterdir())) == 1
    assert home.data_of("list", at=shop) == []


def test_two_projects_at_once_for_one_file(home, shop, tmp_path):
    other = make_checkout(tmp_path / "other", branch="main")
    store = tmp_path / "store"
    store.mkdir()
    (tmp_path / "link").symlink_to(store)
    environment = {
        name: os.environ[name]
        for name in (projects.SETTINGS_ENV, projects.OWN_FOLDERS_ENV, projects.BOARDS_ENV)
    }
    barrier, out = SPAWN.Barrier(2), SPAWN.Queue()
    processes = [
        SPAWN.Process(target=_add_process, args=(
            environment, [name, "--root", str(root), f"--database={folder / 'a.db'}"], barrier, out
        ))
        for name, root, folder in (("shop", shop, store), ("other", other, tmp_path / "link"))
    ]
    for process in processes:
        process.start()
    (won, _said), (lost, refusal) = sorted(out.get(timeout=60) for _ in processes)
    for process in processes:
        process.join(30)

    assert (won, lost) == (0, 1)
    assert "same database" in refusal and "other, shop" in refusal
    (winner,) = home.places.settings.glob("*.json")
    assert sql(store / "a.db", "SELECT project FROM board") == [(winner.stem,)]


def test_the_second_of_two_makers_leaves_the_first_ones_board(tmp_path):
    path = tmp_path / "a.db"
    project = sqlite_backend().project
    assert database.make(path, project) is True
    before = path.read_bytes()
    assert database.make(path, project) is False
    assert path.read_bytes() == before
    assert [file.name for file in tmp_path.iterdir()] == ["a.db"]


# ---------------------------------------------------------------------- where it may be


def refused_place(home, root: Path, path: Path) -> str:
    refusal = home.refusal("project", "add", "shop", "--root", root, "--database", path)
    assert not path.exists() and not home.places.file("shop").exists()
    return refusal


def test_not_where_git_would_take_it_along(home, shop, tmp_path):
    linked = tmp_path / "linked"
    git(shop, "worktree", "add", "--quiet", "-b", "work", str(linked))
    sub = shop / "sub"
    sub.mkdir()

    assert "own folder" in refused_place(home, shop, shop / "a.db")
    assert "a worktree" in refused_place(home, shop, linked / "a.db")
    assert "a worktree" in refused_place(home, sub, shop / "a.db")
    assert "Git folder" in refused_place(home, sub, shop / ".git" / "a.db")
    add(home, shop, str(tmp_path / "a.db"))


def test_not_in_a_git_folder_that_lies_elsewhere(home, shop, tmp_path):
    bare, store, apart = tmp_path / "bare.git", tmp_path / "store", tmp_path / "apart"
    git(tmp_path, "clone", "--quiet", "--bare", str(shop), str(bare))
    git(bare, "worktree", "add", "--quiet", "-b", "one", str(tmp_path / "one"))
    git(tmp_path, "init", "--quiet", f"--separate-git-dir={store}", str(apart))
    (apart / "sub").mkdir()

    assert "Git folder" in refused_place(home, tmp_path / "one", bare / "a.db")
    assert "Git folder" in refused_place(home, apart, store / "a.db")
    assert "a worktree" in refused_place(home, apart / "sub", apart / "a.db")


def test_sessionbays_own_folders_but_for_the_boards(home, shop):
    boards = home.places.boards
    for folder in (home.data, home.config, boards.parent, boards.parent / "engine", boards / "deeper"):
        assert "SessionBay's own folder" in refused_place(home, shop, folder / "a.db")
    add(home, shop, str(boards / "any.db"))


@pytest.mark.parametrize("target", ["engine", "elsewhere"])
def test_a_link_for_the_boards_does_not_lead_to_what_is_removed(home, shop, target):
    boards = home.places.boards
    (boards.parent / target).mkdir(parents=True)
    boards.symlink_to(boards.parent / target)

    assert "own folder" in home.refusal("project", "add", "shop", "--root", shop, "--database")
    assert list(boards.iterdir()) == []

    boards.unlink()
    add(home, shop)
    boards.rename(boards.parent / target / "moved")
    boards.symlink_to(boards.parent / target / "moved")
    assert "own folder" in home.refusal("list", at=shop)


def test_the_boards_in_a_repository(home, tmp_path):
    """A home that is a repository itself is fine, a worktree that will be removed is not."""
    make_checkout(home.folder / "repo", branch="main")
    around = home.folder / "repo"
    (around / "shop").mkdir()
    linked = tmp_path / "linked"
    git(around, "worktree", "add", "--quiet", "-b", "work", str(linked))

    for folder, fine in ((around / "data", True), (linked / "data", False), (around / "shop" / "data", False)):
        path = folder / "tasks" / "boards" / "shop.db"
        places = projects.Places(home.places.settings, (folder,), path.parent)
        project, _text = projects.new_settings(places, "shop", around / "shop", None, use_database=True)
        assert project.sqlite_path == path
        if fine:
            projects.check_places(project, places)
        else:
            with pytest.raises(BoardError):
                projects.check_places(project, places)


def test_a_link_is_no_board(home, shop, tmp_path):
    add(home, shop, str(tmp_path / "a.db"))
    (tmp_path / "b.db").symlink_to(tmp_path / "a.db")
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(tmp_path / "b.db")})
    assert "is a link" in home.refusal("list", at=shop)


@pytest.mark.parametrize("change", ["others", "side", "owner"])
def test_only_the_users_own_private_file(home, shop, monkeypatch, change):
    add(home, shop)
    path = home.places.boards / "shop.db"
    if change == "others":
        path.chmod(0o640)
    elif change == "side":
        Path(f"{path}-wal").touch(mode=0o600)
        Path(f"{path}-wal").chmod(0o644)
    else:
        monkeypatch.setattr(database.os, "geteuid", lambda: os.getuid() + 1)

    refusal = home.refusal("list", at=shop)
    assert ("another user" if change == "owner" else "chmod 600") in refusal


# ---------------------------------------------------------------------- whose it is


def test_a_board_of_another_project_is_refused(home, shop, tmp_path):
    other = make_checkout(tmp_path / "other", branch="main")
    add(home, shop)
    add(home, other, name="other")
    create(home, shop)
    path = str(home.places.boards / "shop.db")
    home.settings("other", other, backend="sqlite", sqlite={"path": path})
    link = tmp_path / "boards"
    link.symlink_to(home.places.boards)

    for at in (shop, other):
        assert "same database" in home.refusal("list", at=at)
    home.settings("other", other, backend="sqlite", sqlite={"path": str(link / "shop.db")})
    assert "same database" in home.refusal("list", at=other)
    home.places.file("shop").unlink()
    refusal = home.refusal("create", "--title", "Wrong", *NEW, at=other)
    assert "belongs to project shop" in refusal and "to other" in refusal


@pytest.mark.parametrize("ids", [{"prefix": "SHOP"}, {"width": 4}])
def test_the_form_of_ids_stays(home, shop, ids):
    add(home, shop)
    path = home.places.boards / "shop.db"
    home.settings("shop", shop, ids=ids, backend="sqlite", sqlite={"path": str(path)})
    for args in (["list"], ["project", "init", "shop"], ["project", "init", "shop", "--adopt"]):
        assert "cannot change" in home.refusal(*args, at=shop)


def test_without_a_repository(home, tmp_path):
    plain = tmp_path / "plain"
    plain.mkdir()
    add(home, plain)
    assert create(home, plain)["id"] == "TASK-001"
    assert home.data_of("check-branch", at=plain)["on_branch"] is True


# ---------------------------------------------------------------------- versions

NOW = schema.STEPS
LATER = (
    *NOW,
    ("ALTER TABLE tickets ADD COLUMN color TEXT NOT NULL DEFAULT 'red'",),
    ("CREATE TABLE extra (a TEXT)", "INSERT INTO extra VALUES ('x')"),
)
TODAY, LATEST = 1 + len(NOW), 1 + len(LATER)


def version(path: Path) -> int:
    return sql(path, "PRAGMA user_version")[0][0]


def test_an_older_board_goes_through_all_steps_at_its_first_use(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    kept = sqlite_backend(path).create_next(make_ticket(title="Kept"))
    monkeypatch.setattr(schema, "STEPS", LATER)

    assert sqlite_backend(path).read(kept.id).title == "Kept"

    assert version(path) == LATEST
    assert sql(path, "SELECT color FROM tickets") == [("red",)]
    assert sql(path, "SELECT a FROM extra") == [("x",)]
    # A new one is the same.
    new = tmp_path / "b.db"
    sqlite_backend(new)
    tables = "SELECT sql FROM sqlite_master ORDER BY name"
    assert version(new) == LATEST and sql(new, tables) == sql(path, tables)


def test_a_step_that_fails_changes_nothing(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    sqlite_backend(path).create_next(make_ticket())
    monkeypatch.setattr(schema, "STEPS", (*LATER, ("CREATE TABLE extra (again TEXT)",)))

    with pytest.raises(BoardError, match="extra"):
        sqlite_backend(path).list()

    assert version(path) == TODAY
    assert sql(path, "SELECT name FROM sqlite_master WHERE name = 'extra'") == []
    monkeypatch.setattr(schema, "STEPS", NOW)
    assert len(sqlite_backend(path).list()) == 1


def test_the_slower_of_two_upgrades_finds_it_done(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    slower = sqlite_backend(path)
    monkeypatch.setattr(schema, "STEPS", LATER)
    begin = database._undone_on_error

    def faster_first(connection, statement):
        monkeypatch.setattr(database, "_undone_on_error", begin)
        sqlite_backend(path).list()
        return begin(connection, statement)

    monkeypatch.setattr(database, "_undone_on_error", faster_first)
    assert slower.list() == []
    assert version(path) == LATEST


def _upgrade_process(path: str, barrier, out) -> None:
    backend = sqlite_backend(path)
    barrier.wait(30)
    out.put([ticket.title for ticket in backend.list()])


def test_two_processes_upgrade_a_board_of_version_two(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    with monkeypatch.context() as patch:
        older_engine(patch, NOW[:1])
        for title in ("One", "Two"):
            sqlite_backend(path).create_next(make_ticket(title=title))
    assert version(path) == 2
    barrier, out = SPAWN.Barrier(2), SPAWN.Queue()
    processes = [SPAWN.Process(target=_upgrade_process, args=(str(path), barrier, out)) for _ in range(2)]
    for process in processes:
        process.start()
    assert [out.get(timeout=60) for _ in processes] == [["One", "Two"]] * 2
    for process in processes:
        process.join(30)
        assert process.exitcode == 0

    assert version(path) == TODAY
    assert sql(path, "SELECT changes, gap_at <> '', target FROM publication") == [(0, 1, "")]
    with monkeypatch.context() as patch:
        patch.setattr(schema, "STEPS", NOW[:1])
        with pytest.raises(BoardError, match="newer SessionBay"):
            sqlite_backend(path).list()


def test_an_upgrade_between_opening_and_beginning_is_noticed(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    backend = sqlite_backend(path)
    begin = database._undone_on_error

    def upgraded_first(connection, statement):
        sql(path, f"PRAGMA user_version = {TODAY + 1}")
        return begin(connection, statement)

    monkeypatch.setattr(database, "_undone_on_error", upgraded_first)
    with pytest.raises(BoardError, match="newer SessionBay"):
        backend.create_next(make_ticket())
    monkeypatch.setattr(database, "_undone_on_error", begin)
    assert sql(path, "SELECT * FROM tickets") == []


@pytest.mark.parametrize("statement, reason", [
    (f"PRAGMA user_version = {TODAY + 1}", "newer SessionBay"),
    ("PRAGMA user_version = 0", "something else"),
    ("PRAGMA application_id = 7", "something else"),
    ("DELETE FROM board", "something else"),
])
def test_what_this_engine_does_not_know_is_refused(tmp_path, statement, reason):
    path = tmp_path / "a.db"
    backend = sqlite_backend(path)
    ticket = backend.create_next(make_ticket())
    sql(path, statement)

    for use in (lambda: backend.read(ticket.id), lambda: backend.reject(ticket.id)):
        with pytest.raises(BoardError, match=reason):
            use()


def older_engine(patch, steps) -> None:
    """An earlier version's tables, and no writing into those that came later."""
    patch.setattr(schema, "STEPS", steps)
    patch.setattr(sqlite_store.change_log, "add", lambda *_args: None)
    if len(steps) < 3:
        patch.setattr(sqlite_store, "_LISTS", sqlite_store._LISTS[:3])
    if len(steps) < 2:
        patch.setattr(publication_state, "note_gap", lambda _tx: None)
        patch.setattr(sqlite_store.SqliteBackend, "stored", lambda *_args: [])


def first_engine(patch) -> None:
    older_engine(patch, ())


def test_a_board_of_version_three_with_tickets_gets_the_redirects(tmp_path):
    path = tmp_path / "a.db"
    with pytest.MonkeyPatch.context() as patch:
        older_engine(patch, NOW[:2])
        board = sqlite_backend(path)
        for title in ("One", "Two"):
            board.create_next(make_ticket(title=title, depends_on=("outside",)))
        board.attach_chunk_members(board.create_chunk(["1"], "Epic", component="Testing", labels=("release:v1",)).id, ["2", "1"])
        before = board.board_snapshot()
    assert version(path) == 3
    board = sqlite_backend(path)
    assert board.board_snapshot() == before
    assert (version(path), sql(path, "SELECT * FROM ticket_replacements")) == (TODAY, [])
    assert board.validate()["ok"]


def version_one(path: Path, *titles: str) -> None:
    """A board as the first version made it."""
    with pytest.MonkeyPatch.context() as patch:
        first_engine(patch)
        board = sqlite_backend(path)
        for title in titles:
            board.create_next(make_ticket(title=title))
    assert version(path) == 1


def dump(path: Path) -> list[str]:
    with closing(sqlite3.connect(path)) as connection:
        return list(connection.iterdump())


def test_an_empty_board_of_version_one_is_upgraded(tmp_path):
    path = tmp_path / "a.db"
    version_one(path)
    assert sqlite_backend(path).create_next(make_ticket()).number == 1
    assert version(path) == TODAY
    assert sql(path, "SELECT * FROM ticket_details") == []


def test_a_board_of_version_one_with_tickets_is_refused_and_left(tmp_path):
    """Its texts do not say whether they are the author's or a document."""
    path = tmp_path / "a.db"
    version_one(path, "One", "Two")
    before, backend = dump(path), sqlite_backend(path)
    for use in (
        lambda: backend.read("1"),
        lambda: backend.board_snapshot(),
        lambda: backend.create_next(make_ticket()),
        lambda: backend.fill([], {}, {}),
        lambda: backend._database.adopt(),
    ):
        with pytest.raises(BoardError, match=r"has 2 ticket\(s\) in the form of version 1.*still reads them"):
            use()
    assert (version(path), dump(path)) == (1, before)


def test_version_one_over_the_commands_and_the_server(home, shop, server):
    path = home.places.boards / "shop.db"
    tools = server()
    path.unlink()
    with pytest.MonkeyPatch.context() as patch:
        first_engine(patch)
        home.data_of("project", "init", "shop")
        create(home, shop)
    before = dump(path)
    for args in (
        ["list"], ["create", "--title", "Two", *NEW], ["project", "init", "shop"],
        ["project", "init", "shop", "--adopt"],
    ):
        assert "in the form of version 1" in home.refusal(*args, at=shop)
    assert "in the form of version 1" in call(tools, "task_board")["error"]
    assert (version(path), dump(path)) == (1, before)


def test_version_one_of_another_project_is_told_as_such(tmp_path):
    path = tmp_path / "a.db"
    version_one(path)
    before = dump(path)
    for others, error in (
        ({"name": "other"}, "belongs to project demo"),
        ({"ids": TicketIds("OTHER", 3)}, "cannot change once there is a board"),
    ):
        with pytest.raises(BoardError, match=error):
            sqlite_backend(path, **others).list()
        assert (version(path), dump(path)) == (1, before)
    adopting = sqlite_backend(path, name="other")
    adopting._database.adopt()
    assert (version(path), adopting.list()) == (TODAY, [])


def test_a_cut_in_the_step_leaves_version_one(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    version_one(path)
    before = dump(path)
    with monkeypatch.context() as patch:
        patch.setattr(schema, "STEPS", ((*NOW[0], "CREATE TABLE board (again TEXT)"),))
        with pytest.raises(BoardError, match="board"):
            sqlite_backend(path).list()
    assert (version(path), dump(path)) == (1, before)
    assert sqlite_backend(path).list() == []


def test_the_slower_of_two_at_version_one_reads_what_the_faster_wrote(tmp_path, monkeypatch):
    """The version that counts is the one read under the lock."""
    path = tmp_path / "a.db"
    version_one(path)
    slower, begin = sqlite_backend(path), database._undone_on_error

    def faster_first(connection, statement):
        monkeypatch.setattr(database, "_undone_on_error", begin)
        sqlite_backend(path).create_next(make_ticket(title="Faster"))
        return begin(connection, statement)

    monkeypatch.setattr(database, "_undone_on_error", faster_first)
    assert [ticket.title for ticket in slower.list()] == ["Faster"]


def test_a_program_of_version_one_refuses_version_two(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    backend = sqlite_backend(path)
    backend.create_next(make_ticket())
    monkeypatch.setattr(schema, "STEPS", ())
    with pytest.raises(BoardError, match="newer SessionBay"):
        backend.list()


def test_the_first_engine_takes_it_for_no_board(tmp_path):
    """It knew a board by these two tables, and would not count revisions."""
    path = tmp_path / "a.db"
    sqlite_backend(path)
    assert sql(path, "PRAGMA table_info(ticket_deps)") == []


# ---------------------------------------------------------------------- transactions


def test_errors_of_sqlite_are_told_with_the_file(tmp_path, monkeypatch):
    path = tmp_path / "a.db"
    backend = sqlite_backend(path)
    monkeypatch.setattr(database, "BUSY_SECONDS", 0.05)
    with closing(sqlite3.connect(path, isolation_level=None)) as other:
        other.execute("BEGIN IMMEDIATE")
        assert backend.list() == []  # reading goes on
        with pytest.raises(BoardError, match="locked by another program"):
            backend.create_next(make_ticket())
    assert backend.create_next(make_ticket()).number == 1


def test_a_full_disk_is_not_hidden_by_the_rollback(tmp_path):
    path = tmp_path / "a.db"
    backend = sqlite_backend(path)

    with pytest.raises(BoardError, match="disk I/O"):
        with backend._database.write() as tx:
            tx.connection.execute("ROLLBACK")  # as SQLite does by itself then
            raise sqlite3.OperationalError("disk I/O error")
    assert backend.list() == []


def test_a_write_that_is_refused_leaves_no_part_and_no_gap(tmp_path):
    backend = sqlite_backend(tmp_path / "a.db")
    one = backend.create_next(make_ticket())
    epic = backend.create_chunk([one.id], "All", component="Till", labels=("release:v1",))

    with pytest.raises(KeyError):
        backend.attach_chunk_members(epic.id, [one.id, "DEMO-099"])

    assert backend.chunk_members(epic.id) == [one.id]
    assert backend.read(epic.id).revision == epic.revision
    assert backend.next_number() == 3


def _write_process(path: str, barrier, out) -> None:
    backend = sqlite_backend(path)
    barrier.wait(30)
    made = []
    for title in ("a", "b", "c"):
        made.append(backend.create_next(make_ticket(title=title)).id)
        made.append(backend.create_chunk(made[-1:], title, component="Till", labels=("release:v1",)).id)
    out.put(made)


def test_processes_that_write_at_once_never_share_an_id(tmp_path):
    path = tmp_path / "a.db"
    backend = sqlite_backend(path)
    backend.create(make_ticket(number=990))
    barrier, out = SPAWN.Barrier(3), SPAWN.Queue()
    processes = [SPAWN.Process(target=_write_process, args=(str(path), barrier, out)) for _ in range(3)]
    for process in processes:
        process.start()
    made = [ticket_id for _ in processes for ticket_id in out.get(timeout=60)]
    for process in processes:
        process.join(30)

    assert sorted(int(ticket_id.split("-")[1]) for ticket_id in made) == list(range(991, 1009))
    assert "DEMO-1000" in made


def test_lists_come_back_as_given(tmp_path):
    given = {
        "allowed_models": ("zeta", "alpha", "zeta"),
        "labels": ("release:v1", "zoo", "ant", "zoo"),
        "depends_on": ("DEMO-009", "DEMO-002", "DEMO-009"),
    }
    backend = sqlite_backend(tmp_path / "a.db")
    ticket = backend.create_next(dataclasses.replace(make_ticket(), **given))
    assert {name: getattr(backend.read(ticket.id), name) for name in given} == given


# ---------------------------------------------------------------------- revisions


def test_every_write_raises_the_revision(tmp_path):
    backend = sqlite_backend(tmp_path / "a.db")
    member = backend.create_next(make_ticket())
    epic = backend.create_chunk([member.id], "All", component="Till", labels=("release:v1",))
    seen = [epic.revision]
    for write in (
        lambda: backend.update(epic.id, body="new"),
        lambda: backend.attach_chunk_members(epic.id, [member.id, member.id]),
        lambda: backend.update(epic.id, status=type(epic.status).IN_PROGRESS),
        lambda: backend.archive(epic.id),
        lambda: backend.reopen(epic.id),
        lambda: backend.reject(epic.id),
    ):
        answer = write().revision
        listed = {ticket.id: ticket.revision for ticket in backend.list(include_archived=True)}
        assert answer == backend.read(epic.id).revision == listed[epic.id]
        seen.append(answer)
    assert len(set(seen)) == len(seen)
    assert backend.read(member.id).revision == member.revision


WRITES = {
    "update": ["--body", "mine"], "archive": [], "reject": [], "reopen": [],
    "chunk-attach-members": ["--members", "1"],
}


@pytest.mark.parametrize("command", WRITES)
def test_a_write_names_the_revision_that_it_read(home, shop, command):
    add(home, shop)
    create(home, shop)
    epic = home.data_of(
        "chunk-create", "--members", "1", "--title", "All", "--component", "Till", at=shop
    )["id"]
    home.data_of("update", epic, "--status", "In Progress", at=shop)
    if command == "reopen":
        home.data_of("archive", epic, at=shop)
    read = home.data_of("read", epic, at=shop)["revision"]
    # Both have read the same one, and the other is faster.
    current = home.data_of(
        "chunk-attach-members", epic, "--members", "1", "--if-revision", read, at=shop
    )["revision"]
    before = home.data_of("read", epic, at=shop)

    refusal = home.refusal(command, epic, *WRITES[command], "--if-revision", read, at=shop)

    assert read in refusal and current in refusal
    assert home.data_of("read", epic, at=shop) == before
    after = home.data_of(command, epic, *WRITES[command], "--if-revision", current, at=shop)
    assert after["revision"] not in (read, current)


def test_a_revision_of_another_board_never_fits(tmp_path):
    first, second = (sqlite_backend(tmp_path / name) for name in ("a.db", "b.db"))
    one, other = (backend.create_next(make_ticket()) for backend in (first, second))
    assert one.id == other.id
    with pytest.raises(RevisionConflictError):
        second.update(other.id, body="x", if_revision=one.revision)


def test_a_board_of_files_counts_none(tasks_dir, checkout, home, shop):
    backend = files_backend(tasks_dir, checkout=checkout)
    ticket = backend.create_next(make_ticket())
    for write in (
        lambda: backend.update(ticket.id, body="x", if_revision="1"),
        lambda: backend.archive(ticket.id, if_revision="1"),
        lambda: backend.reject(ticket.id, if_revision="1"),
        lambda: backend.reopen(ticket.id, if_revision="1"),
        lambda: backend.attach_chunk_members(ticket.id, [ticket.id], if_revision="1"),
    ):
        with pytest.raises(RevisionUnsupportedError):
            write()
    home.data_of("project", "add", "shop", "--root", shop)
    assert "revision" not in create(home, shop)
    before = commits(shop)
    assert "no revisions" in home.refusal("update", "1", "--body", "x", "--if-revision", "1", at=shop)
    assert commits(shop) == before


# ---------------------------------------------------------------------- the server


@pytest.fixture()
def server(home, shop):
    """The tools as a server has them, with a project that is there."""
    pytest.importorskip("mcp")
    from sessionbay_tasks import mcp_server

    add(home, shop)
    create(home, shop)
    found = []

    def start(at: Path = shop):
        def keep(project, open_backend, check):
            found.append(mcp_server.TaskTools(project, open_backend, check))

        with pytest.MonkeyPatch.context() as patch:
            patch.setenv(projects.SERVER_ENV, "1")
            patch.setattr(mcp_server, "serve", keep)
            patch.chdir(at)
            assert cli.main(["mcp"]) == 0
        return found[-1]

    return start


def call(tools, name: str, **args) -> dict:
    return json.loads(tools.call(name, args)[0].text)


def test_revisions_over_mcp(server):
    tools = server()
    schemas = {tool.name: tool.inputSchema["properties"] for tool in tools.tools}
    changing = {"task_update", "task_archive", "task_reject", "task_attach_chunk_members"}
    assert {name for name, properties in schemas.items() if "if_revision" in properties} == changing

    made = call(tools, "task_create_chunk", members=["1"], title="All", component="Till")["data"]
    call(tools, "task_update", ticket_id=made["id"], status="In Progress")
    read = call(tools, "task_read", ticket_id=made["id"])["data"]["revision"]
    assert read != made["revision"]
    current = call(tools, "task_update", ticket_id=made["id"], body="b", if_revision=read)["data"]["revision"]
    for name, more in {
        "task_update": {"body": "c"}, "task_archive": {}, "task_reject": {},
        "task_attach_chunk_members": {"members": ["1"]},
    }.items():
        target = {"epic_id" if name == "task_attach_chunk_members" else "ticket_id": made["id"]}
        assert read in call(tools, name, **target, **more, if_revision=read)["error"]
    after = call(tools, "task_attach_chunk_members", epic_id=made["id"], members=["1"], if_revision=current)
    last = call(tools, "task_archive", ticket_id=made["id"], if_revision=after["data"]["revision"])
    assert last["ok"] is True


def test_the_server_meets_what_happened_to_the_board(home, server, tmp_path, monkeypatch):
    tools, path = server(), home.places.boards / "shop.db"
    assert call(tools, "task_read", ticket_id="1")["ok"]
    copy = tmp_path / "copy.db"
    shutil.copy2(path, copy)
    call(tools, "task_create", title="Two", type="Task", priority="P2", component="Till", effort="S")

    path.unlink()
    assert "no board" in call(tools, "task_board")["error"]
    assert not path.exists()

    os.replace(copy, path)
    assert call(tools, "task_board")["data"]["total"] == 1
    assert [file.name for file in path.parent.glob("*.db*")] == ["shop.db"]

    sql(path, f"PRAGMA user_version = {TODAY + 1}")
    for name, args in (("task_board", {}), ("task_archive", {"ticket_id": "1"})):
        assert "newer SessionBay" in call(tools, name, **args)["error"]


@pytest.mark.parametrize("used", [False, True])
def test_the_server_stops_when_the_settings_change(home, shop, server, tmp_path, used):
    tools = server()
    if used:
        assert call(tools, "task_board")["ok"]
    old = home.places.boards / "shop.db"
    before = old.read_bytes()
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(tmp_path / "new.db")})
    home.data_of("project", "init", "shop")

    for name in ("task_board", "task_check_branch"):
        assert "start the MCP server again" in call(tools, name, path=str(shop))["error"]
    answer = call(tools, "task_create", title="x", type="Task", priority="P2", component="T", effort="S")
    assert answer["ok"] is False and old.read_bytes() == before
    home.places.file("shop").unlink()
    assert call(tools, "task_board")["ok"] is False


def test_the_server_from_a_worktree_has_the_same_board(home, shop, server, tmp_path):
    linked = tmp_path / "linked"
    git(shop, "worktree", "add", "--quiet", "-b", "work", str(linked))
    assert call(server(linked), "task_read", ticket_id="1")["data"]["title"] == "One"
