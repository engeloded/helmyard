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
    if "written" in data:
        lines += [f"  tickets       {data['tickets']}", f"  files         {data['written']} to write, {data['removed']} to remove"]
        lines += _part("Files that get another text", data["replaced_files"])
        lines += _part("Files that go", data["removed_files"])
    lines += _part("Problems, to be corrected in the files" if not undo else "Problems", data["problems"])
    lines += _part("What keeps a write to the files from being made now", data["blocked_by"])
    return "\n".join([*lines, "", *data["notes"]])


def backups_text(data: dict[str, Any]) -> str:
    lines = [f"  {one['at']}  {one['kind']:<6}  {one['bytes']:>10} bytes  {one['file']}" for one in data["backups"]]
    return "\n".join([f"Backups of {data['name']} in {data['folder']}:", *(lines or ["  (none)"])])


def restore_text(data: dict[str, Any]) -> str:
    """What ``project restore`` did, or would do."""
    said = "is restored" if data["applied"] else "can be restored" if data["ok"] else "cannot be restored now"
    lines = [
        f"{data['name']}: {said}", f"  source    {data['source']}, of project {data['source_project']}",
        f"  tickets   {data['tickets']}",
    ]
    lines += [f"  database  {data['database']}"] if data["database"] else []
    lines += [f"  replaces  {data['replaces']}"] if data["replaces"] else []
    if data["not_readable"]:
        lines += ["", f"The board that is there now cannot be compared: {data['not_readable']}"]
    if data["compared"] is not None:
        for key, title in (
            ("only_now", "Tickets that only the board of now has"), ("only_restored", "Tickets that only the restored board has"),
            ("different", "Tickets that differ"),
        ):
            lines += _part(f"{title} ({len(data['compared'][key])})", data["compared"][key])
    if data["settings"] is not None:
        lines += ["", "Settings:", json.dumps(data["settings"], indent=2, ensure_ascii=False)]
    lines += _part("What keeps it from being made now", data["blocked_by"])
    return "\n".join([*lines, "", *data["notes"]])


def publish_text(data: dict[str, Any]) -> str:
    """What ``project publish`` did, or would do."""
    if data.get("off"):
        if data["applied"]:
            return "\n".join([f"{data['name']}: not published any more. What is in the repository stays", *_restart(data)])
        return f"{data['name']}: " + ("published. To stop it: --off --apply" if data["published"] else "not published")
    lines = [f"{data['name']}: {data['remote']}, branch {data['branch']}"]
    if data["applied"]:
        lines += _part("Dropped from the queue", [_change(entry) for entry in data["dropped"]])
        lines += _part("Mind", data["warnings"])
        return "\n".join([*lines, "", *_publication_lines(data["publication"]), *_restart(data)])
    if data["problem"]:
        lines += ["", f"It cannot be used yet: {data['problem']}"]
    there = data["there"]
    if there is not None:
        lines += [f"  there now  {there['commit']}  {there['at']}  {there['subject']}" if there["commit"] else
                  "  there now  no such branch, so it would be made"]
        lines += [f"  replaced   {', '.join(there['replaced'])}"] if there["replaced"] else []
        lines += _part("Mind", data["warnings"])
    lines += _part("Waiting", [
        _change(entry) + ("  (would be dropped)" if entry["dropped"] else "") for entry in data["waiting"]
    ])
    lines += _part("Pushes without an answer", [
        f"{push['since']}  {push['remote']} branch {push['branch']}  {push['count']} time(s)  change(s) {', '.join(map(str, push['changes']))}"
        for push in data["open_pushes"]
    ])
    lines += ["", "Every word of the tickets is sent there. To do it:", f"  {data['command']}"] if data["command"] else []
    return "\n".join([*lines, "", "Nothing was changed"])


def _restart(data: dict[str, Any]) -> list[str]:
    return ["The settings have changed: start an MCP server that runs again"] if data["restart"] else []


def _change(entry: dict[str, Any]) -> str:
    return f"{entry['change']}  {entry['ticket_id'] or 'settings'}  {entry['action']}"


def _publication_lines(data: dict[str, Any]) -> list[str]:
    if data["state"] == "off":
        return ["not published"]
    lines = [f"{data['state']}: {data['remote']}, branch {data['branch']}"]
    lines += [f"  {data['reason']}"] if data["reason"] else []
    if data["waiting"] or data["settings_changed"]:
        what = f"{data['waiting']} change(s)" if data["waiting"] else "changed settings"
        lines.append(f"  waiting    {what}, since {data['waiting_since'] or 'an unknown time'}"
                     + (", with the whole board" if data["whole_board_waits"] else ""))
    lines += [f"    {one['ticket_id']}  {one['revision']}, confirmed {one['confirmed_revision'] or 'nothing yet'}"
              for one in data["tickets"]]
    if data["confirmed"]:
        lines.append(f"  confirmed  change {data['confirmed']['change']}, commit {data['confirmed']['commit'][:12]}, "
                     f"{data['confirmed']['at']}")
    lines += [f"  last try   {data['last_attempt']}"] if data["last_attempt"] else []
    lines += ["  The last push has no answer yet, so it may have arrived"] if data["answer_unknown"] else []
    if data["earlier_pushes_without_answer"]:
        lines.append(f"  {data['earlier_pushes_without_answer']} earlier push(es) without an answer")
    return lines


def _publication(_project: Project, data: Any) -> None:
    print("\n".join(_publication_lines(data)))


def _verify(_project: Project, data: Any) -> None:
    print("\n".join([
        f"compared {data['tickets']} ticket(s) with {data['with']}: "
        + ("no difference" if data["ok"] else f"{len(data['differences'])} difference(s)"),
        *(f"  {difference}" for difference in data["differences"]),
    ]))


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
    if data.get("replaced_by"):
        print(f"  Replaced By: {', '.join(data['replaced_by'])}")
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


def _restructure(_project: Project, data: Any) -> None:
    lines = _part("Problems", data["problems"])
    lines += _part("New", [
        f"{one['id']}  {one['title']}" + (f"  (@{one['name']})" if "name" in one else "") for one in data["created"]
    ])
    lines += _part("Closed", [
        f"{one['id']}  {one['title']}, replaced by {', '.join(one['replaced_by'])}" for one in data["closed"]
    ])
    lines += _part("Changed", [f"{one['id']}  {one['title']}: {', '.join(one['fields'])}" for one in data["changed"]])
    lines += _part("Members", [
        f"{epic}  {', '.join(members) or 'none any more'}" for epic, members in data["members"].items()
    ])
    lines += _part("Mind", data["notes"])
    if data["applied"]:
        lines += ["", "Done"]
        lines += [f"The copy made before: {data['copy_before']}", data["copy_note"]] if "copy_before" in data else []
        lines += [f"The commit before: {data['commit_before']}"] if data.get("commit_before") else []
    else:
        lines += ["", "Nothing was changed"]
        lines += [f"To do it: --apply --expect {data['expect']}"] if data["expect"] else []
    print("\n".join(lines[1:]))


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


def _log(_project: Project, data: Any) -> None:
    for one in data["changes"]:
        values = " -> ".join(one[key] or "-" for key in ("old", "new")) if one["old"] or one["new"] else ""
        print(f"{one['at']}  {one['field']}  {values}".rstrip())
    if data["truncated"]:
        print("(older ones are left out)")
    elif data["since"] is not None:
        print(f"(noted since {data['since']})")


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
    "publication": _publication,
    "verify": _verify,
    "next-number": _next_number,
    **dict.fromkeys(
        ("create", "create-from", "chunk-create", "chunk-attach-members", "read", "update", "archive", "reopen", "reject"),
        _ticket,
    ),
    "restructure": _restructure,
    "list": _tickets,
    "search": _tickets,
    "deps": _deps,
    "test-labels": _test_labels,
    "graph": _graph,
    "chunk-members": _chunk_members,
    "is-blocked": _is_blocked,
    "board-snapshot": _board_snapshot,
    "history": _history,
    "log": _log,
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
