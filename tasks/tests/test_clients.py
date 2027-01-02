"""Several programs on one database: commands and an MCP server, each a process of its own."""

from __future__ import annotations

import io
import json
import multiprocessing
import os
from contextlib import redirect_stdout

import pytest

from sessionbay_tasks import cli, projects
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)

SPAWN = multiprocessing.get_context("spawn")
WAIT_SECONDS = 60


@pytest.fixture()
def database(home, shop):
    home.data_of("project", "add", "shop", "--root", shop, "--database")


def _run(target, environment: dict, at: str, arguments: tuple, barrier, out) -> None:
    try:
        os.environ.update(environment)
        os.chdir(at)
        out.put(target(barrier, *arguments))
    except BaseException as exc:  # told by the test itself
        out.put(f"{arguments}: {type(exc).__name__}: {exc}")


def together(shop, target, *arguments: tuple) -> list:
    """What *target* answers in a process for each of the *arguments*, all started at once."""
    environment = {
        name: os.environ[name]
        for name in (projects.SETTINGS_ENV, projects.OWN_FOLDERS_ENV, projects.BOARDS_ENV)
    }
    barrier, out = SPAWN.Barrier(len(arguments)), SPAWN.Queue()
    processes = [
        SPAWN.Process(target=_run, args=(target, environment, str(shop), more, barrier, out), daemon=True)
        for more in arguments
    ]
    for process in processes:
        process.start()
    answers = [out.get(timeout=WAIT_SECONDS) for _process in processes]
    for process in processes:
        process.join(WAIT_SECONDS)
    return answers


def command(*args: str) -> tuple[int, dict]:
    said = io.StringIO()
    with redirect_stdout(said):
        code = cli.main(["--json", *args])
    return code, json.loads(said.getvalue())


class Commands:
    @staticmethod
    def _data(*args: str):
        code, answer = command(*args)
        assert code == 0, answer
        return answer["data"]

    def create(self, title: str) -> dict:
        return self._data("create", "--title", title, *NEW)

    def update(self, ticket: str, component: str) -> dict:
        return self._data("update", ticket, "--component", component)

    def read(self, ticket: str) -> dict:
        (found,) = [t for t in self._data("board-snapshot")["tickets"] if t["id"] == ticket]
        return found


class Server:
    def __init__(self) -> None:
        from sessionbay_tasks import mcp_server

        found = []
        mcp_server.serve = lambda *parts: found.append(mcp_server.TaskTools(*parts))
        os.environ[projects.SERVER_ENV] = "1"
        assert cli.main(["mcp"]) == 0
        (self._tools,) = found

    def _data(self, name: str, **arguments):
        answer = json.loads(self._tools.call(name, arguments)[0].text)
        assert answer["ok"], answer
        return answer["data"]

    def create(self, title: str) -> dict:
        return self._data(
            "task_create", title=title, type="Task", priority="P2", component="Till", effort="S"
        )

    def update(self, ticket: str, component: str) -> dict:
        return self._data("task_update", ticket_id=ticket, component=component)

    def read(self, ticket: str) -> dict:
        return self._data("task_read", ticket_id=ticket)


def _three_tickets(barrier, kind: str, name: str) -> list[str]:
    """Makes three tickets, changes each, and reads it again."""
    client = Server() if kind == "server" else Commands()
    barrier.wait(WAIT_SECONDS)
    made = []
    for title in (f"{name}{number}" for number in range(3)):
        ticket = client.create(title)["id"]
        client.update(ticket, title)
        seen = client.read(ticket)
        assert seen["component"] == title and f"| {title} " in seen.get("body", f"| {title} ")  # a server gives no table
        made.append(ticket)
    return made


def test_commands_and_a_server_work_on_one_board_at_once(home, shop, database):
    pytest.importorskip("mcp")

    answers = together(shop, _three_tickets, ("command", "A"), ("command", "B"), ("server", "C"))

    assert all(isinstance(made, list) for made in answers), answers
    assert sorted(sum(answers, [])) == [f"TASK-{number:03d}" for number in range(1, 10)]
    tickets = home.data_of("board-snapshot", at=shop)["tickets"]
    assert sorted(t["title"] for t in tickets) == [f"{name}{n}" for name in "ABC" for n in range(3)]
    assert all(t["component"] == t["title"] for t in tickets)
    assert home.data_of("validate", at=shop)["errors"] == []


def _update(barrier, *change: str) -> tuple[int, dict]:
    barrier.wait(WAIT_SECONDS)
    return command("update", "1", *change)


def test_two_changes_of_different_fields_both_stay(home, shop, database):
    home.data_of("create", "--title", "One", *NEW, at=shop)
    done = together(shop, _update, ("--component", "Shelf"), ("--priority", "P0"))
    assert [code for code, _answer in done] == [0, 0]
    ticket = home.data_of("read", "1", at=shop)
    assert (ticket["component"], ticket["priority"]) == ("Shelf", "P0")


def test_of_two_changes_with_one_revision_one_is_written(home, shop, database):
    revision = home.data_of("create", "--title", "One", *NEW, at=shop)["revision"]
    given = ("--if-revision", revision)
    done = together(shop, _update, ("--body", "left", *given), ("--body", "right", *given))
    (code, won), (lost_code, lost) = sorted(done, key=lambda answer: answer[0])
    assert code == 0 and lost_code != 0 and revision in lost["error"]
    assert home.data_of("read", "1", at=shop) == won["data"]
