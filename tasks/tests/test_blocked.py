"""The rule itself. Its answers for a board are in ``test_every_store_reads.py``."""

from __future__ import annotations

from sessionbay_tasks.model import TicketStatus
from tests.support import make_ticket


class TestBlockedUnit:
    def test_root_excluded_from_blocked_by(self):
        from tests.support import is_blocked

        # A single ticket with no deps: not blocked, empty blocked_by.
        tickets = {"DEMO-001": make_ticket(number=1)}
        result = is_blocked(tickets, "DEMO-001")
        assert result == {"blocked": False, "blocked_by": []}

    def test_blocked_by_sorted_by_id(self):
        from tests.support import is_blocked

        # 3 deps in non-sorted insertion order; output must be id-sorted.
        tickets = {
            "DEMO-001": make_ticket(number=1, depends_on=("DEMO-003", "DEMO-002", "DEMO-004")),
            "DEMO-002": make_ticket(number=2, status=TicketStatus.TODO),
            "DEMO-003": make_ticket(number=3, status=TicketStatus.REJECTED),
            "DEMO-004": make_ticket(number=4, status=TicketStatus.DONE),
        }
        result = is_blocked(tickets, "DEMO-001")
        assert [b["id"] for b in result["blocked_by"]] == ["DEMO-002", "DEMO-003"]
