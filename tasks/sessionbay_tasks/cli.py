"""``taskctl``, the command line. It only turns arguments into calls of the backend.

With ``--json`` the answer is ``{"ok": true, "data": ...}`` or ``{"ok": false, "error": ...}``.
"""

from __future__ import annotations

import argparse
import contextlib
import io
import json
import os
import sys
from collections.abc import Callable
from pathlib import Path
from types import ModuleType
from typing import Any

from sessionbay_tasks import backups, projects
from sessionbay_tasks.backend import TaskBackend
from sessionbay_tasks.branch import check_branch
from sessionbay_tasks.cli_parser import axis_dest, build_parser
from sessionbay_tasks.cli_print import backups_text, move_text, print_answer, publish_text, restore_text
from sessionbay_tasks.errors import (
    BackendUnsupportedError,
    BoardError,
    DefaultMappingMissingError,
    ProjectChoiceError,
    SettingsRefused,
    TaskCoreError,
    TicketNotFound,
)
from sessionbay_tasks.git import TooSlow
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.filters import label_filter
from sessionbay_tasks.graph import direct_edges
from sessionbay_tasks.labels import EnforcementMode, LabelFilter
from sessionbay_tasks.model import (
    Classification,
    Effort,
    Priority,
    Ticket,
    TicketStatus,
    TicketType,
)
from sessionbay_tasks.projects import Places, Registry
from sessionbay_tasks.release_report import ReleaseReports
from sessionbay_tasks.settings import Project
from sessionbay_tasks.sqlite_backend import SqliteBackend
from sessionbay_tasks.ticket_file import as_stored, author_text, inline_fields

EXIT_OK = 0
EXIT_ERROR = 1
EXIT_NOT_FOUND = 2

Answer = tuple[int, Any]


def ticket_to_dict(t: Ticket) -> dict[str, Any]:
    return {
        "id": t.id,
        "title": t.title,
        "type": t.type.value,
        "priority": t.priority.value,
        "status": t.status.value,
        "component": t.component,
        "created": t.created,
        "updated": t.updated,
        "depends_on": list(t.depends_on),
        "effort": t.effort.value,
        "related": t.related,
        "body": t.body,
        "classification": t.classification.value,
        "labels": list(t.labels),
        "allowed_models": list(t.allowed_models),
        **({"replaced_by": list(t.replaced_by)} if t.replaced_by else {}),
        **({"revision": t.revision} if t.revision is not None else {}),
    }


def _entries(text: str) -> tuple[str, ...]:
    return tuple(entry.strip() for entry in text.split(",") if entry.strip())


# ---------------------------------------------------------------------- writes


def _create(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    template = Ticket(
        id=backend.project.ids.placeholder,
        title=args.title,
        type=TicketType(args.type),
        priority=Priority(args.priority),
        status=TicketStatus(args.status),
        component=args.component,
        created="",
        updated="",
        depends_on=_entries(args.depends_on),
        effort=Effort(args.effort),
        related=args.related,
        body=args.body,
        classification=Classification(args.classification),
        labels=_entries(args.labels),
        allowed_models=_entries(args.allowed_models),
    )
    return EXIT_OK, ticket_to_dict(backend.create_next(template, commit=not args.no_commit))


def _create_from(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    """A new ticket whose fields are JSON, as its text can be longer than an argument."""
    from sessionbay_tasks import document_edit, restructure_plan

    values = restructure_plan.read_new(restructure_plan.from_file(args.file))
    project = backend.project
    template = Ticket(**{
        "id": project.ids.placeholder, "status": TicketStatus.TODO, "created": "", "updated": "", "depends_on": (),
        "related": "None", "body": "", **values,
    })
    if text := document_edit.without_blank_ends(template.body):
        document = as_stored(project, template, body_is_document=False)
        stored = author_text(project.ids, document)[0]
        if fields := [one for one in inline_fields(project, document.body) if one[0] != "Status"]:
            # A reader of files takes them for the ticket's own, in place of those that were given. Only of the status the table's counts.
            raise ValueError(f"the ticket: body has '**{fields[0][0]}:**' above its first section, where it counts as a field. Put a section above it")
        if not stored.endswith(text.rstrip()):
            raise ValueError("the ticket: body begins like a whole ticket file. Give only the text below the fields")
    return EXIT_OK, ticket_to_dict(backend.create_next(template, commit=not args.no_commit))


def _chunk_create(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    epic = backend.create_chunk(
        list(_entries(args.members)),
        args.title,
        component=args.component,
        priority=Priority(args.priority),
        effort=Effort(args.effort),
        classification=Classification(args.classification),
        labels=_entries(args.labels),
        allowed_models=_entries(args.allowed_models),
        related=args.related,
        commit=not args.no_commit,
    )
    return EXIT_OK, ticket_to_dict(epic)


def _chunk_attach_members(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    epic = backend.attach_chunk_members(
        args.epic_id, list(_entries(args.members)), commit=not args.no_commit, if_revision=args.if_revision
    )
    return EXIT_OK, ticket_to_dict(epic)


def _update(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    convert: dict[str, Callable[[str], Any]] = {
        "status": TicketStatus,
        "priority": Priority,
        "depends_on": _dependencies,
        "body": str,
        "component": str,
        "classification": Classification,
        "labels": _entries,
        "allowed_models": _entries,
    }
    changes = {
        field: to(value) for field, to in convert.items() if (value := getattr(args, field)) is not None
    }
    ticket = backend.update(
        args.ticket_id, **changes, commit=not args.no_commit, if_revision=args.if_revision
    )
    return EXIT_OK, ticket_to_dict(ticket)


def _dependencies(text: str) -> tuple[str, ...]:
    """Only an empty text means none. An empty entry is kept, for the backend to refuse."""
    return tuple(entry.strip() for entry in text.split(",")) if text else ()


def _archive(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    return _moved(backend.archive, args)


def _reopen(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    return _moved(backend.reopen, args)


def _reject(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    return _moved(backend.reject, args)


def _moved(move: Callable[..., Ticket], args: argparse.Namespace) -> Answer:
    return EXIT_OK, ticket_to_dict(
        move(args.ticket_id, commit=not args.no_commit, if_revision=args.if_revision)
    )


# ---------------------------------------------------------------------- reads


def _read(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    ticket = backend.read(args.ticket_id)
    if not args.parts:
        return EXIT_OK, ticket_to_dict(ticket)
    text, editable = author_text(backend.project.ids, ticket)
    parts = {key: value for key, value in ticket_to_dict(ticket).items() if key != "body"}
    return EXIT_OK, {**parts, "text": text, "text_editable": editable}


def _list(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    convert: dict[str, Callable[[str], Any]] = {
        "status": TicketStatus,
        "priority": Priority,
        "component": str,
        "type": TicketType,
        "effort": Effort,
        "depends_on": str,
        "classification": Classification,
        "labels": _entries,
    }
    wanted = {
        field: to(value) for field, to in convert.items() if (value := getattr(args, field)) is not None
    }
    tickets = backend.list(
        include_archived=args.include_archived, label_filter=_label_filter(backend, args), **wanted
    )
    return EXIT_OK, [ticket_to_dict(t) for t in tickets]


def _label_filter(backend: TaskBackend, args: argparse.Namespace) -> LabelFilter:
    axes = backend.project.labels.axes
    return label_filter(
        backend.project,
        {axis.name: getattr(args, axis_dest(axis.name)) for axis in axes},
        getattr(args, "contract", None),
    )


def _restructure(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    from sessionbay_tasks import restructure_plan

    answer = backend.restructure(restructure_plan.from_file(args.plan), apply=args.apply, expect=args.expect)
    return (EXIT_OK if answer["ok"] else EXIT_ERROR), answer


def _validate_release_filter(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    return EXIT_OK, _label_filter(backend, args).as_dict()


def _search(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    tickets = backend.search(args.term, include_archived=not args.exclude_archived)
    return EXIT_OK, [ticket_to_dict(t) for t in tickets]


def _next_number(backend: TaskBackend, _args: argparse.Namespace) -> Answer:
    return EXIT_OK, {"next_number": backend.next_number()}


def _deps(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    found = backend.deps(args.ticket_id)
    return EXIT_OK, {
        key: [ticket_to_dict(t) for t in found[key]] for key in ("depends_on", "depended_on_by")
    }


def _test_labels(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    result = backend.resolve_test_labels(args.ticket_id)
    return (EXIT_ERROR if result["errors"] else EXIT_OK), result


def _graph(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    roots = args.roots
    if roots is None and args.ticket_id is not None:
        roots = [args.ticket_id]
    result = backend.graph(roots=roots, direction=args.direction)
    return EXIT_OK, {
        "nodes": [ticket_to_dict(t) for t in result["nodes"]],
        "edges": list(result["edges"]),
    }


def _chunk_members(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    return EXIT_OK, {"members": backend.chunk_members(args.ticket_id)}


def _is_blocked(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    return EXIT_OK, backend.is_blocked(args.ticket_id)


def _board_snapshot(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    snapshot = backend.board_snapshot()
    if args.no_text:
        tickets = [ticket_to_dict(t) for t in snapshot["tickets"]]
        for ticket in tickets:
            del ticket["body"]
        edges = direct_edges(backend.project.ids, snapshot["tickets"])
        return EXIT_OK, {**snapshot, "tickets": tickets, "edges": edges}
    return EXIT_OK, {**snapshot, "tickets": [ticket_to_dict(t) for t in snapshot["tickets"]]}


def _history(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    detail = backend.history(args.ticket_id)
    if detail.text is not None and not detail.linked:
        print(f"note: the text of {detail.ticket_id} does not name this detail text", file=sys.stderr)
    return EXIT_OK, {"ticket_id": detail.ticket_id, "detail": detail.text}


def _log(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    if not isinstance(backend, SqliteBackend):
        raise BoardError("this board is in files, whose changes their own repository keeps")
    return EXIT_OK, backend.log(args.ticket_id)


def _board(backend: TaskBackend, _args: argparse.Namespace) -> Answer:
    return EXIT_OK, backend.board()


def _release_rollup(backend: TaskBackend, _args: argparse.Namespace) -> Answer:
    return EXIT_OK, backend.release_rollup()


# ---------------------------------------------------------------------- maintenance


def _files(backend: TaskBackend, command: str) -> FilesBackend:
    if not isinstance(backend, FilesBackend):
        raise BackendUnsupportedError(command)
    return backend


def _validate(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    mode = getattr(args, "release_enforcement", EnforcementMode.LEGACY_READ_NEW_WRITE)
    result = backend.validate(enforcement_mode=EnforcementMode(mode))
    return (EXIT_OK if result["ok"] else EXIT_ERROR), result


def _migrate(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    files = _files(backend, "migrate")
    ids = None
    if args.ticket_ids is not None:
        ids = [backend.project.ids.canonical(ticket_id) for ticket_id in args.ticket_ids]
    return EXIT_OK, files.migrate_corpus(
        ticket_ids=ids, dry_run=not args.apply, commit=not args.no_commit
    )


def _reconcile_index(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    files = _files(backend, "reconcile-index")
    return EXIT_OK, files.reconcile_index(dry_run=not args.apply, commit=not args.no_commit)


def _release_migrate(backend: ReleaseReports, args: argparse.Namespace) -> Answer:
    return EXIT_OK, backend.migrate_release_labels(
        args.mapping, dry_run=not args.apply, commit=not args.no_commit, contract_path=args.contract
    )


def _release_completeness(backend: ReleaseReports, args: argparse.Namespace) -> Answer:
    result = backend.release_completeness(args.contract)
    return (EXIT_OK if result["ok"] else EXIT_ERROR), result


def _release_readiness_report(backend: ReleaseReports, args: argparse.Namespace) -> Answer:
    mapping = args.mapping
    if mapping is None:
        mapping = backend.default_mapping_path
        try:
            with mapping.open("rb"):
                pass
        except OSError as exc:
            raise DefaultMappingMissingError(str(mapping)) from exc
    result = backend.release_readiness_report(
        args.contract, mapping_path=mapping, anchors_reviewed=args.anchors_reviewed
    )
    return (EXIT_OK if result[backend.project.release.ready_key] else EXIT_ERROR), result


def _backup(backend: TaskBackend, args: argparse.Namespace) -> Answer:
    if not isinstance(backend, SqliteBackend):
        raise BoardError("this board is in files, which their own repository keeps")
    folder = args.folder.absolute() if args.folder is not None else backups.folder_of(backend.project)
    return EXIT_OK, {"file": str(backups.make(backend.project, folder))}


COMMANDS: dict[str, Callable[[TaskBackend, argparse.Namespace], Answer]] = {
    "create": _create,
    "create-from": _create_from,
    "chunk-create": _chunk_create,
    "chunk-attach-members": _chunk_attach_members,
    "read": _read,
    "update": _update,
    "restructure": _restructure,
    "archive": _archive,
    "reopen": _reopen,
    "reject": _reject,
    "list": _list,
    "search": _search,
    "validate-release-filter": _validate_release_filter,
    "next-number": _next_number,
    "deps": _deps,
    "test-labels": _test_labels,
    "graph": _graph,
    "is-blocked": _is_blocked,
    "chunk-members": _chunk_members,
    "board-snapshot": _board_snapshot,
    "history": _history,
    "log": _log,
    "board": _board,
    "status": _board,
    "release-rollup": _release_rollup,
    "publication": lambda backend, _args: _publish_commands().publication(backend),
    "backup": _backup,
    "export": lambda backend, args: _publish_commands().write_export(backend, args.folder),
    "validate": _validate,
    "migrate": _migrate,
    "reconcile-index": _reconcile_index,
    "release-migrate": _release_migrate,
    "release-completeness": _release_completeness,
    "release-readiness-report": _release_readiness_report,
}


# ---------------------------------------------------------------------- without a board


def _project_command(args: argparse.Namespace) -> int:
    """``project ...`` works before there is any project, and with broken settings."""
    places = Places.from_environment()
    if args.action == "add":
        return _add_project(args, places)
    if args.action == "init":
        with projects.registering(places):
            project = Registry.read(places).choose(args.name, Path.cwd())
            made = projects.init_board(project, places, adopt=args.adopt)
        return _done(
            args, {"name": project.name, "board": _place(project), "made": made.new, **_found(made)},
            f"{'made the board' if made.new else 'the board is there already'}: {_place(project)}"
            f"{_with_tickets(made)}",
        )
    if args.action == "import":
        return _import(args, places)
    if args.action == "restore":
        return _restore(args, places)
    if args.action == "publish":
        return _project_publish(args, places)
    if args.action in ("settings", "configure"):
        return _configure(args, places)
    registry = Registry.read(places)
    if args.action == "list":
        from sessionbay_tasks.configuring import root_of_refused, without_login

        found = [
            {"name": name, "root": str(project.root), "board": _place(project), "error": None, "backend": project.backend,
             "prefix": project.ids.prefix, "label_axes": [axis.name for axis in project.labels.axes]}
            if (project := registry.projects.get(name)) is not None
            else {"name": name, "root": root_of_refused(places, name), "board": None, "error": without_login(str(registry.refused[name]))}
            for name in registry.names
        ]
        lines = [f"  {p['name']}  {p['error'] or p['root']}" for p in found]
        return _done(args, found, "\n".join(lines) or "(no projects)")
    return _check_projects(args, registry)


def _add_project(args: argparse.Namespace, places: Places) -> int:
    given = {
        "use_database": args.database is not None,
        "database_path": Path(args.database) if args.database else None,
    }
    projects.new_settings(places, args.name, args.root, args.prefix, **given)  # before a folder is made
    with projects.registering(places):
        project = projects.add_project(places, args.name, args.root, args.prefix, adopt=args.adopt, **given)
        try:
            made = projects.init_board(project, places, adopt=args.adopt)
        except (TaskCoreError, OSError) as exc:
            raise ProjectChoiceError(
                f"project {args.name} was added, but its board was not made: {exc}\n"
                f"When that is solved: sessionbay taskctl project init {args.name}"
            ) from exc
    return _done(
        args,
        {"name": project.name, "settings": str(places.file(args.name)), "board": _place(project), **_found(made)},
        f"added project {project.name}, with its board at {_place(project)}{_with_tickets(made)}",
    )


def _publish_commands() -> ModuleType:
    """Not loaded for the commands that agents give all day. A test names all such modules."""
    from sessionbay_tasks import publish_commands

    return publish_commands


def _import(args: argparse.Namespace, places: Places) -> int:
    from sessionbay_tasks import importing, returning

    if args.undo and args.database is not None:
        raise ProjectChoiceError("--database is for the way into a database, not for --undo")
    if args.write and not args.undo:
        raise ProjectChoiceError("--write goes with --undo")
    if args.write:
        answer = returning.write_back(places, args.name, apply=args.apply)
    elif args.undo:
        answer = importing.undo(places, args.name, apply=args.apply)
    else:
        path = Path(args.database) if args.database is not None else None
        answer = importing.import_board(places, args.name, path=path, apply=args.apply)
    _done(args, answer, move_text(answer, undo=args.undo))
    return EXIT_OK if answer["ok"] else EXIT_ERROR


def _restore(args: argparse.Namespace, places: Places) -> int:
    from sessionbay_tasks import restoring

    wish = restoring.Wish(args.backup, args.published, args.root, args.remote, args.branch, args.leave_waiting)
    if wish == restoring.Wish() and not args.apply:
        found = restoring.backups_of(places, args.name)
        return _done(args, found, backups_text(found))
    answer = restoring.restore(places, args.name, wish, apply=args.apply)
    _done(args, answer, restore_text(answer))
    return EXIT_OK if answer["ok"] else EXIT_ERROR


def _project_publish(args: argparse.Namespace, places: Places) -> int:
    code, answer = _publish_commands().project_publish(places, args)
    _done(args, answer, publish_text(answer))
    return code


def _configure(args: argparse.Namespace, places: Places) -> int:
    from sessionbay_tasks import configuring

    if args.action == "settings":
        found = configuring.read(places, args.name)
        return _done(args, found, found["text"] or found["withheld"] or str(found["error"]))
    data = sys.stdin.buffer.read(configuring.MAX_BYTES + 1)
    answer = configuring.configure(places, args.name, data, args.if_revision, check=args.check)
    return _done(args, answer, "these settings are right" if args.check else "the settings are saved")


def _publish(project: Project, args: argparse.Namespace, places: Places) -> int:
    code, answer = _publish_commands().publish(places, project.name, args)
    if args.background:
        return code
    if args.use_json:
        return _done(args, answer, "") or code
    print_answer(project, "verify" if "differences" in answer else "publication", answer)
    return code


def _found(made: projects.Made) -> dict[str, int]:
    return {} if made.tickets is None else {"tickets": made.tickets}


def _with_tickets(made: projects.Made) -> str:
    return "" if made.tickets is None else f", which was there with {made.tickets} ticket(s)"


def _check_projects(args: argparse.Namespace, registry: Registry) -> int:
    found = {
        name: projects.problems(registry.projects[name], registry)
        if name in registry.projects else [str(registry.refused[name])]
        for name in projects.names_or_all(registry, args.name)
    }
    lines = [
        f"  {name}  {'ok' if not problems else '; '.join(problems)}" for name, problems in found.items()
    ]
    _done(args, found, "\n".join(lines) or "(no projects)")
    return EXIT_ERROR if any(found.values()) else EXIT_OK


def _place(project: Project) -> str:
    return str(project.sqlite_path if project.sqlite_path and project.backend != "files" else project.tasks_dir)


def _done(args: argparse.Namespace, data: Any, text: str) -> int:
    print(json.dumps({"ok": True, "data": data}, indent=2) if args.use_json else text)
    return EXIT_OK


def _check_branch(project: Project, args: argparse.Namespace) -> int:
    """About the caller's folder, not the project's: "may I file a ticket here?" """
    path = Path(args.path).resolve() if args.path else Path.cwd()
    verdict = check_branch(path, project.files.branch)
    if args.use_json:
        print(json.dumps({"ok": True, "data": verdict}, indent=2))
    elif verdict["on_branch"]:
        print(f"on {verdict['branch']}")
    else:
        print(verdict["message"], file=sys.stderr)
    return verdict["exit_code"]


_INSTALL_SERVER = "run sessionbay tasks install --mcp"


def _serve(project: Project, places: Places) -> int:
    if os.environ.get(projects.SERVER_ENV) != "1":
        # Another Python may have packages of the same name in other versions.
        raise TaskCoreError(f"the MCP server's packages are not installed: {_INSTALL_SERVER}")
    try:
        from sessionbay_tasks.mcp_server import serve
    except ModuleNotFoundError as exc:
        if (exc.name or "").startswith("sessionbay_tasks"):
            raise
        raise TaskCoreError(
            f"the MCP server's packages are not installed ({exc.name}): {_INSTALL_SERVER}"
        ) from exc

    def check() -> None:
        # The tools were described from the settings, so others need another server.
        Registry.read(places).choose(project.name, project.root)
        if projects.settings_changed(project, places):
            raise ProjectChoiceError(
                f"the settings of project {project.name} have changed: start the MCP server again"
            )

    serve(project, lambda: projects.open_backend(project, places), check)
    return EXIT_OK


# ---------------------------------------------------------------------- main


def _leading_options(argv: list[str]) -> tuple[str | None, bool, list[str]]:
    """``--project`` and ``--json`` before the command, and the rest. The project is needed
    first, as the other options depend on it."""
    name, use_json, i = None, False, 0
    while i < len(argv):
        if _is_short(argv[i], "--json"):
            use_json = True
        elif argv[i].startswith("--project="):
            name = argv[i].partition("=")[2]
        elif argv[i] == "--project" and i + 1 < len(argv):
            i += 1
            name = argv[i]
        else:
            break
        i += 1
    return name, use_json, argv[i:]


def _is_short(given: str, option: str) -> bool:
    """Whether the parser takes it for this option, or it is the option."""
    return len(given) > 2 and option.startswith(given)


def _makes_a_pass(argv: list[str]) -> bool:
    """Whether the command sends what waits, and does not only compare an export."""
    try:
        with contextlib.redirect_stderr(io.StringIO()), contextlib.redirect_stdout(io.StringIO()):
            args = build_parser(None).parse_args(argv)
    except SystemExit:
        return False
    return args.command == "publish" and (args.background or not args.verify)


def main(argv: list[str] | None = None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    name, use_json, rest = _leading_options(argv)

    words = [word for word in rest if word != "--"]  # the parser passes over it

    def run() -> int:
        try:
            return _main(name, words, argv)
        except TooSlow:
            if name is not None and _makes_a_pass(argv):
                _publish_commands().note_slow(Places.from_environment(), name)
            raise

    def work() -> int:
        return _told(use_json, run)

    publishes = words[:1] == ["publish"] or words[:2] == ["project", "publish"] or (
        words[:2] == ["project", "restore"] and "--published" in words
    )
    return _publish_commands().alone(work) if publishes else work()


def _main(name: str | None, rest: list[str], argv: list[str]) -> int:
    if rest and rest[0] == "project":
        return _project_command(build_parser(None).parse_args(argv))
    first = rest[0].partition("=")[0] if rest else ""
    if first != "--project" and _is_short(first, "--project"):  # before Git is asked for a project
        raise ProjectChoiceError("give --project in full, before the command")
    project = _choose(name, rest)
    args = build_parser(project).parse_args(argv)
    if project is None or args.project != name:
        raise ProjectChoiceError("give --project in full, before the command")
    return _run(project, args)


def _told(use_json: bool, work: Callable[[], int]) -> int:
    """The exit code of *work*. What is wrong is told and not raised."""
    try:
        return work()
    except SettingsRefused as exc:
        return _fail(str(exc), EXIT_ERROR, use_json, code=exc.code, key=exc.key, reason=exc.reason)
    except TaskCoreError as exc:
        return _fail(str(exc), EXIT_NOT_FOUND if isinstance(exc, TicketNotFound) else EXIT_ERROR, use_json)
    except (KeyError, ValueError, TypeError) as exc:
        return _fail(f"invalid arguments: {exc}" if use_json else str(exc), EXIT_ERROR, use_json)
    except OSError as exc:
        return _fail(str(exc), EXIT_ERROR, use_json)


def _choose(name: str | None, rest: list[str]) -> Project | None:
    """The project, or None when the parser only has to show help or what is wrong."""
    helping = not rest or rest[0].startswith("-") or any(arg in ("-h", "--help") for arg in rest)
    try:
        return Registry.read(Places.from_environment()).choose(
            name, Path.cwd(), os.environ.get(projects.PROJECT_ENV) or None
        )
    except TaskCoreError:
        if helping:
            return None
        raise


def _run(project: Project, args: argparse.Namespace) -> int:
    if args.command == "check-branch":
        return _check_branch(project, args)
    places = Places.from_environment()
    if args.command == "mcp":
        return _serve(project, places)
    if args.command == "publish":
        return _publish(project, args, places)
    try:
        backend = projects.open_backend(project, places)
    except TaskCoreError as exc:
        return _fail(f"failed to open task backend: {exc}", EXIT_ERROR, args.use_json)
    exit_code, data = COMMANDS[args.command](backend, args)
    _warn_of_publication(project, backend)
    _warn_of_backup(backend)
    if args.use_json:
        print(json.dumps({"ok": True, "data": data}, indent=2))
    else:
        print_answer(project, args.command, data)
    return exit_code


def _warn_of_publication(project: Project, backend: TaskBackend) -> None:
    """After a write, beside its answer: that what is sent does not arrive."""
    if not isinstance(backend, SqliteBackend) or backend.publication is None:
        return
    from sessionbay_tasks import publication_status

    found = publication_status.short(project, backend.publication)
    if found is not None and found["reason"] is not None:
        print(f"note: publishing is {found['state']}. {found['reason']}", file=sys.stderr)


def _warn_of_backup(backend: TaskBackend) -> None:
    if isinstance(backend, SqliteBackend) and backend.backup_failure is not None:
        print(f"note: {backend.backup_failure}", file=sys.stderr)


def _fail(message: str, exit_code: int, use_json: bool, **more: str) -> int:
    if use_json:
        print(json.dumps({"ok": False, "error": message, **more}))
    else:
        print(f"error: {message}", file=sys.stderr)
    return exit_code


if __name__ == "__main__":
    raise SystemExit(main())
