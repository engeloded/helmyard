"""The descriptions of the MCP tools, for one project: its label axes are filters."""

from __future__ import annotations

from typing import Any

import mcp.types as types

from sessionbay_tasks.cli_parser import (
    CLASSIFICATIONS,
    DIRECTIONS,
    EFFORTS,
    NEW_STATUSES,
    PRIORITIES,
    STATUSES,
    TYPES,
    required_label_note,
)
from sessionbay_tasks.labels import EnforcementMode
from sessionbay_tasks.settings import SQLITE, Project

DETAIL_LEVELS = ("ids", "summary", "full")
DEFAULT_PAGE_LIMIT = 2
MAX_PAGE_LIMIT = 100

_PAGES = (
    "Pages are in the order of ids and take no snapshot: tickets that are made or removed "
    "meanwhile may appear or vanish, and no other is skipped or repeated. The answer says what "
    "was left out and gives the call for the next page as continue_with {tool, arguments}."
)
_ACK = "Returns id plus changed_fields; use task_read for the ticket."


def _text(description: str = "") -> dict[str, Any]:
    return {"type": "string", **({"description": description} if description else {})}


def _choice(values: list[str], description: str = "", default: str | None = None) -> dict[str, Any]:
    return {
        "type": "string",
        "enum": values,
        **({"default": default} if default is not None else {}),
        **({"description": description} if description else {}),
    }


def _texts(description: str = "") -> dict[str, Any]:
    return {
        "type": "array", "items": {"type": "string"},
        **({"description": description} if description else {}),
    }


def _tool(
    name: str, description: str, properties: dict[str, Any] | None = None, required: tuple[str, ...] = ()
) -> types.Tool:
    schema: dict[str, Any] = {"type": "object", "properties": properties or {}}
    if required:
        schema["required"] = list(required)
    return types.Tool(name=name, description=description, inputSchema=schema)


_COMMIT = {
    "type": "boolean",
    "default": True,
    "description": "commit the change (default true); false to put several writes into one commit of yours",
}
_DETAIL = {
    "detail": _choice(
        list(DETAIL_LEVELS), "how much of each ticket: ids, summary (default), or full with its text",
        "summary",
    )
}
_PAGE = {
    "limit": {
        "type": "integer",
        "minimum": 1,
        "maximum": MAX_PAGE_LIMIT,
        "default": DEFAULT_PAGE_LIMIT,
        "description": f"page size (default {DEFAULT_PAGE_LIMIT}, at most {MAX_PAGE_LIMIT})",
    },
    "cursor": _text("next_cursor of the page before"),
}
_ONE_TICKET = {"ticket_id": _text()}


def tools_for(project: Project) -> list[types.Tool]:
    return [*_writes(project), *_reads(project), *_maintenance(project)]


def _writes(project: Project) -> list[types.Tool]:
    ids = project.ids.example
    note = required_label_note(project.labels)
    labels = _texts("free labels" + (f"; {note}" if note else ""))
    must = f" labels {note}." if note else ""
    # What a write on a ticket that is there can say about it. Only a database counts revisions.
    options = {"commit": _COMMIT}
    if project.backend == SQLITE:
        options["if_revision"] = _text(
            "write only if the ticket still has this revision, as task_read shows it; else nothing is written"
        )
    models = _texts("models that may work on it, such as claude or codex; empty for all")
    return [
        _tool(
            "task_create",
            f"Create a new ticket. It gets the next free id.{must} {_ACK}",
            {
                "title": _text(),
                "type": _choice(TYPES),
                "priority": _choice(PRIORITIES),
                "status": _choice(NEW_STATUSES, default="Todo"),
                "component": _text(),
                "effort": _choice(EFFORTS),
                "depends_on": _texts(f"{ids} ids that it depends on"),
                "related": _text("related tickets as free text (default None)"),
                "body": _text("the ticket's text in Markdown"),
                "classification": _choice(CLASSIFICATIONS, "a strategic group, beside the type", "other"),
                "labels": labels,
                "allowed_models": models,
                "commit": _COMMIT,
            },
            ("title", "type", "priority", "component", "effort"),
        ),
        _tool(
            "task_create_chunk",
            "Create an Epic that bundles tickets into one planned feature. Its text lists them, and "
            f"they do not depend on it.{must} {_ACK}",
            {
                "members": _texts(f"{ids} ids to bundle"),
                "title": _text(),
                "component": _text(),
                "priority": _choice(PRIORITIES, default="P1"),
                "effort": _choice(EFFORTS, default="L"),
                "classification": _choice(CLASSIFICATIONS, default="other"),
                "labels": labels,
                "allowed_models": models,
                "related": {"type": "string", "default": "None"},
                "commit": _COMMIT,
            },
            ("members", "title", "component"),
        ),
        _tool(
            "task_attach_chunk_members",
            "Set the bundled tickets of an Epic that is there already, in place of those it has. The "
            f"Epic's text stays. {_ACK}",
            {
                "epic_id": _text(),
                "members": _texts(f"{ids} ids to bundle"),
                **options,
            },
            ("epic_id", "members"),
        ),
        _tool(
            "task_restructure",
            "Merge, split, move or bulk-change tickets in one step, all or nothing. Call it without apply first: it "
            "changes nothing, and gives the result, the problems and the code for expect. There is no undo. "
            "Operations, in order: {op:merge, tickets, into}; {op:split, ticket, original:close|keep|epic, "
            "parts:[{title, name?, body?, depends_on?, members?, and fields}]}; {op:move, tickets, to:epic|null, "
            "from?, before?}; {op:change, tickets, set?, add?, remove?}. @name is a part made earlier.",
            {
                "operations": {"type": "array", "items": {"type": "object"}},
                "active": _texts("tickets in progress that may be touched"),
                "apply": {"type": "boolean", "default": False},
                "expect": _text("needed with apply"),
            },
            ("operations",),
        ),
        _tool(
            "task_update",
            f"Change the given fields of a ticket. The others stay. {_ACK}",
            {
                **_ONE_TICKET,
                "status": _choice(STATUSES, "must be a step that is allowed from the present one"),
                "priority": _choice(PRIORITIES),
                "depends_on": _texts("replaces those it has"),
                "component": _text(),
                "body": _text("replaces the ticket's text, as task_read gives it"),
                "classification": _choice(CLASSIFICATIONS),
                "labels": _texts("replaces those it has" + (f"; {note}" if note else "")),
                "allowed_models": _texts("replaces those it has"),
                **options,
            },
            ("ticket_id",),
        ),
        _tool(
            "task_archive", f"Mark a ticket as Done and move it to the archive. {_ACK}",
            {**_ONE_TICKET, **options}, ("ticket_id",),
        ),
        _tool(
            "task_reject", f"Mark a ticket as Rejected and move it to the archive. {_ACK}",
            {**_ONE_TICKET, **options}, ("ticket_id",),
        ),
    ]


def _reads(project: Project) -> list[types.Tool]:
    axes = {
        axis.name: {
            "type": "array",
            "items": {"type": "string", **({"enum": list(axis.known)} if axis.values else {})},
            "description": f"tickets with any of these {axis.name} labels",
        }
        for axis in project.labels.axes
    }
    tools = [
        _tool(
            "task_read", f"Return a ticket by its id, such as {project.ids.format(42)}.",
            _ONE_TICKET, ("ticket_id",),
        ),
        _tool(
            "task_list",
            f"List the tickets that match all given filters, {DEFAULT_PAGE_LIMIT} at a time by default. {_PAGES}",
            {
                **_DETAIL,
                **_PAGE,
                "include_archived": {
                    "type": "boolean", "default": False, "description": "include Done and Rejected tickets",
                },
                "status": _choice(STATUSES),
                "priority": _choice(PRIORITIES),
                "component": _text(),
                "type": _choice(TYPES),
                "effort": _choice(EFFORTS),
                "depends_on": _text("only tickets that depend on this one"),
                "classification": _choice(CLASSIFICATIONS),
                "labels": _texts("only tickets that have all of these labels"),
                **axes,
            },
        ),
        _tool(
            "task_search",
            f"Search titles and texts, {DEFAULT_PAGE_LIMIT} tickets at a time by default, each with the "
            f"place that matches. {_PAGES}",
            {
                **_DETAIL,
                **_PAGE,
                "term": _text("what to look for; capitals do not matter"),
                "include_archived": {"type": "boolean", "default": True},
            },
            ("term",),
        ),
        _tool(
            "task_next_number",
            "Return the next free ticket number, for display. task_create takes the number itself.",
        ),
        _tool(
            "task_deps", "Return what a ticket depends on and what depends on it.",
            {**_DETAIL, **_ONE_TICKET}, ("ticket_id",),
        ),
        _tool(
            "task_test_labels",
            "Return what to give the project's test runner for a ticket's test labels, as {ticket_id, "
            "atoms, marker_expr, errors}. With errors the expression is empty and must not be read as "
            "\"run everything\". No atoms and no errors means that the ticket has no test labels.",
            _ONE_TICKET, ("ticket_id",),
        ),
        _tool(
            "task_graph",
            "Return dependencies over any number of steps as {nodes, edges}, of the whole board or from "
            "some tickets on. An edge {from: A, to: B} means that A depends on B. All edges of this "
            "page's tickets are there; a ticket on another page is only an id with out_of_page. "
            f"{_PAGES}",
            {
                **_DETAIL,
                **_PAGE,
                "roots": _texts("ids to start from; the whole board without them"),
                "ticket_id": _text("the same for one ticket"),
                "direction": _choice(DIRECTIONS, "which way to follow the dependencies", "both"),
            },
        ),
        _tool(
            "task_chunk_members",
            "Return the ids that an Epic bundles, as they were set. Empty for an Epic without any.",
            _ONE_TICKET, ("ticket_id",),
        ),
        _tool(
            "task_is_blocked",
            "Say whether a ticket waits for another, over any number of steps: {blocked, blocked_by: "
            "[{id, status}]}. Every dependency that is not Done blocks, a rejected one too.",
            _ONE_TICKET, ("ticket_id",),
        ),
        _tool("task_board", "Count all tickets by status, priority, component and effort."),
    ]
    if axes:
        tools.append(_tool("task_release_rollup", f"Count all tickets by label: {', '.join(axes)}."))
    return tools


def _maintenance(project: Project) -> list[types.Tool]:
    modes = [mode.value for mode in EnforcementMode]
    strictness = {"release_enforcement": _choice(modes, default=EnforcementMode.LEGACY_READ_NEW_WRITE.value)}
    return [
        _tool(
            "task_validate",
            "Check all tickets: ids that are there twice, dependencies on tickets that are not there, "
            "missing fields, labels, and on a board of files whether folders, names and INDEX.md fit. "
            "Returns {errors, warnings, ticket_count, ok}.",
            strictness if project.labels.required is not None else {},
        ),
        _tool(
            "task_publication",
            "Say how far the board is sent to its private Git repository: {state, reason, ...}, where state is "
            "off, stopped, failing, pending or current. A ticket that is not listed as waiting has arrived at "
            "the revision that task_read shows, unless whole_board_waits.",
        ),
        _tool(
            "task_check_branch",
            "Say whether the checkout of a path is on the branch where the project files its tickets. "
            "exit_code 3 means that it is not.",
            {"path": _text("a path in the checkout")}, ("path",),
        ),
    ]
