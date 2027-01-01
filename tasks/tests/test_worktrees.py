"""Which project a folder belongs to when a repository has several worktrees."""

from __future__ import annotations

import os
from pathlib import Path

import pytest

from sessionbay_tasks import git as engine_git
from tests.support import make_checkout
from tests.support_projects import NEW, commits, git, home, shop  # noqa: F401  (fixtures)

VARIABLE = "SESSIONBAY_TASKS_PROJECT"


def worktree(repo: Path, path: Path, branch: str = "work") -> Path:
    git(repo, "worktree", "add", "--quiet", "-b", branch, str(path))
    return path


def commit(repo: Path, *files: str) -> None:
    for name in files:
        (repo / name).parent.mkdir(parents=True, exist_ok=True)
        (repo / name).write_text("x")
    git(repo, "add", "-A")
    git(repo, "commit", "--quiet", "-m", "more")


def add(home, name: str, root: Path, *more: str) -> None:
    home.data_of("project", "add", name, "--root", root, "--prefix", name.upper(), "--database", *more)


def which(home, at: Path, *args: str) -> str:
    return home.data_of(*args, "create", "--title", "Which", *NEW, at=at)["id"].split("-")[0]


# ---------------------------------------------------------------------- the folder


def test_a_worktree_inside_another_projects_folder_belongs_to_its_own(home, shop, tmp_path):
    outer = make_checkout(tmp_path / "outer", branch="main")
    add(home, "outer", outer)
    add(home, "shop", shop)

    inside = worktree(shop, outer / "deep" / "shop-work")
    beside = worktree(shop, tmp_path / "beside", "beside")
    own = worktree(shop, shop / ".worktrees" / "own", "own")
    (inside / "src").mkdir()

    for at in (shop, inside, inside / "src", beside, own):
        assert which(home, at) == "SHOP"
    assert which(home, outer / "deep") == "OUTER"
    # One board, whoever writes.
    assert len(home.data_of("list", at=beside)) == 5


def test_a_board_of_files_is_found_from_a_worktree_too(home, shop, tmp_path):
    home.data_of("project", "add", "shop", "--root", shop)
    beside = worktree(shop, tmp_path / "beside")

    assert home.data_of("create", "--title", "One", *NEW, at=beside)["id"] == "TASK-001"

    assert len(commits(shop)) == 3 and len(commits(beside)) == 2
    assert [t["title"] for t in home.data_of("list", at=beside)] == ["One"]


def test_two_projects_in_one_repository(home, shop, tmp_path):
    commit(shop, "web/a", "api/a")
    add(home, "web", shop / "web")
    add(home, "api", shop / "api")
    beside = worktree(shop, tmp_path / "beside")
    commit(beside, "api/only/here", "docs/a")

    assert which(home, beside / "web") == "WEB"
    assert which(home, beside / "api" / "only") == "API"
    assert "no project" in home.refusal("list", at=beside / "docs")
    assert "no project" in home.refusal("list", at=beside)


def test_a_root_that_the_main_checkout_lacks_is_not_replaced_by_an_outer_one(home, shop, tmp_path, monkeypatch):
    commit(shop, "inner/a")
    add(home, "outer", shop)
    add(home, "inner", shop / "inner")
    beside = worktree(shop, tmp_path / "beside")
    git(shop, "rm", "-r", "--quiet", "inner")
    git(shop, "commit", "--quiet", "-m", "gone here")
    assert not (shop / "inner").exists()

    assert "does not exist" in home.refusal("list", at=beside / "inner")
    monkeypatch.setenv(VARIABLE, "outer")
    assert "project inner" in home.refusal("list", at=beside / "inner")
    assert which(home, beside) == "OUTER"


@pytest.mark.parametrize("instead", ["link", "sibling", "repository"])
def test_a_root_that_another_branch_leads_away_is_not_replaced_by_an_outer_one(
    home, shop, tmp_path, monkeypatch, instead
):
    commit(shop, "inner/a", "sibling/a")
    add(home, "outer", shop)
    add(home, "inner", shop / "inner")
    beside = worktree(shop, tmp_path / "beside")
    git(shop, "rm", "-r", "--quiet", "inner")
    if instead == "link":
        (tmp_path / "far").mkdir()
        (shop / "inner").symlink_to(tmp_path / "far")
    elif instead == "sibling":
        (shop / "inner").symlink_to("sibling")
    else:
        make_checkout(shop / "inner", branch="main")

    assert f"root {shop / 'inner'}" in home.refusal("create", "--title", "x", *NEW, at=beside / "inner")
    monkeypatch.setenv(VARIABLE, "outer")
    assert "inner" in home.refusal("create", "--title", "x", *NEW, at=beside / "inner")
    assert home.data_of("list", at=beside) == []


def test_a_broken_repository_of_another_project_stops_no_named_one(home, shop, tmp_path):
    other = make_checkout(tmp_path / "other", branch="main")
    add(home, "shop", shop)
    add(home, "other", other)
    (other / ".git" / "HEAD").write_text("broken")
    assert which(home, tmp_path, "--project", "shop") == "SHOP"


def test_a_moved_repository_gets_no_second_project_before_its_repair(home, shop, tmp_path):
    beside = worktree(shop, tmp_path / "beside")
    home.settings("work", beside, backend="sqlite", sqlite={"path": str(tmp_path / "work.db")})
    home.data_of("project", "init", "work")
    moved = tmp_path / "moved"
    shop.rename(moved)

    assert "cannot tell the state" in home.refusal("project", "add", "shop", "--root", moved, "--database")
    git(moved, "worktree", "repair", str(beside))
    assert which(home, moved) == "TASK"


@pytest.mark.parametrize("store", ["store", "store/.git"])
def test_a_git_folder_that_is_kept_apart(home, shop, tmp_path, store):
    apart = tmp_path / "apart"
    (tmp_path / store).parent.mkdir(exist_ok=True)
    git(tmp_path, "init", "--quiet", f"--separate-git-dir={tmp_path / store}", str(apart))
    git(apart, "config", "user.email", "test@example.com")
    git(apart, "config", "user.name", "Test")
    commit(apart, "a")
    beside = worktree(apart, tmp_path / "beside")

    assert "main checkout" in home.refusal("project", "add", "shop", "--root", beside, "--database")
    path = apart / "a.db"
    home.settings("shop", beside, backend="sqlite", sqlite={"path": str(path)})
    assert "a worktree of the project" in home.refusal("project", "init", "shop")
    assert not path.exists()
    home.places.file("shop").unlink()
    add(home, "shop", apart)
    assert which(home, beside) == "SHOP"


@pytest.mark.parametrize("name", ["two\nlines", "two\ndetached"])
def test_a_worktree_with_a_line_break_in_its_path(home, shop, tmp_path, name):
    odd = worktree(shop, tmp_path / name)
    refusal = home.refusal("project", "add", "shop", "--root", shop, "--database", odd / "a.db")
    assert "a worktree of the project" in refusal and not (odd / "a.db").exists()

    add(home, "shop", shop)  # it is in nobody's way
    assert which(home, shop) == which(home, odd) == "SHOP"


def test_a_database_in_a_repository_inside_a_worktree(home, shop, tmp_path):
    beside = worktree(shop, tmp_path / "beside")
    inner = make_checkout(beside / "inner", branch="main")
    refusal = home.refusal("project", "add", "shop", "--root", shop, "--database", inner / "a.db")
    assert f"in {beside}, a worktree" in refusal


def test_a_bare_repository_with_worktrees(home, shop, tmp_path):
    bare = tmp_path / "bare.git"
    git(tmp_path, "clone", "--quiet", "--bare", str(shop), str(bare))
    one, two = worktree(bare, tmp_path / "one", "one"), worktree(bare, tmp_path / "two", "two")
    add(home, "shop", one)

    assert which(home, two) == "SHOP"
    for inside in (bare, bare / "objects"):
        assert "no project" in home.refusal("list", at=inside)


def test_a_caller_in_the_git_folder_is_in_the_project_around_it(home, shop):
    add(home, "shop", shop)
    assert which(home, shop / ".git" / "refs") == "SHOP"


def test_without_a_repository_git_is_not_started(home, tmp_path, monkeypatch):
    plain = tmp_path / "plain"
    (plain / "deep").mkdir(parents=True)
    monkeypatch.setenv("PATH", str(tmp_path / "nothing"))

    add(home, "plain", plain)
    assert which(home, plain / "deep") == "PLAIN"


def test_a_repository_that_git_cannot_read_is_an_error(home, shop, tmp_path, monkeypatch):
    add(home, "shop", shop)
    path = os.environ["PATH"]
    monkeypatch.setenv("PATH", str(tmp_path / "nothing"))
    assert "cannot run git" in home.refusal("list", at=shop)

    monkeypatch.setenv("PATH", path)
    (shop / ".git" / "HEAD").write_text("broken")
    assert "cannot tell the state" in home.refusal("list", at=shop)


def test_variables_of_a_hook_do_not_lead_elsewhere(home, shop, tmp_path, monkeypatch):
    other = make_checkout(tmp_path / "other", branch="main")
    add(home, "shop", shop)
    add(home, "other", other)
    monkeypatch.setenv("GIT_DIR", str(other / ".git"))
    monkeypatch.setenv("GIT_WORK_TREE", str(other))

    monkeypatch.chdir(shop)
    assert home.data_of("create", "--title", "x", *NEW, at=shop)["id"] == "SHOP-001"


def test_repositories_are_told_apart(shop, tmp_path):
    beside = worktree(shop, tmp_path / "beside")
    store = tmp_path / "store"
    apart = tmp_path / "apart"
    git(tmp_path, "init", "--quiet", f"--separate-git-dir={store}", str(apart))

    main, other = engine_git.repository(shop / "not" / "there"), engine_git.repository(beside)
    assert (main.common, main.top, main.linked) == (shop / ".git", shop, False)
    assert (other.common, other.top, other.linked) == (shop / ".git", beside, True)
    assert engine_git.main_checkout(other) == shop
    assert engine_git.repository(tmp_path) is None
    split = engine_git.repository(apart)
    assert (split.common, split.top, split.linked) == (store, apart, False)


# ---------------------------------------------------------------------- the variable


def test_a_variable_counts_where_the_folder_does_not_disagree(home, shop, tmp_path, monkeypatch):
    other = make_checkout(tmp_path / "other", branch="main")
    add(home, "shop", shop)
    add(home, "other", other)
    beside = worktree(shop, tmp_path / "beside")
    monkeypatch.setenv(VARIABLE, "shop")

    for at in (tmp_path, shop, beside):
        assert which(home, at) == "SHOP"
    assert "--project" in home.refusal("create", "--title", "x", *NEW, at=other)
    assert home.data_of("--project", "other", "list", at=other) == []
    assert which(home, shop, "--project", "other") == "OTHER"
    home.places.file("broken").write_text("{")
    assert which(home, shop) == "SHOP"
    monkeypatch.setenv(VARIABLE, "nothing")
    assert "no project 'nothing'" in home.refusal("list", at=shop)


# ---------------------------------------------------------------------- adding


def test_a_worktree_is_no_project_of_its_own(home, shop, tmp_path):
    beside = worktree(shop, tmp_path / "beside")

    # From outside any repository, too: it is about the root.
    for at in (tmp_path, beside):
        assert f"--root {shop}" in home.refusal("project", "add", "work", "--root", beside, "--database", at=at)
    add(home, "shop", shop)
    refusal = home.refusal("project", "add", "work", "--root", beside, "--database")
    assert "two worktrees" in refusal and "shop" in refusal
    assert [path.name for path in home.places.settings.iterdir()] == ["shop.json"]
    assert [path.name for path in home.places.boards.iterdir()] == ["shop.db"]


def test_two_files_for_one_folder_are_refused_at_every_use(home, shop, tmp_path):
    beside = worktree(shop, tmp_path / "beside")
    add(home, "shop", shop)
    home.settings("work", beside, backend="sqlite", sqlite={"path": str(tmp_path / "work.db")})

    for args in (["list"], ["--project", "shop", "list"], ["project", "init", "work"]):
        for at in (tmp_path, shop, beside):
            if args == ["list"] and at == tmp_path:
                continue
            assert "two worktrees" in home.refusal(*args, at=at)
    assert not (tmp_path / "work.db").exists()


def test_a_worktree_written_by_hand_can_be_the_only_one(home, shop, tmp_path):
    beside = worktree(shop, tmp_path / "beside")
    home.settings("work", beside, backend="sqlite", sqlite={"path": str(tmp_path / "work.db")})
    home.data_of("project", "init", "work")
    assert which(home, shop) == "TASK"


@pytest.mark.parametrize("inside", ["", "objects"])
def test_a_git_folder_is_no_root(home, shop, tmp_path, inside):
    bare = tmp_path / "bare.git"
    git(tmp_path, "clone", "--quiet", "--bare", str(shop), str(bare))
    linked = worktree(bare, tmp_path / "linked")
    database = linked / "shop.db"

    refusal = home.refusal("project", "add", "shop", "--root", bare / inside, "--database", str(database))
    assert "inside a Git folder" in refusal
    home.settings("shop", bare / inside, backend="sqlite", sqlite={"path": str(database)})
    assert "inside a Git folder" in home.refusal("project", "init", "shop")
    assert not database.exists()


def test_the_contract_is_read_from_the_root_and_not_from_the_worktree(home, shop, tmp_path):
    (shop / "contract.json").write_text('{"version": 1, "foods": ["orange"]}')
    git(shop, "add", "-A")
    git(shop, "commit", "--quiet", "-m", "contract")
    beside = worktree(shop, tmp_path / "beside")
    (beside / "contract.json").write_text('{"version": 1, "foods": ["apple"]}')
    home.settings(
        "shop", shop, backend="sqlite", sqlite={"path": str(tmp_path / "a.db")},
        labels={"contract": "contract.json", "axes": [{"name": "food", "contract_key": "foods"}]},
        test_labels={"axis": "test", "command": ["sh", "./tests.sh"]},
    )
    for folder, domain in ((shop, "till"), (beside, "wrong")):
        (folder / "tests.sh").write_text(f"""echo '{{"domains": ["{domain}"], "components": {{}}}}'\n""")
    home.data_of("project", "init", "shop")

    home.data_of("create", "--title", "x", *NEW, "--labels", "food:orange,test:till", at=beside)
    assert "apple" in home.refusal("create", "--title", "x", *NEW, "--labels", "food:apple", at=beside)
    assert "wrong" in home.refusal("create", "--title", "x", *NEW, "--labels", "test:wrong", at=beside)
