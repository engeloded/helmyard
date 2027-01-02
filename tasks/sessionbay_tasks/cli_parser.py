"""The command line of one project: its label axes are options, and without a release report
there are no release commands."""

from __future__ import annotations

import argparse
from pathlib import Path

from sessionbay_tasks.labels import EnforcementMode, LabelRules
from sessionbay_tasks.model import Classification
from sessionbay_tasks.settings import Project

TYPES = ["Task", "Bug", "Feature", "Epic"]
PRIORITIES = ["P0", "P1", "P2", "P3"]
EFFORTS = ["S", "M", "L"]
NEW_STATUSES = ["Todo", "In Progress", "Future"]
STATUSES = [*NEW_STATUSES, "Done", "Rejected"]
CLASSIFICATIONS = [c.value for c in Classification]
DIRECTIONS = ["depends_on", "depended_on_by", "both"]


def required_label_note(rules: LabelRules) -> str:
    """What a writer must know about the project's required label, "" without one."""
    if rules.required is None:
        return ""
    name = rules.required.name
    return f"must have exactly one {name}:<value> label, such as {name}:{rules.required.values[0]}"


def axis_dest(axis: str) -> str:
    return f"axis_{axis}"


def _no_commit(parser: argparse.ArgumentParser) -> None:
    parser.add_argument("--no-commit", action="store_true", help="write without a Git commit")


def _if_revision(parser: argparse.ArgumentParser) -> None:
    parser.add_argument(
        "--if-revision", metavar="REVISION",
        help="write only if the ticket still has this revision, as read shows it (databases only)",
    )


def build_parser(project: Project | None) -> argparse.ArgumentParser:
    """Without a *project*, for help and the commands on projects, only what all have."""
    parser = argparse.ArgumentParser(prog="taskctl", description="A project's tickets")
    parser.add_argument("--json", dest="use_json", action="store_true", help="print JSON")
    parser.add_argument(
        "--project", help="the project (default: SESSIONBAY_TASKS_PROJECT, else that of this folder)"
    )
    sub = parser.add_subparsers(dest="command", metavar="command", required=True)
    _add_projects(sub)
    _add_server(sub)
    project = project or Project("", Path("/"))
    _add_writes(sub, project)
    _add_reads(sub, project)
    _add_maintenance(sub, project)
    if project.release is not None:
        _add_release(sub, project)
    return parser


def _add_projects(sub) -> None:
    parser = sub.add_parser("project", help="add, make, list or check projects")
    actions = parser.add_subparsers(dest="action", metavar="action", required=True)
    add = actions.add_parser("add", help="write a settings file and make the board")
    add.add_argument("name")
    add.add_argument("--root", required=True, type=Path, help="the project's folder")
    add.add_argument("--prefix", help="what its ids start with (default: TASK)")
    add.add_argument(
        "--database", nargs="?", const="", metavar="FILE",
        help="keep the tickets in a database, not in files of the repository (default place: SessionBay's data folder)",
    )
    _adopt(add)
    init = actions.add_parser("init", help="make the board of a settings file that is there")
    init.add_argument("name")
    _adopt(init)
    move = actions.add_parser(
        "import", help="move the tickets of a project from files into a database: rehearse it, make it, or go back",
        description="Without --apply nothing is changed. The ticket files always stay as they are. Once after the "
        "upgrade that brought this command: end every taskctl that runs before a move, and start the MCP servers "
        "again after it.",
    )
    move.add_argument("name")
    move.add_argument("--apply", action="store_true", help="make the move (default: only rehearse it)")
    move.add_argument(
        "--database", metavar="FILE",
        help="where the database is to be (default: sqlite.path of the settings, else SessionBay's data folder)",
    )
    move.add_argument(
        "--undo", action="store_true",
        help="back to the files, while nothing was written to the database; without --apply only tell whether it can",
    )
    move.add_argument(
        "--write", action="store_true",
        help="with --undo, also after writes: write the tickets as files again and commit them",
    )
    _add_restore(actions)
    _add_publishing(actions)
    actions.add_parser("list", help="list all projects")
    shown = actions.add_parser("settings", help="print the settings of a project, and what cannot be changed")
    shown.add_argument("name")
    change = actions.add_parser(
        "configure", help="replace the settings of a project by those on standard input",
        description="The whole file is checked first, and nothing is written if anything is wrong with it. An MCP "
        "server that runs has to be started again afterwards.",
    )
    change.add_argument("name")
    change.add_argument("--if-revision", required=True, metavar="REVISION", help="as project settings tells it")
    change.add_argument("--check", action="store_true", help="only tell whether it would be taken")
    check = actions.add_parser("check", help="check one project or all")
    check.add_argument("name", nargs="?")


def _add_restore(actions) -> None:
    restore = actions.add_parser(
        "restore", help="list the backups of a database, or make the board again from one or from its repository",
        description="Without --apply nothing is changed: it tells what would differ. The board gets a new database, "
        "and the old one stays where it is. Nothing is published afterwards until you accept it with project publish.",
    )
    restore.add_argument("name")
    restore.add_argument("--backup", type=Path, metavar="FILE", help="from this backup")
    restore.add_argument(
        "--published", nargs="?", const="", metavar="COMMIT",
        help="from the private repository: its newest whole board, or the one of a commit",
    )
    restore.add_argument(
        "--root", type=Path, metavar="FOLDER", help="the project's folder, if its settings are lost too: they are made again"
    )
    restore.add_argument("--remote", metavar="ADDRESS", help="the repository (default: that of the settings)")
    restore.add_argument("--branch", help="its branch (default: that of the settings, else main)")
    restore.add_argument(
        "--leave-waiting", action="store_true", help="also if changes wait to be published, which then stay in the old database"
    )
    restore.add_argument("--apply", action="store_true", help="do it (default: only tell)")


def _add_publishing(actions) -> None:
    publish = actions.add_parser(
        "publish", help="send every change of a database to a private Git repository: look first, then turn it on",
        description="Without --apply nothing is changed: it tells what is there, what would be replaced, and the "
        "command to run. The branch belongs to SessionBay from then on. Any other commit there stops it until you "
        "name that commit with --onto. Every word of a ticket is published there.",
    )
    publish.add_argument("name")
    publish.add_argument("--remote", metavar="ADDRESS", help="https, ssh, file:// or a folder's full path")
    publish.add_argument("--branch", help="default: main")
    publish.add_argument(
        "--private", action="store_true", help="say that only you can read it, where that cannot be tested"
    )
    publish.add_argument("--onto", metavar="COMMIT", help='what is there now, "none" for no branch; needed with --apply')
    publish.add_argument(
        "--drop", type=int, metavar="N", help="never send the waiting changes up to number N, such as one with a password"
    )
    publish.add_argument("--off", action="store_true", help="stop publishing; what is there stays")
    publish.add_argument("--apply", action="store_true", help="do it (default: only tell)")


def _adopt(parser: argparse.ArgumentParser) -> None:
    parser.add_argument(
        "--adopt", action="store_true",
        help="take over a database that is there, of a project with another name or root",
    )


def _add_server(sub) -> None:
    sub.add_parser("mcp", help="run the MCP server of the project on standard input and output")


def _add_writes(sub, project: Project) -> None:
    ids = f"comma-separated {project.ids.example} ids"
    note = required_label_note(project.labels)
    labels_help = "comma-separated labels" + (f"; {note}" if note else "")
    models_help = "comma-separated models that may work on it (default: all)"

    create = sub.add_parser("create", help="create a new ticket")
    create.add_argument("--title", required=True)
    create.add_argument("--type", required=True, choices=TYPES)
    create.add_argument("--priority", required=True, choices=PRIORITIES)
    create.add_argument("--component", required=True)
    create.add_argument("--effort", required=True, choices=EFFORTS)
    create.add_argument("--status", default="Todo", choices=NEW_STATUSES)
    create.add_argument("--depends-on", default="", help=ids)
    create.add_argument("--related", default="None")
    create.add_argument("--body", default="")
    create.add_argument("--classification", default="other", choices=CLASSIFICATIONS)
    create.add_argument("--labels", default="", help=labels_help)
    create.add_argument("--allowed-models", default="", help=models_help)
    _no_commit(create)
    create_from = sub.add_parser("create-from", help="create a new ticket whose fields are JSON, for long texts")
    create_from.add_argument(
        "file", metavar="FILE",
        help="the file, or - for standard input: title, type, priority, component and effort, and any of status, body, "
        "related, classification, and the lists depends_on, labels and allowed_models",
    )
    _no_commit(create_from)

    chunk = sub.add_parser("chunk-create", help="create an Epic that bundles tickets into one feature")
    chunk.add_argument("--members", required=True, help=ids)
    chunk.add_argument("--title", required=True)
    chunk.add_argument("--component", required=True)
    chunk.add_argument("--priority", default="P1", choices=PRIORITIES)
    chunk.add_argument("--effort", default="L", choices=EFFORTS)
    chunk.add_argument("--classification", default="other", choices=CLASSIFICATIONS)
    chunk.add_argument("--labels", default="", help=labels_help)
    chunk.add_argument("--allowed-models", default="", help=models_help)
    chunk.add_argument("--related", default="None")
    _no_commit(chunk)

    attach = sub.add_parser("chunk-attach-members", help="set the bundled tickets of an Epic that is there")
    attach.add_argument("epic_id")
    attach.add_argument("--members", required=True, help=ids)
    _no_commit(attach)
    _if_revision(attach)

    update = sub.add_parser("update", help="update a ticket")
    update.add_argument("ticket_id")
    update.add_argument("--status", choices=STATUSES)
    update.add_argument("--priority", choices=PRIORITIES)
    update.add_argument("--depends-on", help=f"{ids}; replaces those it has")
    update.add_argument("--component")
    update.add_argument("--body")
    update.add_argument("--classification", choices=CLASSIFICATIONS)
    update.add_argument("--labels", help=f"{labels_help}; replaces those it has")
    update.add_argument("--allowed-models", help=f"{models_help}; replaces those it has")
    _no_commit(update)
    _if_revision(update)

    restructure = sub.add_parser(
        "restructure", help="merge, split, move and change tickets in one step: look first, then do it",
        description="The plan is JSON: {\"operations\": [...], \"active\": [ids]}. The operations are "
        "merge {tickets, into}, split {ticket, original: close|keep|epic, parts}, move {tickets, to, from, before} and "
        "change {tickets, set, add, remove, was}. Without --apply nothing is changed: it tells what would happen and "
        "gives the code for --expect. Tickets in progress have to be named in active. There is no undo.",
    )
    restructure.add_argument("plan", metavar="FILE", help="the file with the plan, or - for standard input")
    restructure.add_argument("--apply", action="store_true", help="do it, all or nothing (default: only look)")
    restructure.add_argument("--expect", metavar="CODE", help="the code that the look gave; needed with --apply")

    for name, text in (
        ("archive", "archive a ticket (Done)"),
        ("reopen", "reopen a Done ticket as In Progress"),
        ("reject", "reject a ticket"),
    ):
        command = sub.add_parser(name, help=text)
        command.add_argument("ticket_id")
        _no_commit(command)
        _if_revision(command)


def _add_reads(sub, project: Project) -> None:
    read = sub.add_parser("read", help="read a ticket by id")
    read.add_argument("ticket_id")
    read.add_argument(
        "--parts", action="store_true",
        help="with --json: the author's text without heading and table, and whether it can be edited, instead of the document",
    )

    listing = sub.add_parser("list", help="list tickets")
    listing.add_argument("--include-archived", action="store_true", help="include Done and Rejected tickets")
    listing.add_argument("--status", choices=STATUSES)
    listing.add_argument("--priority", choices=PRIORITIES)
    listing.add_argument("--component")
    listing.add_argument("--type", choices=TYPES)
    listing.add_argument("--effort", choices=EFFORTS)
    listing.add_argument("--depends-on", help="only tickets that depend on this one")
    listing.add_argument("--classification", choices=CLASSIFICATIONS)
    listing.add_argument("--labels", help="comma-separated labels that a ticket must all have")
    _add_axes(listing, project.labels)
    if project.labels.axes:
        _add_axes(
            sub.add_parser("validate-release-filter", help="check a filter by labels, without a search"),
            project.labels,
        )
        sub.add_parser("release-rollup", help="count tickets by the values of each label axis")

    search = sub.add_parser("search", help="search ticket titles and bodies")
    search.add_argument("term")
    search.add_argument("--exclude-archived", action="store_true", help="leave archived tickets out")

    sub.add_parser("next-number", help="show the next free ticket number")
    for name, text in (
        ("deps", "show what a ticket depends on and what depends on it"),
        ("test-labels", "show what to give the project's test runner for a ticket's test labels"),
        ("chunk-members", "show the tickets that an Epic bundles"),
        ("history", "print the long text of a ticket that was shortened"),
        ("log", "show what changed in a ticket, the newest first (databases only)"),
        ("is-blocked", "show whether a ticket waits for one that is not Done; a rejected one blocks too"),
    ):
        sub.add_parser(name, help=text).add_argument("ticket_id")

    graph = sub.add_parser("graph", help="show dependencies over any number of steps")
    graph.add_argument("--root", dest="roots", action="append", help="where to start (repeatable; default: all)")
    graph.add_argument("--ticket-id", help="the same for one ticket")
    graph.add_argument("--direction", default="both", choices=DIRECTIONS)

    snapshot = sub.add_parser("board-snapshot", help="every ticket with its blockers and bundled tickets, in one read")
    snapshot.add_argument("--no-text", action="store_true", help="with --json: without the texts, and with the dependencies")
    sub.add_parser("board", help="count tickets by status, priority, component and effort")
    sub.add_parser("status", help="the same as board")


def _add_axes(parser: argparse.ArgumentParser, rules: LabelRules) -> None:
    for axis in rules.axes:
        known = f" ({', '.join(axis.known)})" if axis.values else ""
        parser.add_argument(
            f"--{axis.name}", dest=axis_dest(axis.name), action="append", default=[], metavar="VALUE",
            help=f"{axis.name} label{known}; repeatable for any of several, and all options must match",
        )
    if rules.contract_axes:
        parser.add_argument("--contract", type=Path, help="another contract file than the project's")


def _add_maintenance(sub, project: Project) -> None:
    validate = sub.add_parser("validate", help="check all tickets")
    if project.labels.required is not None:
        validate.add_argument(
            "--release-enforcement", choices=[mode.value for mode in EnforcementMode],
            default=EnforcementMode.LEGACY_READ_NEW_WRITE.value,
            help="how strict to be with a ticket that lacks its required label",
        )
    migrate = sub.add_parser("migrate", help="show or make the change of old ticket files to today's form")
    migrate.add_argument("--apply", action="store_true", help="make the change (default: only show it)")
    migrate.add_argument(
        "--ticket", dest="ticket_ids", action="append", help="only this ticket (repeatable)"
    )
    _no_commit(migrate)
    reconcile = sub.add_parser("reconcile-index", help="show or add rows that INDEX.md lacks")
    reconcile.add_argument("--apply", action="store_true", help="add them (default: only show them)")
    _no_commit(reconcile)
    publish = sub.add_parser("publish", help="send now what waits for the private repository, and tell how it is")
    publish.add_argument(
        "--verify", nargs="?", const="", metavar="FOLDER",
        help="then compare the repository, or an exported folder, with the database",
    )
    publish.add_argument("--background", action="store_true", help=argparse.SUPPRESS)
    sub.add_parser("publication", help="show how far the board is published")
    backup = sub.add_parser("backup", help="copy a database now, also while it is used; such a copy is never deleted")
    backup.add_argument("folder", nargs="?", type=Path, help="default: the folder of the daily backups")
    export = sub.add_parser("export", help="write a database's tickets as files into a new folder")
    export.add_argument("folder", type=Path)
    branch = sub.add_parser(
        "check-branch", help="exit 0 if a folder's checkout is on the project's branch, else 3"
    )
    branch.add_argument("path", nargs="?", help="default: the current folder")


def _add_release(sub, project: Project) -> None:
    migrate = sub.add_parser("release-migrate", help="show or make the labels of a reviewed mapping")
    migrate.add_argument("--mapping", required=True, type=Path, help="the reviewed JSON file")
    migrate.add_argument("--contract", required=True, type=Path, help="the contract that lists the values")
    migrate.add_argument("--apply", action="store_true", help="write the labels (default: only show them)")
    _no_commit(migrate)
    completeness = sub.add_parser(
        "release-completeness", help="check the tickets that the release contract names"
    )
    completeness.add_argument("--contract", required=True, type=Path)
    readiness = sub.add_parser(
        "release-readiness-report", help=f"everything that must hold before {project.release.target} is cut"
    )
    readiness.add_argument("--contract", required=True, type=Path)
    readiness.add_argument(
        "--mapping", type=Path, help="the reviewed mapping to compare the board with (default: the project's)"
    )
    readiness.add_argument(
        "--anchors-reviewed", action="store_true",
        help="say that a person looked at every ticket the contract names; without it the answer is no",
    )
