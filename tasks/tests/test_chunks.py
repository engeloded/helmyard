from __future__ import annotations

import dataclasses
import subprocess
from pathlib import Path

import pytest

from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.model import Effort, Priority, Ticket, TicketStatus, TicketType
from tests.support import (
    chunk_body,
    file_name,
    files_backend,
    make_index,
    make_ticket,
    parse_meta,
    render_ticket,
    write_ticket_file,
)


def _member(**overrides) -> Ticket:
    base = dict(
        id="DEMO-000",
        title="member",
        type=TicketType.TASK,
        priority=Priority.P1,
        status=TicketStatus.TODO,
        component="orders",
        created="2026-06-30",
        updated="2026-06-30",
        depends_on=(),
        effort=Effort.M,
        related="None",
        body="",
        labels=("release:v1",),
    )
    base.update(overrides)
    return Ticket(**base)


def _files(tasks_dir: Path, checkout: Path) -> FilesBackend:
    return files_backend(tasks_dir, checkout=checkout, today="2026-06-30")


# --- synthesis helper -------------------------------------------------------

def test_synthesize_chunk_body_has_scope_table_and_metadata():
    epic = _member(id="DEMO-003", title="orders chunk", type=TicketType.EPIC)
    members = [
        _member(id="DEMO-001", title="billing vlan", priority=Priority.P1),
        _member(id="DEMO-002", title="mail hardening", priority=Priority.P2),
    ]
    body = chunk_body(epic, members)
    # metadata table is parseable and carries the Epic id + classification
    meta = parse_meta(body)
    assert meta["Ticket"] == "DEMO-003"
    assert meta["Type"] == "Epic"
    # scope table lists every member with its priority
    assert "| G1 | DEMO-001 | P1 |" in body
    assert "| G2 | DEMO-002 | P2 |" in body


def test_synthesize_chunk_body_escapes_pipe_in_member_title():
    epic = _member(id="DEMO-003", title="chunk", type=TicketType.EPIC)
    members = [_member(id="DEMO-001", title="a|b")]
    body = chunk_body(epic, members)
    # the literal pipe is escaped so the scope row stays a single row
    assert "a\\|b" in body


# --- the file with the members ------------------------------------------------

def test_files_create_chunk_persists_sidecar_round_trip(
    tasks_dir: Path, checkout: Path
):
    be = _files(tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="m2"))

    epic = be.create_chunk(
        ["DEMO-001", "DEMO-002"], "files chunk",
        component="orders", labels=("release:v1",),
    )
    assert be.chunk_members(epic.id) == ["DEMO-001", "DEMO-002"]


def test_files_chunk_members_sidecar_does_not_parse_body(
    tasks_dir: Path, checkout: Path
):
    """chunk_members reads the sidecar, so corrupting the body must NOT change
    the membership read. This proves the single-producer/source-of-truth
    obligation: the body is a regenerable projection, not the source."""
    be = _files(tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="m2"))

    epic = be.create_chunk(["DEMO-001", "DEMO-002"], "chunk", component="orders", labels=("release:v1",))
    # Overwrite the Epic .md with a body that lists NO members — the sidecar
    # must remain authoritative.
    gutted = dataclasses.replace(epic, body="# gutted\n\nno members here\n")
    epic_path = tasks_dir / epic.status.to_dir() / file_name(gutted)
    epic_path.write_text(render_ticket(gutted), encoding="utf-8")

    assert be.chunk_members(epic.id) == ["DEMO-001", "DEMO-002"]


def test_files_create_chunk_commits_sidecar_atomically_with_epic(
    checkout: Path,
):
    nested = checkout / "docs" / "tasks"
    for sub in ("todo", "in-progress", "future", "archived"):
        (nested / sub).mkdir(parents=True, exist_ok=True)
    make_index(nested)
    subprocess.run(
        ["git", "-C", str(checkout), "add", "-A"],
        check=True, capture_output=True,
    )
    subprocess.run(
        ["git", "-C", str(checkout), "commit", "-m", "scaffold"],
        check=True, capture_output=True,
    )
    be = files_backend(nested, checkout=checkout, today="2026-06-30")
    # Pre-stage a member ticket (committed separately so it is NOT swept into
    # the chunk commit — the chunk commit's file list is the Epic .md + sidecar
    # + the INDEX.md update from _write_new_locked's _add_to_index call).
    write_ticket_file(nested, make_ticket(number=1, title="m1"))
    subprocess.run(
        ["git", "-C", str(checkout), "add", "-A"],
        check=True, capture_output=True,
    )
    subprocess.run(
        ["git", "-C", str(checkout), "commit", "-m", "scaffold members"],
        check=True, capture_output=True,
    )

    epic = be.create_chunk(["DEMO-001"], "atomic chunk", component="orders", labels=("release:v1",))

    show = subprocess.run(
        ["git", "-C", str(checkout), "show", "--stat", "--name-only",
         "--pretty=format:", "HEAD"],
        capture_output=True, text=True, check=True,
    ).stdout
    files_in_commit = [line.strip() for line in show.splitlines() if line.strip()]
    epic_filename = file_name(epic)
    expected_commit_set = {
        "docs/tasks/INDEX.md",
        f"docs/tasks/todo/{epic_filename}",
        f"docs/tasks/chunks/{epic.id}.json",
    }
    assert set(files_in_commit) == expected_commit_set, (
        f"create-chunk commit file set drift:\n"
        f"  got:      {sorted(files_in_commit)}\n"
        f"  expected: {sorted(expected_commit_set)}"
    )
    # The tree is clean after the commit (no leftover untracked sidecar).
    status = subprocess.run(
        ["git", "-C", str(checkout), "status", "--porcelain"],
        capture_output=True, text=True, check=True,
    ).stdout
    assert status.strip() == "", f"tree dirty after create_chunk: {status}"


def test_files_chunk_members_raises_on_corrupt_sidecar(
    tasks_dir: Path, checkout: Path
):
    from sessionbay_tasks.errors import CorruptChunkSidecarError

    be = _files(tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    epic = be.create_chunk(["DEMO-001"], "chunk", component="orders", labels=("release:v1",))

    # Overwrite the sidecar with malformed JSON; the file EXISTS but cannot
    # be parsed — chunk_members must raise rather than return [].
    sidecar = tasks_dir / "chunks" / f"{epic.id}.json"
    sidecar.write_text("{not valid json", encoding="utf-8")

    with pytest.raises(CorruptChunkSidecarError):
        be.chunk_members(epic.id)


def test_files_chunk_members_raises_on_sidecar_missing_members_field(
    tasks_dir: Path, checkout: Path
):
    """A sidecar with valid JSON but no ``members`` list also raises.

    The shape contract is ``{"epic_id", "members", "created_at"}``; a sidecar
    that exists but lacks the members list is present-but-invalid, not
    missing — it must fail loudly too.
    """
    from sessionbay_tasks.errors import CorruptChunkSidecarError

    be = _files(tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    epic = be.create_chunk(["DEMO-001"], "chunk", component="orders", labels=("release:v1",))

    sidecar = tasks_dir / "chunks" / f"{epic.id}.json"
    sidecar.write_text('{"epic_id": "x", "created_at": "y"}', encoding="utf-8")

    with pytest.raises(CorruptChunkSidecarError):
        be.chunk_members(epic.id)
