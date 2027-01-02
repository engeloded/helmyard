from __future__ import annotations

import json
from pathlib import Path

import pytest

from sessionbay_tasks import cli
from tests.support import files_backend, make_ticket, use_board, write_ticket_file
from tests.support_mcp import call_tool, result_data, use_tools


@pytest.fixture()
def shared_backend(tasks_dir: Path, checkout: Path):
    return files_backend(tasks_dir, checkout=checkout, today="2026-06-27")


def _cli_data(argv, tasks_dir, checkout, capsys, monkeypatch):
    use_board(monkeypatch, tasks_dir, checkout)
    cli.main(["--json", *argv])
    parsed = json.loads(capsys.readouterr().out)
    assert parsed["ok"] is True, f"the command line returned an error: {parsed}"
    return parsed["data"]


def test_contract_next_number(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """next_number over an empty backend is identical via MCP and CLI."""

    # MCP path
    use_tools(shared_backend)
    mcp_result = call_tool("task_next_number", {})
    mcp_data = result_data(mcp_result)

    cli_data = _cli_data(["next-number"], tasks_dir, checkout, capsys, monkeypatch)

    assert mcp_data == cli_data, (
        f"MCP and CLI disagree on next_number: {mcp_data!r} vs {cli_data!r}"
    )


def test_contract_list(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """Listing tickets via MCP and CLI returns identical results."""

    # Pre-populate
    for n in (1, 2, 3):
        write_ticket_file(tasks_dir, make_ticket(number=n))

    # MCP
    use_tools(shared_backend)
    mcp_result = call_tool("task_list", {
        "include_archived": False,
        "detail": "full",
        "limit": 100,
    })
    mcp_data = result_data(mcp_result)["items"]

    # CLI
    cli_data = _cli_data(["list"], tasks_dir, checkout, capsys, monkeypatch)

    # Strip body (it's long and not identity-relevant for comparison)
    def _strip_body(tickets):
        return [{k: v for k, v in t.items() if k not in ("body", "text")} for t in tickets]

    assert _strip_body(mcp_data) == _strip_body(cli_data), (
        f"MCP and CLI disagree on list:\nMCP: {mcp_data}\nCLI: {cli_data}"
    )


def test_contract_read_after_create(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """Reading a ticket via MCP and CLI yields the same ticket fields."""

    # Create a ticket via the backend directly (shared)
    ticket = make_ticket(number=42, title="Contract ticket")
    write_ticket_file(tasks_dir, ticket)

    # MCP read
    use_tools(shared_backend)
    mcp_result = call_tool("task_read", {"ticket_id": "DEMO-042"})
    mcp_data = result_data(mcp_result)

    # CLI read
    cli_data = _cli_data(["read", "DEMO-042"], tasks_dir, checkout, capsys, monkeypatch)

    # Compare all non-body fields
    for key in ("id", "title", "type", "priority", "status", "component",
                "depends_on", "effort", "related"):
        assert mcp_data[key] == cli_data[key], (
            f"Field {key!r} differs: MCP={mcp_data[key]!r} CLI={cli_data[key]!r}"
        )


def test_contract_search(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """Search results are identical via MCP and CLI."""

    write_ticket_file(tasks_dir, make_ticket(number=1, title="Alpha feature"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="Beta feature"))
    write_ticket_file(tasks_dir, make_ticket(number=3, title="Gamma fix"))

    # MCP
    use_tools(shared_backend)
    mcp_result = call_tool("task_search", {
        "term": "feature",
        "include_archived": True,
    })
    mcp_data = result_data(mcp_result)

    # CLI (default include-archived)
    cli_data = _cli_data(["search", "feature"], tasks_dir, checkout, capsys, monkeypatch)

    mcp_ids = sorted(t["id"] for t in mcp_data["items"])
    cli_ids = sorted(t["id"] for t in cli_data)
    assert mcp_ids == cli_ids, f"Search ids differ: MCP={mcp_ids} CLI={cli_ids}"


def test_contract_deps(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """deps() result is identical via MCP and CLI."""

    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    # MCP
    use_tools(shared_backend)
    mcp_result = call_tool("task_deps", {"ticket_id": "DEMO-001"})
    mcp_data = result_data(mcp_result)

    # CLI
    cli_data = _cli_data(["deps", "DEMO-001"], tasks_dir, checkout, capsys, monkeypatch)

    mcp_depended_ids = sorted(t["id"] for t in mcp_data["depended_on_by"])
    cli_depended_ids = sorted(t["id"] for t in cli_data["depended_on_by"])
    assert mcp_depended_ids == cli_depended_ids


def _strip_body_nodes_edges(data):
    """Strip ticket bodies from graph nodes so comparison focuses on shape."""
    nodes = [{k: v for k, v in t.items() if k not in ("body", "text")} for t in data["nodes"]]
    return {"nodes": sorted(nodes, key=lambda t: t["id"]),
            "edges": sorted((e["from"], e["to"]) for e in data["edges"])}


def test_contract_graph_whole_board(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """graph() over the whole board is identical via MCP and CLI."""

    # Multi-hop chain + diamond so the closure is non-trivial.
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-001",)))
    write_ticket_file(tasks_dir, make_ticket(number=4, depends_on=("DEMO-002", "DEMO-003")))

    # MCP
    use_tools(shared_backend)
    mcp_result = call_tool("task_graph", {
        "detail": "full", "limit": 100,
    })
    mcp_data = result_data(mcp_result)

    # CLI
    cli_data = _cli_data(["graph"], tasks_dir, checkout, capsys, monkeypatch)

    assert _strip_body_nodes_edges(mcp_data) == _strip_body_nodes_edges(cli_data), (
        f"MCP and CLI disagree on whole-board graph:\n"
        f"MCP: {mcp_data}\nCLI: {cli_data}"
    )


def test_contract_graph_rooted_closure(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """graph(roots=[id]) closure is identical via MCP and CLI."""

    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-002",)))

    # MCP: single-root convenience (ticket_id arg).
    use_tools(shared_backend)
    mcp_result = call_tool("task_graph", {
        "ticket_id": "DEMO-003",
        "direction": "depends_on",
        "detail": "full",
        "limit": 100,
    })
    mcp_data = result_data(mcp_result)

    # CLI: --root + --direction.
    cli_data = _cli_data(
        ["graph", "--root", "DEMO-003", "--direction", "depends_on"],
        tasks_dir, checkout, capsys, monkeypatch,
    )

    assert _strip_body_nodes_edges(mcp_data) == _strip_body_nodes_edges(cli_data), (
        f"MCP and CLI disagree on rooted closure:\n"
        f"MCP: {mcp_data}\nCLI: {cli_data}"
    )


def test_contract_graph_direction_parity(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """graph(direction=depended_on_by) is identical via MCP and CLI."""

    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-002",)))

    use_tools(shared_backend)
    mcp_result = call_tool("task_graph", {
        "roots": ["DEMO-001"],
        "direction": "depended_on_by",
        "detail": "full",
        "limit": 100,
    })
    mcp_data = result_data(mcp_result)

    cli_data = _cli_data(
        ["graph", "--root", "DEMO-001", "--direction", "depended_on_by"],
        tasks_dir, checkout, capsys, monkeypatch,
    )

    assert _strip_body_nodes_edges(mcp_data) == _strip_body_nodes_edges(cli_data)


def test_contract_board(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """board() aggregation is identical via MCP and CLI."""

    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))

    use_tools(shared_backend)
    mcp_result = call_tool("task_board", {})
    mcp_data = result_data(mcp_result)

    cli_data = _cli_data(["board"], tasks_dir, checkout, capsys, monkeypatch)

    assert mcp_data == cli_data, (
        f"MCP and CLI disagree on board:\nMCP: {mcp_data}\nCLI: {cli_data}"
    )


def test_contract_validate(shared_backend, tasks_dir, checkout, capsys, monkeypatch):
    """validate() result is identical via MCP and CLI (same violations)."""

    # A dangling dep produces a deterministic fail-closed error in both front-ends.
    write_ticket_file(tasks_dir, make_ticket(number=1, depends_on=("DEMO-999",)))

    use_tools(shared_backend)
    mcp_result = call_tool("task_validate", {})
    mcp_data = result_data(mcp_result)

    cli_data = _cli_data(["validate"], tasks_dir, checkout, capsys, monkeypatch)

    assert mcp_data == cli_data, (
        f"MCP and CLI disagree on validate:\nMCP: {mcp_data}\nCLI: {cli_data}"
    )


def test_no_logic_in_mcp_server():
    import ast
    import inspect
    import sessionbay_tasks.mcp_server as srv

    src = inspect.getsource(srv)
    tree = ast.parse(src)

    # Collect all attribute accesses that look like direct filesystem ops
    # (open(), Path.write_text(), etc.) — these would indicate logic leaking
    # into the front-end.
    forbidden_calls = {"open", "write_text", "read_text", "unlink", "mkdir"}
    for node in ast.walk(tree):
        if isinstance(node, ast.Call):
            func = node.func
            if isinstance(func, ast.Name) and func.id in forbidden_calls:
                pytest.fail(
                    f"mcp_server.py calls {func.id}() directly — "
                    "backend logic must not leak into the front-end"
                )
            if isinstance(func, ast.Attribute) and func.attr in forbidden_calls:
                pytest.fail(
                    f"mcp_server.py calls .{func.attr}() directly — "
                    "backend logic must not leak into the front-end"
                )


def test_no_logic_in_cli():
    import ast
    import inspect
    import sessionbay_tasks.cli as cli_mod

    src = inspect.getsource(cli_mod)
    tree = ast.parse(src)

    forbidden_calls = {"write_text", "read_text", "unlink"}
    for node in ast.walk(tree):
        if isinstance(node, ast.Call):
            func = node.func
            if isinstance(func, ast.Attribute) and func.attr in forbidden_calls:
                pytest.fail(
                    f"cli.py calls .{func.attr}() directly — "
                    "backend logic must not leak into the front-end"
                )
