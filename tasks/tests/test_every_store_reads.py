"""Reads and checks, for a board in every store. See :mod:`tests.stores`."""

from __future__ import annotations

import dataclasses

import pytest

from sessionbay_tasks.labels import EnforcementMode, LabelFilter
from sessionbay_tasks.model import Classification, Effort, Priority, TicketStatus, TicketType
from tests.stores import new, put
from tests.support import make_ticket

TODO, DOING, FUTURE = TicketStatus.TODO, TicketStatus.IN_PROGRESS, TicketStatus.FUTURE
DONE, REJECTED = TicketStatus.DONE, TicketStatus.REJECTED


def numbers(tickets) -> list[int]:
    return [ticket.number for ticket in tickets]


@pytest.fixture()
def mixed(board):
    """A ticket of each kind."""
    put(
        board,
        make_ticket(1, "Paint pool", TODO, Priority.P1, component="Stock", effort=Effort.M),
        make_ticket(2, "Orders list", DOING, Priority.P0, ("DEMO-001",), "Orders", Effort.L),
        make_ticket(3, "Sign in", FUTURE, Priority.P2, component="Auth", effort=Effort.S),
        make_ticket(4, "Export", DONE, Priority.P1, component="Stock", labels=("release:v2", "Billing")),
        make_ticket(5, "Mail fix", REJECTED, Priority.P3, ("DEMO-002",), "Orders", Effort.S),
        dataclasses.replace(
            make_ticket(6, "Bundle", TODO, Priority.P1, ("DEMO-001", "DEMO-777"), "Orders, Stock",
                        labels=("release:v1", "billing", "own")),
            type=TicketType.EPIC, classification=Classification.TECH_DEBT,
        ),
    )
    return board


# ---------------------------------------------------------------------- list and search


@pytest.mark.parametrize("wanted, active, all_", [
    ({}, [2, 1, 6, 3], [2, 1, 4, 6, 3, 5]),
    ({"status": TODO}, [1, 6], [1, 6]),
    ({"status": DONE}, [], [4]),
    ({"priority": Priority.P1}, [1, 6], [1, 4, 6]),
    ({"component": "orders"}, [2, 6], [2, 6, 5]),
    ({"component": "stock"}, [1, 6], [1, 4, 6]),
    ({"type": TicketType.EPIC}, [6], [6]),
    ({"effort": Effort.S}, [3], [3, 5]),
    ({"depends_on": "demo-001"}, [2, 6], [2, 6]),
    ({"depends_on": "DEMO-002"}, [], [5]),
    ({"classification": Classification.TECH_DEBT}, [6], [6]),
    ({"labels": ("BILLING",)}, [6], [4, 6]),
    ({"labels": ("billing", "own")}, [6], [6]),
    ({"labels": ("billing", "nope")}, [], []),
    ({"label_filter": LabelFilter((("release", ("v2",)),))}, [], [4]),
    ({"priority": Priority.P1, "component": "Stock", "effort": Effort.M, "status": TODO}, [1, 6], [1, 6]),
])
def test_list(mixed, wanted, active, all_):
    assert numbers(mixed.list(**wanted)) == active
    assert numbers(mixed.list(include_archived=True, **wanted)) == all_


def test_search_is_for_plain_text_in_any_case(board):
    for title, body in (
        ("100% done", "x"), ("snake_case", "x"), ("a\\b", "x"), ("ÉCLAIR", "x"), ("plain", "Hidden Words"),
    ):
        new(board, title=title, body=body)
    for term, found in {
        "%": [1], "0% d": [1], "_": [2], "\\": [3], "éclair": [4], "hidden WORDS": [5], "PLAIN": [5],
        "": [1, 2, 3, 4, 5], "effort": [1, 2, 3, 4, 5], "nowhere": [],
    }.items():
        assert numbers(board.search(term)) == found, term
    board.reject("5")
    assert numbers(board.search("hidden")) == [5]
    assert board.search("hidden", include_archived=False) == []


# ---------------------------------------------------------------------- numbers and counts


def test_next_number(board):
    assert board.next_number() == 1
    put(board, make_ticket(number=2, status=DONE))
    assert board.next_number() == 3
    put(board, make_ticket(number=999))
    assert board.next_number() == 1000
    assert new(board).id == "DEMO-1000"
    assert board.next_number() == 1001
    put(board, make_ticket(number=1234))
    assert new(board).id == "DEMO-1235"
    assert board.read("DEMO-1000").number == 1000


def test_counts(mixed):
    assert mixed.board() == {
        "total": 6,
        "by_status": {"Todo": 2, "In Progress": 1, "Future": 1, "Archived": 2},
        "by_priority": {"P0": 1, "P1": 3, "P2": 1, "P3": 1},
        "by_component": {
            "Stock": 2, "Orders": 2, "Auth": 1, mixed.read("6").component: 1,
        },
        "by_effort": {"M": 3, "L": 1, "S": 2},
    }
    rollup = mixed.release_rollup()
    assert (rollup["total"], rollup["by_release"]) == (6, {"v1": 5, "v2": 1})


def test_an_empty_board(board):
    assert board.list(include_archived=True) == board.search("") == []
    assert board.board() == {
        "total": 0, "by_status": {}, "by_priority": {}, "by_component": {}, "by_effort": {},
    }
    assert board.graph() == {"nodes": [], "edges": []}
    assert board.board_snapshot() == {
        "tickets": [], "blocked_by": {}, "chunk_members": {}, "chunk_errors": {},
    }
    assert board.validate() == {"errors": [], "warnings": [], "ticket_count": 0, "ok": True}


# ---------------------------------------------------------------------- the graph


def plant(board, graph: dict[int, tuple], **statuses) -> None:
    """Tickets by number with their dependencies, by number or as text."""
    put(board, *(
        make_ticket(
            number, status=statuses.get(f"s{number}", TODO),
            depends_on=tuple(f"DEMO-{d:03d}" if isinstance(d, int) else d for d in depends_on),
        )
        for number, depends_on in graph.items()
    ))


def shape(answer: dict) -> tuple[set[int], list[tuple[int, int]]]:
    nodes = numbers(answer["nodes"])
    assert len(nodes) == len(set(nodes))
    return set(nodes), sorted((int(e["from"][5:]), int(e["to"][5:])) for e in answer["edges"])


CHAIN = {1: (), 2: (1,), 3: (2,), 9: ()}
DIAMOND = {1: (), 2: (1,), 3: (1,), 4: (2, 3)}


@pytest.mark.parametrize("graph, root, direction, nodes, edges", [
    (CHAIN, 3, "depends_on", {1, 2, 3}, [(2, 1), (3, 2)]),
    (CHAIN, 1, "depended_on_by", {1, 2, 3}, [(2, 1), (3, 2)]),
    (CHAIN, 2, "both", {1, 2, 3}, [(2, 1), (3, 2)]),
    (CHAIN, 2, "depends_on", {1, 2}, [(2, 1), (3, 2)]),
    (CHAIN, 2, "depended_on_by", {2, 3}, [(2, 1), (3, 2)]),
    (CHAIN, 9, "both", {9}, []),
    (DIAMOND, 4, "depends_on", {1, 2, 3, 4}, [(2, 1), (3, 1), (4, 2), (4, 3)]),
    ({1: (), 2: (1, 3), 3: (), 4: (3,)}, 1, "both", {1, 2, 3, 4}, [(2, 1), (2, 3), (4, 3)]),
    ({1: (2,), 2: (1,)}, 1, "depends_on", {1, 2}, [(1, 2), (2, 1)]),
    ({1: (1,)}, 1, "depends_on", {1}, [(1, 1)]),
    ({1: (3,), 2: (1,), 3: (2,)}, 1, "both", {1, 2, 3}, [(1, 3), (2, 1), (3, 2)]),
    ({1: (999,), 2: (1,)}, 1, "depends_on", {1}, [(1, 999), (2, 1)]),
])
def test_the_graph_from_one_ticket(board, graph, root, direction, nodes, edges):
    """The edges are all that touch one of the tickets."""
    plant(board, graph)
    for answer in (board.closure(str(root), direction=direction),
                   board.graph(roots=[f"demo-{root:03d}"], direction=direction)):
        assert shape(answer) == (nodes, edges)


def test_the_whole_graph_and_several_roots(board):
    plant(board, {**CHAIN, 5: (999,)})
    assert shape(board.graph()) == ({1, 2, 3, 5, 9}, [(2, 1), (3, 2), (5, 999)])
    assert shape(board.graph(roots=["1", "9"]))[0] == {1, 2, 3, 9}
    with pytest.raises(ValueError):
        board.graph(direction="sideways")


def test_direct_dependencies(board):
    plant(board, {1: (), 2: (1,), 3: (1, 2, 999)}, s1=DONE)
    first, last = board.deps("1"), board.deps("3")
    assert (numbers(first["depends_on"]), numbers(first["depended_on_by"])) == ([], [2, 3])
    assert (numbers(last["depends_on"]), numbers(last["depended_on_by"])) == ([1, 2], [])


@pytest.mark.parametrize("graph, statuses, root, blockers", [
    ({1: ()}, {}, 1, []),
    ({1: (), 2: (1,)}, {"s1": DONE}, 2, []),
    ({1: (), 2: (1,), 3: (2,)}, {"s1": DONE, "s2": DONE}, 3, []),
    ({1: (), 2: (1,)}, {}, 2, [(1, "Todo")]),
    ({1: (), 2: (1,)}, {"s1": DOING}, 2, [(1, "In Progress")]),
    ({1: (), 2: (1,)}, {"s1": FUTURE}, 2, [(1, "Future")]),
    ({1: (), 2: (1,)}, {"s1": REJECTED}, 2, [(1, "Rejected")]),
    ({1: (), 2: (1,), 3: (2,)}, {"s2": DONE}, 3, [(1, "Todo")]),
    ({1: (), 2: (), 3: (2, 1)}, {"s2": REJECTED}, 3, [(1, "Todo"), (2, "Rejected")]),
    (DIAMOND, {"s2": DONE, "s3": DONE}, 4, [(1, "Todo")]),
    ({1: (2,), 2: (1,)}, {}, 1, [(2, "Todo")]),
    ({1: (999,)}, {}, 1, [(999, "Missing")]),
    ({1: (999,), 2: (1, 999)}, {}, 2, [(1, "Todo"), (999, "Missing")]),
    ({54: (), 121: ("DEMO-054 (a note)",)}, {"s54": DONE}, 121, []),
    ({54: (), 121: ("DEMO-054 (a note)",)}, {}, 121, [(54, "Todo")]),
    ({121: ("DEMO-999 (a note)",)}, {}, 121, [(999, "Missing")]),
])
def test_what_a_ticket_waits_for(board, graph, statuses, root, blockers):
    plant(board, graph, **statuses)
    expected = [{"id": f"DEMO-{number:03d}", "status": status} for number, status in blockers]
    assert board.is_blocked(str(root)) == {"blocked": bool(blockers), "blocked_by": expected}


# ---------------------------------------------------------------------- the snapshot


def test_the_snapshot_is_what_the_single_reads_say(mixed):
    mixed.attach_chunk_members("6", ["5", "1"])
    mixed.create_chunk(["2"], "Second", component="Orders", labels=("release:v1",))
    snapshot = mixed.board_snapshot()

    assert set(snapshot) == {"tickets", "blocked_by", "chunk_members", "chunk_errors"}
    assert snapshot["tickets"] == mixed.list(include_archived=True)
    assert snapshot["chunk_members"] == {"DEMO-006": ["DEMO-005", "DEMO-001"], "DEMO-007": ["DEMO-002"]}
    assert snapshot["chunk_errors"] == {}
    assert set(snapshot["blocked_by"]) == {"DEMO-002", "DEMO-005", "DEMO-006"}
    for ticket in snapshot["tickets"]:
        assert snapshot["blocked_by"].get(ticket.id, []) == mixed.is_blocked(ticket.id)["blocked_by"]
        assert snapshot["chunk_members"].get(ticket.id, []) == mixed.chunk_members(ticket.id)


# ---------------------------------------------------------------------- validate


@pytest.mark.parametrize("fields, error", [
    ({"title": ""}, "missing required field 'Title'"),
    ({"component": ""}, "missing required field 'Component'"),
    ({"component": "-"}, "missing required field 'Component'"),
    ({"depends_on": ("DEMO-999",)}, "depends on DEMO-999 which doesn't exist"),
    ({"body": "**Component:** Other\n\n## Description\n\nx"}, "inline legacy Component 'Other' conflicts"),
])
def test_what_validate_finds(board, fields, error):
    new(board, title="Fine")
    new(board, **fields)
    found = board.validate()
    assert found["ok"] is False and found["ticket_count"] == 2
    assert [one for one in found["errors"] if error in one] == [
        one for one in found["errors"] if one.startswith("DEMO-002: ")
    ] != []
    assert all(one.startswith("DEMO-002: ") for one in found["errors"])


@pytest.mark.parametrize("heading, error", [
    ("# DEMO-999:", "H1 ID 'DEMO-999' doesn't match filename ID"),
    ("# DEMO-001 —", "H1 must use canonical '# DEMO-NNN: title' syntax"),
])
def test_validate_looks_at_the_heading(opened, tasks_dir, checkout, heading, error):
    from tests.support import write_ticket_file

    path = write_ticket_file(tasks_dir, make_ticket(1))
    path.write_text(path.read_text(encoding="utf-8").replace("# DEMO-001:", heading, 1), encoding="utf-8")
    errors = opened(tasks_dir, checkout=checkout).validate()["errors"]
    assert [one for one in errors if " H1 " in one] == [f"DEMO-001: {error}"]


@pytest.mark.parametrize("mode", EnforcementMode)
def test_how_strict_validate_is(opened, tasks_dir, checkout, mode):
    from tests.support import write_ticket_file

    write_ticket_file(tasks_dir, make_ticket(1, labels=()))
    found = opened(tasks_dir, checkout=checkout).validate(enforcement_mode=mode)
    lax = mode is EnforcementMode.LEGACY_READ_NEW_WRITE
    told = [one for one in found["warnings" if lax else "errors"] if "release label" in one]
    assert len(told) == 1 and told[0].startswith("DEMO-001: ")
