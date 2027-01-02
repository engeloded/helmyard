"""The answers of the command line for a person to read. Scripts use ``--json``."""

from __future__ import annotations

import json
import shlex
from collections.abc import Callable
from typing import Any

from sessionbay_tasks.settings import Project


def print_answer(project: Project, command: str, data: Any) -> None:
    printer = _PRINTERS.get(command)
    if printer is None:
        print(json.dumps(data, indent=2))
    else:
        printer(project, data)


def move_text(data: dict[str, Any], *, undo: bool) -> str:
    """What ``project import`` did, or would do."""
    what = "the way back to files" if undo else "the move into a database"
    said = "is made" if data["applied"] else "can be made" if data["ok"] else "cannot be made"
    lines = [f"{data['name']}: {what} {said}", f"  board now     {data['board']}"]
    if not undo:
        states = ", ".join(f"{count} {status}" for status, count in sorted(data["by_status"].items()))
        lines += [
            f"  database      {data['database']}",
            f"  tickets       {data['tickets']} ({states})" if states else "  tickets       0",
            f"  members       {data['member_lists']} list(s)",
            f"  detail texts  {data['detail_texts']}"
            + (f", not named by their tickets: {', '.join(data['details_not_named'])}" if data["details_not_named"] else ""),
            f"  next number   {data['next_number']}",
            f"  commit        {data['commit'] or 'none: the files are not as they were committed'}",
            f"  fingerprint   {data['fingerprint'] or '-'}",
        ]
        lines += _part("Explained differences", [f"{count}: {name}" for name, count in data["differences"].items()])
        lines += _part(
            "Other values in the texts of tickets. The first value counts, and the text is kept",
            [f"{c['ticket_id']} {c['field']}: {c['counts']!r}, and further on {c['other']!r}" for c in data["copies"]],
        )
        lines += _part("Not taken along: INDEX.md, the dates in the lists of members, and", data["left_out"])
    lines += _part("Problems, to be corrected in the files" if not undo else "Problems", data["problems"])
    lines += _part("What keeps a write to the files from being made now", data["blocked_by"])
    return "\n".join([*lines, "", *data["notes"]])


def _part(title: str, entries: list[str]) -> list[str]:
    return ["", f"{title}:", *(f"  {entry}" for entry in entries)] if entries else []


def _next_number(_project: Project, data: Any) -> None:
    print(f"Next ticket number: {data['next_number']}")


def _ticket(_project: Project, data: Any) -> None:
    print(f"{data['id']}  [{data['status']}]  {data['title']}")
    print(
        f"  Type: {data['type']}  Priority: {data['priority']}  "
        f"Effort: {data['effort']}  Component: {data['component']}"
    )
    extras = [f"Classification: {data['classification']}"]
    if data["labels"]:
        extras.append(f"Labels: {', '.join(data['labels'])}")
    if data["allowed_models"]:
        extras.append(f"Allowed Models: {', '.join(data['allowed_models'])}")
    print(f"  {'  '.join(extras)}")
    if data["depends_on"]:
        print(f"  Depends On: {', '.join(data['depends_on'])}")
    if data["related"] and data["related"] != "None":
        print(f"  Related: {data['related']}")
    revision = f"  Revision: {data['revision']}" if "revision" in data else ""
    print(f"  Created: {data['created']}  Updated: {data['updated']}{revision}")


def _line(ticket: dict) -> str:
    return f"  {ticket['id']}  [{ticket['status']}]  {ticket['priority']}  {ticket['title']}"


def _tickets(_project: Project, data: Any) -> None:
    print("\n".join(_line(ticket) for ticket in data) or "(no tickets)")


def _deps(_project: Project, data: Any) -> None:
    for title, key in (("Depends on:", "depends_on"), ("Depended on by:", "depended_on_by")):
        print(title)
        for ticket in data[key]:
            print(f"  {ticket['id']}  {ticket['title']}")


def _test_labels(_project: Project, data: Any) -> None:
    if data["errors"]:
        _errors(data["errors"])
    elif not data["atoms"]:
        print("(no test labels declared)")
    else:
        print(f"Declared: {', '.join(data['atoms'])}")
        # Quoted, as it is to be pasted into a shell, which would split "a or b".
        print(f"-m {shlex.quote(data['marker_expr'])}")


def _errors(errors: list[str]) -> None:
    print("ERRORS:")
    for error in errors:
        print(f"  x {error}")


def _graph(_project: Project, data: Any) -> None:
    print(f"Nodes ({len(data['nodes'])}):")
    for ticket in data["nodes"]:
        print(_line(ticket))
    print(f"Edges ({len(data['edges'])}):")
    for edge in data["edges"]:
        print(f"  {edge['from']}  ->  {edge['to']}")


def _chunk_members(_project: Project, data: Any) -> None:
    print("\n".join(f"  {member}" for member in data["members"]) or "(no members)")


def _is_blocked(_project: Project, data: Any) -> None:
    if not data["blocked"]:
        print("Not blocked (every transitive dep is Done)")
        return
    print("Blocked by:")
    for blocker in data["blocked_by"]:
        print(f"  {blocker['id']}  ({blocker['status']})")


def _board_snapshot(_project: Project, data: Any) -> None:
    print(
        f"{len(data['tickets'])} tickets, {len(data['blocked_by'])} blocked, "
        f"{len(data['chunk_members'])} chunk Epics, {len(data['chunk_errors'])} chunk errors"
    )


def _history(_project: Project, data: Any) -> None:
    print("(no detail text)" if data["detail"] is None else data["detail"])


def _board(_project: Project, data: Any) -> None:
    print(f"Total tickets: {data['total']}")
    for key in ("status", "priority", "component", "effort"):
        print(f"By {key}: {data[f'by_{key}']}")


def _release_rollup(project: Project, data: Any) -> None:
    required = project.labels.required
    print(f"Total tickets: {data['total']}")
    for axis in (required,) if required is not None else project.labels.axes:
        print(f"By {axis.name}: {data[f'by_{axis.name}']}")


def _validate(_project: Project, data: Any) -> None:
    errors, warnings, count = data["errors"], data["warnings"], data["ticket_count"]
    if errors:
        _errors(errors)
    if warnings:
        print("WARNINGS:")
        for warning in warnings:
            print(f"  ! {warning}")
    if errors or warnings:
        print(f"{len(errors)} error(s), {len(warnings)} warning(s) across {count} tickets")
    else:
        print(f"All checks passed. ({count} tickets)")


def _migrate(_project: Project, data: Any) -> None:
    print(
        f"Migration {_mode(data)}: {len(data['tickets_changed'])} ticket(s), "
        f"index_changed={data['index_changed']}, "
        f"dropped_dependencies={sum(len(v) for v in data['dropped_dependencies'].values())}"
    )


def _mode(data: Any) -> str:
    return "applied" if data["apply"] else "dry-run"


def _reconcile_index(_project: Project, data: Any) -> None:
    done = "restored" if data["apply"] else "would be restored"
    print(f"INDEX row repair {_mode(data)}: {len(data['rows_added'])} row(s) {done}")


def _release_migrate(_project: Project, data: Any) -> None:
    print(f"Release migration {_mode(data)}: {len(data['tickets_changed'])} ticket(s)")


def _three_answers(data: Any) -> str:
    # Never "ok" alone: it says that the labels and states are in order, not that the work is.
    return "  ".join(
        f"{key}: {data[key]}" for key in ("metadata_complete", "implementation_complete", "proof_complete")
    )


def _release_completeness(project: Project, data: Any) -> None:
    report = project.release
    print(
        f"Release contract coverage {'OK' if data['ok'] else 'has gaps'}: "
        f"{len(data['coverage'])} {report.subject} relation(s)"
    )
    print(f"  {_three_answers(data)}")
    incomplete = [entry[report.subject] for entry in data["coverage"] if not entry["complete"]]
    if incomplete:
        print(
            f"  Incomplete {report.subjects}: {', '.join(incomplete)} (see --json for per-anchor detail)"
        )


def _release_readiness(project: Project, data: Any) -> None:
    report, completeness = project.release, data["completeness"]
    print(f"{report.target} readiness: {'READY' if data[report.ready_key] else 'NOT READY'}")
    print(f"  {_three_answers(completeness)}  (coverage ok: {completeness['ok']})")
    print(f"  Scanned tickets: {completeness['ticket_count']}  Untriaged: {len(completeness['untriaged'])}")
    if data["physical_corpus_errors"]:
        print(f"  Physical corpus errors: {len(data['physical_corpus_errors'])} (see --json for detail)")
    if data["corpus_integrity_errors"] or data["corpus_integrity_warnings"]:
        print(
            f"  Corpus integrity: {len(data['corpus_integrity_errors'])} error(s), "
            f"{len(data['corpus_integrity_warnings'])} warning(s) (see --json for detail)"
        )
    if (drift := data["corpus_drift"]) is not None:
        print(
            f"  Mapping: {drift['mapping_ticket_count']} ticket(s), "
            f"unmapped since snapshot: {len(drift['unmapped_ticket_ids'])}, "
            f"missing from corpus: {len(drift['mapping_ids_missing_from_corpus'])}"
        )
    if data[report.incomplete_key]:
        print(f"  Incomplete {report.subjects}: {', '.join(data[report.incomplete_key])}")
    if data["release_label_errors"]:
        print(f"  Release label errors: {len(data['release_label_errors'])} (see --json for detail)")
    print(f"  Anchors reviewed: {data['anchors_reviewed']}")


_PRINTERS: dict[str, Callable[[Project, Any], None]] = {
    "next-number": _next_number,
    **dict.fromkeys(
        ("create", "chunk-create", "chunk-attach-members", "read", "update", "archive", "reopen", "reject"),
        _ticket,
    ),
    "list": _tickets,
    "search": _tickets,
    "deps": _deps,
    "test-labels": _test_labels,
    "graph": _graph,
    "chunk-members": _chunk_members,
    "is-blocked": _is_blocked,
    "board-snapshot": _board_snapshot,
    "history": _history,
    "board": _board,
    "status": _board,
    "release-rollup": _release_rollup,
    "validate": _validate,
    "migrate": _migrate,
    "reconcile-index": _reconcile_index,
    "release-migrate": _release_migrate,
    "release-completeness": _release_completeness,
    "release-readiness-report": _release_readiness,
}
