"""The walk itself. Its answers for a board are in ``test_every_store_reads.py``."""

from __future__ import annotations

import pytest


class TestTraversalUnit:
    def test_build_graph_invalid_direction(self):
        from tests.support import build_graph
        with pytest.raises(ValueError):
            build_graph({}, direction="invalid")

    def test_normalise_root_variants(self):
        from tests.support import canonical_root
        assert canonical_root("42") == "DEMO-042"
        assert canonical_root("demo-007") == "DEMO-007"
        assert canonical_root("DEMO-100") == "DEMO-100"
        assert canonical_root("  DEMO-005  ") == "DEMO-005"

    def test_normalise_root_strips_parenthetical_annotation(self):
        from tests.support import canonical_root
        assert canonical_root("DEMO-054 (invoices model)") == "DEMO-054"
        assert canonical_root("DEMO-001 (DEMO-054 closed 2026-05-20)") == "DEMO-001"
        assert canonical_root("DEMO-049 (all phases)") == "DEMO-049"
        assert canonical_root("DEMO-096 (archived)") == "DEMO-096"
        # Annotation mid-string (text after the close-paren) — strip from the
        # first "(" onward, so the leading id still resolves.
        assert canonical_root("DEMO-119 (ACME) trailing prose") == "DEMO-119"
        # Bare and shorthand forms stay unaffected:
        assert canonical_root("DEMO-054") == "DEMO-054"
        assert canonical_root("1") == "DEMO-001"
        assert canonical_root("demo-001") == "DEMO-001"
        # No-paren id is untouched:
        assert canonical_root("DEMO-100") == "DEMO-100"

    def test_looks_like_id(self):
        from tests.support import IDS
        assert IDS.looks_like_id("42") is True
        assert IDS.looks_like_id("DEMO-042") is True
        assert IDS.looks_like_id("demo-042") is True
        assert IDS.looks_like_id("IDEA-001") is False
        assert IDS.looks_like_id("none") is False
        assert IDS.looks_like_id("") is False

    def test_bfs_visits_each_node_once_under_cycle(self):
        from sessionbay_tasks.graph import _bfs
        # Build a cyclic adjacency: 1 -> 2 -> 1, 2 -> 3.
        adj = {"DEMO-001": ["DEMO-002"], "DEMO-002": ["DEMO-001", "DEMO-003"]}
        seen: set[str] = set()
        _bfs("DEMO-001", adj, seen)
        assert seen == {"DEMO-001", "DEMO-002", "DEMO-003"}
