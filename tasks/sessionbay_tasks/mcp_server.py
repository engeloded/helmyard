"""The MCP server of one project, on standard input and output.

It only turns arguments into calls of the backend. Answers are kept small, as a model reads
them: a write gives only the changed fields, and lists come in pages.
"""

from __future__ import annotations

import asyncio
import base64
import dataclasses
import json
from collections.abc import Callable, Iterable
from pathlib import Path
from typing import Any

import mcp.types as types
from mcp.server import Server
from mcp.server.stdio import stdio_server

from sessionbay_tasks import publication_status, publish_commands
from sessionbay_tasks.backend import TaskBackend
from sessionbay_tasks.branch import check_branch
from sessionbay_tasks.errors import TaskCoreError
from sessionbay_tasks.filters import label_filter
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.labels import EnforcementMode
from sessionbay_tasks.mcp_tools import DEFAULT_PAGE_LIMIT, DETAIL_LEVELS, MAX_PAGE_LIMIT, tools_for
from sessionbay_tasks.model import (
    Classification,
    Effort,
    Priority,
    Ticket,
    TicketStatus,
    TicketType,
)
from sessionbay_tasks.settings import Project
from sessionbay_tasks.sqlite_backend import SqliteBackend
from sessionbay_tasks.text_check import refuse_fields_in_text, refuse_new_text
from sessionbay_tasks.ticket_file import author_text
from sessionbay_tasks.update_validation import given_dependencies

_SNIPPET_CHARS = 180


# ---------------------------------------------------------------------- answers


def _answer(data: dict[str, Any]) -> list[types.TextContent]:
    text = json.dumps(data, separators=(",", ":"), ensure_ascii=False)
    return [types.TextContent(type="text", text=text)]


def _detail(args: dict) -> str:
    detail = args.get("detail", "summary")
    if detail not in DETAIL_LEVELS:
        raise ValueError(f"detail must be one of {', '.join(DETAIL_LEVELS)}")
    return detail


def ticket_to_dict(
    ids: TicketIds, t: Ticket, *, detail: str = "summary", snippet: str | None = None
) -> dict[str, Any]:
    """With *detail* "full" the ``text`` is what the author wrote: the table of fields above it is the other keys,
    and ``task_update`` takes the text alone."""
    shown: dict[str, Any] = {"id": t.id}
    if detail != "ids":
        shown.update({
            "title": t.title,
            "type": t.type.value,
            "priority": t.priority.value,
            "status": t.status.value,
            "component": t.component,
            "depends_on": list(t.depends_on),
            "effort": t.effort.value,
            "classification": t.classification.value,
        })
    if detail == "full":
        text, editable = author_text(ids, t)
        shown.update({
            "created": t.created,
            "updated": t.updated,
            "related": t.related,
            "text": text,
            **({} if editable else {"text_editable": False}),
            "labels": list(t.labels),
            "allowed_models": list(t.allowed_models),
            **({"replaced_by": list(t.replaced_by)} if t.replaced_by else {}),
            **({"revision": t.revision} if t.revision is not None else {}),
        })
    if snippet is not None:
        shown["snippet"] = snippet
    return shown


def matched_snippet(ticket: Ticket, term: str, max_chars: int = _SNIPPET_CHARS) -> str:
    """The part of the title or text around the first match."""
    wanted = term.lower()
    text = " ".join((ticket.title if wanted in ticket.title.lower() else ticket.body).split())
    index = max(0, text.lower().find(wanted))
    end = min(len(text), max(0, index - max_chars // 3) + max_chars)
    start = max(0, end - max_chars)
    snippet = text[start:end]
    if start:
        snippet = "…" + snippet[1:]
    if end < len(text):
        snippet = snippet[:-1] + "…"
    return snippet


# ---------------------------------------------------------------------- pages


def _encode_cursor(ticket_id: str) -> str:
    payload = json.dumps({"v": 1, "id": ticket_id}, separators=(",", ":"), sort_keys=True)
    return base64.urlsafe_b64encode(payload.encode()).decode("ascii").rstrip("=")


class TaskTools:
    """The tools of *project*. Each call runs *check*, which refuses settings that have changed,
    and opens the board anew: the server can run for days, and the board be moved meanwhile.
    What is wrong with it is an answer, and not a server that does not start."""

    def __init__(
        self, project: Project, open_backend: Callable[[], TaskBackend],
        check: Callable[[], None] = lambda: None,
    ) -> None:
        self._project = project
        self._open_backend = open_backend
        self._check = check
        self.tools = tools_for(project)
        self._handlers: dict[str, Callable[[TaskBackend, dict], Any]] = {
            "task_create": self._create,
            "task_create_chunk": self._create_chunk,
            "task_attach_chunk_members": self._attach_chunk_members,
            "task_read": lambda backend, args: ticket_to_dict(
                project.ids, backend.read(args["ticket_id"]), detail="full"
            ),
            "task_update": self._update,
            "task_restructure": lambda backend, args: backend.restructure(
                {key: value for key, value in args.items() if key not in ("apply", "expect")},
                apply=args.get("apply", False), expect=args.get("expect"),
            ),
            "task_archive": self._archive,
            "task_reject": self._reject,
            "task_list": self._list,
            "task_search": self._search,
            "task_next_number": lambda backend, _args: {"next_number": backend.next_number()},
            "task_deps": self._deps,
            "task_test_labels": lambda backend, args: backend.resolve_test_labels(args["ticket_id"]),
            "task_graph": self._graph,
            "task_chunk_members": lambda backend, args: {
                "members": backend.chunk_members(args["ticket_id"])
            },
            "task_is_blocked": lambda backend, args: backend.is_blocked(args["ticket_id"]),
            "task_board": lambda backend, _args: backend.board(),
            "task_release_rollup": lambda backend, _args: backend.release_rollup(),
            "task_validate": self._validate,
            "task_publication": lambda backend, _args: publish_commands.publication(backend)[1],
        }

    def call(self, name: str, args: dict) -> list[types.TextContent]:
        try:
            return _answer({"ok": True, "data": self._data(name, args)})
        except (TaskCoreError, OSError) as exc:
            return _answer({"ok": False, "error": str(exc)})
        except (KeyError, ValueError, TypeError) as exc:
            return _answer({"ok": False, "error": f"invalid arguments: {exc}"})

    def _data(self, name: str, args: dict) -> Any:
        if name not in {tool.name for tool in self.tools}:
            raise ValueError(f"unknown tool: {name}")
        self._check()
        if name == "task_check_branch":  # needs no board
            return check_branch(Path(args["path"]), self._project.files.branch)
        backend = self._open_backend()
        found = self._handlers[name](backend, args)
        told = publication_status.short(self._project, backend.publication) if isinstance(backend, SqliteBackend) else None
        failure = backend.backup_failure if isinstance(backend, SqliteBackend) else None
        return {
            **found, **({"publication": told} if told is not None else {}), **({"backup": failure} if failure is not None else {}),
        } if told is not None or failure is not None else found

    # ------------------------------------------------------------------ writes

    @staticmethod
    def _ack(ticket: Ticket, fields: Iterable[str]) -> dict[str, Any]:
        revision = {"revision": ticket.revision} if ticket.revision is not None else {}
        return {"id": ticket.id, "changed_fields": sorted(set(fields)), **revision}

    @staticmethod
    def _write_options(args: dict) -> dict[str, Any]:
        return {"commit": args.get("commit", True), "if_revision": args.get("if_revision")}

    def _create(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        template = Ticket(
            id=self._project.ids.placeholder,
            title=args["title"],
            type=TicketType(args["type"]),
            priority=Priority(args["priority"]),
            status=TicketStatus(args.get("status", "Todo")),
            component=args["component"],
            created="",
            updated="",
            depends_on=tuple(args.get("depends_on", [])),
            effort=Effort(args["effort"]),
            related=args.get("related", "None"),
            body=args.get("body", ""),
            classification=Classification(args.get("classification", "other")),
            labels=tuple(args.get("labels", [])),
            allowed_models=tuple(args.get("allowed_models", [])),
        )
        refuse_fields_in_text(self._project, template)
        dependencies = given_dependencies(self._project.ids, backend.read, template.depends_on)
        template = dataclasses.replace(template, depends_on=dependencies)
        return self._ack(backend.create_next(template, commit=args.get("commit", True)), (
            "title", "type", "priority", "status", "component", "depends_on",
            "effort", "related", "body", "classification", "labels", "allowed_models",
        ))

    def _create_chunk(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        epic = backend.create_chunk(
            list(args["members"]),
            args["title"],
            component=args["component"],
            priority=Priority(args.get("priority", "P1")),
            effort=Effort(args.get("effort", "L")),
            classification=Classification(args.get("classification", "other")),
            labels=tuple(args.get("labels", [])),
            allowed_models=tuple(args.get("allowed_models", [])),
            related=args.get("related", "None"),
            commit=args.get("commit", True),
        )
        return self._ack(epic, (
            "members", "title", "type", "priority", "status", "component", "effort",
            "related", "classification", "labels", "allowed_models",
        ))

    def _attach_chunk_members(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        epic = backend.attach_chunk_members(
            args["epic_id"], list(args["members"]), **self._write_options(args)
        )
        return self._ack(epic, ("members",))

    def _update(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        convert: dict[str, Callable[[Any], Any]] = {
            "status": TicketStatus,
            "priority": Priority,
            "depends_on": tuple,
            "body": lambda text: text,
            "component": lambda text: text,
            "classification": Classification,
            "labels": tuple,
            "allowed_models": tuple,
        }
        changes = {field: to(args[field]) for field, to in convert.items() if field in args}
        if "body" in changes:
            refuse_new_text(backend, args["ticket_id"], changes["body"])
        ticket = backend.update(args["ticket_id"], **changes, **self._write_options(args))
        return self._ack(ticket, changes)

    def _archive(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        return self._ack(backend.archive(args["ticket_id"], **self._write_options(args)), ("status",))

    def _reject(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        return self._ack(backend.reject(args["ticket_id"], **self._write_options(args)), ("status",))

    # ------------------------------------------------------------------ reads

    def _list(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        detail = _detail(args)
        convert: dict[str, Callable[[Any], Any]] = {
            "status": TicketStatus,
            "priority": Priority,
            "component": lambda text: text,
            "type": TicketType,
            "effort": Effort,
            "depends_on": lambda text: text,
            "classification": Classification,
            "labels": tuple,
        }
        include_archived = args.get("include_archived", False)
        tickets = backend.list(
            include_archived=include_archived,
            label_filter=label_filter(
                self._project, {axis.name: args.get(axis.name, ()) for axis in self._project.labels.axes}
            ),
            **{field: to(args[field]) for field, to in convert.items() if field in args},
        )
        shown = {**args, "detail": detail, "include_archived": include_archived}
        selected, page = self._page(tickets, shown, "task_list")
        return {"items": [ticket_to_dict(self._project.ids, t, detail=detail) for t in selected], "page": page}

    def _search(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        detail, term = _detail(args), args["term"]
        include_archived = args.get("include_archived", True)
        tickets = backend.search(term, include_archived=include_archived)
        shown = {**args, "detail": detail, "include_archived": include_archived}
        selected, page = self._page(tickets, shown, "task_search")
        items = [
            ticket_to_dict(
                self._project.ids, t, detail=detail, snippet=matched_snippet(t, term) if detail != "ids" else None
            )
            for t in selected
        ]
        return {"items": items, "page": page}

    def _deps(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        detail = _detail(args)
        found = backend.deps(args["ticket_id"])
        return {
            key: [ticket_to_dict(self._project.ids, t, detail=detail) for t in found[key]]
            for key in ("depends_on", "depended_on_by")
        }

    def _graph(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        detail, direction = _detail(args), args.get("direction", "both")
        roots = args.get("roots")
        if roots is None and "ticket_id" in args:
            roots = [args["ticket_id"]]
        found = backend.graph(roots=roots, direction=direction)
        shown = {**args, "detail": detail, "direction": direction}
        selected, page = self._page(found["nodes"], shown, "task_graph")
        here = {ticket.id for ticket in selected}
        edges = [edge for edge in found["edges"] if edge["from"] in here or edge["to"] in here]
        elsewhere = {end for edge in edges for end in (edge["from"], edge["to"]) if end not in here}
        return {
            "nodes": [
                *(ticket_to_dict(self._project.ids, ticket, detail=detail) for ticket in selected),
                *({"id": end, "out_of_page": True} for end in sorted(elsewhere, key=self._end_key)),
            ],
            "edges": edges,
            "page": page,
        }

    def _validate(self, backend: TaskBackend, args: dict) -> dict[str, Any]:
        value = args.get("release_enforcement", EnforcementMode.LEGACY_READ_NEW_WRITE.value)
        try:
            mode = EnforcementMode(value)
        except ValueError as exc:
            raise TaskCoreError(f"invalid release_enforcement value {value!r}") from exc
        return backend.validate(enforcement_mode=mode)

    # ------------------------------------------------------------------ pages

    def _end_key(self, end: str) -> tuple[int, int, str]:
        """Tickets by number, then whatever else a dependency names."""
        match = self._project.ids.any_width.fullmatch(end)
        return (0, int(match.group(1)), end) if match else (1, 0, end)

    def _decode_cursor(self, value: Any) -> tuple[int, str]:
        try:
            padded = value + "=" * (-len(value) % 4)
            payload = json.loads(base64.b64decode(padded.encode("ascii"), altchars=b"-_", validate=True))
            match = self._project.ids.any_width.fullmatch(payload["id"])
            if set(payload) == {"v", "id"} and payload["v"] == 1 and match:
                return int(match.group(1)), payload["id"]
        except (ValueError, TypeError, KeyError) as exc:
            raise ValueError("cursor is malformed") from exc
        raise ValueError("cursor is malformed")

    def _page(self, tickets: list[Ticket], args: dict, tool: str) -> tuple[list[Ticket], dict[str, Any]]:
        limit = args.get("limit", DEFAULT_PAGE_LIMIT)
        if isinstance(limit, bool) or not isinstance(limit, int) or not 1 <= limit <= MAX_PAGE_LIMIT:
            raise ValueError(f"limit must be an integer from 1 to {MAX_PAGE_LIMIT}")
        ordered = sorted(tickets, key=lambda ticket: (ticket.number, ticket.id))
        if "cursor" in args:
            after = self._decode_cursor(args["cursor"])
            ordered = [ticket for ticket in ordered if (ticket.number, ticket.id) > after]
        selected = ordered[:limit]
        omitted = len(ordered) - len(selected)
        more = omitted > 0
        cursor = _encode_cursor(selected[-1].id) if more else None
        return selected, {
            "limit": limit,
            "returned": len(selected),
            "has_more": more,
            "next_cursor": cursor,
            "truncation": {
                "occurred": more,
                "omitted_count": omitted,
                "omitted": f"{omitted} ticket(s) after {selected[-1].id}" if more else None,
                "continue_with": (
                    {"tool": tool, "arguments": {**args, "cursor": cursor, "limit": limit}} if more else None
                ),
                "operationally_complete": not more,
            },
        }


def serve(project: Project, open_backend: Callable[[], TaskBackend], check: Callable[[], None]) -> None:
    """Answer until standard input ends."""
    tools = TaskTools(project, open_backend, check)
    server = Server("sessionbay-tasks")

    @server.list_tools()
    async def list_tools() -> list[types.Tool]:
        return tools.tools

    @server.call_tool()
    async def call_tool(name: str, arguments: dict) -> list[types.TextContent]:
        return tools.call(name, arguments)

    async def run() -> None:
        async with stdio_server() as (read, write):
            await server.run(read, write, server.create_initialization_options())

    asyncio.run(run())
