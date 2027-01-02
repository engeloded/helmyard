from __future__ import annotations

import dataclasses
import json
from pathlib import Path

import pytest

from sessionbay_tasks.model import TicketStatus
from tests.support import CONTRACT, files_backend, label_command, make_ticket, write_ticket_file
from tests.support_mcp import (
    call_tool,
    list_tools,
    mcp_backend,
    result_data,
    result_error,
    use_tools,
)


def _items(result):
    """Extract canonical paginated ticket items from a tool result."""
    return result_data(result)["items"]


@pytest.fixture()
def mcp_release_contract(checkout: Path):
    contract = checkout / CONTRACT
    contract.parent.mkdir(parents=True)
    contract.write_text(json.dumps({
        "version": 1,
        "providers": ["nova"],
        "areas": ["portal"],
        "capabilities": ["portal.signin"],
        "roles": ["outcome", "enabler", "proof"],
        "provider_capabilities": {"nova": ["portal.signin"]},
        "coverage": [{
            "capability": "portal.signin",
            "outcomes": ["DEMO-001"],
            "enablers": ["DEMO-002"],
            "proof": ["DEMO-003"],
        }],
    }), encoding="utf-8")
    return contract


def test_list_tools_names(mcp_backend):
    tools = list_tools()
    names = {t.name for t in tools}
    expected = {
        "task_create", "task_create_chunk", "task_attach_chunk_members", "task_read",
        "task_restructure", "task_update", "task_archive", "task_reject", "task_list", "task_search",
        "task_next_number", "task_deps", "task_test_labels", "task_graph", "task_board",
        "task_validate", "task_check_branch", "task_chunk_members", "task_is_blocked",
        "task_release_rollup", "task_publication",
    }
    assert expected == names


def test_paginated_tool_schemas_publish_bounded_default(mcp_backend):
    tools = {tool.name: tool for tool in list_tools()}
    for name in ("task_list", "task_search", "task_graph"):
        limit = tools[name].inputSchema["properties"]["limit"]
        assert limit == {
            "type": "integer",
            "minimum": 1,
            "maximum": 100,
            "default": 2,
            "description": "page size (default 2, at most 100)",
        }


def test_mcp_release_filter_and_rollup(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "role:proof")))
    write_ticket_file(tasks_dir, make_ticket(number=2, labels=("release:v2", "role:enabler")))
    listed = _items(call_tool("task_list", {"release": ["v1"]}))
    assert [ticket["id"] for ticket in listed] == ["DEMO-001"]
    listed = _items(call_tool("task_list", {"release": ["v1", "v2"]}))
    assert [ticket["id"] for ticket in listed] == ["DEMO-001", "DEMO-002"]
    rollup = result_data(call_tool("task_release_rollup", {}))
    assert rollup["by_role"] == {"enabler": 1, "proof": 1}


def test_mcp_release_arguments_return_structured_errors(mcp_backend):
    validation = call_tool("task_validate", {"release_enforcement": "invalid"})
    assert "invalid release_enforcement value 'invalid'" in result_error(validation)

    # Routed through the same normalize_release_filter() the CLI uses (see
    # test_list_taxonomy_filter_rejects_unsupported_value below for the
    # provider/area/capability/role axes), so the message now carries the
    # taxonomy.InvalidReleaseFilter wording rather than the old ad hoc one.
    listing = call_tool("task_list", {"release": ["invalid"]})
    assert "invalid filter arguments" in result_error(listing)
    assert "not a valid ReleaseLabel" in result_error(listing)


def test_list_tools_have_schemas(mcp_backend):
    tools = list_tools()
    for t in tools:
        assert t.inputSchema is not None, f"{t.name} missing inputSchema"


def test_next_number_empty_backend(mcp_backend):
    result = call_tool("task_next_number", {})
    data = result_data(result)
    assert data["next_number"] == 1


def test_create_returns_ticket(mcp_backend):
    result = call_tool("task_create", {
        "title": "MCP test ticket",
        "type": "Task",
        "priority": "P2",
        "component": "Testing",
        "effort": "S",
        "labels": ["release:v1"],
    })
    data = result_data(result)
    assert data == {
        "id": "DEMO-001",
        "changed_fields": [
            "allowed_models", "body", "classification", "component", "depends_on",
            "effort", "labels", "priority", "related", "status", "title", "type",
        ],
    }


def test_create_with_allowed_models(mcp_backend):
    result = call_tool("task_create", {
        "title": "Allowed models ticket",
        "type": "Task",
        "priority": "P2",
        "component": "Testing",
        "effort": "S",
        "allowed_models": ["claude", "codex"],
        "labels": ["release:v1"],
    })
    data = result_data(result)
    assert "allowed_models" in data["changed_fields"]
    assert mcp_backend.read(data["id"]).allowed_models == ("claude", "codex")


def test_create_default_allowed_models_is_empty(mcp_backend):
    result = call_tool("task_create", {
        "title": "No restriction ticket",
        "type": "Task",
        "priority": "P2",
        "component": "Testing",
        "effort": "S",
        "labels": ["release:v1"],
    })
    data = result_data(result)
    assert "allowed_models" in data["changed_fields"]
    assert mcp_backend.read(data["id"]).allowed_models == ()


def test_create_with_depends_on(mcp_backend, tasks_dir: Path, checkout: Path):
    # pre-create a ticket to depend on
    existing = make_ticket(number=1)
    write_ticket_file(tasks_dir, existing)

    result = call_tool("task_create", {
        "title": "Depends ticket",
        "type": "Task",
        "priority": "P2",
        "component": "Testing",
        "effort": "S",
        "depends_on": ["DEMO-001"],
        "labels": ["release:v1"],
    })
    data = result_data(result)
    assert "depends_on" in data["changed_fields"]
    assert mcp_backend.read(data["id"]).depends_on == ("DEMO-001",)


def test_create_with_authored_sections_does_not_append_empty_template_sections(
    mcp_backend,
):
    body = """## Description

Authored description.

## Motivation

Authored motivation.

## Acceptance Criteria

- [ ] Authored criterion

## Implementation Notes

Authored notes.

## Test Plan

Authored tests.
"""

    result = call_tool("task_create", {
        "title": "Authored body",
        "type": "Task",
        "priority": "P2",
        "component": "Testing",
        "effort": "S",
        "body": body,
        "labels": ["release:v1"],
    })
    ticket = mcp_backend.read(result_data(result)["id"])

    assert ticket.body.startswith("# DEMO-001: Authored body\n")
    assert ticket.body.count("## Motivation") == 1
    assert ticket.body.count("## Acceptance Criteria") == 1
    assert ticket.body.count("## Implementation Notes") == 1
    assert ticket.body.count("## Test Plan") == 1
    assert "_(fill in)_" not in ticket.body
    assert "- [ ] TBD" not in ticket.body


def test_create_with_leading_content_table_preserves_it_outside_metadata(
    mcp_backend,
):
    body = """# DEMO-000 — Noncanonical supplied heading

| Risk | Mitigation |
|------|------------|
| Drift | Pin it |

## Description

Authored after the table.
"""

    result = call_tool("task_create", {
        "title": "Table body",
        "type": "Task",
        "priority": "P2",
        "component": "Testing",
        "effort": "S",
        "body": body,
        "labels": ["release:v1"],
    })
    ticket = mcp_backend.read(result_data(result)["id"])

    assert ticket.body.startswith("# DEMO-001: Table body\n")
    assert "## Description\n\nAuthored" in ticket.body and "Noncanonical supplied heading" in ticket.body
    assert "| Risk | Mitigation |\n|------|------------|\n| Drift | Pin it |" in ticket.body
    assert "| Ticket" not in ticket.body.split("| Risk | Mitigation |", 1)[1].split(
        "## Description", 1
    )[0]


def test_create_with_field_value_content_table_preserves_authored_values(
    mcp_backend,
):
    body = """| Field | Value |
|-------|-------|
| Status | Authored rollout status |
| Priority | Authored decision priority |

This is an authored decision table, not ticket metadata.
"""

    result = call_tool("task_create", {
        "title": "Canonical-looking content table",
        "type": "Task",
        "priority": "P2",
        "component": "Testing",
        "effort": "S",
        "body": body,
        "labels": ["release:v1"],
    })
    ticket = mcp_backend.read(result_data(result)["id"])

    assert ticket.body.startswith("# DEMO-001: Canonical-looking content table\n")
    assert body.strip() in ticket.body
    assert "| Status | Authored rollout status |" in ticket.body
    assert "| Priority | Authored decision priority |" in ticket.body


def test_create_rejects_missing_release_label(mcp_backend):
    result = call_tool("task_create", {
        "title": "Missing release", "type": "Task", "priority": "P2",
        "component": "Testing", "effort": "S",
    })
    assert "missing release label" in result_error(result)


def test_create_rejects_migration_only_release_label(mcp_backend):
    result = call_tool("task_create", {
        "title": "Untriaged release", "type": "Task", "priority": "P2",
        "component": "Testing", "effort": "S", "labels": ["release:untriaged"],
    })
    assert "release:untriaged is reserved for migration only" in result_error(result)


def test_read_existing(mcp_backend, tasks_dir: Path):
    t = make_ticket(number=5, title="Read me")
    write_ticket_file(tasks_dir, t)

    result = call_tool("task_read", {"ticket_id": "DEMO-005"})
    data = result_data(result)
    assert data["id"] == "DEMO-005"
    assert data["title"] == "Read me"


def test_read_not_found_returns_error(mcp_backend):
    result = call_tool("task_read", {"ticket_id": "DEMO-999"})
    err = result_error(result)
    assert "999" in err


def test_update_status(mcp_backend, tasks_dir: Path):
    t = make_ticket(number=10, status=TicketStatus.TODO)
    write_ticket_file(tasks_dir, t)

    result = call_tool("task_update", {
        "ticket_id": "DEMO-010",
        "status": "In Progress",
    })
    data = result_data(result)
    assert data == {"id": "DEMO-010", "changed_fields": ["status"]}
    assert mcp_backend.read("DEMO-010").status == TicketStatus.IN_PROGRESS


def test_update_priority_and_dependencies(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-001",)))

    result = call_tool("task_update", {
        "ticket_id": "DEMO-003", "priority": "P0", "depends_on": ["DEMO-002"],
    })
    data = result_data(result)
    assert data == {
        "id": "DEMO-003", "changed_fields": ["depends_on", "priority"],
    }
    updated = mcp_backend.read("DEMO-003")
    assert updated.priority.value == "P0"
    assert updated.depends_on == ("DEMO-002",)


def test_update_with_authored_sections_does_not_append_empty_template_sections(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="Existing"))
    body = """## Description

Replacement description.

## Motivation

Replacement motivation.

## Acceptance Criteria

- [ ] Replacement criterion

## Implementation Notes

Replacement notes.

## Test Plan

Replacement tests.
"""

    result_data(call_tool("task_update", {
        "ticket_id": "DEMO-001",
        "body": body,
    }))
    ticket = mcp_backend.read("DEMO-001")

    assert ticket.body.startswith("# DEMO-001: Existing\n")
    assert ticket.body.count("## Motivation") == 1
    assert ticket.body.count("## Acceptance Criteria") == 1
    assert ticket.body.count("## Implementation Notes") == 1
    assert ticket.body.count("## Test Plan") == 1
    assert "_(fill in)_" not in ticket.body
    assert "- [ ] TBD" not in ticket.body


def test_update_with_leading_content_table_preserves_it_outside_metadata(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="Existing"))
    body = """| Risk | Mitigation |
|------|------------|
| Drift | Pin it |

## Description

Replacement after the table.
"""

    result_data(call_tool("task_update", {
        "ticket_id": "DEMO-001",
        "body": body,
    }))
    ticket = mcp_backend.read("DEMO-001")

    assert ticket.body.startswith("# DEMO-001: Existing\n")
    assert body.strip() in ticket.body
    assert "| Risk | Mitigation |\n|------|------------|\n| Drift | Pin it |" in ticket.body
    assert "| Ticket" not in ticket.body.split("| Risk | Mitigation |", 1)[1].split(
        "## Description", 1
    )[0]


def test_update_with_field_value_content_table_preserves_authored_values(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="Existing"))
    body = """| Field | Value |
|-------|-------|
| Status | Authored rollout status |
| Priority | Authored decision priority |

Replacement prose after the authored table.
"""

    result_data(call_tool("task_update", {
        "ticket_id": "DEMO-001",
        "body": body,
    }))
    ticket = mcp_backend.read("DEMO-001")

    assert ticket.body.startswith("# DEMO-001: Existing\n")
    assert body.strip() in ticket.body
    assert "| Status | Authored rollout status |" in ticket.body
    assert "| Priority | Authored decision priority |" in ticket.body


def test_update_explicit_dependency_clear_is_visible_to_graph_and_blocked(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-001",)))

    replaced = result_data(call_tool("task_update", {
        "ticket_id": "DEMO-003", "depends_on": ["DEMO-002"], "commit": False,
    }))
    assert replaced == {"id": "DEMO-003", "changed_fields": ["depends_on"]}
    graph = result_data(call_tool("task_graph", {
        "ticket_id": "DEMO-003", "direction": "depends_on",
    }))
    assert graph["edges"] == [{"from": "DEMO-003", "to": "DEMO-002"}]
    assert result_data(call_tool("task_is_blocked", {
        "ticket_id": "DEMO-003",
    })) == {
        "blocked": True,
        "blocked_by": [{"id": "DEMO-002", "status": "Todo"}],
    }

    cleared = result_data(call_tool("task_update", {
        "ticket_id": "DEMO-003", "depends_on": [], "commit": False,
    }))
    assert cleared == {"id": "DEMO-003", "changed_fields": ["depends_on"]}
    graph = result_data(call_tool("task_graph", {
        "ticket_id": "DEMO-003", "direction": "depends_on",
    }))
    assert graph["edges"] == []
    assert result_data(call_tool("task_is_blocked", {
        "ticket_id": "DEMO-003",
    })) == {"blocked": False, "blocked_by": []}


def test_archive(mcp_backend, tasks_dir: Path):
    t = make_ticket(number=20, status=TicketStatus.IN_PROGRESS)
    write_ticket_file(tasks_dir, t)

    result = call_tool("task_archive", {"ticket_id": "DEMO-020"})
    data = result_data(result)
    assert data == {"id": "DEMO-020", "changed_fields": ["status"]}
    assert mcp_backend.read("DEMO-020").status == TicketStatus.DONE


def test_reject(mcp_backend, tasks_dir: Path):
    t = make_ticket(number=21, status=TicketStatus.TODO)
    write_ticket_file(tasks_dir, t)

    result = call_tool("task_reject", {"ticket_id": "DEMO-021"})
    data = result_data(result)
    assert data == {"id": "DEMO-021", "changed_fields": ["status"]}
    assert mcp_backend.read("DEMO-021").status == TicketStatus.REJECTED


def test_list_empty(mcp_backend):
    result = call_tool("task_list", {})
    data = result_data(result)
    assert data["items"] == []
    assert data["page"]["has_more"] is False
    assert data["page"]["truncation"] == {
        "occurred": False,
        "omitted_count": 0,
        "omitted": None,
        "continue_with": None,
        "operationally_complete": True,
    }


def test_list_returns_tickets(mcp_backend, tasks_dir: Path):
    for n in (1, 2, 3):
        write_ticket_file(tasks_dir, make_ticket(number=n))

    result = call_tool("task_list", {})
    data = result_data(result)
    assert [ticket["id"] for ticket in data["items"]] == ["DEMO-001", "DEMO-002"]
    assert data["page"]["limit"] == 2
    assert data["page"]["has_more"] is True


def test_list_filter_by_status(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO))
    write_ticket_file(tasks_dir, make_ticket(number=2, status=TicketStatus.IN_PROGRESS))

    result = call_tool("task_list", {"status": "In Progress"})
    data = _items(result)
    assert len(data) == 1
    assert data[0]["id"] == "DEMO-002"


def test_list_taxonomy_filter_accepts_valid_value(mcp_backend, mcp_release_contract, tasks_dir: Path):
    """A provider/area/capability/role filter matching the checked-in contract works."""
    write_ticket_file(tasks_dir, make_ticket(
        number=1,
        labels=("release:v1", "provider:nova", "area:portal", "capability:portal.signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(number=2, labels=("release:v1",)))

    listed = _items(call_tool("task_list", {"provider": ["nova"]}))
    assert [t["id"] for t in listed] == ["DEMO-001"]


def test_list_taxonomy_filter_rejects_unsupported_value(mcp_backend, mcp_release_contract, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(
        number=1,
        labels=("release:v1", "provider:nova", "area:portal", "capability:portal.signin", "role:outcome"),
    ))

    result = call_tool("task_list", {"provider": ["not-a-real-provider"]})
    error = result_error(result)
    assert "unsupported provider taxonomy value" in error


def test_list_filter_by_priority(mcp_backend, tasks_dir: Path):
    from sessionbay_tasks.model import Priority
    write_ticket_file(tasks_dir, make_ticket(number=1, priority=Priority.P0))
    write_ticket_file(tasks_dir, make_ticket(number=2, priority=Priority.P3))

    result = call_tool("task_list", {"priority": "P0"})
    data = _items(result)
    assert len(data) == 1
    assert data[0]["id"] == "DEMO-001"


def test_search_by_title(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="Database migration"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="Web refactor"))

    result = call_tool("task_search", {"term": "database"})
    data = _items(result)
    assert len(data) == 1
    assert data[0]["id"] == "DEMO-001"


def test_search_case_insensitive(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="AUTH service"))

    result = call_tool("task_search", {"term": "auth"})
    data = _items(result)
    assert len(data) == 1


def test_ticket_projection_detail_is_single_authority(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(
        number=1,
        title="Projection authority",
        labels=("release:v1", "area:test"),
    ))

    ids = _items(call_tool("task_list", {"detail": "ids"}))[0]
    summary = _items(call_tool("task_list", {}))[0]
    full = _items(call_tool("task_list", {"detail": "full"}))[0]

    assert ids == {"id": "DEMO-001"}
    assert summary == {
        "id": "DEMO-001",
        "title": "Projection authority",
        "type": "Task",
        "priority": "P2",
        "status": "Todo",
        "component": "Testing",
        "depends_on": [],
        "effort": "M",
        "classification": "other",
    }
    assert full["text"].startswith("## Description") and "body" not in full
    assert full["labels"] == ["release:v1", "area:test"]
    assert set(summary) < set(full)


@pytest.mark.parametrize("detail", ["", "titles", 1, None])
def test_ticket_projection_rejects_invalid_detail(mcp_backend, detail):
    result = call_tool("task_list", {"detail": detail})
    assert "detail must be one of ids, summary, full" in result_error(result)


def test_search_returns_short_matched_snippet_not_body(mcp_backend, tasks_dir: Path):
    body = "prefix " + ("x" * 400) + " TOKEN needle " + ("y" * 400)
    write_ticket_file(tasks_dir, make_ticket(number=1, body=body))

    ticket = _items(call_tool("task_search", {"term": "token"}))[0]

    assert "snippet" in ticket
    assert "TOKEN needle" in ticket["snippet"]
    assert len(ticket["snippet"]) <= 200
    assert "body" not in ticket


def test_search_default_envelope_is_bounded_below_prior_spill_notice(
    mcp_backend, tasks_dir: Path
):
    prior_spill_notice_bytes = 1_396
    for n in range(1, 6):
        path = write_ticket_file(tasks_dir, make_ticket(number=n, title=f"token ticket {n}"))
        path.write_text(
            path.read_text(encoding="utf-8") + "\n\ntoken " + ("payload " * 2_000),
            encoding="utf-8",
        )

    result = call_tool("task_search", {"term": "token"})
    data = result_data(result)

    assert data["page"]["limit"] == 2
    assert data["page"]["returned"] == 2
    assert data["page"]["has_more"] is True
    assert len(result[0].text.encode("utf-8")) < prior_spill_notice_bytes * 3 // 4
    continuation = data["page"]["truncation"]["continue_with"]
    replay = result_data(call_tool(
        continuation["tool"], continuation["arguments"],
    ))
    assert [ticket["id"] for ticket in replay["items"]] == ["DEMO-003", "DEMO-004"]


def test_list_paginates_by_immutable_numeric_id_without_skips_on_edit(
    mcp_backend, tasks_dir: Path
):
    for n in (2, 10, 1000):
        write_ticket_file(tasks_dir, make_ticket(number=n, title=f"ticket {n}"))

    first = result_data(call_tool("task_list", {"limit": 2, "detail": "ids"}))
    assert first["items"] == [{"id": "DEMO-002"}, {"id": "DEMO-010"}]
    assert first["page"]["has_more"] is True
    assert first["page"]["truncation"]["omitted_count"] == 1
    assert first["page"]["truncation"]["operationally_complete"] is False
    cursor = first["page"]["next_cursor"]
    assert first["page"]["truncation"]["continue_with"] == {
        "tool": "task_list",
        "arguments": {
            "limit": 2,
            "detail": "ids",
            "include_archived": False,
            "cursor": cursor,
        },
    }

    mcp_backend.update("DEMO-010", body="changed after page one", commit=False)
    second = result_data(call_tool("task_list", {
        "limit": 2, "cursor": cursor, "detail": "ids",
    }))
    assert second["items"] == [{"id": "DEMO-1000"}]
    assert second["page"]["has_more"] is False
    assert second["page"]["truncation"]["operationally_complete"] is True


def test_filtered_list_continuation_replays_complete_next_call(
    mcp_backend, tasks_dir: Path
):
    for n in (1, 2):
        write_ticket_file(tasks_dir, make_ticket(number=n, status=TicketStatus.TODO))
    write_ticket_file(tasks_dir, make_ticket(number=3, status=TicketStatus.IN_PROGRESS))

    first = result_data(call_tool("task_list", {
        "status": "Todo", "detail": "ids", "limit": 1,
    }))
    cursor = first["page"]["next_cursor"]

    assert first["page"]["truncation"]["continue_with"] == {
        "tool": "task_list",
        "arguments": {
            "status": "Todo",
            "detail": "ids",
            "limit": 1,
            "include_archived": False,
            "cursor": cursor,
        },
    }
    replay = result_data(call_tool(
        first["page"]["truncation"]["continue_with"]["tool"],
        first["page"]["truncation"]["continue_with"]["arguments"],
    ))
    assert replay["items"] == [{"id": "DEMO-002"}]


def test_cursor_survives_last_seen_row_deletion_without_skip_or_duplicate(
    mcp_backend, tasks_dir: Path
):
    for n in (1, 2, 3, 4):
        write_ticket_file(tasks_dir, make_ticket(number=n))

    first = result_data(call_tool("task_list", {"limit": 2, "detail": "ids"}))
    next(tasks_dir.rglob("DEMO-002-*.md")).unlink()
    second = result_data(call_tool("task_list", {
        "limit": 2,
        "detail": "ids",
        "cursor": first["page"]["next_cursor"],
    }))

    assert first["items"] + second["items"] == [
        {"id": "DEMO-001"},
        {"id": "DEMO-002"},
        {"id": "DEMO-003"},
        {"id": "DEMO-004"},
    ]


@pytest.mark.parametrize("limit", [-1, 0, 101, 10_000, "2", 1.5, True])
def test_paginated_tools_reject_malformed_or_out_of_bounds_limit(mcp_backend, limit):
    result = call_tool("task_list", {"limit": limit})
    assert "limit must be an integer from 1 to 100" in result_error(result)


@pytest.mark.parametrize("cursor", ["", "not-base64!", "e30=", 42, None])
def test_paginated_tools_reject_malformed_cursor(mcp_backend, cursor):
    result = call_tool("task_list", {"cursor": cursor})
    assert "cursor is malformed" in result_error(result)


def test_machine_results_use_compact_json_and_projection_drives_savings(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, body="z" * 5_000))

    ids_result = call_tool("task_list", {"detail": "ids"})[0].text
    full_result = call_tool("task_list", {"detail": "full"})[0].text

    assert "\n" not in ids_result
    assert ": " not in ids_result
    assert len(ids_result) * 10 < len(full_result)


def test_deps_empty(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1))

    result = call_tool("task_deps", {"ticket_id": "DEMO-001"})
    data = result_data(result)
    assert data["depends_on"] == []
    assert data["depended_on_by"] == []


def test_deps_with_dependency(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    result = call_tool("task_deps", {"ticket_id": "DEMO-001"})
    data = result_data(result)
    assert len(data["depended_on_by"]) == 1
    assert data["depended_on_by"][0]["id"] == "DEMO-002"


def test_deps_uses_same_ticket_projection(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, depends_on=("DEMO-001",),
    ))

    ids = result_data(call_tool("task_deps", {
        "ticket_id": "DEMO-001", "detail": "ids",
    }))
    full = result_data(call_tool("task_deps", {
        "ticket_id": "DEMO-001", "detail": "full",
    }))

    assert ids["depended_on_by"] == [{"id": "DEMO-002"}]
    assert full["depended_on_by"][0]["text"].startswith("## Description")


@pytest.fixture()
def label_catalog(tasks_dir: Path, checkout: Path, tmp_path: Path):
    rule = label_command(tmp_path)
    use_tools(files_backend(tasks_dir, checkout=checkout, test_labels=rule))
    return rule


def test_task_test_labels_no_declared_labels(mcp_backend, tasks_dir: Path, label_catalog):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1",)))
    result = call_tool("task_test_labels", {"ticket_id": "DEMO-001"})
    data = result_data(result)
    assert data == {"ticket_id": "DEMO-001", "atoms": [], "marker_expr": "", "errors": []}


def test_task_test_labels_resolves_declared_atoms(mcp_backend, tasks_dir: Path, label_catalog):
    write_ticket_file(
        tasks_dir,
        make_ticket(number=1, labels=("release:v1", "test:auth", "test:stock:ct")),
    )
    result = call_tool("task_test_labels", {"ticket_id": "DEMO-001"})
    data = result_data(result)
    assert data["atoms"] == ["auth", "stock:ct"]
    assert data["marker_expr"] == "auth or stock:ct"
    assert data["errors"] == []


def test_task_test_labels_unknown_atom_returns_ok_with_errors_populated(
    mcp_backend, tasks_dir: Path, label_catalog
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "test:bogus")))
    result = call_tool("task_test_labels", {"ticket_id": "DEMO-001"})
    data = result_data(result)
    assert data["marker_expr"] == ""
    assert data["errors"]


def test_graph_paginates_nodes_and_keeps_cross_page_endpoint_as_id_stub(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-100",)))
    write_ticket_file(tasks_dir, make_ticket(number=3))
    write_ticket_file(tasks_dir, make_ticket(number=100))

    graph = result_data(call_tool("task_graph", {
        "limit": 2, "detail": "ids",
    }))

    assert graph["nodes"] == [
        {"id": "DEMO-002"},
        {"id": "DEMO-003"},
        {"id": "DEMO-100", "out_of_page": True},
    ]
    assert graph["edges"] == [{"from": "DEMO-002", "to": "DEMO-100"}]
    assert graph["page"]["has_more"] is True
    assert graph["page"]["truncation"]["omitted_count"] == 1
    assert graph["page"]["truncation"]["operationally_complete"] is False

    second = result_data(call_tool("task_graph", {
        "limit": 2,
        "detail": "ids",
        "cursor": graph["page"]["next_cursor"],
    }))
    assert second["nodes"] == [
        {"id": "DEMO-100"},
        {"id": "DEMO-002", "out_of_page": True},
    ]
    assert second["edges"] == [{"from": "DEMO-002", "to": "DEMO-100"}]


def test_rooted_graph_continuation_replays_root_and_direction(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-002",)))

    first = result_data(call_tool("task_graph", {
        "ticket_id": "DEMO-003",
        "direction": "depends_on",
        "detail": "ids",
        "limit": 1,
    }))
    cursor = first["page"]["next_cursor"]

    assert first["page"]["truncation"]["continue_with"] == {
        "tool": "task_graph",
        "arguments": {
            "ticket_id": "DEMO-003",
            "direction": "depends_on",
            "detail": "ids",
            "limit": 1,
            "cursor": cursor,
        },
    }
    replay = result_data(call_tool(
        first["page"]["truncation"]["continue_with"]["tool"],
        first["page"]["truncation"]["continue_with"]["arguments"],
    ))
    assert replay["nodes"][0] == {"id": "DEMO-002"}


def test_graph_sorts_nonticket_dangling_endpoint_without_cursor_validation(
    mcp_backend, tasks_dir: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, depends_on=("IDEA-001",),
    ))

    graph = result_data(call_tool("task_graph", {"detail": "ids"}))

    assert graph["nodes"] == [
        {"id": "DEMO-001"},
        {"id": "IDEA-001", "out_of_page": True},
    ]
    assert graph["edges"] == [{"from": "DEMO-001", "to": "IDEA-001"}]


def test_search_pagination_uses_same_cursor_contract(mcp_backend, tasks_dir: Path):
    for n in (1, 2, 3):
        write_ticket_file(tasks_dir, make_ticket(number=n, title="needle"))

    first = result_data(call_tool("task_search", {
        "term": "needle", "limit": 1, "detail": "ids",
    }))
    second = result_data(call_tool("task_search", {
        "term": "needle", "limit": 2, "detail": "ids",
        "cursor": first["page"]["next_cursor"],
    }))

    assert first["items"] == [{"id": "DEMO-001"}]
    assert second["items"] == [{"id": "DEMO-002"}, {"id": "DEMO-003"}]


def test_search_continuation_replays_term_and_archive_scope(
    mcp_backend, tasks_dir: Path
):
    for n in (1, 2):
        write_ticket_file(tasks_dir, make_ticket(number=n, title="needle"))

    first = result_data(call_tool("task_search", {
        "term": "needle",
        "include_archived": False,
        "detail": "summary",
        "limit": 1,
    }))
    cursor = first["page"]["next_cursor"]

    assert first["page"]["truncation"]["continue_with"] == {
        "tool": "task_search",
        "arguments": {
            "term": "needle",
            "include_archived": False,
            "detail": "summary",
            "limit": 1,
            "cursor": cursor,
        },
    }
    replay = result_data(call_tool(
        first["page"]["truncation"]["continue_with"]["tool"],
        first["page"]["truncation"]["continue_with"]["arguments"],
    ))
    assert [item["id"] for item in replay["items"]] == ["DEMO-002"]


def test_chunk_members_round_trip(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="m2"))

    epic = call_tool("task_create_chunk", {
        "members": ["DEMO-001", "DEMO-002"],
        "title": "mcp chunk",
        "component": "Testing",
        "labels": ["release:v1"],
    })
    acknowledgment = result_data(epic)
    assert set(acknowledgment) == {"id", "changed_fields"}
    assert "members" in acknowledgment["changed_fields"]
    assert "body" not in acknowledgment["changed_fields"]
    epic_id = acknowledgment["id"]

    result = call_tool("task_chunk_members", {"ticket_id": epic_id})
    data = result_data(result)
    assert data["members"] == ["DEMO-001", "DEMO-002"]


def test_chunk_members_empty_for_non_chunk(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1))

    result = call_tool("task_chunk_members", {"ticket_id": "DEMO-001"})
    data = result_data(result)
    assert data["members"] == []


def test_attach_chunk_members_round_trip(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="m2"))
    write_ticket_file(tasks_dir, make_ticket(
        number=3, title="prose-bundled epic", status=TicketStatus.TODO,
    ))
    from tests.support import file_name, render_ticket
    from sessionbay_tasks.model import TicketType
    epic_ticket = dataclasses.replace(
        make_ticket(number=3, title="prose-bundled epic"), type=TicketType.EPIC,
    )
    (tasks_dir / "todo" / file_name(epic_ticket)).write_text(
        render_ticket(epic_ticket), encoding="utf-8",
    )

    result = call_tool("task_attach_chunk_members", {
        "epic_id": "DEMO-003",
        "members": ["DEMO-001", "DEMO-002"],
    })
    data = result_data(result)
    assert data == {"id": "DEMO-003", "changed_fields": ["members"]}

    members = call_tool("task_chunk_members", {"ticket_id": "DEMO-003"})
    assert result_data(members)["members"] == ["DEMO-001", "DEMO-002"]


def test_attach_chunk_members_unknown_epic_errors(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))

    result = call_tool("task_attach_chunk_members", {
        "epic_id": "DEMO-999",
        "members": ["DEMO-001"],
    })
    assert "not found" in result_error(result).lower()


def test_attach_chunk_members_non_epic_errors(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="a plain task"))

    result = call_tool("task_attach_chunk_members", {
        "epic_id": "DEMO-002",
        "members": ["DEMO-001"],
    })
    assert "epic" in result_error(result).lower()


def test_is_blocked_not_blocked_when_dep_done(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.DONE))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    result = call_tool("task_is_blocked", {"ticket_id": "DEMO-002"})
    data = result_data(result)
    assert data["blocked"] is False
    assert data["blocked_by"] == []


def test_is_blocked_returns_blocker_with_status(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.IN_PROGRESS))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    result = call_tool("task_is_blocked", {"ticket_id": "DEMO-002"})
    data = result_data(result)
    assert data["blocked"] is True
    assert data["blocked_by"] == [{"id": "DEMO-001", "status": "In Progress"}]


def test_is_blocked_rejected_dep_surfaces_distinctly(mcp_backend, tasks_dir: Path):
    """The load-bearing policy test: a Rejected transitive dep BLOCKS, and the
    per-blocker status carries 'Rejected' so the UI can surface it distinctly."""
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.REJECTED))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    result = call_tool("task_is_blocked", {"ticket_id": "DEMO-002"})
    data = result_data(result)
    assert data["blocked"] is True
    assert data["blocked_by"] == [{"id": "DEMO-001", "status": "Rejected"}]


def test_is_blocked_missing_ticket_raises(mcp_backend, tasks_dir: Path):
    write_ticket_file(tasks_dir, make_ticket(number=1))

    err = result_error(call_tool("task_is_blocked", {"ticket_id": "DEMO-999"}))
    assert "999" in err


def test_board_empty(mcp_backend):
    result = call_tool("task_board", {})
    data = result_data(result)
    assert data["total"] == 0
    assert data["by_status"] == {}


def test_board_aggregates(mcp_backend, tasks_dir: Path):
    from sessionbay_tasks.model import Priority

    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, priority=Priority.P0))
    write_ticket_file(tasks_dir, make_ticket(number=2, status=TicketStatus.IN_PROGRESS, priority=Priority.P1))

    result = call_tool("task_board", {})
    data = result_data(result)
    assert data["total"] == 2
    assert data["by_status"]["Todo"] == 1
    assert data["by_status"]["In Progress"] == 1
    assert data["by_priority"]["P0"] == 1
    assert data["by_component"]["Testing"] == 2


def _seed_index_fixture_tickets(tasks_dir: Path) -> None:
    for num, title in ((900, "already done"), (901, "also done")):
        write_ticket_file(
            tasks_dir, make_ticket(number=num, title=title, status=TicketStatus.DONE)
        )
    write_ticket_file(tasks_dir, make_ticket(number=902, title="existing active"))


def test_validate_clean_board(mcp_backend, tasks_dir: Path):
    _seed_index_fixture_tickets(tasks_dir)
    # backend.create() (not write_ticket_file) so the new ticket ALSO gets its
    # INDEX.md row — otherwise the INDEX<->files check would flag it.
    mcp_backend.create(make_ticket(number=1))

    result = call_tool("task_validate", {})
    data = result_data(result)
    assert data["ok"] is True
    assert data["errors"] == []


def test_validate_dangling_dependency_fails_closed(mcp_backend, tasks_dir: Path):
    _seed_index_fixture_tickets(tasks_dir)
    mcp_backend.create(make_ticket(number=1, depends_on=("DEMO-999",)))

    result = call_tool("task_validate", {})
    data = result_data(result)
    assert data["ok"] is False
    assert any("DEMO-999" in e for e in data["errors"])


def test_check_branch_on_branch(mcp_backend, checkout: Path):
    result = call_tool("task_check_branch", {"path": str(checkout)})
    data = result_data(result)
    assert data["exit_code"] == 0
    assert data["on_branch"] is True
    assert data["branch"] == "trunk"


def test_check_branch_off_trunk(mcp_backend, tmp_path: Path):
    import subprocess

    repo = tmp_path / "feature"
    repo.mkdir()
    subprocess.run(["git", "init", "-b", "feature/x", str(repo)], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.email", "t@t.com"],
                   check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.name", "T"],
                   check=True, capture_output=True)
    (repo / "README.md").write_text("x\n")
    subprocess.run(["git", "-C", str(repo), "add", "README.md"], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "commit", "-m", "init"], check=True, capture_output=True)

    result = call_tool("task_check_branch", {"path": str(repo)})
    data = result_data(result)
    assert data["exit_code"] == 3
    assert data["on_branch"] is False


def test_unknown_tool_returns_error(mcp_backend):
    """Unknown tool names return an error dict (not a raised exception).

    The MCP handler wraps ValueError so a bad tool name returns a graceful
    error response rather than crashing the stdio server.
    """
    result = call_tool("nonexistent_tool", {})
    err = result_error(result)
    assert "unknown tool" in err.lower() or "nonexistent" in err.lower()
