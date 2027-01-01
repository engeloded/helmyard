"""How far a board is published, in one answer for people, scripts and agents."""

from __future__ import annotations

from typing import Any

from sessionbay_tasks import publication_state as state
from sessionbay_tasks.database import Transaction
from sessionbay_tasks.publishing import failure_text
from sessionbay_tasks.settings import Project
from sessionbay_tasks.sqlite_backend import SqliteBackend

OFF, STOPPED, FAILING, PENDING, CURRENT = "off", "stopped", "failing", "pending", "current"


def _verdict(project: Project, found: state.State, waits: bool) -> tuple[str, str | None]:
    """The state, and the reason with what to do about it."""
    if project.publish is None:
        return OFF, None
    if found.target != project.publish.target:
        return STOPPED, (
            "The address in the settings was not accepted, so nothing is sent. Look at it with: "
            f"sessionbay taskctl project publish {project.name}"
        )
    if found.stopped:
        return STOPPED, found.stopped
    if found.failure:
        return FAILING, failure_text(project, found.failure)
    return (PENDING if waits else CURRENT), None


def short(project: Project, found: state.State | None) -> dict[str, Any] | None:
    """What a write tells of the publication before it. None if the board is not published."""
    if found is None or project.publish is None:
        return None
    verdict, reason = _verdict(project, found, True)
    return {"state": verdict, "reason": reason}


def off() -> dict[str, Any]:
    return {"state": OFF, "reason": None}


def full(backend: SqliteBackend) -> dict[str, Any]:
    with backend.publication_read() as tx:
        return _full(tx, backend.project)


def _full(tx: Transaction, project: Project) -> dict[str, Any]:
    found, queue, pushes = state.read(tx), state.queue(tx), state.open_pushes(tx)
    changed_settings = found.settings != state.settings_text(project)
    whole = bool(found.gap_at) or any(entry.action == state.WHOLE for entry in queue)
    verdict, reason = _verdict(project, found, bool(queue) or whole or changed_settings)
    if verdict == OFF:
        return off()
    tickets: dict[str, dict[str, Any]] = {}
    for entry in queue:
        if not entry.ticket_id:
            continue
        # Its first entry tells what was confirmed before.
        first = tx.revision(entry.revision - 1) if entry.revision > 1 and not whole else None
        known = tickets.setdefault(entry.ticket_id, {"ticket_id": entry.ticket_id, "confirmed_revision": first})
        known["revision"] = tx.revision(entry.revision)
    unknown = [push for push in pushes if (push.target, push.base) == (found.target, found.expected)]
    since = [entry.at for entry in queue] + ([found.gap_at] if found.gap_at else [])
    numbers = {entry.change for entry in queue}
    return {
        "state": verdict,
        "reason": reason,
        "remote": project.publish.remote,
        "branch": project.publish.branch,
        "waiting": len(numbers) + (1 if found.gap_at and not any(e.action == state.WHOLE for e in queue) else 0),
        "waiting_since": min(since) if since else None,
        "whole_board_waits": whole,
        "settings_changed": changed_settings,
        "tickets": list(tickets.values()),
        "confirmed": {
            "change": found.confirmed_change, "commit": found.confirmed_commit, "at": found.confirmed_at,
        } if found.confirmed_commit else None,
        "last_attempt": found.tried_at or None,
        "failing_since": found.failing_since or None,
        "answer_unknown": bool(unknown),
        "earlier_pushes_without_answer": sum(push.count for push in pushes if push not in unknown),
    }
