"""Tests for the one-process bulk read behind ``taskctl board-snapshot``."""
from __future__ import annotations

import dataclasses
import json
import threading
from collections.abc import Callable
from pathlib import Path

import pytest

import sessionbay_tasks.cli as cli

from sessionbay_tasks import chunk_sidecar, files_backend as files_backend_module, graph
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.model import Ticket, TicketStatus, TicketType
from tests.support import (
    IDS,
    files_backend,
    make_index,
    make_ticket,
    use_board,
    write_ticket_file,
)


WAIT_SECONDS = 10
STILL_WAITING_SECONDS = 0.2


@pytest.fixture
def backend(tasks_dir: Path, checkout: Path) -> FilesBackend:
    return files_backend(tasks_dir, checkout=checkout, today="2026-12-26")


@pytest.fixture
def cli_env(tasks_dir: Path, checkout: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    use_board(monkeypatch, tasks_dir, checkout)
    return tasks_dir


def _epic(number: int, status: TicketStatus = TicketStatus.TODO) -> Ticket:
    return dataclasses.replace(
        make_ticket(number=number, status=status), type=TicketType.EPIC
    )


def _sidecar(tasks_dir: Path, epic_id: str, text: str) -> None:
    path = chunk_sidecar.path_for(tasks_dir, epic_id)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")


def _seed_mixed_board(tasks_dir: Path) -> list[Ticket]:
    tickets = [
        make_ticket(number=1, status=TicketStatus.DONE),
        make_ticket(number=2, status=TicketStatus.REJECTED),
        make_ticket(number=3, status=TicketStatus.FUTURE),
        make_ticket(number=4, status=TicketStatus.IN_PROGRESS, depends_on=("DEMO-001",)),
        make_ticket(number=5, depends_on=("DEMO-001", "DEMO-004 (annotated)")),
        make_ticket(number=6, depends_on=("DEMO-002", "DEMO-003", "DEMO-005")),
        make_ticket(number=7, depends_on=("DEMO-008",)),
        make_ticket(number=8, depends_on=("DEMO-007",)),
        make_ticket(number=9, depends_on=("DEMO-777",)),
        make_ticket(number=10, depends_on=("DEMO-009", "DEMO-777")),
        make_ticket(number=11, depends_on=("DEMO-011",)),
        _epic(20),
        _epic(21),
        _epic(22, TicketStatus.DONE),
    ]
    for ticket in tickets:
        write_ticket_file(tasks_dir, ticket)
    _sidecar(tasks_dir, "DEMO-020", json.dumps({"members": ["DEMO-005", "DEMO-888"]}))
    _sidecar(tasks_dir, "DEMO-022", json.dumps({"members": ["DEMO-001"]}))
    return tickets


def test_snapshot_equals_the_single_ticket_reads(backend: FilesBackend, tasks_dir: Path) -> None:
    tickets = _seed_mixed_board(tasks_dir)

    snapshot = backend.board_snapshot()

    assert snapshot["tickets"] == backend.list(include_archived=True)
    for ticket in tickets:
        verdict = backend.is_blocked(ticket.id)
        assert snapshot["blocked_by"].get(ticket.id, []) == verdict["blocked_by"]
        assert snapshot["chunk_members"].get(ticket.id, []) == backend.chunk_members(ticket.id)
    assert snapshot["chunk_errors"] == {}
    assert all(snapshot["blocked_by"].values())
    assert set(snapshot["chunk_members"]) == {"DEMO-020", "DEMO-022"}


def test_missing_id_under_two_parents_is_listed_once(backend: FilesBackend, tasks_dir: Path) -> None:
    _seed_mixed_board(tasks_dir)

    blockers = backend.is_blocked("DEMO-010")["blocked_by"]

    assert blockers == [
        {"id": "DEMO-009", "status": "Todo"},
        {"id": "DEMO-777", "status": "Missing"},
    ]


def test_blocked_board_builds_the_adjacency_once(monkeypatch: pytest.MonkeyPatch) -> None:
    calls = 0
    original = graph._forward_adjacency

    def counted(ids: TicketIds, tickets: dict[str, Ticket]) -> dict[str, list[str]]:
        nonlocal calls
        calls += 1
        return original(ids, tickets)

    monkeypatch.setattr(graph, "_forward_adjacency", counted)
    tickets = {f"DEMO-{n:03d}": make_ticket(number=n) for n in range(1, 6)}

    assert graph.blocked_board(IDS, tickets) == {}
    assert calls == 1


def test_corrupt_sidecar_is_reported_for_its_epic_only(backend: FilesBackend, tasks_dir: Path) -> None:
    _seed_mixed_board(tasks_dir)
    _sidecar(tasks_dir, "DEMO-021", "{not json")

    snapshot = backend.board_snapshot()

    assert set(snapshot["chunk_errors"]) == {"DEMO-021"}
    assert "invalid JSON" in snapshot["chunk_errors"]["DEMO-021"]
    assert snapshot["chunk_members"]["DEMO-020"] == ["DEMO-005", "DEMO-888"]


def test_cli_envelope(cli_env: Path, capsys: pytest.CaptureFixture[str]) -> None:
    _seed_mixed_board(cli_env)

    assert cli.main(["--json", "board-snapshot"]) == cli.EXIT_OK
    envelope = json.loads(capsys.readouterr().out)
    assert cli.main(["--json", "list", "--include-archived"]) == cli.EXIT_OK
    listed = json.loads(capsys.readouterr().out)

    assert envelope["ok"] is True
    assert set(envelope["data"]) == {"tickets", "blocked_by", "chunk_members", "chunk_errors"}
    assert envelope["data"]["tickets"] == listed["data"]


def test_cli_human_output_is_a_summary(cli_env: Path, capsys: pytest.CaptureFixture[str]) -> None:
    _seed_mixed_board(cli_env)

    assert cli.main(["board-snapshot"]) == cli.EXIT_OK

    assert capsys.readouterr().out.strip() == "14 tickets, 6 blocked, 2 chunk Epics, 0 chunk errors"


class _Pause:
    """Holds a writer between two of its writes until the test releases it."""

    def __init__(self) -> None:
        self.reached = threading.Event()
        self.release = threading.Event()

    def hold(self) -> None:
        self.reached.set()
        assert self.release.wait(WAIT_SECONDS)


def _read_during(backend: FilesBackend, write: Callable[[], object], pause: _Pause) -> dict:
    """Start *write*, read the board while it is paused, and return that read."""
    results: list[dict] = []
    failures: list[BaseException] = []

    def guarded(action: Callable[[], object]) -> None:
        try:
            action()
        except BaseException as exc:  # reported by the main thread below
            failures.append(exc)

    writer = threading.Thread(target=guarded, args=(write,))
    reader = threading.Thread(
        target=guarded, args=(lambda: results.append(backend.board_snapshot()),)
    )
    writer.start()
    try:
        assert pause.reached.wait(WAIT_SECONDS)
        reader.start()
        reader.join(STILL_WAITING_SECONDS)
        assert reader.is_alive(), "the read did not wait for the writer"
    finally:
        pause.release.set()
        writer.join(WAIT_SECONDS)
    reader.join(WAIT_SECONDS)
    assert failures == []
    return results[0]


def test_read_waits_for_a_half_finished_move(
    backend: FilesBackend, tasks_dir: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    write_ticket_file(tasks_dir, make_ticket(number=1))
    pause = _Pause()
    original = files_backend_module.os.replace

    def paused_replace(source: object, target: object) -> None:
        original(source, target)
        if Path(str(target)).parent.name == TicketStatus.IN_PROGRESS.to_dir():
            pause.hold()

    monkeypatch.setattr(files_backend_module.os, "replace", paused_replace)

    snapshot = _read_during(
        backend,
        lambda: backend.update("DEMO-001", status=TicketStatus.IN_PROGRESS, commit=False),
        pause,
    )

    assert [(t.id, t.status) for t in snapshot["tickets"]] == [
        ("DEMO-001", TicketStatus.IN_PROGRESS)
    ]


def test_read_waits_for_a_half_finished_chunk(
    backend: FilesBackend, tasks_dir: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    write_ticket_file(tasks_dir, make_ticket(number=1))
    make_index(tasks_dir)
    pause = _Pause()
    original = files_backend_module.os.replace

    def paused_replace(source: object, target: object) -> None:
        if Path(str(target)).parent.name == "chunks":
            pause.hold()
        original(source, target)

    monkeypatch.setattr(files_backend_module.os, "replace", paused_replace)

    snapshot = _read_during(
        backend,
        lambda: backend.create_chunk(
            ["DEMO-001"], title="chunk", component="Testing", labels=("release:v1",), commit=False
        ),
        pause,
    )

    assert list(snapshot["chunk_members"].values()) == [["DEMO-001"]]


def test_two_reads_do_not_wait_for_each_other(backend: FilesBackend, tasks_dir: Path) -> None:
    _seed_mixed_board(tasks_dir)
    results: list[dict] = []

    with backend._read_lock():
        reader = threading.Thread(target=lambda: results.append(backend.board_snapshot()))
        reader.start()
        reader.join(WAIT_SECONDS)

    assert len(results) == 1
