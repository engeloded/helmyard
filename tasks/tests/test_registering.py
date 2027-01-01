"""What ``project init`` and ``project add`` do beside a board that is there, and two projects
with one folder of tickets."""

from __future__ import annotations

import json
import os

import pytest

from sessionbay_tasks import projects
from tests.support import git, make_checkout
from tests.support_import import Shop, board, document, full  # noqa: F401  (fixtures)
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)


def purge(board) -> str:
    """The settings are lost. Returns what they said."""
    text = board.settings.read_text()
    board.settings.unlink()
    return text


# ---------------------------------------------------------------------- init


def test_a_board_that_is_there_is_registered_by_its_settings_file(home, shop):
    settings = {"files": {"folder": "work/items"}, "ids": {"prefix": "SHOP", "width": 4}}
    home.settings("shop", shop, **settings)
    home.data_of("project", "init", "shop")
    home.data_of("create", "--title", "One", *NEW, at=shop)
    home.places.file("shop").unlink()

    home.settings("shop", shop, **settings)
    assert home.data_of("project", "init", "shop") == {
        "name": "shop", "board": str(shop / "work/items"), "made": False, "tickets": 1,
    }
    assert home.data_of("create", "--title", "Two", *NEW, at=shop)["id"] == "SHOP-0002"


def test_one_that_is_not_as_committed(full):
    full.ticket(8)
    assert "not committed" in full.home.refusal("project", "init", "shop")
    full.commit()
    assert full.home.data_of("project", "init", "shop")["tickets"] == 8


def test_one_without_an_index_and_one_with_another_prefix(full, tmp_path):
    git(full.root, "rm", "--quiet", "tasks/INDEX.md")
    git(full.root, "commit", "--quiet", "-m", "x")
    full.home.refusal("project", "init", "shop")

    git(full.root, "revert", "--no-edit", "HEAD")
    raw = json.loads(full.settings.read_text())
    full.settings.write_text(json.dumps(raw | {"ids": {"prefix": "SHOP"}}))
    said = full.home.refusal("project", "init", "shop")
    assert "TASK" in said and "ids.prefix is SHOP" in said


@pytest.mark.parametrize("folder", ["backlog", "todo/old", "_history"])
def test_one_with_a_ticket_where_no_command_looks(full, folder):
    full.write(f"{folder}/TASK-1006-P2-later.md", document(1006))
    full.commit()

    assert f"{folder}/TASK-1006-P2-later.md: has the name of a ticket" in full.home.refusal("project", "init", "shop")


def test_one_of_which_a_part_is_hidden(full):
    git(full.root, "sparse-checkout", "set", "--no-cone", "/*", "!/tasks/todo/TASK-1005*")

    said = full.home.refusal("project", "init", "shop")
    assert "TASK-1005-P2-a-ticket.md" in said and "git sparse-checkout disable" in said
    git(full.root, "sparse-checkout", "disable")
    assert full.home.data_of("project", "init", "shop")["tickets"] == 7
    assert full.run("create", "--title", "x", *NEW)["id"] == "TASK-1006"


def test_the_steps_of_the_refusal_lead_to_a_finished_import(full):
    raw = json.loads(full.settings.read_text())
    full.settings.write_text(json.dumps(raw | {"backend": "sqlite", "sqlite": {"path": str(full.database)}}))
    said = full.home.refusal("project", "init", "shop")
    assert 'say "backend": "files"' in said and "project import shop" in said
    assert not full.database.exists()

    full.settings.write_text(json.dumps(raw | {"backend": "files"}))
    assert full.moved()["tickets"] == 7


def test_a_lost_database_is_put_back(full, tmp_path):
    full.moved()
    full.database.rename(tmp_path / "saved.db")

    assert f"put it back at {full.database}" in full.home.refusal("project", "init", "shop")
    (tmp_path / "saved.db").rename(full.database)
    assert full.run("board")["total"] == 7


# ---------------------------------------------------------------------- add


def _add(board, *more) -> list:
    return ["project", "add", "shop", "--root", str(board.root), *more]


@pytest.mark.parametrize("more", [(), ("--database",)])
def test_add_beside_tickets_leads_to_the_settings_file(full, more):
    text = purge(full)

    said = full.home.refusal(*_add(full, *more))

    assert "holds tickets" in said and str(full.settings) in said and "project init shop" in said
    assert not full.settings.exists() and not full.database.exists()
    full.settings.write_text(text)
    assert full.home.data_of("project", "init", "shop")["tickets"] == 7


@pytest.mark.parametrize("more", [(), ("--database",)])
def test_add_beside_tickets_that_only_the_commit_has(full, more):
    purge(full)
    git(full.root, "sparse-checkout", "set", "--no-cone", "/*", "!/tasks/")
    assert not full.folder.exists()

    assert "holds tickets" in full.home.refusal(*_add(full, *more))
    assert not full.settings.exists()


@pytest.mark.parametrize("more", [(), ("--database",)])
def test_add_beside_another_prefix(home, shop, more):
    path = shop / "tasks/todo/OLD-001-P2-x.md"
    path.parent.mkdir(parents=True)
    path.write_text(document(1))

    assert "OLD-001" in home.refusal("project", "add", "shop", "--root", shop, *more)
    assert not home.places.file("shop").exists()


def test_add_beside_an_index_alone(board):
    purge(board)

    assert "INDEX.md" in board.home.refusal(*_add(board))
    assert not board.settings.exists()
    board.home.data_of(*_add(board, "--database"))
    assert board.run("board")["total"] == 0


def test_add_beside_a_database_at_the_usual_place(home, shop, tmp_path):
    usual = home.places.boards / "shop.db"
    home.data_of("project", "add", "shop", "--root", shop, "--database")
    home.data_of("create", "--title", "x", *NEW, at=shop)
    home.places.file("shop").unlink()

    for more in ((), ("--database", tmp_path / "new.db")):
        said = home.refusal("project", "add", "shop", "--root", shop, *more)
        assert str(usual) in said and not home.places.file("shop").exists()
    home.data_of("project", "add", "shop", "--root", shop, "--database")
    assert home.data_of("board", at=shop)["total"] == 1


@pytest.mark.skipif(os.geteuid() == 0, reason="root reads everything")
@pytest.mark.parametrize("more", [(), ("--database",)])
def test_add_beside_a_folder_that_cannot_be_read(board, more):
    purge(board)
    closed = board.folder / "todo"
    closed.mkdir(exist_ok=True)
    closed.chmod(0)
    try:
        assert "cannot tell whether" in board.home.refusal(*_add(board, *more))
    finally:
        closed.chmod(0o755)
    assert not board.settings.exists()


@pytest.mark.parametrize("folder", ["tasks", "work/items"])
@pytest.mark.parametrize("back", [False, True])
def test_settings_lost_after_a_move(home, shop, folder, back):
    """The store that was left is older. ``add`` never goes on with it."""
    home.settings("shop", shop, files={"folder": folder})
    home.data_of("project", "init", "shop")
    home.data_of("create", "--title", "One", *NEW, at=shop)
    for more in ([], ["--undo"])[: 2 if back else 1]:
        assert home.data_of("project", "import", "shop", "--apply", *more)["applied"]
    home.data_of("create", "--title", "Two", *NEW, at=shop)
    file = home.places.file("shop")
    text = file.read_text()
    file.unlink()

    home.refusal("project", "add", "shop", "--root", shop)
    if folder == "tasks" or back:
        home.refusal("project", "add", "shop", "--root", shop, "--database")
    assert not file.exists()
    file.write_text(text)
    assert home.data_of("board", at=shop)["total"] == 2


def test_adopt_is_the_owners_word_beside_files(full):
    full.moved()
    full.run("create", "--title", "x", *NEW)
    purge(full)

    full.home.data_of(*_add(full, "--database", "--adopt"))
    assert full.run("board")["total"] == 8


# ---------------------------------------------------------------------- one folder, two projects


@pytest.fixture()
def nested(tmp_path):
    root = make_checkout(tmp_path / "all", branch="main")
    (root / "service").mkdir()
    return root


OUTER = {"files": {"folder": "service/tasks"}}


@pytest.mark.parametrize("first", ["outer", "inner"])
@pytest.mark.parametrize("moved", [False, True])
def test_two_projects_with_one_folder(home, nested, tmp_path, first, moved):
    roots = {"outer": (nested, OUTER), "inner": (nested / "service", {})}
    second = "inner" if first == "outer" else "outer"
    home.settings(first, roots[first][0], **roots[first][1])
    home.data_of("project", "init", first)
    home.data_of("create", "--title", "x", *NEW, at=roots[first][0])
    if moved:
        assert home.data_of("project", "import", first, "--apply")["applied"]

    if second == "inner":
        home.refusal("project", "add", second, "--root", roots[second][0])
        assert not home.places.file(second).exists()
        assert home.data_of("board", at=roots[first][0])["total"] == 1
    home.settings(second, roots[second][0], **roots[second][1])
    assert "have the same folder of tickets" in home.refusal("project", "init", second)
    home.places.file(second).unlink()
    assert home.data_of("board", at=roots[first][0])["total"] == 1


def test_two_projects_whose_folder_is_not_there(home, nested):
    home.settings("outer", nested, **OUTER)
    home.settings("inner", nested / "service")

    assert "have the same folder of tickets" in home.refusal("board", at=nested)


def test_two_databases_do_not_share_a_folder_that_none_uses(home, nested, tmp_path):
    for name, root, more in (("outer", nested, OUTER), ("inner", nested / "service", {})):
        home.settings(name, root, backend="sqlite", sqlite={"path": str(tmp_path / f"{name}.db")}, **more)
        home.data_of("project", "init", name)

    assert home.data_of("board", at=nested)["total"] == 0


def test_a_way_back_that_would_make_a_twin(home, nested, tmp_path):
    home.settings("outer", nested, **OUTER)
    home.data_of("project", "init", "outer")
    assert home.data_of("project", "import", "outer", "--apply")["applied"]
    home.settings("inner", nested / "service", backend="sqlite", sqlite={"path": str(tmp_path / "i.db")})
    home.data_of("project", "init", "inner")

    assert "have the same folder of tickets" in home.refusal("project", "import", "outer", "--undo", "--apply")
    assert home.data_of("board", at=nested)["total"] == 0


def test_an_add_that_was_cut_off_is_no_way_around(home, nested, monkeypatch):
    def cut(*_args, **_more):
        raise OSError("cut")

    with monkeypatch.context() as patch:
        patch.setattr(projects, "init_board", cut)
        home.refusal("project", "add", "inner", "--root", nested / "service")
    assert home.places.file("inner").exists()
    home.settings("outer", nested, **OUTER)

    assert "have the same folder" in home.refusal("project", "init", "outer")
