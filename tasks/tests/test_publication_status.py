"""What people, scripts and agents are told of a published board."""

from __future__ import annotations

import json

import pytest

from sessionbay_tasks import cli, publishing
from sessionbay_tasks.mcp_server import TaskTools
from sessionbay_tasks.projects import Registry
from tests.support_publish import home, make_remote, published, run_git, shop  # noqa: F401  (fixtures)


@pytest.fixture()
def board(published):  # noqa: F811
    published.first = published.ticket("One")
    published.on()
    return published


def text(board, capsys, *args: str) -> str:
    capsys.readouterr()
    cli.main(["--project", "shop", *args])
    return capsys.readouterr().out


def tools(board) -> TaskTools:
    return TaskTools(Registry.read(board.home.places).projects["shop"], board.open)


def ask(board, name: str, **args):
    return json.loads(tools(board).call(name, args)[0].text)["data"]


def test_what_waits_and_what_has_arrived(board, capsys):
    two = board.ticket("Two")
    board.open().update(board.first.id, body="Other.")
    board.open().update(board.first.id, body="Another.")

    code, answer = board.home.run("--project", "shop", "publication")
    data = answer["data"]
    assert (code, data["state"], data["waiting"], data["whole_board_waits"]) == (0, "pending", 3, False)
    shown = {one["ticket_id"]: (one["confirmed_revision"], one["revision"]) for one in data["tickets"]}
    newest = board.open().read(board.first.id).revision
    assert shown[two.id][0] is None
    assert shown[board.first.id][1] == newest and shown[board.first.id][0] not in (None, newest)
    assert data["confirmed"]["commit"] == board.tip()
    assert ask(board, "task_publication") == data
    said = text(board, capsys, "publication")
    assert "pending" in said and "3 change(s)" in said and f"{two.id}" in said

    assert board.home.run("--project", "shop", "publish")[0] == 0
    assert "current" in text(board, capsys, "publication")


def test_not_published_and_a_board_of_files(published, shop, capsys):  # noqa: F811
    assert published.home.data_of("--project", "shop", "publication") == {"state": "off", "reason": None}
    assert "publication" not in ask_to_write(published)
    assert text(published, capsys, "publication") == "not published\n"
    code, answer = published.home.run("--project", "shop", "publish")
    assert code == 1 and "is not published" in answer["error"]


def ask_to_write(board) -> dict:
    return ask(board, "task_create", title="By an agent", type="Task", priority="P2", component="Till", effort="S")


def test_a_write_tells_of_the_failure_before_it(board, capsys):
    assert ask_to_write(board)["publication"] == {"state": "pending", "reason": None}
    board.outage()
    board.run_pass()
    assert ask_to_write(board)["publication"]["state"] == "failing"
    capsys.readouterr()
    assert cli.main(["--json", "--project", "shop", "update", board.first.id, "--priority", "P0"]) == 0
    told = capsys.readouterr()
    assert "note: publishing is failing" in told.err
    assert "publication" not in json.loads(told.out)["data"]


def test_a_write_that_works_says_nothing(board, capsys):
    capsys.readouterr()
    cli.main(["--project", "shop", "update", board.first.id, "--priority", "P0"])
    assert capsys.readouterr().err == ""


def test_publish_now_and_its_exit_code(board):
    board.ticket("Two")
    board.outage()
    code, answer = board.home.run("--project", "shop", "publish")
    assert (code, answer["data"]["state"]) == (1, "failing")
    board.back()
    board.foreign()
    code, answer = board.home.run("--project", "shop", "publish")
    assert (code, answer["data"]["state"]) == (1, "stopped")
    assert "sessionbay taskctl project publish shop" in answer["data"]["reason"]


def test_after_an_acceptance_without_a_pass(board, monkeypatch):
    with monkeypatch.context() as patch:
        patch.setattr(publishing, "run_pass", lambda _backend: None)
        code, answer = board.publish(onto=board.tip())
    data = answer["data"]["publication"]
    assert (code, data["state"], data["whole_board_waits"], data["waiting"]) == (1, "pending", True, 1)
    assert data["confirmed"]


def test_the_texts_of_the_commands(board, capsys):
    board.ticket("Two")
    said = text(board, capsys, "publish")
    assert "current" in said and "confirmed" in said
    capsys.readouterr()
    cli.main(["project", "publish", "shop"])
    said = capsys.readouterr().out
    assert "there now" in said and "Nothing was changed" in said and "--apply" in said
    cli.main(["project", "publish", "shop", "--off"])
    assert "--off --apply" in capsys.readouterr().out
    cli.main(["project", "publish", "shop", "--off", "--apply"])
    assert "start an MCP server that runs again" in capsys.readouterr().out


def test_two_projects_on_one_branch(board, tmp_path):
    other = tmp_path / "other"
    other.mkdir()
    board.home.data_of("project", "add", "other", "--root", other, "--prefix", "OTH", "--database")
    code, answer = board.home.run(
        "project", "publish", "other", "--remote", board.remote, "--private", "--onto", board.tip(), "--apply"
    )
    assert code == 1 and "same branch of one repository" in answer["error"]
    assert board.home.run("project", "publish", "other", "--remote", board.remote, "--private", "--branch", "other",
                          "--onto", "none", "--apply")[0] == 0


def test_a_place_that_is_sessionbays_own(published):  # noqa: F811
    published.ticket()
    inside = published.home.data / "x.git"
    make_remote(inside)
    code, answer = published.publish("--remote", inside, "--private", onto="none")
    assert code == 1 and "SessionBay's own folder" in answer["error"]


def test_a_write_over_mcp_tells_that_the_backup_failed(published):
    published.path.with_name("shop.backups").write_text("in the way")
    assert "daily backup" in ask_to_write(published)["backup"]
    published.path.with_name("shop.backups").unlink()
    assert "backup" not in ask_to_write(published)
