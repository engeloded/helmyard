"""What a write queues for a published board, in its own transaction."""

from __future__ import annotations

import dataclasses
import inspect
import json
import threading
from pathlib import Path

import pytest

from sessionbay_tasks import export
from sessionbay_tasks import publication_state as state
from sessionbay_tasks.errors import RevisionConflictError
from sessionbay_tasks.model import TicketStatus
from tests.support import make_ticket
from tests.support_import import board, full  # noqa: F401  (fixtures)
from tests.support_publish import home, published, shop  # noqa: F401  (fixtures)


@pytest.fixture()
def on(published):  # noqa: F811
    """Published, and all that came before is settled."""
    published.publishes()
    settle(published)
    return published


def settle(board) -> None:  # noqa: F811
    backend = board.open()
    with backend.publication_write() as tx:
        state.catch_up(tx, backend.project)
        state.remove_changes(tx, [entry.change for entry in state.queue(tx)])


def test_every_write_is_queued_with_its_own_text(on):
    one = on.ticket("One")
    backend = on.open()
    backend.update(one.id, body="Other text.", status=TicketStatus.IN_PROGRESS)
    backend.archive(one.id)
    backend.reopen(one.id)
    backend.reject(one.id)
    two = on.ticket("Two")
    epic = backend.create_chunk([two.id], "Both", component="Till")
    backend.attach_chunk_members(epic.id, [one.id, two.id])

    entries = on.queue()
    assert [(e.action, e.ticket_id, e.revision) for e in entries] == [
        ("created", one.id, 1), ("updated", one.id, 2), ("moved to Done", one.id, 3),
        ("moved to In Progress", one.id, 4), ("moved to Rejected", one.id, 5), ("created", two.id, 1),
        ("created", epic.id, 1), ("members set", epic.id, 2),
    ]
    numbers = [entry.change for entry in entries]
    assert numbers == list(range(numbers[0], numbers[0] + len(numbers)))
    assert "Other text." not in entries[0].document and "Other text." in entries[1].document
    assert entries[-1].document == backend.read(epic.id).body
    assert json.loads(entries[-1].fields)["members"] == [one.id, two.id]
    assert json.loads(entries[2].fields)["status"] == "Done"
    assert on.started == len(entries)


def test_a_ticket_with_an_id_of_its_own_is_queued_too(on):
    given = make_ticket(number=7, title="Seven")
    made = on.open().create(dataclasses.replace(given, id="SHOP-007"))
    assert [(entry.action, entry.ticket_id) for entry in on.queue()] == [("created", made.id)]


def test_every_method_that_writes_is_tested_here(on):
    """By their signatures: what takes "commit" writes."""
    writers = {
        name for name, method in inspect.getmembers(type(on.open()), inspect.isfunction)
        if not name.startswith("_") and "commit" in inspect.signature(method).parameters
    }
    source = Path(__file__).read_text(encoding="utf-8")
    assert len(writers) >= 9
    assert {name for name in writers if f".{name}(" not in source} <= {
        "create_next", "migrate_release_labels",  # by "ticket", and by "_relabel"
    }


def test_many_tickets_of_one_write_are_one_change(on):
    for title in ("One", "Two"):
        on.ticket(title)
    settle(on)
    backend = on.open()
    backend._relabel(lambda tickets: list(tickets.values()), dry_run=False, commit=True)

    entries = on.queue()
    assert len({entry.change for entry in entries}) == 1
    assert [entry.ticket_id for entry in entries] == ["SHOP-001", "SHOP-002"]


def test_what_changes_no_ticket_counts_nothing(on):
    one = on.ticket()
    settle(on)
    before, backend = on.state().changes, on.open()

    with pytest.raises(RevisionConflictError):
        backend.archive(one.id, if_revision="abcdef-9")
    backend._relabel(lambda tickets: list(tickets.values()), dry_run=True, commit=True)
    backend._relabel(lambda _tickets: [], dry_run=False, commit=True)

    assert on.state().changes == before and on.queue() == []


def test_an_error_while_queuing_undoes_the_write(on, monkeypatch):
    before = on.state()

    def broken(*_args):
        raise RuntimeError("no")

    monkeypatch.setattr(state, "add_tickets", broken)
    with pytest.raises(RuntimeError):
        on.ticket()
    assert on.open().list() == [] and on.state() == before


def test_without_publish_a_write_leaves_only_a_gap(published):  # noqa: F811
    assert published.state().gap_at.startswith("20") and "T" in published.state().gap_at
    published.publishes()
    settle(published)
    published.settings(publish=None)
    published.ticket("One")
    first = published.state()
    published.ticket("Two")

    assert first.gap_at and published.state().gap_at == first.gap_at
    assert published.state().changes == first.changes + 1
    assert published.queue() == [] and published.started == 0

    published.publishes()
    three = published.ticket("Three")
    entries = published.queue()
    assert [(e.action, e.ticket_id) for e in entries] == [("created", three.id), (state.WHOLE, "")]
    assert entries[-1].at == first.gap_at and published.state().gap_at == ""


def test_only_one_whole_board_waits_and_it_is_last(on):
    backend = on.open()
    with backend.publication_write() as tx:
        first = state.add_whole_board(tx, "2026-01-01T00:00:00Z")
    on.ticket()
    with backend.publication_write() as tx:
        second = state.add_whole_board(tx, "2026-01-02T00:00:00Z")
    on.ticket("Two")

    assert second > first
    assert [action for _number, action, _id in on.waits()] == ["created", "created", state.WHOLE]
    assert on.waits()[-1][0] == second


def test_the_settings_come_before_the_tickets_written_under_them(on):
    """Changed, used for a ticket and changed back, while no pass looks."""
    on.settings(components={"aliases": {"kasse": "Till"}})
    ticket = on.ticket(component="kasse")
    on.settings(components=None)
    backend = on.open()
    with backend.publication_write() as tx:
        state.catch_up(tx, backend.project)

    entries = on.queue()
    assert [entry.action for entry in entries] == [state.SETTINGS, "created", state.SETTINGS]
    told = [json.loads(entry.fields)["settings"] for entry in entries if entry.action == state.SETTINGS]
    assert told == [{"components": {"aliases": {"kasse": "Till"}}, "ids": {"prefix": "SHOP"}}, {"ids": {"prefix": "SHOP"}}]
    assert entries[1].ticket_id == ticket.id


def test_settings_of_a_time_without_publishing_are_not_told(on):
    on.settings(publish=None, components={"aliases": {"kasse": "Till"}})
    on.ticket()
    on.settings(components=None)
    on.publishes()
    on.ticket("Two")

    assert [entry.action for entry in on.queue()] == ["created", state.WHOLE]


def test_other_settings_end_the_mark_that_nothing_is_left(on):
    backend = on.open()
    with backend.publication_write() as tx:
        state.change(tx, seen=backend.project.digest)
    on.ticket()
    assert on.state().seen == backend.project.digest
    on.settings(files={"index_title": "Shop"})
    on.ticket("Two")
    assert on.state().seen == ""


def test_two_writers_at_once(on):
    gate = threading.Barrier(2)

    def write(title):
        backend = on.open()
        gate.wait()
        for number in range(5):
            backend.create_next(make_ticket(title=f"{title} {number}"))

    threads = [threading.Thread(target=write, args=(title,)) for title in ("A", "B")]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()

    entries = on.queue()
    assert [entry.ticket_id for entry in entries] == [f"SHOP-{number:03d}" for number in range(1, 11)]
    assert len({entry.change for entry in entries}) == 10


def test_an_import_is_one_gap_and_starts_nothing(full):  # noqa: F811
    full.home.settings(
        "shop", full.root, components={"aliases": {"till": "Till", "ui": "UI"}},
        publish={"remote": "/srv/tickets.git"},
    )
    full.moved()
    backend = Opened(full).backend
    with backend.publication_read() as tx:
        found = state.read(tx)
        assert found.gap_at and state.queue(tx) == [] and found.changes == 1


class Opened:
    def __init__(self, board) -> None:  # noqa: F811
        from sessionbay_tasks import projects

        places = board.home.places
        self.backend = projects.open_backend(projects.Registry.read(places).projects["shop"], places)


def test_a_ticket_with_a_detail_text_keeps_its_digest(full):  # noqa: F811
    full.moved()
    backend = Opened(full).backend
    with backend.publication_read() as tx:
        (seven,) = backend.stored(tx, ["TASK-007"])
        everything = {one.ticket.id: one for one in backend.stored(tx)}
    assert everything["TASK-007"] == seven and seven.detail
    assert json.loads(export.ticket_json(seven))["detail_sha256"]
    assert everything["TASK-004"].members == ("TASK-002", "TASK-005", "TASK-002")
    assert backend.read("TASK-001").status is TicketStatus.TODO
