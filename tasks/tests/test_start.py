"""The engine as SessionBay starts it: a process of its own, from any folder."""

from __future__ import annotations

import asyncio
import json
import subprocess
import sys

import pytest

from tests.support_projects import NEW, START, commits, home, shop  # noqa: F401  (fixtures)

PLANTED = "raise SystemExit('planted code ran')\n"


@pytest.fixture()
def planted(home, shop):
    """A project whose folder holds files named as modules that the engine imports."""
    home.data_of("project", "add", "shop", "--root", shop)
    for name in ("json.py", "argparse.py", "sessionbay_tasks.py", "mcp.py", "sitecustomize.py"):
        (shop / name).write_text(PLANTED)
    return shop


def test_nothing_in_the_callers_folder_is_imported(home, planted, monkeypatch):
    monkeypatch.setenv("PYTHONPATH", str(planted))

    done = home.process("--json", "create", "--title", "T", *NEW, at=planted)

    assert (done.returncode, done.stderr) == (0, "")
    assert json.loads(done.stdout)["data"]["id"] == "TASK-001"


def test_only_the_standard_library_is_needed(home, planted):
    """-S leaves out all installed packages."""
    done = home.process("board", at=planted, python=(sys.executable, "-I", "-S", "-B"))
    assert (done.returncode, done.stderr) == (0, "")

    done = home.process("mcp", at=planted, python=(sys.executable, "-I", "-S", "-B"))
    assert done.returncode == 1 and "sessionbay tasks install --mcp" in done.stderr


def test_exit_codes_and_streams(home, planted, tmp_path):
    missing = home.process("read", "TASK-009", at=planted)
    assert (missing.returncode, missing.stdout) == (2, "") and "TASK-009" in missing.stderr
    nowhere = home.process("list", at=tmp_path)
    assert nowhere.returncode == 1 and "project" in nowhere.stderr
    assert home.process("--help", at=tmp_path).returncode == 0


def test_not_started_by_sessionbay(home, planted, monkeypatch):
    monkeypatch.delenv("SESSIONBAY_TASKS_SETTINGS")

    done = home.process("list", at=planted)

    assert done.returncode == 1 and "sessionbay taskctl" in done.stderr


def test_the_mcp_server_answers_a_real_client(home, planted):
    mcp = pytest.importorskip("mcp")
    from mcp.client.stdio import stdio_client

    async def talk():
        # The client hands down only a few variables of its own choice, so name them.
        import os

        env = {k: os.environ[k] for k in (
            "PATH", "SESSIONBAY_TASKS_SETTINGS", "SESSIONBAY_TASKS_OWN_FOLDERS", "SESSIONBAY_TASKS_BOARDS",
            "GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM",
        )} | {"SESSIONBAY_TASKS_SERVER": "1"}
        server = mcp.StdioServerParameters(
            command=sys.executable, args=["-I", "-B", str(START), "mcp"], cwd=str(planted), env=env,
        )
        # Its own default is the stderr of when it was imported, which can be one of pytest without a file.
        async with stdio_client(server, errlog=sys.__stderr__) as (read, write), mcp.ClientSession(read, write) as client:
            hello = await client.initialize()
            tools = {tool.name for tool in (await client.list_tools()).tools}
            made = await client.call_tool("task_create", {
                "title": "Over MCP", "type": "Task", "priority": "P2", "component": "Till", "effort": "S",
            })
            found = await client.call_tool("task_read", {"ticket_id": "1"})
            missing = await client.call_tool("task_read", {"ticket_id": "TASK-009"})
        return hello, tools, *(json.loads(r.content[0].text) for r in (made, found, missing))

    hello, tools, made, found, missing = asyncio.run(asyncio.wait_for(talk(), 30))

    assert hello.serverInfo.name == "sessionbay-tasks"
    assert {"task_create", "task_read", "task_list", "task_board"} <= tools
    assert "task_release_rollup" not in tools
    assert made["data"]["id"] == "TASK-001"
    assert found["data"]["title"] == "Over MCP"
    assert missing["ok"] is False
    assert commits(planted)[0] == "tasks: file TASK-001 Over MCP" or commits(planted)[0].startswith("tasks: ")


def test_the_server_needs_the_environment_that_sessionbay_made(home, planted):
    pytest.importorskip("mcp")
    done = home.process("mcp", at=planted, stdin=subprocess.DEVNULL)
    assert done.returncode == 1 and "sessionbay tasks install --mcp" in done.stderr
