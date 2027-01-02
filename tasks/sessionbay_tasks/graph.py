"""The walk over the dependency graph, for every backend.

A backend gathers its own direct dependencies; what follows from them is worked out only
here, so that all backends give the same answer. An edge ``{from: A, to: B}`` means that A
depends on B.

A cycle ends the walk instead of repeating it, and an id without a ticket stays as the end
of an edge. Nodes and edges are sorted.
"""

from __future__ import annotations

from typing import Iterable

from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.model import Ticket, TicketStatus

#: ``nodes``: the tickets; ``edges``: ``{from, to}`` pairs. Plain data, ready for JSON.
Graph = dict[str, object]


def canonical_root(ids: TicketIds, ticket_id: str) -> str:
    """The canonical id, without a note in parentheses, which a dependency may carry:
    "TASK-054 (firewall model)" is TASK-054."""
    return ids.canonical(ticket_id.partition("(")[0].strip() or ticket_id)


def meant(ids: TicketIds, entry: str) -> str:
    """What an entry of a list of dependencies stands for: the id of a ticket, or free text as it is. Two entries
    are compared by this and never as they are written, as one of them can carry a note."""
    return canonical_root(ids, entry) if ids.looks_like_id(entry) else entry


def build_graph(
    ids: TicketIds,
    tickets_by_id: dict[str, Ticket],
    *,
    roots: Iterable[str] | None = None,
    direction: str = "both",
) -> Graph:
    """Return the (sub)graph over *tickets_by_id* as ``{nodes, edges}``.

    *tickets_by_id* — the full set of tickets the backend can see, keyed by
                      canonical id.  This is the SINGLE source
                      of truth the backend owns; this function only walks it.
    *roots*         — optional iterable of root ids.  When ``None`` the WHOLE
                      board is returned.  When supplied, the result is the
                      transitive closure reachable from those roots (in the
                      chosen direction).
    *direction*     — ``"depends_on"`` (forward: what the roots depend on,
                      transitively), ``"depended_on_by"`` (reverse: what
                      transitively depends on the roots), or ``"both"``
                      (the full connected component the roots live in —
                      alternating forward and reverse hops, so a node whose
                      only path to a root changes direction is included).

    Edge convention: ``{from: A, to: B}`` means *A depends on B*.

    Cycle-safe (a seen-set caps the walk) and dangling-dep-safe (an edge to
    an unknown id is kept in the edge set but the unknown id has no node and
    is never traversed into).
    """
    if direction not in ("depends_on", "depended_on_by", "both"):
        raise ValueError(
            f"direction must be 'depends_on', 'depended_on_by', or 'both'; "
            f"got {direction!r}"
        )

    # Build the forward (depends_on) and reverse (depended_on_by) adjacency
    # from the SINGLE source of truth (the tickets themselves).  Edges point
    # along the dependency arrow (A -> B means A depends on B).
    forward = _forward_adjacency(ids, tickets_by_id)
    reverse: dict[str, list[str]] = {}
    edges: set[tuple[str, str]] = set()
    for tid, dep_ids in forward.items():
        for dep_id in dep_ids:
            reverse.setdefault(dep_id, []).append(tid)
            edges.add((tid, dep_id))

    if roots is None:
        # Whole board: every ticket is a node, every edge is in the set.
        node_ids = set(tickets_by_id.keys())
    else:
        # Closure walk from the roots.
        #
        # For ``direction="both"`` the result is the full CONNECTED COMPONENT
        # the root lives in — which means alternating forward and reverse
        # hops (A is depended-on by B, which depends on C, which is depended
        # on by D …).  Two independent single-direction BFS passes would
        # give only forward-closure ∪ reverse-closure and MISS nodes whose
        # only path to the root alternates directions.  So for "both" we
        # walk the COMBINED (forward + reverse) adjacency as ONE BFS, which
        # naturally explores the whole component.
        reachable: set[str] = set()
        if direction == "both":
            combined: dict[str, list[str]] = {}
            for tid, deps in forward.items():
                combined.setdefault(tid, []).extend(deps)
            for dep_id, sources in reverse.items():
                combined.setdefault(dep_id, []).extend(sources)
            for raw_root in roots:
                _bfs(canonical_root(ids, raw_root), combined, reachable)
        elif direction == "depends_on":
            for raw_root in roots:
                _bfs(canonical_root(ids, raw_root), forward, reachable)
        else:  # direction == "depended_on_by"
            for raw_root in roots:
                _bfs(canonical_root(ids, raw_root), reverse, reachable)
        node_ids = {tid for tid in reachable if tid in tickets_by_id}
        # The root itself is always a node (even if it has no edges), so a
        # closure on an isolated ticket returns that one node + no edges.
        for raw_root in roots:
            node_ids.add(canonical_root(ids, raw_root))
        # Filter edges to those with AT LEAST ONE endpoint in the reachable
        # set — but keep an edge to a dangling dep (an endpoint with no
        # node) so the graph honestly shows the missing reference.  A
        # dangling dep is reachable by definition (the walk visited it), so
        # this branch only trims edges wholly outside the closure.
        edges = {
            (a, b) for (a, b) in edges
            if a in reachable or b in reachable
        }

    nodes = [tickets_by_id[tid] for tid in node_ids if tid in tickets_by_id]
    nodes.sort(key=lambda t: t.number)
    edge_list = [
        {"from": a, "to": b}
        for (a, b) in sorted(edges)
    ]
    return {"nodes": nodes, "edges": edge_list}


def reaches(ids: TicketIds, tickets_by_id: dict[str, Ticket], starts: Iterable[str], target: str) -> bool:
    """Whether one of *starts* is *target* or depends on it, over any number of steps."""
    forward = _forward_adjacency(ids, tickets_by_id)
    seen: set[str] = set()
    for start in starts:
        _bfs(start, forward, seen)
    return target in seen


def direct_edges(ids: TicketIds, tickets: Iterable[Ticket]) -> list[dict[str, str]]:
    """Each dependency on a ticket as ``{from, to, entry}``: *entry* is how the ticket has it, which
    can carry a note. Free text is left out, and an id without a ticket is not."""
    return [
        {"from": ticket.id, "to": canonical_root(ids, entry), "entry": entry}
        for ticket in tickets for entry in ticket.depends_on if ids.looks_like_id(entry)
    ]


def _forward_adjacency(ids: TicketIds, tickets_by_id: dict[str, Ticket]) -> dict[str, list[str]]:
    """Return ``{ticket id: [ids it depends on]}`` with canonical dep ids."""
    return {
        tid: [meant(ids, dep) for dep in ticket.depends_on]
        for tid, ticket in tickets_by_id.items()
    }


def _bfs(start: str, adj: dict[str, list[str]], seen: set[str]) -> None:
    """Breadth-first walk from *start* over *adj*, marking *seen*.

    Cycle-safe: a neighbor already in *seen* is not re-enqueued, so a
    cyclic dependency (``A -> B -> A``) terminates rather than loops
    forever.

    When called multiple times against the same *seen* set (e.g. multiple
    roots), a start that was already reached by a prior call still has its
    neighbors examined once here — without that, a root that is also a
    reachable neighbor of another root would have its edges silently
    skipped.  So *start* is always enqueued; only NEIGHBORS are gated by
    the seen-check.

    Iterative (no recursion) so a long dependency chain cannot overflow
    Python's recursion limit on a large board.
    """
    queue: list[str] = [start]
    if start not in seen:
        seen.add(start)
    while queue:
        cur = queue.pop(0)
        for nxt in adj.get(cur, []):
            if nxt not in seen:
                seen.add(nxt)
                queue.append(nxt)


def closure(
    ids: TicketIds,
    tickets_by_id: dict[str, Ticket],
    ticket_id: str,
    *,
    direction: str = "both",
) -> Graph:
    """Transitive closure reachable from *ticket_id*.

    Thin convenience over :func:`build_graph` with ``roots=[ticket_id]``.
    """
    return build_graph(
        ids,
        tickets_by_id,
        roots=[canonical_root(ids, ticket_id)],
        direction=direction,
    )


#: ``blocked`` and ``blocked_by``, a list of ``{id, status}`` sorted by id.
BlockedResult = dict[str, object]


def _blockers(
    tickets_by_id: dict[str, Ticket],
    forward: dict[str, list[str]],
    root: str,
) -> list[dict[str, str]]:
    """Return what blocks *root*: every id it transitively depends on that is
    not ``Done``, sorted by id, with ``"Missing"`` for an id without a ticket.
    """
    reachable: set[str] = set()
    _bfs(root, forward, reachable)
    statuses = {
        dep_id: tickets_by_id[dep_id].status.value if dep_id in tickets_by_id else "Missing"
        for dep_id in reachable - {root}
    }
    return [
        {"id": dep_id, "status": status}
        for dep_id, status in sorted(statuses.items())
        if status != TicketStatus.DONE.value
    ]


def blocked_board(ids: TicketIds, tickets_by_id: dict[str, Ticket]) -> dict[str, list[dict[str, str]]]:
    """Return the blockers of every blocked ticket, keyed by ticket id.

    The same policy as :func:`is_blocked`, for the whole board in one pass.
    A ticket that nothing blocks has no entry.
    """
    forward = _forward_adjacency(ids, tickets_by_id)
    verdicts = {tid: _blockers(tickets_by_id, forward, tid) for tid in tickets_by_id}
    return {tid: blockers for tid, blockers in verdicts.items() if blockers}


def is_blocked(
    ids: TicketIds,
    tickets_by_id: dict[str, Ticket],
    ticket_id: str,
) -> BlockedResult:
    """Whether work on *ticket_id* can start: only when everything it depends on, near and
    far, is ``Done``.

    A ``Rejected`` dependency blocks, as given up is not finished. So does an id without a
    ticket, with the status ``Missing``: a mistyped id must not read as "not blocked". The
    status is in the answer, so that a reader can say why. A ticket never blocks itself.
    """
    blockers = _blockers(
        tickets_by_id, _forward_adjacency(ids, tickets_by_id), canonical_root(ids, ticket_id)
    )
    return {"blocked": bool(blockers), "blocked_by": blockers}
