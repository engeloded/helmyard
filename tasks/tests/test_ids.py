"""Ticket ids of other forms than the demo project's, on both backends."""

from __future__ import annotations

import dataclasses

import pytest

from sessionbay_tasks.ids import TicketIds
from tests.support import files_backend, make_ticket, sqlite_backend


@pytest.fixture(params=["files", "sqlite"])
def board(request, tasks_dir, checkout):
    def make(ids: TicketIds):
        if request.param == "sqlite":
            return sqlite_backend(ids=ids)
        for folder in ("todo", "archived"):
            assert not list((tasks_dir / folder).iterdir())
        (tasks_dir / "INDEX.md").write_text("# Board\n")
        return files_backend(tasks_dir, checkout=checkout, ids=ids)

    return make


@pytest.mark.parametrize(
    ("prefix", "width", "first"),
    [("A", 1, "A-1"), ("TASK", 3, "TASK-001"), ("TASK", 5, "TASK-00001"), ("WAREHOUSE2", 4, "WAREHOUSE2-0001")],
)
def test_create_read_link_and_find(board, prefix, width, first):
    ids = TicketIds(prefix, width)
    backend = board(ids)
    template = dataclasses.replace(make_ticket(), id=ids.placeholder)

    one = backend.create_next(template)
    two = backend.create_next(dataclasses.replace(template, depends_on=(first,)))

    assert (one.id, two.id) == (first, ids.format(2))
    assert backend.read("1").id == backend.read(first.lower()).id == first
    assert backend.read(two.id).depends_on == (first,)
    assert [t.id for t in backend.deps(first)["depended_on_by"]] == [two.id]
    assert backend.is_blocked(two.id)["blocked_by"] == [{"id": first, "status": "Todo"}]


@pytest.mark.parametrize("width", [3, 5])
def test_numbers_past_the_width_count_on_as_numbers(board, width):
    ids = TicketIds("STORE", width)
    backend = board(ids)
    last = 10**width - 1
    for number in (last, 9):
        backend.create(dataclasses.replace(make_ticket(), id=ids.format(number)))

    after = backend.create_next(dataclasses.replace(make_ticket(), id=ids.placeholder))
    again = backend.create_next(dataclasses.replace(make_ticket(), id=ids.placeholder))

    assert (after.number, again.number) == (last + 1, last + 2)
    assert backend.read(str(last + 1)).id == f"STORE-{last + 1}"


def test_another_projects_id_is_none_of_ours():
    ids = TicketIds("TASK", 3)

    assert ids.parse("STORE-001") is None
    assert not ids.looks_like_id("STORE-001")
    assert ids.in_text.findall("TASK-001, XTASK-002, TASK-0003x and STORE-004") != []
    assert "STORE" not in "".join(map(str, ids.in_text.findall("STORE-004")))
