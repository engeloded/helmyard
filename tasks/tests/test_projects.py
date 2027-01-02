"""Which project a command means, making a board, and a whole life of tickets with defaults."""

from __future__ import annotations

import pytest

from tests.support import make_checkout, write_ticket_file, make_ticket
from tests.support_projects import NEW, commits, git, home, shop, status  # noqa: F401  (fixtures)

EMPTY = "INDEX.md"


# ---------------------------------------------------------------------- a new project


def test_a_new_project_works_with_defaults_in_a_dirty_repository_on_main(home, shop):
    (shop / "code.py").write_text("not committed\n")
    (shop / "README.md").write_text("changed\n")
    git(shop, "add", "README.md")

    added = home.data_of("project", "add", "shop", "--root", shop)
    assert added["board"] == str(shop / "tasks")

    def ctl(*args):
        return home.data_of(*args, at=shop)

    one = ctl("create", "--title", "Open the till", *NEW)["id"]
    two = ctl("create", "--title", "Close the till", "--depends-on", one, *NEW, "--labels", "any,thing")["id"]
    assert (one, two) == ("TASK-001", "TASK-002")
    assert ctl("is-blocked", two)["blocked_by"] == [{"id": one, "status": "Todo"}]
    ctl("update", one, "--status", "In Progress", "--body", "With a key.")
    ctl("archive", one)
    assert ctl("read", one)["status"] == "Done"
    ctl("reopen", one)
    ctl("reject", two)
    epic = ctl("chunk-create", "--members", f"{one},{two}", "--title", "Till", "--component", "Till")["id"]
    assert ctl("chunk-members", epic)["members"] == [one, two]
    assert {t["id"] for t in ctl("list", "--include-archived")} == {one, two, epic}
    assert [t["id"] for t in ctl("list", "--labels", "any", "--include-archived")] == [two]
    assert [t["id"] for t in ctl("search", "key")] == [one]
    assert ctl("validate")["errors"] == []
    snapshot = ctl("board-snapshot")
    assert (len(snapshot["tickets"]), snapshot["chunk_members"]) == (3, {epic: [one, two]})
    assert ctl("board")

    # One commit for each write, and nothing of the user's in them.
    assert len(commits(shop)) == 1 + 1 + 7
    assert all(line.startswith("tasks: ") for line in commits(shop)[:-1])
    assert status(shop) == ["M  README.md", "?? code.py"]


def test_no_release_commands_and_filters_without_their_settings(home, shop):
    home.data_of("project", "add", "shop", "--root", shop)

    for command in (["release-readiness-report"], ["list", "--release", "v1"]):
        done = home.process(*command, at=shop)
        assert done.returncode == 2 and "usage" in done.stderr


# ---------------------------------------------------------------------- which one


@pytest.fixture()
def two(home, shop, tmp_path):
    """One project inside the other's root, with other settings."""
    inner = make_checkout(shop / "stock", branch="main")
    home.data_of("project", "add", "shop", "--root", shop)
    home.data_of("project", "add", "stock", "--root", inner, "--prefix", "STOCK")
    return shop, inner


def _which(home, *args, at) -> str:
    return home.data_of(*args, "create", "--title", "Which", *NEW, at=at)["id"].split("-")[0]


def test_by_option_by_variable_and_by_the_deepest_folder(home, two, monkeypatch, tmp_path):
    shop, inner = two
    (inner / "deep").mkdir()
    link = tmp_path / "link"
    link.symlink_to(inner)

    assert _which(home, at=shop) == "TASK"
    assert _which(home, at=inner / "deep") == "STOCK"
    assert _which(home, at=link) == "STOCK"
    assert _which(home, "--project", "shop", at=inner) == "TASK"
    assert _which(home, "--project=stock", at=tmp_path) == "STOCK"
    monkeypatch.setenv("SESSIONBAY_TASKS_PROJECT", "stock")
    assert _which(home, at=tmp_path) == "STOCK"
    assert _which(home, at=inner) == "STOCK"
    before = commits(shop)
    assert "--project" in home.refusal("create", "--title", "Which", *NEW, at=shop)
    assert commits(shop) == before
    assert _which(home, "--project", "shop", at=inner) == "TASK"


def test_what_sessionbay_says_counts_only_in_a_folder_of_no_project(home, two, monkeypatch, tmp_path):
    shop, inner = two
    monkeypatch.setenv("SESSIONBAY_TASKS_DEFAULT", "stock")
    assert _which(home, at=tmp_path) == "STOCK"
    assert _which(home, at=inner) == "STOCK"
    assert _which(home, at=shop) == "TASK"
    assert _which(home, "--project", "shop", at=tmp_path) == "TASK"
    monkeypatch.setenv("SESSIONBAY_TASKS_PROJECT", "shop")
    assert _which(home, at=tmp_path) == "TASK"
    monkeypatch.delenv("SESSIONBAY_TASKS_PROJECT")
    # One that is gone is no reason for another error than without it.
    monkeypatch.setenv("SESSIONBAY_TASKS_DEFAULT", "gone")
    assert "Projects: shop, stock" in home.refusal("list", at=tmp_path)


def test_none_and_unknown_are_errors_that_list_the_projects(home, two, tmp_path):
    for args in (("list",), ("--project", "nothing", "list")):
        assert "Projects: shop, stock" in home.refusal(*args, at=tmp_path)


def test_no_projects_at_all(home, tmp_path):
    assert "project add NAME" in home.refusal("list", at=tmp_path)
    assert home.data_of("project", "list") == []
    assert home.data_of("project", "check") == {}


def test_the_same_root_twice_is_refused_for_both_until_one_is_changed(home, shop, tmp_path):
    home.data_of("project", "add", "shop", "--root", shop)
    link = tmp_path / "again"
    link.symlink_to(shop)
    assert "same root" in home.refusal("project", "add", "again", "--root", link)
    second = home.settings("again", link)

    for args in (("list",), ("--project", "shop", "list"), ("--project", "again", "list")):
        assert "same root" in home.refusal(*args, at=shop)
    second.unlink()
    assert home.data_of("list", at=shop) == []


def test_one_broken_file_does_not_stop_a_project_that_is_named(home, two, tmp_path):
    shop, _inner = two
    home.places.file("broken").write_text("{")

    assert "broken.json" in home.refusal("list", at=shop)
    assert home.data_of("--project", "shop", "list", at=tmp_path) == []
    assert "broken.json" in home.refusal("--project", "broken", "list", at=shop)
    listed = {p["name"]: p["error"] for p in home.data_of("project", "list")}
    assert listed["shop"] is None and "JSON" in listed["broken"]
    code, answer = home.run("project", "check")
    assert code == 1
    assert (answer["data"]["shop"], answer["data"]["stock"]) == ([], [])
    assert len(answer["data"]["broken"]) == 1
    assert home.data_of("project", "check", "shop") == {"shop": []}


def test_an_option_after_the_command_or_shortened_is_refused_and_not_ignored(home, two):
    shop, _inner = two

    done = home.process("list", "--project", "stock", at=shop)
    assert done.returncode != 0
    done = home.process("--proj", "stock", "list", at=shop)
    assert done.returncode != 0


def test_two_projects_in_one_process_keep_their_own_settings(home, two):
    from sessionbay_tasks.projects import Registry, open_backend

    shop, inner = two
    registry = Registry.read(home.places)
    first, second = (open_backend(registry.choose(name, shop), home.places) for name in ("shop", "stock"))

    made = [b.create_next(make_ticket(labels=())).id for b in (first, second, first)]

    assert made[1].startswith("STOCK-") and made[0].startswith("TASK-") and made[2] == "TASK-002"
    assert not first.project.ids.looks_like_id(made[1])


# ---------------------------------------------------------------------- the settings file


def test_add_refuses_a_bad_name_a_bad_prefix_and_a_second_time(home, shop, tmp_path):
    assert "no project name" in home.refusal("project", "add", "My Shop", "--root", shop)
    assert "ids.prefix" in home.refusal("project", "add", "shop", "--root", shop, "--prefix", "a-b")
    assert not home.places.settings.exists()
    file = home.data_of("project", "add", "shop", "--root", shop)["settings"]
    before = open(file).read()
    other = make_checkout(tmp_path / "other")
    assert "already" in home.refusal("project", "add", "shop", "--root", other)
    assert open(file).read() == before
    assert sorted(p.name for p in home.places.settings.iterdir()) == ["shop.json"]


def test_no_board_in_sessionbays_own_folders(home, shop):
    inside = make_checkout(home.data / "editor" / "project")
    assert "own folder" in home.refusal("project", "add", "inside", "--root", inside)
    (shop / "tasks").symlink_to(home.data / "editor")
    assert "own folder" in home.refusal("project", "add", "linked", "--root", shop)
    for folder in (home.config, home.data / "tasks"):
        home.settings("db", shop, backend="sqlite", sqlite={"path": str(folder / "a.db")})
        assert "own folder" in home.refusal("--project", "db", "project", "init", "db")
        assert not (folder / "a.db").exists()


# ---------------------------------------------------------------------- the board


def test_reading_before_the_board_is_made_names_the_command(home, shop):
    home.settings("shop", shop)

    assert "project init shop" in home.refusal("list", at=shop)
    assert home.data_of("project", "init", "shop")["made"] is True
    assert home.data_of("list", at=shop) == []
    assert home.data_of("project", "init", "shop")["made"] is False
    assert len(commits(shop)) == 2


def test_a_board_that_is_lost_later_is_an_error_and_not_empty(home, shop):
    home.data_of("project", "add", "shop", "--root", shop)
    home.data_of("create", "--title", "Kept", *NEW, at=shop)
    git(shop, "rm", "-r", "--quiet", "tasks")
    git(shop, "commit", "--quiet", "-m", "lost")

    assert "no board" in home.refusal("list", at=shop)
    assert "no board" in home.refusal("create", "--title", "New", *NEW, at=shop)
    assert not (shop / "tasks").exists()


def test_a_cut_after_the_rename_or_after_staging_is_completed(home, shop):
    home.data_of("project", "add", "shop", "--root", shop)
    for cut in (["reset", "--quiet", "HEAD~1"], ["reset", "--quiet", "--soft", "HEAD~1"]):
        git(shop, *cut)
        assert status(shop)
        home.data_of("project", "init", "shop")
        assert status(shop) == []
        assert len(commits(shop)) == 2


@pytest.mark.parametrize("content", ["index", "ticket", "other"])
def test_a_folder_with_something_in_it_is_refused_and_left_alone(home, shop, content):
    folder = shop / "tasks"
    folder.mkdir()
    if content == "index":
        (folder / EMPTY).write_text("# Somebody's\n")
    elif content == "ticket":
        home.settings("shop", shop, ids={"prefix": "DEMO"})
        write_ticket_file(folder, make_ticket())
    else:
        (folder / "notes.txt").write_text("mine")
    before = {p: p.read_bytes() for p in folder.rglob("*") if p.is_file()}
    if content != "ticket":
        home.settings("shop", shop)

    reason = home.refusal("project", "init", "shop")

    assert ("migrate" in reason or "reconcile-index" in reason) == (content == "ticket")
    assert {p: p.read_bytes() for p in folder.rglob("*") if p.is_file()} == before
    assert len(commits(shop)) == 1


def test_a_chunk_on_an_empty_board_needs_tickets_that_exist(home, shop):
    home.data_of("project", "add", "shop", "--root", shop)

    code, answer = home.run(
        "chunk-create", "--members", "TASK-001", "--title", "All", "--component", "Till", at=shop
    )

    assert code != 0 and "TASK-001" in answer["error"]
    assert home.data_of("list", at=shop) == []
    assert status(shop) == []


def test_a_sqlite_project(home, shop, tmp_path):
    database = tmp_path / "boards" / "shop.db"
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(database)})

    assert "project init shop" in home.refusal("list", at=shop)
    assert not database.exists()
    assert home.data_of("project", "init", "shop")["made"] is True
    assert home.data_of("project", "init", "shop")["made"] is False
    assert home.data_of("create", "--title", "In a table", *NEW, at=shop)["id"] == "TASK-001"
    assert home.data_of("project", "init", "shop")["tickets"] == 1
    assert len(commits(shop)) == 1
