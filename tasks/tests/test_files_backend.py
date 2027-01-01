"""Tests for the FilesBackend — all operations + every refusal path."""

from __future__ import annotations

import dataclasses
import fcntl
import json
import re
import subprocess
import textwrap
import threading
import time
from pathlib import Path

import pytest

from sessionbay_tasks.errors import (
    CommitError,
    DirtyTreeError,
    IndexMissingError,
    InvalidTransitionError,
    MergeInProgressError,
    TicketNotFound,
    WrongBranchError,
)
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.labels import EnforcementMode
from sessionbay_tasks.model import Classification, Effort, Priority, Ticket, TicketStatus, TicketType
from sessionbay_tasks.ticket_file import REQUIRED_ROWS
from tests.support import (
    CONTRACT,
    assert_golden_ticket_format,
    build_row,
    file_name,
    files_backend,
    insert_index_row,
    make_index,
    make_ticket,
    parse_ticket_file,
    render_index,
    render_ticket,
    write_ticket_file,
)


def _backend(tasks_dir: Path, trunk: Path, today: str = "2026-06-27") -> FilesBackend:
    return files_backend(tasks_dir, checkout=trunk, today=today)


def _add_ticket(backend: FilesBackend, tasks_dir: Path, number: int = 1, **kw) -> Ticket:
    """Write a ticket file directly (bypassing write-lock) and return a parsed Ticket."""
    t = make_ticket(number=number, **kw)
    write_ticket_file(tasks_dir, t)
    return t


class TestParsing:
    def test_parse_todo_ticket(self, tasks_dir: Path):
        t = make_ticket(number=5, status=TicketStatus.TODO)
        path = write_ticket_file(tasks_dir, t)
        parsed = parse_ticket_file(path, "todo")
        assert parsed is not None
        assert parsed.id == "DEMO-005"
        assert parsed.status == TicketStatus.TODO
        assert parsed.priority == Priority.P2

    def test_parse_in_progress_ticket(self, tasks_dir: Path):
        t = make_ticket(number=10, status=TicketStatus.IN_PROGRESS)
        path = write_ticket_file(tasks_dir, t)
        parsed = parse_ticket_file(path, "in-progress")
        assert parsed is not None
        assert parsed.status == TicketStatus.IN_PROGRESS

    def test_parse_archived_done(self, tasks_dir: Path):
        t = make_ticket(number=3, status=TicketStatus.DONE)
        path = write_ticket_file(tasks_dir, t)
        parsed = parse_ticket_file(path, "archived")
        assert parsed is not None
        assert parsed.status == TicketStatus.DONE

    def test_parse_archived_rejected(self, tasks_dir: Path):
        t = make_ticket(number=4, status=TicketStatus.REJECTED)
        path = write_ticket_file(tasks_dir, t)
        parsed = parse_ticket_file(path, "archived")
        assert parsed is not None
        assert parsed.status == TicketStatus.REJECTED

    def test_non_matching_file_returns_none(self, tasks_dir: Path):
        path = tasks_dir / "todo" / "README.md"
        path.write_text("not a ticket")
        assert parse_ticket_file(path, "todo") is None

    def test_depends_on_parsed(self, tasks_dir: Path):
        t = make_ticket(number=7, depends_on=("DEMO-001", "DEMO-002"))
        path = write_ticket_file(tasks_dir, t)
        parsed = parse_ticket_file(path, "todo")
        assert parsed is not None
        assert "DEMO-001" in parsed.depends_on
        assert "DEMO-002" in parsed.depends_on

    def test_no_depends_on(self, tasks_dir: Path):
        t = make_ticket(number=8)
        path = write_ticket_file(tasks_dir, t)
        parsed = parse_ticket_file(path, "todo")
        assert parsed is not None
        assert parsed.depends_on == ()


class TestRead:
    def test_read_existing(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)
        t = backend.read("DEMO-001")
        assert t.id == "DEMO-001"

    def test_read_by_short_number(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=5)
        t = backend.read("5")
        assert t.id == "DEMO-005"

    def test_read_missing_raises(self, backend: FilesBackend):
        with pytest.raises(TicketNotFound):
            backend.read("DEMO-999")


class TestList:
    def test_list_all_active(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        _add_ticket(backend, tasks_dir, number=2, status=TicketStatus.IN_PROGRESS)
        tickets = backend.list()
        ids = {t.id for t in tickets}
        assert "DEMO-001" in ids
        assert "DEMO-002" in ids

    def test_list_excludes_archived_by_default(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        _add_ticket(backend, tasks_dir, number=2, status=TicketStatus.DONE)
        tickets = backend.list()
        ids = {t.id for t in tickets}
        assert "DEMO-001" in ids
        assert "DEMO-002" not in ids

    def test_list_includes_archived_when_requested(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=2, status=TicketStatus.DONE)
        tickets = backend.list(include_archived=True)
        assert any(t.id == "DEMO-002" for t in tickets)

    def test_filter_by_status(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        _add_ticket(backend, tasks_dir, number=2, status=TicketStatus.IN_PROGRESS)
        tickets = backend.list(status=TicketStatus.TODO)
        assert all(t.status == TicketStatus.TODO for t in tickets)
        assert len(tickets) == 1

    def test_filter_by_priority(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, priority=Priority.P0)
        _add_ticket(backend, tasks_dir, number=2, priority=Priority.P2)
        p0 = backend.list(priority=Priority.P0)
        assert all(t.priority == Priority.P0 for t in p0)

    def test_filter_by_component(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, component="Orders")
        _add_ticket(backend, tasks_dir, number=2, component="Stock")
        nets = backend.list(component="Orders")
        assert all(t.component == "Orders" for t in nets)

    def test_filter_by_type(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)  # Task
        tickets = backend.list(type=TicketType.TASK)
        assert all(t.type == TicketType.TASK for t in tickets)

    def test_filter_by_effort(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, effort=Effort.S)
        _add_ticket(backend, tasks_dir, number=2, effort=Effort.L)
        small = backend.list(effort=Effort.S)
        assert all(t.effort == Effort.S for t in small)

    def test_filter_by_depends_on(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)
        _add_ticket(backend, tasks_dir, number=2, depends_on=("DEMO-001",))
        deps = backend.list(depends_on="DEMO-001")
        assert any(t.id == "DEMO-002" for t in deps)
        assert not any(t.id == "DEMO-001" for t in deps)


class TestSearch:
    def test_search_by_title(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, title="PAINT pool export")
        results = backend.search("paint")
        assert any(t.id == "DEMO-001" for t in results)

    def test_search_by_body_content(self, backend: FilesBackend, tasks_dir: Path):
        from tests.support import render_ticket
        t = make_ticket(number=2, title="orders thing")
        # Write a ticket with special content in the body.
        path = write_ticket_file(tasks_dir, t)
        content = path.read_text() + "\n## Extra\nuniquestringXYZ\n"
        path.write_text(content)
        results = backend.search("uniquestringXYZ")
        assert any(r.id == "DEMO-002" for r in results)

    def test_search_no_match(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, title="plain title")
        results = backend.search("xyzzy_nomatch_9999")
        assert results == []

    def test_search_case_insensitive(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, title="PAINT Pool")
        assert backend.search("paint pool")
        assert backend.search("PAINT POOL")


class TestDeps:
    def test_deps_depends_on(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)
        _add_ticket(backend, tasks_dir, number=2, depends_on=("DEMO-001",))
        result = backend.deps("DEMO-002")
        assert any(t.id == "DEMO-001" for t in result["depends_on"])
        assert result["depended_on_by"] == []

    def test_deps_depended_on_by(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)
        _add_ticket(backend, tasks_dir, number=2, depends_on=("DEMO-001",))
        result = backend.deps("DEMO-001")
        assert result["depends_on"] == []
        assert any(t.id == "DEMO-002" for t in result["depended_on_by"])

    def test_deps_missing_ticket(self, backend: FilesBackend):
        with pytest.raises(TicketNotFound):
            backend.deps("DEMO-999")


class TestNextNumber:
    def test_next_number_empty(self, backend: FilesBackend):
        assert backend.next_number() == 1

    def test_next_number_after_existing(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=3)
        _add_ticket(backend, tasks_dir, number=7)
        assert backend.next_number() == 8

    def test_next_number_includes_archived(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=10, status=TicketStatus.DONE)
        assert backend.next_number() == 11

    def test_next_number_crosses_thousand_boundary(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _add_ticket(backend, tasks_dir, number=999)
        _add_ticket(backend, tasks_dir, number=1000)
        assert backend.next_number() == 1001
        # The 4-digit ticket is fully visible (read + list), not just counted.
        assert backend.read("DEMO-1000").number == 1000
        assert any(t.number == 1000 for t in backend.list(include_archived=True))


class TestFindPathPrefixExactness:

    def test_read_resolves_exact_id_not_longer_prefix(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _add_ticket(backend, tasks_dir, number=100, title="hundred")
        _add_ticket(backend, tasks_dir, number=1000, title="thousand")
        assert backend.read("DEMO-100").number == 100
        assert backend.read("DEMO-100").title == "hundred"
        assert backend.read("DEMO-1000").number == 1000
        assert backend.read("DEMO-1000").title == "thousand"

    def test_update_mutates_exact_id_not_longer_prefix(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _add_ticket(backend, tasks_dir, number=1000, title="thousand")
        with pytest.raises(TicketNotFound):
            backend.update("DEMO-100", body="should not touch DEMO-1000")
        assert "should not touch" not in backend.read("DEMO-1000").body

    def test_archive_targets_exact_id_not_longer_prefix(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        # IN_PROGRESS so DONE is a valid transition for the archive target.
        _add_ticket(
            backend, tasks_dir, number=100, title="hundred",
            status=TicketStatus.IN_PROGRESS,
        )
        _add_ticket(
            backend, tasks_dir, number=1000, title="thousand",
            status=TicketStatus.IN_PROGRESS,
        )
        backend.archive("DEMO-100")
        assert backend.read("DEMO-100").status == TicketStatus.DONE
        assert backend.read("DEMO-1000").status == TicketStatus.IN_PROGRESS

    def test_missing_prefix_id_raises_not_found(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _add_ticket(backend, tasks_dir, number=1000, title="thousand")
        with pytest.raises(TicketNotFound):
            backend.read("DEMO-100")


# A minimal but fully valid release contract (passes validate_release_contract):
# one provider owning one capability, coverage supplying all three role tickets.
_MINIMAL_CONTRACT = {
    "version": 1,
    "providers": ["nova"],
    "areas": ["portal"],
    "capabilities": ["portal.signin"],
    "roles": ["outcome", "enabler", "proof"],
    "provider_capabilities": {"nova": ["portal.signin"]},
    "coverage": [
        {
            "capability": "portal.signin",
            "outcomes": ["DEMO-001"],
            "enablers": ["DEMO-002"],
            "proof": ["DEMO-003"],
        }
    ],
}


def _write_release_contract(trunk: Path, contract: dict = _MINIMAL_CONTRACT) -> Path:
    path = trunk / CONTRACT
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(contract), encoding="utf-8")
    subprocess.run(
        ["git", "-C", str(trunk), "add", "docs/release/contract.json"],
        check=True, capture_output=True,
    )
    subprocess.run(
        ["git", "-C", str(trunk), "commit", "-m", "add release contract"],
        check=True, capture_output=True,
    )
    return path


class TestTaxonomyWriteValidation:
    """The create/update write seam enforces the full taxonomy vocabulary, not
    just the release axis — the same values the migration path validates."""

    @pytest.mark.parametrize(
        "label, expected",
        [
            ("provider:not-a-real-provider", "unsupported provider taxonomy value"),
            ("area:not-an-area", "unsupported area taxonomy value"),
            ("capability:totally-fake", "unsupported capability taxonomy value"),
            ("role:bogus", "unsupported role taxonomy value"),
        ],
    )
    def test_create_rejects_bogus_taxonomy_value(
        self, backend: FilesBackend, checkout: Path, label: str, expected: str
    ):
        _write_release_contract(checkout)
        with pytest.raises(ValueError, match=expected):
            backend.create_next(make_ticket(number=1, labels=("release:v1", label)))

    @pytest.mark.parametrize(
        "label",
        [
            "provider:nova",
            "area:portal",
            "capability:portal.signin",
            "role:outcome",
        ],
    )
    def test_create_accepts_valid_taxonomy_value(
        self, backend: FilesBackend, checkout: Path, label: str
    ):
        _write_release_contract(checkout)
        created = backend.create_next(
            make_ticket(number=1, labels=("release:v1", label))
        )
        assert label in created.labels

    def test_update_rejects_bogus_taxonomy_value(
        self, backend: FilesBackend, checkout: Path
    ):
        _write_release_contract(checkout)
        created = backend.create_next(
            make_ticket(number=1, labels=("release:v1", "provider:nova"))
        )
        with pytest.raises(ValueError, match="unsupported provider taxonomy value"):
            backend.update(created.id, labels=("release:v1", "provider:not-real"))

    def test_release_only_create_succeeds_without_contract(
        self, backend: FilesBackend, checkout: Path
    ):
        # No contract file present: a release-only write (no taxonomy axis) needs
        # no vocabulary and must still succeed — optional axes may be omitted.
        assert not (checkout / CONTRACT).exists()
        created = backend.create_next(make_ticket(number=1, labels=("release:v1",)))
        assert created.labels == ("release:v1",)

    def test_taxonomy_label_without_contract_fails_loud(
        self, backend: FilesBackend, checkout: Path
    ):
        assert not (checkout / CONTRACT).exists()
        with pytest.raises(ValueError, match="cannot read release contract"):
            backend.create_next(
                make_ticket(number=1, labels=("release:v1", "provider:nova"))
            )

    def test_create_canonicalizes_noncanonical_taxonomy_labels(
        self, backend: FilesBackend, checkout: Path
    ):
        _write_release_contract(checkout)
        created = backend.create_next(make_ticket(
            number=1, labels=("release:V1", "capability:PORTAL.SIGNIN", "role:OUTCOME"),
        ))
        assert created.labels == ("release:v1", "capability:portal.signin", "role:outcome")
        # And it is on disk in canonical form (a fresh parse, not the return value).
        reparsed = backend.read("DEMO-001")
        assert reparsed.labels == ("release:v1", "capability:portal.signin", "role:outcome")

    def test_update_canonicalizes_noncanonical_taxonomy_labels(
        self, backend: FilesBackend, checkout: Path
    ):
        # The update write seam canonicalizes a replacement label set the same way.
        _write_release_contract(checkout)
        created = backend.create_next(
            make_ticket(number=1, labels=("release:v1", "provider:nova"))
        )
        updated = backend.update(
            created.id, labels=("release:V1", "capability:PORTAL.SIGNIN", "role:PROOF"),
        )
        assert updated.labels == ("release:v1", "capability:portal.signin", "role:proof")

    def test_noncanonical_create_is_visible_to_release_completeness(
        self, backend: FilesBackend, checkout: Path
    ):
        contract = {
            "version": 1,
            "providers": ["nova"], "areas": ["portal"], "capabilities": ["portal.signin"],
            "roles": ["outcome", "enabler", "proof"],
            "provider_capabilities": {"nova": ["portal.signin"]},
            "coverage": [{
                "capability": "portal.signin",
                "outcomes": ["DEMO-001"], "enablers": ["DEMO-002"], "proof": ["DEMO-003"],
            }],
        }
        contract_path = _write_release_contract(checkout, contract)
        backend.create_next(make_ticket(
            number=1, title="signin outcome", status=TicketStatus.DONE,
            labels=("release:V1", "capability:PORTAL.SIGNIN", "role:OUTCOME")))
        backend.create_next(make_ticket(
            number=2, title="signin enabler", status=TicketStatus.DONE,
            labels=("release:V1", "capability:Portal.Signin", "role:Enabler")))
        proof_ticket = make_ticket(
            number=3, title="signin proof", status=TicketStatus.DONE,
            labels=("release:v1", "capability:portal.signin", "role:proof"))
        proof_ticket = dataclasses.replace(
            proof_ticket,
            body=render_ticket(proof_ticket) + "\n## Release Evidence\n\nSee `README.md`.\n",
        )
        backend.create_next(proof_ticket)

        result = backend.release_completeness(contract_path)

        assert result["ok"] is True, result["errors"]
        coverage = result["coverage"][0]
        assert coverage["complete"] is True
        assert all(anchor["labels_ok"] for anchor in coverage["anchors"])


class TestCreate:
    def test_create_next_rejects_migration_only_release_label(self, backend: FilesBackend):
        with pytest.raises(ValueError, match="release:untriaged is reserved for migration only"):
            backend.create_next(make_ticket(number=1, labels=("release:untriaged",)))

    def test_create_writes_file(self, backend: FilesBackend, tasks_dir: Path):
        t = make_ticket(number=1)
        backend.create(t)
        todo_dir = tasks_dir / "todo"
        files = list(todo_dir.glob("DEMO-001*.md"))
        assert len(files) == 1

    def test_create_adds_to_index(self, backend: FilesBackend, tasks_dir: Path):
        t = make_ticket(number=1)
        backend.create(t)
        index = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-001" in index

    def test_create_returns_ticket_with_body(self, backend: FilesBackend, tasks_dir: Path):
        t = make_ticket(number=1)
        result = backend.create(t)
        assert result.body
        assert "DEMO-001" in result.body

    def test_create_duplicate_raises(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)
        t = make_ticket(number=1)
        with pytest.raises(ValueError, match="already exists"):
            backend.create(t)

    def test_create_future_ticket(self, backend: FilesBackend, tasks_dir: Path):
        t = make_ticket(number=1, status=TicketStatus.FUTURE)
        backend.create(t)
        future_dir = tasks_dir / "future"
        assert len(list(future_dir.glob("DEMO-001*.md"))) == 1

    def test_create_blank_dates_filled_with_today(self, backend: FilesBackend):
        """CLI/MCP pass created/updated="" — the backend stamps them with today."""
        backend.create(make_ticket(number=1, created="", updated=""))
        t = backend.read("DEMO-001")
        assert t.created == "2026-06-27"
        assert t.updated == "2026-06-27"

    def test_create_explicit_dates_preserved(self, backend: FilesBackend):
        backend.create(make_ticket(number=1, created="2025-01-02", updated="2025-03-04"))
        t = backend.read("DEMO-001")
        assert t.created == "2025-01-02"
        assert t.updated == "2025-03-04"

    def test_create_next_blank_dates_filled_with_today(self, backend: FilesBackend):
        created = backend.create_next(make_ticket(number=999, created="", updated=""))
        assert created.created == "2026-06-27"
        assert created.updated == "2026-06-27"
        persisted = backend.read(created.id)
        assert persisted.created == "2026-06-27"
        assert persisted.updated == "2026-06-27"

    def test_create_with_partial_body_table_keeps_structured_fields(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        partial_body = textwrap.dedent("""\
            # DEMO-000: placeholder

            | Field        | Value                          |
            |--------------|--------------------------------|
            | Type         | Task                           |
            | Priority     | P2                             |
            | Status       | Todo                           |

            ## Description

            Seeded from a partial template.
            """)
        t = Ticket(
            id="DEMO-000",
            title="Real Structured Title",
            type=TicketType.TASK,
            priority=Priority.P2,
            status=TicketStatus.TODO,
            component="Testing",
            created="",
            updated="",
            depends_on=(),
            effort=Effort.M,
            related="None",
            body=partial_body,
            classification=Classification.STABILITY,
            labels=("release:v1", "billing", "orders"),
        )
        created = backend.create_next(t)

        reread = backend.read(created.id)
        assert reread.title == "Real Structured Title"  # not the filename slug
        assert reread.labels == ("release:v1", "billing", "orders")
        assert reread.classification == Classification.STABILITY
        assert "Seeded from a partial template." in reread.body


class TestUpdate:
    def test_update_status(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        result = backend.update("DEMO-001", status=TicketStatus.IN_PROGRESS)
        assert result.status == TicketStatus.IN_PROGRESS
        # File should have moved.
        assert not any((tasks_dir / "todo").glob("DEMO-001*.md"))
        assert any((tasks_dir / "in-progress").glob("DEMO-001*.md"))

    def test_update_same_status_stays_in_dir(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        result = backend.update("DEMO-001")
        assert result.status == TicketStatus.TODO
        assert any((tasks_dir / "todo").glob("DEMO-001*.md"))

    def test_metadata_update_preserves_intro_before_existing_ticket_table(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        path = write_ticket_file(tasks_dir, make_ticket(number=1, title="Existing"))
        original = path.read_text(encoding="utf-8")
        with_intro = original.replace(
            "\n\n| Field", "\n\n> Existing status note.\n\n| Field", 1
        )
        path.write_text(with_intro, encoding="utf-8")

        result = backend.update("DEMO-001", priority=Priority.P1)

        assert "> Existing status note." in result.body
        assert result.body.count("| Ticket") == 1
        assert result.body.count("| Status") == 1
        assert "| Priority     | P1" in result.body

    @pytest.mark.parametrize(
        ("operation", "initial_status", "expected_status"),
        (
            ("update", TicketStatus.TODO, TicketStatus.TODO),
            ("archive", TicketStatus.IN_PROGRESS, TicketStatus.DONE),
            ("reject", TicketStatus.TODO, TicketStatus.REJECTED),
        ),
    )
    def test_headerless_canonical_metadata_updates_without_duplication(
        self,
        backend: FilesBackend,
        tasks_dir: Path,
        operation: str,
        initial_status: TicketStatus,
        expected_status: TicketStatus,
    ):
        ticket = make_ticket(
            number=1,
            title="Registry hardening residuals",
            status=initial_status,
        )
        body = textwrap.dedent("""\
            # DEMO-001: Registry hardening residuals

            | Ticket       | DEMO-001                        |
            | Title        | Registry hardening residuals   |
            | Type         | Task                           |
            | Priority     | P2                             |
            | Status       | Todo                           |
            | Component    | Testing                        |
            | Created      | 2026-06-27                     |
            | Updated      | 2026-06-27                     |
            | Depends On   | None                           |
            | Effort       | M                              |
            | Related      | None                           |
            | Classification | other                          |
            | Labels       | release:v1                     |
            | Allowed Models | None                           |

            ## Background

            Preserved DEMO-409-style prose.
        """)
        body = body.replace(
            "| Status       | Todo", f"| Status       | {initial_status.value}"
        )
        path = tasks_dir / initial_status.to_dir() / file_name(ticket)
        path.write_text(body, encoding="utf-8")

        if operation == "update":
            backend.update(ticket.id, priority=Priority.P1)
        elif operation == "archive":
            backend.archive(ticket.id)
        else:
            backend.reject(ticket.id)

        reread = backend.read(ticket.id)
        assert reread.status is expected_status
        assert reread.body.count("| Ticket") == 1
        assert reread.body.count("| Status") == 1
        assert f"| Status       | {expected_status.value}" in reread.body
        assert "Preserved DEMO-409-style prose." in reread.body
        if operation == "update":
            assert reread.priority is Priority.P1
            assert "| Priority     | P1" in reread.body

    def test_update_body(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)
        orig = backend.read("DEMO-001")
        new_body = orig.body + "\n## Extra\nextra content\n"
        result = backend.update("DEMO-001", body=new_body)
        assert "extra content" in result.body

    def test_update_sets_updated_date(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1)
        result = backend.update("DEMO-001")
        assert result.updated == "2026-06-27"

    def test_update_invalid_transition(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.DONE)
        with pytest.raises(InvalidTransitionError):
            backend.update("DEMO-001", status=TicketStatus.TODO)

    def test_update_missing_ticket(self, backend: FilesBackend):
        with pytest.raises(TicketNotFound):
            backend.update("DEMO-999", status=TicketStatus.IN_PROGRESS)

    def test_update_body_and_status_persists_new_body_on_disk(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        orig = backend.read("DEMO-001")
        marker = "UNIQUE_BODY_MARKER_42"
        new_body = orig.body + f"\n## Extra\n{marker}\n"

        result = backend.update(
            "DEMO-001", body=new_body, status=TicketStatus.IN_PROGRESS
        )

        # Returned Ticket reports the new body AND new status.
        assert marker in result.body
        assert result.status == TicketStatus.IN_PROGRESS

        # On-disk truth must match: the moved file carries the new body.
        moved = list((tasks_dir / "in-progress").glob("DEMO-001*.md"))
        assert len(moved) == 1
        disk_text = moved[0].read_text(encoding="utf-8")
        assert marker in disk_text, "new body silently dropped on move"
        # And the status metadata reflects the new status.
        assert "In Progress" in disk_text
        # The old directory no longer holds the file.
        assert not any((tasks_dir / "todo").glob("DEMO-001*.md"))

    def test_update_labels_persist_even_with_custom_body_missing_rows(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _add_ticket(backend, tasks_dir, number=1)
        # A custom body whose metadata table deliberately omits Classification
        # AND Labels (an older-format table the user hand-authored).
        custom_body = textwrap.dedent("""\
            # DEMO-001: Hand authored

            | Field        | Value                          |
            |--------------|--------------------------------|
            | Ticket       | DEMO-001                        |
            | Title        | Hand authored                  |
            | Type         | Task                           |
            | Priority     | P2                             |
            | Status       | Todo                           |
            | Component    | Testing                        |
            | Created      | 2026-06-27                     |
            | Updated      | 2026-06-27                     |
            | Depends On   | None                           |
            | Effort       | M                              |
            | Related      | None                           |

            ## Description

            Body the caller supplied verbatim.
            """)

        result = backend.update(
            "DEMO-001",
            body=custom_body,
            labels=["release:v1", "billing", "orders"],
            classification=Classification.STABILITY,
        )

        # The returned Ticket carries the structured fields …
        assert result.labels == ("release:v1", "billing", "orders")
        assert result.classification == Classification.STABILITY

        # … and they actually landed on disk (re-read from the file, not memory).
        reread = backend.read("DEMO-001")
        assert reread.labels == ("release:v1", "billing", "orders")
        assert reread.classification == Classification.STABILITY
        # The caller's body content is still preserved.
        assert "Body the caller supplied verbatim." in reread.body
        disk_text = list((tasks_dir / "todo").glob("DEMO-001*.md"))[0].read_text()
        assert "| Labels" in disk_text and "billing, orders" in disk_text
        assert "| Classification" in disk_text and "stability" in disk_text


class TestArchive:
    def test_archive_moves_to_archived(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.IN_PROGRESS)
        result = backend.archive("DEMO-001")
        assert result.status == TicketStatus.DONE
        assert any((tasks_dir / "archived").glob("DEMO-001*.md"))
        assert not any((tasks_dir / "in-progress").glob("DEMO-001*.md"))

    def test_archive_moves_the_index_row_out_of_the_active_area(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        t = make_ticket(number=1, status=TicketStatus.IN_PROGRESS)
        write_ticket_file(tasks_dir, t)
        # Add to index manually.
        index_path = tasks_dir / "INDEX.md"
        index_text = index_path.read_text()
        row = f"| [DEMO-001](in-progress/DEMO-001-P2-test-ticket.md) | Task | P2 | Testing | Test ticket | M | None |"
        index_path.write_text(index_text + "\n" + row + "\n")

        backend.archive("DEMO-001")
        updated_index = index_path.read_text()
        # The active row is gone — but the ticket is not dropped from the INDEX:
        # it now sits in the archived table, exactly where a full `taskctl
        # migrate` would render it.
        assert "DEMO-001" not in _ids_in(
            _table_for_section(updated_index, "## In Progress")
        )
        assert "DEMO-001" not in _ids_in(
            _table_for_section(updated_index, "## Future (Parked)")
        )
        assert "DEMO-001" in _ids_in(
            _table_for_section(updated_index, "## Recently Archived")
        )
        assert updated_index.count("[DEMO-001]") == 1

    def test_archive_from_todo(self, backend: FilesBackend, tasks_dir: Path):
        # todo → Done is not a valid transition.
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        with pytest.raises(InvalidTransitionError):
            backend.archive("DEMO-001")

    def test_archive_missing(self, backend: FilesBackend):
        with pytest.raises(TicketNotFound):
            backend.archive("DEMO-999")


class TestReopen:
    def test_reopen_moves_done_ticket_and_index_to_in_progress(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        ticket = make_ticket(number=1, status=TicketStatus.DONE)
        write_ticket_file(tasks_dir, ticket)
        index_path = tasks_dir / "INDEX.md"
        index_path.write_text(
            index_path.read_text()
            + "\n| [DEMO-001](archived/DEMO-001-P2-test-ticket.md) | Task | P2 | Testing | Test ticket | M | None |\n"
        )

        result = backend.reopen("DEMO-001", commit=False)

        assert result.status == TicketStatus.IN_PROGRESS
        assert any((tasks_dir / "in-progress").glob("DEMO-001*.md"))
        assert not any((tasks_dir / "archived").glob("DEMO-001*.md"))
        updated_index = index_path.read_text()
        assert "DEMO-001" in _ids_in(_table_for_section(updated_index, "## In Progress"))
        assert "DEMO-001" not in _ids_in(
            _table_for_section(updated_index, "## Recently Archived")
        )
        assert updated_index.count("[DEMO-001]") == 1

    @pytest.mark.parametrize(
        "status", [TicketStatus.TODO, TicketStatus.IN_PROGRESS, TicketStatus.REJECTED]
    )
    def test_reopen_rejects_every_non_done_source(
        self, backend: FilesBackend, tasks_dir: Path, status: TicketStatus
    ):
        _add_ticket(backend, tasks_dir, number=1, status=status)
        with pytest.raises(InvalidTransitionError):
            backend.reopen("DEMO-001", commit=False)

    def test_reopen_missing(self, backend: FilesBackend):
        with pytest.raises(TicketNotFound):
            backend.reopen("DEMO-999", commit=False)

    def test_reopen_rolls_back_ticket_and_index_when_atomic_plan_fails(
        self, backend: FilesBackend, tasks_dir: Path, monkeypatch
    ):
        ticket = make_ticket(number=1, status=TicketStatus.DONE)
        archived_path = write_ticket_file(tasks_dir, ticket)
        index_path = tasks_dir / "INDEX.md"
        index_path.write_text(
            index_path.read_text()
            + "\n| [DEMO-001](archived/DEMO-001-P2-test-ticket.md) | Task | P2 | Testing | Test ticket | M | None |\n"
        )
        before_ticket = archived_path.read_bytes()
        before_index = index_path.read_bytes()
        import sessionbay_tasks.files_backend as files_backend_module

        real_replace = files_backend_module.os.replace
        calls = 0

        def fail_second_replace(source, destination):
            nonlocal calls
            calls += 1
            if calls == 2:
                raise OSError("injected second replace failure")
            return real_replace(source, destination)

        monkeypatch.setattr(files_backend_module.os, "replace", fail_second_replace)

        with pytest.raises(OSError, match="injected second replace failure"):
            backend.reopen("DEMO-001", commit=False)

        assert archived_path.read_bytes() == before_ticket
        assert index_path.read_bytes() == before_index
        assert not any((tasks_dir / "in-progress").glob("DEMO-001*.md"))


class TestReject:
    def test_reject_in_progress(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.IN_PROGRESS)
        result = backend.reject("DEMO-001")
        assert result.status == TicketStatus.REJECTED
        assert any((tasks_dir / "archived").glob("DEMO-001*.md"))

    def test_reject_todo(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.TODO)
        result = backend.reject("DEMO-001")
        assert result.status == TicketStatus.REJECTED

    def test_reject_done_raises(self, backend: FilesBackend, tasks_dir: Path):
        _add_ticket(backend, tasks_dir, number=1, status=TicketStatus.DONE)
        with pytest.raises(InvalidTransitionError):
            backend.reject("DEMO-001")


def _nested_backend(checkout: Path) -> FilesBackend:
    nested = checkout / "docs" / "tasks"
    for sub in ("todo", "in-progress", "future", "archived"):
        (nested / sub).mkdir(parents=True, exist_ok=True)
    make_index(nested)
    subprocess.run(["git", "-C", str(checkout), "add", "-A"],
                   check=True, capture_output=True)
    subprocess.run(["git", "-C", str(checkout), "commit", "-m", "scaffold"],
                   check=True, capture_output=True)
    return files_backend(nested, checkout=checkout, today="2026-06-27")


def _tree_clean(trunk: Path) -> bool:
    out = subprocess.run(
        ["git", "-C", str(trunk), "status", "--porcelain"],
        capture_output=True, text=True, check=True,
    )
    return out.stdout.strip() == ""


def _last_commit_subject(trunk: Path) -> str:
    return subprocess.run(
        ["git", "-C", str(trunk), "log", "-1", "--pretty=%s"],
        capture_output=True, text=True, check=True,
    ).stdout.strip()


class TestAutoCommit:
    def test_create_auto_commits_by_default(self, checkout: Path):
        b = _nested_backend(checkout)
        b.create_next(make_ticket(number=1, title="Auto committed"))
        assert _tree_clean(checkout), "create left the tree dirty"
        assert _last_commit_subject(checkout) == (
            "docs(tasks): create DEMO-001 Auto committed"
        )

    def test_update_auto_commits_by_default(self, checkout: Path):
        b = _nested_backend(checkout)
        created = b.create_next(make_ticket(number=1, title="A"))
        b.update(created.id, status=TicketStatus.IN_PROGRESS)
        assert _tree_clean(checkout)
        assert _last_commit_subject(checkout) == "docs(tasks): update DEMO-001 A"

    def test_reject_auto_commits_by_default(self, checkout: Path):
        b = _nested_backend(checkout)
        created = b.create_next(make_ticket(number=1, title="Nope"))
        b.reject(created.id)
        assert _tree_clean(checkout)
        assert _last_commit_subject(checkout) == "docs(tasks): reject DEMO-001 Nope"

    def test_commit_false_leaves_tree_dirty(self, checkout: Path):
        b = _nested_backend(checkout)
        b.create_next(make_ticket(number=1, title="Uncommitted"), commit=False)
        assert not _tree_clean(checkout), (
            "commit=False must NOT commit — tree should be dirty"
        )
        # The baseline scaffold commit is still HEAD (nothing new committed).
        assert _last_commit_subject(checkout) == "scaffold"

    def test_sibling_layout_commit_is_noop(self, backend: FilesBackend, checkout: Path):
        backend.create_next(make_ticket(number=1, title="sibling"))
        assert _tree_clean(checkout)

    def test_actual_commit_path_rejects_staged_ticket_without_canonical_h1(
        self, checkout: Path, monkeypatch: pytest.MonkeyPatch
    ):
        b = _nested_backend(checkout)
        hook_dir = checkout / ".git" / "refusing-hooks"
        hook_dir.mkdir()
        hook = hook_dir / "pre-commit"
        hook.write_text("#!/bin/sh\necho 'missing the canonical H1 heading' >&2\nexit 1\n")
        hook.chmod(0o755)
        subprocess.run(
            [
                "git", "-C", str(checkout), "config",
                "core.hooksPath", str(hook_dir),
            ],
            check=True,
            capture_output=True,
        )
        malformed = (
            checkout
            / "docs"
            / "tasks"
            / "todo"
            / "DEMO-001-P2-missing-canonical-h1.md"
        )
        malformed.write_text("## Description\n\nMissing canonical heading.\n", encoding="utf-8")

        with pytest.raises(CommitError, match="missing the canonical H1 heading"):
            b._git_commit("docs(tasks): reject malformed ticket", {malformed})

        assert _last_commit_subject(checkout) == "scaffold"
        relative = malformed.relative_to(checkout)
        staged = subprocess.run(
            ["git", "-C", str(checkout), "show", f":{relative}"],
            check=True,
            capture_output=True,
            text=True,
        ).stdout
        assert staged == "## Description\n\nMissing canonical heading.\n"


class TestBranchAssertion:
    def test_raises_on_non_branch(self, tasks_dir: Path, tmp_path: Path):
        repo = tmp_path / "feature"
        repo.mkdir()
        subprocess.run(["git", "init", "-b", "feature/foo", str(repo)], check=True, capture_output=True)
        subprocess.run(["git", "-C", str(repo), "config", "user.email", "t@t.com"], check=True, capture_output=True)
        subprocess.run(["git", "-C", str(repo), "config", "user.name", "T"], check=True, capture_output=True)
        (repo / "f").write_text("x")
        subprocess.run(["git", "-C", str(repo), "add", "f"], check=True, capture_output=True)
        subprocess.run(["git", "-C", str(repo), "commit", "-m", "x"], check=True, capture_output=True)

        b = files_backend(tasks_dir, checkout=repo, today="2026-06-27")
        t = make_ticket(number=1)
        with pytest.raises(WrongBranchError):
            b.create(t)

    def test_allows_trunk(self, backend: FilesBackend, tasks_dir: Path):
        t = make_ticket(number=1)
        result = backend.create(t)
        assert result.id == "DEMO-001"


class TestDirtyTreeAssertion:
    def test_raises_when_dirty(self, tasks_dir: Path, checkout: Path):
        # Create an uncommitted file.
        (checkout / "dirty.txt").write_text("untracked")
        b = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
        t = make_ticket(number=1)
        with pytest.raises(DirtyTreeError):
            b.create(t)

    def test_allows_clean_tree(self, backend: FilesBackend, tasks_dir: Path):
        t = make_ticket(number=1)
        result = backend.create(t)
        assert result.id == "DEMO-001"


class TestMergeInProgressAssertion:
    def test_raises_on_merge_head(self, tasks_dir: Path, checkout: Path):
        # Simulate a merge in progress by writing MERGE_HEAD.
        git_dir_result = subprocess.run(
            ["git", "-C", str(checkout), "rev-parse", "--git-dir"],
            capture_output=True, text=True,
        )
        git_dir = Path(git_dir_result.stdout.strip())
        if not git_dir.is_absolute():
            git_dir = checkout / git_dir
        (git_dir / "MERGE_HEAD").write_text("deadbeef")
        b = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
        t = make_ticket(number=1)
        with pytest.raises(MergeInProgressError):
            b.create(t)


class TestFlockContention:
    def test_two_writers_serialize(self, tasks_dir: Path, checkout: Path):
        """Two concurrent create() calls should serialise and both succeed."""
        b1 = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
        b2 = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")

        results: list[str] = []
        errors: list[Exception] = []

        def writer1():
            try:
                r = b1.create(make_ticket(number=1, title="writer1"))
                results.append(r.id)
            except Exception as exc:
                errors.append(exc)

        def writer2():
            try:
                r = b2.create(make_ticket(number=2, title="writer2"))
                results.append(r.id)
            except Exception as exc:
                errors.append(exc)

        t1 = threading.Thread(target=writer1)
        t2 = threading.Thread(target=writer2)
        t1.start()
        t2.start()
        t1.join(timeout=10)
        t2.join(timeout=10)

        assert errors == [], f"Unexpected errors: {errors}"
        assert set(results) == {"DEMO-001", "DEMO-002"}

    def test_second_writer_blocked_while_first_holds_lock(
        self, tasks_dir: Path, checkout: Path
    ):
        """A second writer waiting on flock must NOT race to next_number."""
        b1 = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
        b2 = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")

        # Manually hold the lock from outside for a short time, then release.
        # Use the same lock path the backend computes (inside .git/).
        lock_path = b1._lock_path
        lock_path.parent.mkdir(parents=True, exist_ok=True)

        holder_fd = open(lock_path, "w")
        fcntl.flock(holder_fd, fcntl.LOCK_EX)

        results: list[int] = []

        def try_next_number_under_flock():
            # This should block until holder_fd releases.
            inner_fd = open(lock_path, "w")
            try:
                fcntl.flock(inner_fd, fcntl.LOCK_EX)
                # Add a file so next_number sees it.
                write_ticket_file(tasks_dir, make_ticket(number=5))
                n = b1.next_number()
                results.append(n)
            finally:
                fcntl.flock(inner_fd, fcntl.LOCK_UN)
                inner_fd.close()

        t = threading.Thread(target=try_next_number_under_flock)
        t.start()
        time.sleep(0.05)  # ensure thread is blocked on flock
        # Release the outer lock.
        fcntl.flock(holder_fd, fcntl.LOCK_UN)
        holder_fd.close()
        t.join(timeout=5)

        assert results == [6], f"Expected [6], got {results}"


class TestNextNumberRace:
    def test_create_next_assigns_and_persists_number(
        self, tasks_dir: Path, checkout: Path
    ):
        """create_next() mints the id from next_number() and persists the ticket,
        ignoring the placeholder id on the template."""
        b = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
        template = make_ticket(number=999, title="placeholder-ignored")  # id ignored
        created = b.create_next(template)
        assert created.id == "DEMO-001"  # first ticket → number 1, not the template's 999
        assert b.read("DEMO-001").title == "placeholder-ignored"
        # A second create_next mints the next sequential number.
        second = b.create_next(make_ticket(number=1, title="second"))
        assert second.id == "DEMO-002"

    def test_concurrent_create_next_get_unique_numbers(
        self, tasks_dir: Path, checkout: Path
    ):
        backends = [
            files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
            for _ in range(5)
        ]
        created_ids: list[str] = []
        errors: list[Exception] = []
        lock = threading.Lock()

        def create_ticket(b: FilesBackend, seq: int) -> None:
            try:
                # Drive the production path: id minted + written under ONE lock.
                created = b.create_next(make_ticket(number=1, title=f"concurrent-{seq}"))
                with lock:
                    created_ids.append(created.id)
            except Exception as exc:
                with lock:
                    errors.append(exc)

        threads = [
            threading.Thread(target=create_ticket, args=(b, i))
            for i, b in enumerate(backends)
        ]
        for th in threads:
            th.start()
        for th in threads:
            th.join(timeout=15)

        assert errors == [], f"Errors: {errors}"
        assert len(created_ids) == 5
        assert len(set(created_ids)) == 5, f"Duplicate IDs: {created_ids}"

    def test_concurrent_nested_create_next_commits_before_releasing_write_lock(
        self, checkout: Path
    ):
        nested = checkout / "docs" / "tasks"
        for subdir in ("todo", "in-progress", "future", "archived"):
            (nested / subdir).mkdir(parents=True, exist_ok=True)
        make_index(nested)
        subprocess.run(
            ["git", "-C", str(checkout), "add", "-A"],
            check=True,
            capture_output=True,
        )
        subprocess.run(
            ["git", "-C", str(checkout), "commit", "-m", "scaffold"],
            check=True,
            capture_output=True,
        )

        backends = [
            files_backend(nested, checkout=checkout, today="2026-06-27")
            for _ in range(5)
        ]
        created_ids: list[str] = []
        errors: list[Exception] = []
        result_lock = threading.Lock()

        def create_ticket(backend: FilesBackend, seq: int) -> None:
            try:
                created = backend.create_next(
                    make_ticket(number=999, title=f"nested-concurrent-{seq}")
                )
                with result_lock:
                    created_ids.append(created.id)
            except Exception as exc:
                with result_lock:
                    errors.append(exc)

        threads = [
            threading.Thread(target=create_ticket, args=(backend, seq))
            for seq, backend in enumerate(backends)
        ]
        for thread in threads:
            thread.start()
        for thread in threads:
            thread.join(timeout=15)

        status = subprocess.run(
            ["git", "-C", str(checkout), "status", "--porcelain"],
            check=True,
            capture_output=True,
            text=True,
        ).stdout
        assert errors == [], f"Unexpected create failures: {errors}"
        assert sorted(created_ids) == [f"DEMO-{number:03d}" for number in range(1, 6)]
        assert status == ""


class TestOffDevelopRefusal:
    def test_all_mutations_refused_off_trunk(
        self, tasks_dir: Path, tmp_path: Path
    ):
        repo = tmp_path / "featrepo"
        repo.mkdir()
        subprocess.run(["git", "init", "-b", "feat/foo", str(repo)], check=True, capture_output=True)
        subprocess.run(["git", "-C", str(repo), "config", "user.email", "t@t.com"], check=True, capture_output=True)
        subprocess.run(["git", "-C", str(repo), "config", "user.name", "T"], check=True, capture_output=True)
        (repo / "x").write_text("x")
        subprocess.run(["git", "-C", str(repo), "add", "x"], check=True, capture_output=True)
        subprocess.run(["git", "-C", str(repo), "commit", "-m", "x"], check=True, capture_output=True)

        # Write a ticket file directly so update/archive/reject have something to find.
        write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.IN_PROGRESS))

        b = files_backend(tasks_dir, checkout=repo, today="2026-06-27")

        with pytest.raises(WrongBranchError):
            b.create(make_ticket(number=2))
        with pytest.raises(WrongBranchError):
            b.update("DEMO-001", status=TicketStatus.TODO)
        with pytest.raises(WrongBranchError):
            b.archive("DEMO-001")
        with pytest.raises(WrongBranchError):
            b.reject("DEMO-001")


def _index_sections(index_text: str) -> dict[str, list[str]]:
    """Split INDEX text into {section_heading: [rows under it]}.

    A ## heading opens a new section; ### sub-tables stay under their parent ##.
    """
    sections: dict[str, list[str]] = {}
    current = "(preamble)"
    sections[current] = []
    for line in index_text.splitlines():
        if line.startswith("## "):
            current = line.strip()
            sections.setdefault(current, [])
        sections.setdefault(current, []).append(line)
    return sections


def _archived_row_ids(index_text: str) -> list[str]:
    """Ticket ids under ``## Recently Archived``, in file order."""
    out: list[str] = []
    for line in _table_for_section(index_text, "## Recently Archived"):
        m = re.match(r"^\|\s*\[(DEMO-\d{3,})\]", line)
        if m:
            out.append(m.group(1))
    return out


def _ids_in(lines: list[str]) -> set[str]:
    out: set[str] = set()
    for line in lines:
        m = re.match(r"^\|\s*\[(DEMO-\d{3,})\]", line)
        if m:
            out.add(m.group(1))
    return out


class TestIndexActiveRowPlacement:

    def test_create_row_lands_in_active_table_not_preamble(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(number=10, title="brand new ticket"))
        index_text = (tasks_dir / "INDEX.md").read_text()
        sections = _index_sections(index_text)

        # The new row is under "## In Progress" (the preferred active table).
        assert "DEMO-010" in _ids_in(sections["## In Progress"])
        # NOT in the preamble.
        assert "DEMO-010" not in _ids_in(sections["(preamble)"])
        # NOT in the archived section.
        assert "DEMO-010" not in _ids_in(sections["## Recently Archived"])

    def test_create_does_not_disturb_archived_rows(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        before = (tasks_dir / "INDEX.md").read_text()
        archived_before = _ids_in(_index_sections(before)["## Recently Archived"])

        backend.create(make_ticket(number=11, title="another new ticket"))
        after = (tasks_dir / "INDEX.md").read_text()
        archived_after = _ids_in(_index_sections(after)["## Recently Archived"])

        assert archived_before == archived_after == {"DEMO-900", "DEMO-901"}

    def test_new_row_is_inside_the_table_not_dangling(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(number=12, title="inline ticket"))
        index_text = (tasks_dir / "INDEX.md").read_text()
        lines = index_text.splitlines()

        # The new row line must be immediately preceded (somewhere above, with
        # no intervening ## heading) by a table separator — i.e. it joins a
        # table rather than dangling under a bare heading.
        row_idx = next(i for i, l in enumerate(lines) if "[DEMO-012]" in l)
        saw_separator = False
        for j in range(row_idx - 1, -1, -1):
            if lines[j].startswith("## "):
                break
            if re.match(r"^\s*\|\s*:?-{2,}.*\|\s*$", lines[j]):
                saw_separator = True
                break
        assert saw_separator, "new row is not inside a markdown table"

    def test_generated_row_column_count_matches_in_progress_header(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(
            make_ticket(
                number=13,
                title="column count ticket",
                depends_on=("DEMO-001",),
                effort=Effort.L,
            )
        )
        index_text = (tasks_dir / "INDEX.md").read_text()
        lines = index_text.splitlines()

        # Locate the ## In Progress header row (the line directly above its
        # table separator under the heading).
        in_progress_idx = next(
            i for i, l in enumerate(lines) if l.strip() == "## In Progress"
        )
        header_row = next(
            l
            for l in lines[in_progress_idx:]
            if l.strip().startswith("|") and "Ticket" in l
        )
        generated_row = next(l for l in lines if "[DEMO-013]" in l)

        def _pipe_count(row: str) -> int:
            return row.count("|")

        assert _pipe_count(generated_row) == _pipe_count(header_row), (
            "generated active row column count does not match the "
            f"## In Progress header:\n header:    {header_row}\n generated: {generated_row}"
        )

        # Concretely: the Effort and Depends On values land in their own cells
        # (not crushed into Title / shifted / dropped).
        cells = [c.strip() for c in generated_row.strip().strip("|").split("|")]
        # | Ticket | Type | Pri | Component | Title | Effort | Depends On |
        assert cells[1] == "Task"          # Type
        assert cells[2] == "P2"            # Pri
        assert cells[4] == "column count ticket"  # Title
        assert cells[5] == "L"             # Effort
        assert cells[6] == "DEMO-001"       # Depends On (not dropped)


def _table_for_section(index_text: str, heading: str) -> list[str]:
    """Return the table rows directly under a top-level ``## <heading>`` section,
    stopping at the next ``## `` heading (excludes ### sub-tables only insofar as
    they appear after the section's own table)."""
    rows: list[str] = []
    in_section = False
    for line in index_text.splitlines():
        if line.startswith("## "):
            in_section = line.strip() == heading
            continue
        if in_section and line.strip().startswith("|"):
            rows.append(line)
    return rows


def _markdown_cells(row: str) -> list[str]:
    # Split on a pipe NOT preceded by a backslash.
    parts = re.split(r"(?<!\\)\|", row)
    # Drop the empty first/last fragments produced by the border pipes.
    if parts and parts[0].strip() == "":
        parts = parts[1:]
    if parts and parts[-1].strip() == "":
        parts = parts[:-1]
    return [p.strip() for p in parts]


def _section_column_count(index_text: str, heading: str) -> int:
    """Number of columns (cells) in the header row of the table under
    ``## <heading>``."""
    for line in _table_for_section(index_text, heading):
        if "Ticket" in line:
            return len(_markdown_cells(line))
    raise AssertionError(f"no header row found under {heading}")


class TestFutureSectionTargeting:

    def test_future_row_lands_in_future_section(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(number=50, status=TicketStatus.FUTURE,
                                    title="parked thing"))
        index_text = (tasks_dir / "INDEX.md").read_text()

        future_ids = _ids_in(_table_for_section(index_text, "## Future (Parked)"))
        in_progress_ids = _ids_in(_table_for_section(index_text, "## In Progress"))

        assert "DEMO-050" in future_ids, "FUTURE row not in ## Future (Parked)"
        assert "DEMO-050" not in in_progress_ids, (
            "FUTURE row wrongly landed under ## In Progress"
        )

    def test_future_row_uses_future_six_column_shape(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(number=51, status=TicketStatus.FUTURE,
                                    title="parked shape", depends_on=("DEMO-001",)))
        index_text = (tasks_dir / "INDEX.md").read_text()

        future_cols = _section_column_count(index_text, "## Future (Parked)")
        row = next(
            l for l in _table_for_section(index_text, "## Future (Parked)")
            if "[DEMO-051]" in l
        )
        # The FUTURE row's column count must equal the Future header's (6 cols),
        # NOT the In-Progress header's (7 cols).
        assert len(_markdown_cells(row)) == future_cols, (
            f"FUTURE row column count != Future header:\n {row}"
        )
        in_progress_cols = _section_column_count(index_text, "## In Progress")
        assert future_cols != in_progress_cols, (
            "fixture Future/In-Progress tables must have DIFFERENT shapes"
        )
        assert len(_markdown_cells(row)) != in_progress_cols

    def test_active_row_still_lands_in_in_progress(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """Guard the inverse: a TODO ticket must still land in ## In Progress,
        not in Future."""
        backend.create(make_ticket(number=52, status=TicketStatus.TODO,
                                    title="active again"))
        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-052" in _ids_in(_table_for_section(index_text, "## In Progress"))
        assert "DEMO-052" not in _ids_in(
            _table_for_section(index_text, "## Future (Parked)")
        )

    def test_update_to_future_moves_row_to_future_section(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """A TODO→FUTURE update must relocate the INDEX row to the Future table
        with the Future shape (not leave a stale In-Progress-shaped row)."""
        backend.create(make_ticket(number=53, status=TicketStatus.TODO,
                                   title="will be parked"))
        backend.update("DEMO-053", status=TicketStatus.FUTURE)
        index_text = (tasks_dir / "INDEX.md").read_text()

        assert "DEMO-053" in _ids_in(_table_for_section(index_text, "## Future (Parked)"))
        assert "DEMO-053" not in _ids_in(_table_for_section(index_text, "## In Progress"))
        # Exactly one row for the ticket (the old one was removed, not duplicated).
        assert index_text.count("[DEMO-053]") == 1
        # And it carries the Future 6-column shape.
        future_cols = _section_column_count(index_text, "## Future (Parked)")
        row = next(l for l in index_text.splitlines() if "[DEMO-053]" in l)
        assert len(_markdown_cells(row)) == future_cols


def _seed_archived_row(index_path: Path, row: str) -> None:
    """Insert *row* directly under the ``## Recently Archived`` table header.

    Deliberately independent of the production insert helper: these tests must
    fail on a broken writer, not on a broken fixture.
    """
    lines = (index_path.read_text(encoding="utf-8")).splitlines(keepends=True)
    in_archived = False
    for i, line in enumerate(lines):
        if line.startswith("## "):
            in_archived = line.strip() == "## Recently Archived"
            continue
        if in_archived and re.match(r"^\s*\|\s*:?-{2,}.*\|\s*$", line):
            lines.insert(i + 1, row + "\n")
            index_path.write_text("".join(lines), encoding="utf-8")
            return
    raise AssertionError("fixture INDEX has no ## Recently Archived table")


class TestArchivedSectionTargeting:

    def test_update_on_an_archived_ticket_keeps_its_archived_row(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        ticket = make_ticket(
            number=910, status=TicketStatus.DONE, title="already shipped thing"
        )
        write_ticket_file(tasks_dir, ticket)
        index_path = tasks_dir / "INDEX.md"
        _seed_archived_row(
            index_path,
            f"| [DEMO-910](archived/{file_name(ticket)}) "
            "| Task | P2 | Testing | already shipped thing | M | None |",
        )
        assert "DEMO-910" in _ids_in(
            _table_for_section(index_path.read_text(), "## Recently Archived")
        )

        existing = backend.read("DEMO-910").body
        backend.update(
            "DEMO-910",
            body=existing + "\n## Release Evidence\n\n`docs/tasks/README.md`\n",
            commit=False,
        )

        index_text = index_path.read_text()
        assert "DEMO-910" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert index_text.count("[DEMO-910]") == 1

    def test_archive_moves_the_row_into_recently_archived(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(
            make_ticket(number=911, status=TicketStatus.IN_PROGRESS,
                        title="about to be done"),
            commit=False,
        )
        backend.archive("DEMO-911", commit=False)

        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-911" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert "DEMO-911" not in _ids_in(_table_for_section(index_text, "## In Progress"))
        assert index_text.count("[DEMO-911]") == 1

    def test_reject_moves_the_row_into_recently_archived(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(
            make_ticket(number=912, status=TicketStatus.TODO, title="about to be cut"),
            commit=False,
        )
        backend.reject("DEMO-912", commit=False)

        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-912" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert "DEMO-912" not in _ids_in(_table_for_section(index_text, "## In Progress"))
        assert index_text.count("[DEMO-912]") == 1

    def test_archived_row_carries_the_archived_table_column_shape(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(
            make_ticket(number=913, status=TicketStatus.IN_PROGRESS,
                        title="shape check"),
            commit=False,
        )
        backend.archive("DEMO-913", commit=False)

        index_text = (tasks_dir / "INDEX.md").read_text()
        archived_cols = _section_column_count(index_text, "## Recently Archived")
        row = next(l for l in index_text.splitlines() if "[DEMO-913]" in l)
        assert len(_markdown_cells(row)) == archived_cols
        # The link points at the file's real (archived) home.
        assert "(archived/DEMO-913-" in row

    def test_archiving_leaves_validate_clean_for_that_ticket(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """A row placed in the archived table satisfies the INDEX consistency
        check — it is neither a stale active row nor a dangling reference."""
        backend.create(
            make_ticket(number=914, status=TicketStatus.IN_PROGRESS,
                        title="validate me"),
            commit=False,
        )
        backend.archive("DEMO-914", commit=False)

        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-914" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        report = backend.validate()
        assert not [w for w in report["warnings"] if "DEMO-914" in w]
        assert not [e for e in report["errors"] if "DEMO-914" in e]

    def test_creating_an_already_terminal_ticket_lands_in_recently_archived(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """Placement is decided by status, not by which writer ran — so a ticket
        created already-Done lands in the archived table, not the active one."""
        backend.create(
            make_ticket(number=915, status=TicketStatus.DONE, title="born done"),
            commit=False,
        )
        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-915" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert "DEMO-915" not in _ids_in(_table_for_section(index_text, "## In Progress"))

    def test_index_without_an_archived_section_keeps_the_row_rather_than_dropping_it(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """Deliberate fallback (same one the active path uses): with no archived
        table to land in, the row is appended rather than silently dropped, and
        ``validate`` then reports the index as needing a rebuild."""
        index_path = tasks_dir / "INDEX.md"
        backend.create(
            make_ticket(number=916, status=TicketStatus.IN_PROGRESS,
                        title="no archive table"),
            commit=False,
        )
        stripped = "\n".join(
            line
            for line in index_path.read_text().splitlines()
            if "Recently Archived" not in line and "DEMO-900" not in line
            and "DEMO-901" not in line
        )
        index_path.write_text(stripped + "\n", encoding="utf-8")

        backend.archive("DEMO-916", commit=False)

        index_text = index_path.read_text()
        assert index_text.count("[DEMO-916]") == 1
        assert [e for e in backend.validate()["errors"] if "DEMO-916" in e] == [
            "INDEX.md lists archived ticket DEMO-916"
        ]

    def test_archiving_keeps_the_archived_table_in_canonical_order(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """The archived table is a historical projection, so an incremental write
        must place a terminal row canonically — head insertion there would have
        every archive invert the order ``migrate`` renders."""
        index_path = tasks_dir / "INDEX.md"
        seeded = [
            make_ticket(number=n, status=TicketStatus.DONE, title=f"done {n}")
            for n in (10, 30)
        ]
        for ticket in seeded:
            write_ticket_file(tasks_dir, ticket)
        index_path.write_text(render_index(seeded), encoding="utf-8")

        backend.create(
            make_ticket(number=20, status=TicketStatus.IN_PROGRESS,
                        title="lands between"),
            commit=False,
        )
        backend.archive("DEMO-020", commit=False)

        assert _archived_row_ids(index_path.read_text()) == [
            "DEMO-010", "DEMO-020", "DEMO-030",
        ]

    def test_updating_an_archived_ticket_does_not_reorder_the_table(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """Nothing about a terminal ticket becomes newer when its body is edited."""
        index_path = tasks_dir / "INDEX.md"
        seeded = [
            make_ticket(number=n, status=TicketStatus.DONE, title=f"done {n}")
            for n in (10, 20, 30)
        ]
        for ticket in seeded:
            write_ticket_file(tasks_dir, ticket)
        index_path.write_text(render_index(seeded), encoding="utf-8")

        body = backend.read("DEMO-010").body
        backend.update("DEMO-010", body=body + "\nedited\n", commit=False)

        assert _archived_row_ids(index_path.read_text()) == [
            "DEMO-010", "DEMO-020", "DEMO-030",
        ]

    def test_terminal_row_placement_on_the_canonical_archived_last_layout(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        index_path = tasks_dir / "INDEX.md"
        seed = make_ticket(number=917, status=TicketStatus.IN_PROGRESS,
                           title="canonical layout")
        write_ticket_file(tasks_dir, seed)
        index_path.write_text(
            render_index([seed]), encoding="utf-8"
        )
        assert "DEMO-917" in _ids_in(
            _table_for_section(index_path.read_text(), "## Active")
        )

        backend.archive("DEMO-917", commit=False)

        index_text = index_path.read_text()
        assert "DEMO-917" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert "DEMO-917" not in _ids_in(_table_for_section(index_text, "## Active"))
        assert index_text.count("[DEMO-917]") == 1
        assert len(_markdown_cells(
            next(l for l in index_text.splitlines() if "[DEMO-917]" in l)
        )) == _section_column_count(index_text, "## Recently Archived")


class TestArchivedRowAbsenceIsValidated:

    def _archive_then_strip_the_row(
        self, backend: FilesBackend, tasks_dir: Path, number: int
    ) -> str:
        ticket_id = f"DEMO-{number:03d}"
        backend.create(
            make_ticket(number=number, status=TicketStatus.IN_PROGRESS,
                        title="row goes missing"),
            commit=False,
        )
        backend.archive(ticket_id, commit=False)
        index_path = tasks_dir / "INDEX.md"
        index_path.write_text(
            "\n".join(
                line
                for line in index_path.read_text().splitlines()
                if f"[{ticket_id}]" not in line
            )
            + "\n",
            encoding="utf-8",
        )
        return ticket_id

    def test_validate_reports_an_archived_ticket_with_no_row(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        ticket_id = self._archive_then_strip_the_row(backend, tasks_dir, 920)

        assert [e for e in backend.validate()["errors"] if ticket_id in e] == [
            f"{ticket_id}: archived ticket not listed in INDEX.md; "
            "run taskctl reconcile-index"
        ]

    def test_a_misplaced_row_is_reported_once_not_twice(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(
            make_ticket(number=921, status=TicketStatus.IN_PROGRESS,
                        title="misplaced row"),
            commit=False,
        )
        index_path = tasks_dir / "INDEX.md"
        before = index_path.read_text()
        backend.archive("DEMO-921", commit=False)
        # Put the row back where an unfixed writer would have left it: the
        # active table, while the file lives in archived/.
        index_path.write_text(
            insert_index_row(
                "\n".join(
                    l for l in index_path.read_text().splitlines()
                    if "[DEMO-921]" not in l
                ) + "\n",
                next(l for l in before.splitlines() if "[DEMO-921]" in l),
                TicketStatus.IN_PROGRESS,
            ),
            encoding="utf-8",
        )

        assert [e for e in backend.validate()["errors"] if "DEMO-921" in e] == [
            "INDEX.md lists archived ticket DEMO-921"
        ]

    def test_reconcile_index_restores_only_the_missing_rows(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        ticket_id = self._archive_then_strip_the_row(backend, tasks_dir, 922)
        index_path = tasks_dir / "INDEX.md"
        # An unrelated active ticket whose row is intact must not be disturbed.
        backend.create(
            make_ticket(number=923, status=TicketStatus.TODO, title="untouched"),
            commit=False,
        )
        before = index_path.read_text()

        preview = backend.reconcile_index()
        assert preview == {"apply": False, "rows_added": [ticket_id]}
        assert index_path.read_text() == before, "dry-run must not write"

        applied = backend.reconcile_index(dry_run=False, commit=False)
        assert applied == {"apply": True, "rows_added": [ticket_id]}

        index_text = index_path.read_text()
        assert ticket_id in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert index_text.count(f"[{ticket_id}]") == 1
        assert not [e for e in backend.validate()["errors"] if ticket_id in e]
        # Every pre-existing row survived byte-identically.
        assert all(line in index_text.splitlines() for line in before.splitlines())

    def test_reconcile_index_restores_a_future_row_with_the_future_shape(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """The repair covers every status dir, and the Future table's 6-column
        ``Notes`` shape is NOT the active shape — restoring the wrong one would
        corrupt the table."""
        write_ticket_file(
            tasks_dir,
            make_ticket(number=925, status=TicketStatus.FUTURE, title="parked"),
        )

        assert backend.reconcile_index(dry_run=False, commit=False) == {
            "apply": True,
            "rows_added": ["DEMO-925"],
        }

        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-925" in _ids_in(
            _table_for_section(index_text, "## Future (Parked)")
        )
        row = next(l for l in index_text.splitlines() if "[DEMO-925]" in l)
        assert len(_markdown_cells(row)) == _section_column_count(
            index_text, "## Future (Parked)"
        )

    def test_reconcile_index_restores_an_active_row(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        write_ticket_file(
            tasks_dir,
            make_ticket(number=926, status=TicketStatus.TODO, title="never indexed"),
        )

        assert backend.reconcile_index(dry_run=False, commit=False) == {
            "apply": True,
            "rows_added": ["DEMO-926"],
        }

        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-926" in _ids_in(_table_for_section(index_text, "## In Progress"))
        assert not [e for e in backend.validate()["errors"] if "DEMO-926" in e]

    def test_a_ticket_named_only_in_another_rows_cell_is_not_counted_as_listed(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """`validate` and the repair must answer "does it have a row" the same
        way: a bare id inside another row's Depends On cell is not a row."""
        write_ticket_file(
            tasks_dir, make_ticket(number=927, status=TicketStatus.TODO,
                                   title="unlisted dependency")
        )
        backend.create(
            make_ticket(number=928, status=TicketStatus.TODO, title="depends on it",
                        depends_on=("DEMO-927",)),
            commit=False,
        )
        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-927" in index_text, "the fixture must mention it in a deps cell"

        assert [e for e in backend.validate()["errors"] if "DEMO-927" in e] == [
            "DEMO-927: active ticket not listed in INDEX.md; "
            "run taskctl reconcile-index"
        ]
        assert backend.reconcile_index()["rows_added"] == ["DEMO-927"]

    def test_reconcile_index_fails_typed_when_there_is_no_index(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """An explicit repair cannot no-op like the incremental writers: "restored
        nothing" and "there was nothing to restore" must stay distinguishable."""
        (tasks_dir / "INDEX.md").unlink()

        with pytest.raises(IndexMissingError):
            backend.reconcile_index()

    def test_reconcile_index_restores_rows_in_canonical_order(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """A repair restores the projection; it must not reorder it.  Rows land
        where ``render_index`` would have rendered them, not at the
        table head (which is where an incremental write puts a touched row)."""
        index_path = tasks_dir / "INDEX.md"
        seeded = [
            make_ticket(number=n, status=TicketStatus.DONE, title=f"done {n}")
            for n in (10, 30, 50)
        ]
        for ticket in seeded:
            write_ticket_file(tasks_dir, ticket)
        index_path.write_text(render_index(seeded), encoding="utf-8")
        # Two lost rows, one landing mid-table and one before every existing row.
        for number in (5, 40):
            write_ticket_file(
                tasks_dir,
                make_ticket(number=number, status=TicketStatus.DONE,
                            title=f"done {number}"),
            )

        backend.reconcile_index(dry_run=False, commit=False)

        assert _archived_row_ids(index_path.read_text()) == [
            "DEMO-005", "DEMO-010", "DEMO-030", "DEMO-040", "DEMO-050",
        ]

    def test_reconcile_index_rolls_back_when_the_commit_fails(
        self, checkout: Path, monkeypatch
    ):
        """A repair that reports failure must leave nothing half-applied."""
        backend = _nested_backend(checkout)
        write_ticket_file(backend._tasks_dir, make_ticket(number=929, status=TicketStatus.DONE))
        subprocess.run(["git", "-C", str(checkout), "add", "-A"], check=True, capture_output=True)
        subprocess.run(["git", "-C", str(checkout), "commit", "-m", "no row"], check=True, capture_output=True)
        index_path = backend._tasks_dir / "INDEX.md"
        before = index_path.read_bytes()

        def boom(_message: str, _changed: set) -> None:
            raise CommitError("injected")

        monkeypatch.setattr(backend, "_git_commit", boom)

        with pytest.raises(CommitError):
            backend.reconcile_index(dry_run=False)

        assert index_path.read_bytes() == before

    def test_reconcile_index_is_idempotent(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        self._archive_then_strip_the_row(backend, tasks_dir, 924)
        backend.reconcile_index(dry_run=False, commit=False)
        repaired = (tasks_dir / "INDEX.md").read_text()

        assert backend.reconcile_index(dry_run=False, commit=False) == {
            "apply": True,
            "rows_added": [],
        }
        assert (tasks_dir / "INDEX.md").read_text() == repaired


class TestIndexCellEscaping:

    def test_pipe_in_title_does_not_inflate_columns(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=60,
            title="Refactor A | B | C pipeline",
            status=TicketStatus.TODO,
        ))
        index_text = (tasks_dir / "INDEX.md").read_text()
        header_cols = _section_column_count(index_text, "## In Progress")
        row = next(l for l in index_text.splitlines() if "[DEMO-060]" in l)
        # A renderer splits this row on UNescaped pipes only; the escaped pipes
        # in the title must NOT open new cells.
        assert len(_markdown_cells(row)) == header_cols, (
            "a pipe in the title inflated the row column count:\n"
            f" header cols: {header_cols}\n cells: {_markdown_cells(row)}\n row: {row}"
        )
        # The title text survives intact (not truncated at the first pipe) and
        # the pipes are present as escaped literals inside the one Title cell.
        title_cell = _markdown_cells(row)[4]
        assert title_cell == "Refactor A \\| B \\| C pipeline"

    def test_pipe_in_component_and_deps_does_not_inflate_columns(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=61,
            title="normal title",
            component="Orders | Stock",
            depends_on=("DEMO-001|weird", "DEMO-002"),
            status=TicketStatus.TODO,
        ))
        index_text = (tasks_dir / "INDEX.md").read_text()
        header_cols = _section_column_count(index_text, "## In Progress")
        row = next(l for l in index_text.splitlines() if "[DEMO-061]" in l)
        cells = _markdown_cells(row)
        assert len(cells) == header_cols
        # Still exactly 7 cells (active shape) despite the embedded pipes.
        assert len(cells) == 7
        assert cells[3] == "Orders \\| Stock"      # Component, one cell
        assert cells[6] == "DEMO-001\\|weird, DEMO-002"  # Depends On, one cell

    def test_pipe_in_future_notes_does_not_inflate_columns(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=62,
            title="parked | with pipe",
            status=TicketStatus.FUTURE,
            depends_on=("DEMO-001|x",),
        ))
        index_text = (tasks_dir / "INDEX.md").read_text()
        header_cols = _section_column_count(index_text, "## Future (Parked)")
        row = next(l for l in index_text.splitlines() if "[DEMO-062]" in l)
        cells = _markdown_cells(row)
        assert len(cells) == header_cols
        assert len(cells) == 6  # Future shape

    def test_newline_in_title_collapses_to_single_row(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=63,
            title="line one\nline two\r\nline three",
            status=TicketStatus.TODO,
        ))
        index_text = (tasks_dir / "INDEX.md").read_text()
        header_cols = _section_column_count(index_text, "## In Progress")
        matching = [l for l in index_text.splitlines() if "[DEMO-063]" in l]
        # The multi-line title must NOT split into multiple table rows.
        assert len(matching) == 1, "multi-line title split the row in two"
        assert len(_markdown_cells(matching[0])) == header_cols
        assert "line one" in matching[0] and "line three" in matching[0]


class TestRowBuilderUnit:
    def test_escape_cell_escapes_pipe_and_backslash(self):
        from tests.support import escape_cell
        assert escape_cell("a | b") == "a \\| b"
        # Backslash escaped first, so an existing backslash does not corrupt the
        # pipe escape.
        assert escape_cell("a \\ b") == "a \\\\ b"
        assert escape_cell("a\nb") == "a b"
        assert escape_cell("a\r\nb") == "a b"

    def test_build_index_row_active_is_seven_cell(self):
        from tests.support import build_row
        t = make_ticket(number=70, status=TicketStatus.TODO, effort=Effort.L,
                        depends_on=("DEMO-001",))
        row = build_row(t)
        cells = [c.strip() for c in row.strip().strip("|").split("|")]
        assert len(cells) == 7
        assert cells[5] == "L"
        assert cells[6] == "DEMO-001"

    def test_build_index_row_future_is_six_cell(self):
        from tests.support import build_row
        t = make_ticket(number=71, status=TicketStatus.FUTURE,
                        depends_on=("DEMO-001", "DEMO-002"))
        row = build_row(t)
        cells = [c.strip() for c in row.strip().strip("|").split("|")]
        assert len(cells) == 6
        # Notes cell carries the deps summary.
        assert cells[5] == "DEMO-001, DEMO-002"

    def test_unescape_cell_is_inverse_of_escape_cell(self):
        from tests.support import escape_cell, unescape_cell
        # unescape_cell undoes the pipe/backslash half of escape_cell exactly.
        for logical in (
            "a | b",
            "a \\ b",
            "A | B \\ C",
            "DEMO-001|weird, DEMO-002",
            "Orders | Stock",
            "plain text no specials",
            "trailing pipe |",
            "| leading pipe",
            "\\| escaped-looking literal",
        ):
            assert unescape_cell(escape_cell(logical)) == logical, logical

    def test_unescape_cell_collapses_double_backslash_and_escaped_pipe(self):
        from tests.support import unescape_cell
        assert unescape_cell("a \\| b") == "a | b"
        assert unescape_cell("a \\\\ b") == "a \\ b"
        assert unescape_cell("DEMO-001\\|weird, DEMO-002") == "DEMO-001|weird, DEMO-002"


class TestEscapingRoundTripSymmetry:

    def test_read_returns_logical_pipe_bearing_title(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=10, title="Refactor A | B pipeline", status=TicketStatus.TODO,
        ))
        t = backend.read("DEMO-010")
        # The logical title, NOT the escaped on-disk form ("A \| B").
        assert t.title == "Refactor A | B pipeline"
        assert "\\" not in t.title

    def test_read_returns_logical_component_deps_related(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=11,
            title="t",
            component="Orders | Stock",
            depends_on=("DEMO-001|weird", "DEMO-002"),
            related="see | also",
            status=TicketStatus.TODO,
        ))
        t = backend.read("DEMO-011")
        assert t.component == "Orders | Stock"
        assert t.depends_on == ("DEMO-001|weird", "DEMO-002")
        assert t.related == "see | also"
        assert "\\" not in t.component
        assert all("\\" not in d for d in t.depends_on)
        assert "\\" not in t.related

    def _disk_title_cell(self, tasks_dir: Path, dir_name: str, tid: str) -> str:
        path = next((tasks_dir / dir_name).glob(f"{tid}*.md"))
        for line in path.read_text(encoding="utf-8").splitlines():
            if line.strip().startswith("| Title"):
                # | Title | <value> | — split on UNescaped pipes only so an
                # escaped `\|` inside the value is not treated as a boundary.
                return _markdown_cells(line)[1]
        raise AssertionError("no Title cell in body")

    def _index_row(self, tasks_dir: Path, tid: str) -> str:
        for line in (tasks_dir / "INDEX.md").read_text(encoding="utf-8").splitlines():
            if f"[{tid}]" in line:
                return line
        raise AssertionError(f"no INDEX row for {tid}")

    def test_create_update_update_is_byte_stable_on_disk(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=12, title="A | B \\ C", status=TicketStatus.TODO,
        ))

        body_after_create = self._disk_title_cell(tasks_dir, "todo", "DEMO-012")
        index_after_create = self._index_row(tasks_dir, "DEMO-012")

        # Same-status update (rewrites body + INDEX over the parsed value).
        backend.update("DEMO-012")
        body_after_u1 = self._disk_title_cell(tasks_dir, "todo", "DEMO-012")
        index_after_u1 = self._index_row(tasks_dir, "DEMO-012")

        backend.update("DEMO-012")
        body_after_u2 = self._disk_title_cell(tasks_dir, "todo", "DEMO-012")
        index_after_u2 = self._index_row(tasks_dir, "DEMO-012")

        # Byte-stable: no growth of the escape run on either surface.
        assert body_after_create == body_after_u1 == body_after_u2
        assert index_after_create == index_after_u1 == index_after_u2
        # And the read-back logical title is exactly the input after N edits.
        assert backend.read("DEMO-012").title == "A | B \\ C"

    def test_component_deps_related_byte_stable_across_updates(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(make_ticket(
            number=13,
            title="t",
            component="Net | Stor",
            depends_on=("DEMO-001|x", "DEMO-002"),
            related="a | b",
            status=TicketStatus.TODO,
        ))

        def _snapshot() -> tuple[str, str]:
            path = next((tasks_dir / "todo").glob("DEMO-013*.md"))
            body = path.read_text(encoding="utf-8")
            index_row = self._index_row(tasks_dir, "DEMO-013")
            return body, index_row

        body0, index0 = _snapshot()
        backend.update("DEMO-013")
        body1, index1 = _snapshot()
        backend.update("DEMO-013")
        body2, index2 = _snapshot()

        assert body0 == body1 == body2, "per-file body grew an escape run on update"
        assert index0 == index1 == index2, "INDEX row grew an escape run on update"

        # Logical fields are exact after N edits.
        t = backend.read("DEMO-013")
        assert t.component == "Net | Stor"
        assert t.depends_on == ("DEMO-001|x", "DEMO-002")
        assert t.related == "a | b"

    def test_pipe_bearing_title_byte_stable_across_status_move(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """A status-change move (which also re-renders body + INDEX) must keep the
        escape single, not double it on relocation."""
        backend.create(make_ticket(
            number=14, title="X | Y", status=TicketStatus.TODO,
        ))
        index_create = self._index_row(tasks_dir, "DEMO-014")
        backend.update("DEMO-014", status=TicketStatus.IN_PROGRESS)
        body_moved = self._disk_title_cell(tasks_dir, "in-progress", "DEMO-014")
        index_moved = self._index_row(tasks_dir, "DEMO-014")

        # The body Title cell carries exactly one escape level.
        assert body_moved == "X \\| Y"
        # The INDEX Title cell text is unchanged from create (only the link path
        # changed dirs, but the title escaping did not double).
        assert "X \\| Y" in index_moved and "X \\\\\\| Y" not in index_moved
        assert backend.read("DEMO-014").title == "X | Y"


class TestGoldenFormatParity:

    def test_round_trip_validates_clean(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        # Make the archived rows in the INDEX fixture resolve to real files so
        # they're present in the tree (mirrors the real board's shape).
        for num, title in ((900, "already done"), (901, "also done")):
            write_ticket_file(
                tasks_dir,
                make_ticket(number=num, title=title, status=TicketStatus.DONE),
            )
        write_ticket_file(
            tasks_dir, make_ticket(number=902, title="existing active")
        )

        backend.create(make_ticket(number=20, title="round trip ticket"))
        backend.update("DEMO-020", status=TicketStatus.IN_PROGRESS)

        # After create+update (active, in-progress): golden format intact.
        in_progress_path = next((tasks_dir / "in-progress").glob("DEMO-020*.md"))
        assert_golden_ticket_format(in_progress_path, "in-progress")

        # Archive it → row leaves the active area; file moves to archived/.
        backend.archive("DEMO-020")
        archived_path = next((tasks_dir / "archived").glob("DEMO-020*.md"), None)
        assert archived_path is not None
        # The active row is gone; the ticket is listed in the archived table.
        index_text = (tasks_dir / "INDEX.md").read_text()
        assert "DEMO-020" not in _ids_in(_table_for_section(index_text, "## In Progress"))
        assert "DEMO-020" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert index_text.count("[DEMO-020]") == 1

        assert_golden_ticket_format(archived_path, "archived")

    def test_nested_tasks_dir_round_trip_auto_commit_validates_clean(
        self, checkout: Path
    ):
        nested = checkout / "docs" / "tasks"
        for sub in ("todo", "in-progress", "future", "archived"):
            (nested / sub).mkdir(parents=True, exist_ok=True)
        make_index(nested)
        # Seed the archived/active fixture rows as real files, then commit the
        # whole scaffold so the tree starts clean.
        for num, title in ((900, "already done"), (901, "also done")):
            write_ticket_file(
                nested, make_ticket(number=num, title=title, status=TicketStatus.DONE)
            )
        write_ticket_file(nested, make_ticket(number=902, title="existing active"))

        def _commit(msg: str) -> None:
            subprocess.run(
                ["git", "-C", str(checkout), "add", "-A"],
                check=True, capture_output=True,
            )
            subprocess.run(
                ["git", "-C", str(checkout), "commit", "-m", msg],
                check=True, capture_output=True,
            )

        def _is_clean() -> bool:
            out = subprocess.run(
                ["git", "-C", str(checkout), "status", "--porcelain"],
                capture_output=True, text=True, check=True,
            )
            return out.stdout.strip() == ""

        _commit("scaffold docs/tasks")

        backend = files_backend(
            nested, checkout=checkout, today="2026-06-27"
        )

        # Each mutation auto-commits (default commit=True) — no external git, and
        # the tree is clean again afterward so the next mutation's clean-tree
        # pre-check passes.
        backend.create(make_ticket(number=20, title="round trip ticket"))
        assert _is_clean(), "create did not auto-commit — tree left dirty"
        backend.update("DEMO-020", status=TicketStatus.IN_PROGRESS)
        assert _is_clean(), "update did not auto-commit — tree left dirty"
        backend.archive("DEMO-020")
        assert _is_clean(), "archive did not auto-commit — tree left dirty"

        # The auto-commit landed a real commit with the canonical message.
        last_msg = subprocess.run(
            ["git", "-C", str(checkout), "log", "-1", "--pretty=%s"],
            capture_output=True, text=True, check=True,
        ).stdout.strip()
        assert last_msg == "docs(tasks): archive DEMO-020 round trip ticket"

        # Sanity: file moved, row relocated from the active table to the
        # archived one (never dropped).
        archived_path = next((nested / "archived").glob("DEMO-020*.md"), None)
        assert archived_path is not None
        index_text = (nested / "INDEX.md").read_text()
        assert "DEMO-020" not in _ids_in(_table_for_section(index_text, "## In Progress"))
        assert "DEMO-020" in _ids_in(
            _table_for_section(index_text, "## Recently Archived")
        )
        assert index_text.count("[DEMO-020]") == 1

        assert_golden_ticket_format(archived_path, "archived")

    def test_nested_tasks_dir_without_commit_hits_clean_tree_refusal(
        self, checkout: Path
    ):
        nested = checkout / "docs" / "tasks"
        for sub in ("todo", "in-progress", "future", "archived"):
            (nested / sub).mkdir(parents=True, exist_ok=True)
        make_index(nested)
        subprocess.run(
            ["git", "-C", str(checkout), "add", "-A"], check=True, capture_output=True
        )
        subprocess.run(
            ["git", "-C", str(checkout), "commit", "-m", "scaffold"],
            check=True, capture_output=True,
        )

        backend = files_backend(
            nested, checkout=checkout, today="2026-06-27"
        )
        # First create with commit=False dirties the nested tree (uncommitted).
        backend.create(make_ticket(number=21, title="first"), commit=False)
        # Second mutation, no commit in between → clean-tree refusal.
        with pytest.raises(DirtyTreeError):
            backend.create(make_ticket(number=22, title="second"))

    def test_round_trip_with_pipes_and_future_validates_and_keeps_shapes(
        self, checkout: Path
    ):
        nested = checkout / "docs" / "tasks"
        for sub in ("todo", "in-progress", "future", "archived"):
            (nested / sub).mkdir(parents=True, exist_ok=True)
        make_index(nested)
        # Seed the fixture's archived + active rows as real files so validate's
        # "INDEX lists X which doesn't exist" check stays clean.
        for num, title in ((900, "already done"), (901, "also done")):
            write_ticket_file(
                nested, make_ticket(number=num, title=title, status=TicketStatus.DONE)
            )
        write_ticket_file(nested, make_ticket(number=902, title="existing active"))

        def _commit(msg: str) -> None:
            subprocess.run(["git", "-C", str(checkout), "add", "-A"],
                           check=True, capture_output=True)
            subprocess.run(["git", "-C", str(checkout), "commit", "-m", msg],
                           check=True, capture_output=True)

        _commit("scaffold")
        backend = files_backend(nested, checkout=checkout, today="2026-06-27")

        # Each create auto-commits (default commit=True), so the tree stays clean
        # for the next create with no external git in between.
        # Active ticket with pipes in title + component + a pipe-bearing dep.
        backend.create(make_ticket(
            number=80,
            title="Refactor A | B  &  C <html> pipeline",
            component="Orders | Stock",
            depends_on=("DEMO-902",),
            status=TicketStatus.TODO,
        ))
        # Active ticket with a multi-line title.
        backend.create(make_ticket(
            number=81,
            title="multi\nline\ntitle",
            status=TicketStatus.TODO,
        ))
        # FUTURE ticket (different table + different shape).
        backend.create(make_ticket(
            number=82,
            title="parked | thing",
            status=TicketStatus.FUTURE,
            depends_on=("DEMO-902",),
        ))

        index_text = (nested / "INDEX.md").read_text()

        # 1) each new ticket file satisfies the golden format (no corruption from
        #    the pipes / multi-line title / special chars).
        todo_080 = next((nested / "todo").glob("DEMO-080*.md"))
        assert_golden_ticket_format(todo_080, "todo")
        todo_081 = next((nested / "todo").glob("DEMO-081*.md"))
        assert_golden_ticket_format(todo_081, "todo")
        future_082 = next((nested / "future").glob("DEMO-082*.md"))
        assert_golden_ticket_format(future_082, "future")

        # 2) every active row matches the ## In Progress header column count.
        ip_cols = _section_column_count(index_text, "## In Progress")
        for tid in ("DEMO-080", "DEMO-081"):
            row = next(l for l in index_text.splitlines() if f"[{tid}]" in l)
            assert len(_markdown_cells(row)) == ip_cols, (
                f"{tid} active row column count != ## In Progress header:\n {row}"
            )
            # Each active row appears exactly once (no row split by a newline).
            assert index_text.count(f"[{tid}]") == 1

        # 3) FUTURE row under ## Future (Parked) with the Future column count.
        future_rows = _table_for_section(index_text, "## Future (Parked)")
        in_progress_rows = _table_for_section(index_text, "## In Progress")
        assert "DEMO-082" in _ids_in(future_rows)
        assert "DEMO-082" not in _ids_in(in_progress_rows)
        fut_cols = _section_column_count(index_text, "## Future (Parked)")
        fut_row = next(l for l in future_rows if "[DEMO-082]" in l)
        assert len(_markdown_cells(fut_row)) == fut_cols
        assert fut_cols != ip_cols

    def test_created_file_has_all_required_fields_and_priority_matches(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        backend.create(
            make_ticket(number=30, title="field check", priority=Priority.P1)
        )
        created = list((tasks_dir / "todo").glob("DEMO-030*.md"))
        assert len(created) == 1
        text = created[0].read_text()

        # Priority field matches the P-token in the filename.
        assert "P1" in created[0].name
        assert "| Priority" in text and "P1" in text
        # Status field is 'todo' (matches directory).
        assert "todo" in text.lower()
        # All required fields present.
        for field in (
            "Ticket", "Title", "Type", "Priority", "Status", "Component",
            "Created", "Updated", "Depends On", "Effort", "Related",
        ):
            assert f"| {field}" in text, f"missing required field {field}"


class TestBoard:
    def test_board_empty(self, backend: FilesBackend):
        result = backend.board()
        assert result == {
            "total": 0,
            "by_status": {},
            "by_priority": {},
            "by_component": {},
            "by_effort": {},
        }

    def test_board_aggregates_by_directory_and_filename_source(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, priority=Priority.P0, effort=Effort.S))
        write_ticket_file(tasks_dir, make_ticket(number=2, status=TicketStatus.IN_PROGRESS, priority=Priority.P1, effort=Effort.M))
        write_ticket_file(tasks_dir, make_ticket(number=3, status=TicketStatus.DONE, priority=Priority.P2, effort=Effort.L))
        write_ticket_file(tasks_dir, make_ticket(number=4, status=TicketStatus.REJECTED, priority=Priority.P3, effort=Effort.L))

        result = backend.board()
        assert result["total"] == 4
        assert result["by_status"] == {"Todo": 1, "In Progress": 1, "Archived": 2}
        assert result["by_priority"] == {"P0": 1, "P1": 1, "P2": 1, "P3": 1}
        assert result["by_effort"] == {"S": 1, "M": 1, "L": 2}
        assert result["by_component"] == {"Testing": 4}

    def test_board_counts_by_directory_not_drifted_metadata(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row

        # File lives in todo/ but its metadata Status cell says "In Progress".
        write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO))
        path = next((tasks_dir / "todo").glob(("DEMO-" + "001") + "*.md"))
        text = path.read_text(encoding="utf-8")
        text = text.replace(meta_row("Status", "Todo"), meta_row("Status", "In Progress"))
        path.write_text(text, encoding="utf-8")

        result = backend.board()
        # Counted under its DIRECTORY ("Todo"), NOT the drifted metadata.
        assert result["by_status"] == {"Todo": 1}
        assert "In Progress" not in result["by_status"]


def _seed_index_fixture_tickets(tasks_dir: Path) -> None:
    for num, title in ((900, "already done"), (901, "also done")):
        write_ticket_file(
            tasks_dir, make_ticket(number=num, title=title, status=TicketStatus.DONE)
        )
    write_ticket_file(tasks_dir, make_ticket(number=902, title="existing active"))


class TestValidate:
    def test_validate_clean_board(self, backend: FilesBackend, tasks_dir: Path):
        _seed_index_fixture_tickets(tasks_dir)
        # backend.create() (not write_ticket_file) so the new ticket ALSO gets
        # its INDEX.md row — otherwise the INDEX<->files check would flag it.
        backend.create(make_ticket(number=1))
        result = backend.validate()
        assert result["ok"] is True
        assert result["errors"] == []
        assert result["ticket_count"] == 4

    def test_validate_missing_release_label_is_staged_migration_debt(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _seed_index_fixture_tickets(tasks_dir)
        backend.create(make_ticket(number=1))  # labelled; adds its INDEX row
        # Planted directly, then given its archived INDEX row through the writer,
        # so the only issue it carries is the missing release label.
        legacy_ticket = make_ticket(
            number=903, title="legacy no label", status=TicketStatus.DONE, labels=()
        )
        write_ticket_file(tasks_dir, legacy_ticket)
        index = tasks_dir / "INDEX.md"
        index.write_text(insert_index_row(index.read_text(), build_row(legacy_ticket), legacy_ticket.status))

        legacy = backend.validate()  # default LEGACY_READ_NEW_WRITE
        assert legacy["ok"] is True, legacy["errors"]
        assert "DEMO-903: missing release label (migration debt)" in legacy["warnings"]
        assert not any("DEMO-903" in e for e in legacy["errors"])

        transitional = backend.validate(enforcement_mode=EnforcementMode.TRANSITIONAL)
        assert transitional["ok"] is False
        assert "DEMO-903: missing release label (migration debt)" in transitional["errors"]

        strict = backend.validate(enforcement_mode=EnforcementMode.STRICT)
        assert strict["ok"] is False
        assert "DEMO-903: exactly one release label is required; found 0" in strict["errors"]

    def test_validate_duplicate_id_is_an_error(self, backend: FilesBackend, tasks_dir: Path):
        write_ticket_file(tasks_dir, make_ticket(number=1, priority=Priority.P1))
        (tasks_dir / "todo" / "DEMO-001-P2-dup.md").write_text(
            (tasks_dir / "todo" / "DEMO-001-P1-test-ticket.md").read_text(encoding="utf-8"),
            encoding="utf-8",
        )
        result = backend.validate()
        assert result["ok"] is False
        assert any("duplicate ticket id" in e for e in result["errors"])

    def test_validate_dangling_dependency_fails_closed(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _seed_index_fixture_tickets(tasks_dir)
        backend.create(make_ticket(number=1, depends_on=("DEMO-999",)))
        result = backend.validate()
        assert result["ok"] is False
        assert any("DEMO-999" in e for e in result["errors"])

    def test_validate_present_but_blank_required_row_is_flagged_exactly_once(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row

        _seed_index_fixture_tickets(tasks_dir)
        backend.create(make_ticket(number=1))
        path = next((tasks_dir / "todo").glob("DEMO-001*.md"))
        text = path.read_text(encoding="utf-8")
        # Blank the Title VALUE but keep the row present.
        text = text.replace(meta_row("Title", "Test ticket"), meta_row("Title", ""))
        path.write_text(text, encoding="utf-8")

        result = backend.validate()
        assert result["ok"] is False
        # Reported once, under the raw-row spelling only — never also as the
        # generic layer's lowercase 'title'.
        assert [e for e in result["errors"] if "required field" in e] == [
            ("DEMO-" + "001") + ": missing required field 'Title'"
        ], result["errors"]

    @pytest.mark.parametrize("placeholder", ["-", "_", "(platform)"])
    def test_validate_required_row_that_canonicalizes_to_empty_is_flagged_exactly_once(
        self, backend: FilesBackend, tasks_dir: Path, placeholder: str
    ):
        from tests.support import meta_row
        from tests.support import normalize_component

        assert normalize_component(placeholder) == "", "test setup: value must canonicalize away"

        _seed_index_fixture_tickets(tasks_dir)
        backend.create(make_ticket(number=1))
        path = next((tasks_dir / "todo").glob("DEMO-001*.md"))
        text = path.read_text(encoding="utf-8")
        component_row = meta_row("Component", "Testing")
        assert component_row in text, "test setup: Component row not found to replace"
        path.write_text(
            text.replace(component_row, meta_row("Component", placeholder), 1), encoding="utf-8"
        )

        result = backend.validate()
        assert result["ok"] is False
        # Reported once, under the raw-row spelling only — never also as the
        # generic layer's lowercase 'component'.
        assert [e for e in result["errors"] if "required field" in e] == [
            ("DEMO-" + "001") + ": missing required field 'Component'"
        ], result["errors"]

    def test_validate_accepts_a_component_row_that_canonicalizes_to_a_real_family(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row

        _seed_index_fixture_tickets(tasks_dir)
        backend.create(make_ticket(number=1))
        path = next((tasks_dir / "todo").glob("DEMO-001*.md"))
        text = path.read_text(encoding="utf-8")
        path.write_text(
            text.replace(
                meta_row("Component", "Testing"), meta_row("Component", "Auth / SSO"), 1
            ),
            encoding="utf-8",
        )

        result = backend.validate()
        assert [e for e in result["errors"] if "required field" in e] == [], result["errors"]

    # -- files-only checks ---------------------------------------------------

    def test_validate_status_directory_mismatch_is_an_error(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row

        # Write a ticket file into todo/ whose Status field says "In Progress".
        t = make_ticket(number=1, status=TicketStatus.TODO)
        write_ticket_file(tasks_dir, t)
        path = next((tasks_dir / "todo").glob("DEMO-001*.md"))
        text = path.read_text(encoding="utf-8")
        text = text.replace(meta_row("Status", "Todo"), meta_row("Status", "In Progress"))
        path.write_text(text, encoding="utf-8")

        result = backend.validate()
        assert result["ok"] is False
        assert any("doesn't match directory" in e for e in result["errors"])

    def test_validate_malformed_raw_status_flagged_even_when_parsed_status_clean(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row, parse_ticket_file

        # An active ticket whose raw Status cell carries trailing prose.
        t = make_ticket(number=1, status=TicketStatus.TODO, title="drifted status")
        write_ticket_file(tasks_dir, t)
        path = next((tasks_dir / "todo").glob(("DEMO-" + "001") + "*.md"))
        text = path.read_text(encoding="utf-8")
        text = text.replace(meta_row("Status", "Todo"), meta_row("Status", "Todo (started)"))
        path.write_text(text, encoding="utf-8")

        # Sanity: the PARSED status falls back to the directory (the mask a parsed check hits).
        assert parse_ticket_file(path, "todo").status == TicketStatus.TODO

        result = backend.validate()
        assert result["ok"] is False
        assert any(
            "Status field 'Todo (started)'" in w and "doesn't match directory" in w
            for w in result["errors"]
        ), result["errors"]

    def test_validate_priority_filename_mismatch_is_an_error(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row

        t = make_ticket(number=1, priority=Priority.P1)
        write_ticket_file(tasks_dir, t)
        path = next((tasks_dir / "todo").glob(("DEMO-" + "001") + "*.md"))
        text = path.read_text(encoding="utf-8")
        text = text.replace(meta_row("Priority", "P1"), meta_row("Priority", "P2"))
        path.write_text(text, encoding="utf-8")

        result = backend.validate()
        assert result["ok"] is False
        assert any("doesn't match filename" in e for e in result["errors"])

    def test_validate_malformed_raw_priority_flagged(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row

        t = make_ticket(number=1, priority=Priority.P1)
        write_ticket_file(tasks_dir, t)
        path = next((tasks_dir / "todo").glob("DEMO-001*.md"))
        text = path.read_text(encoding="utf-8")
        text = text.replace(meta_row("Priority", "P1"), meta_row("Priority", "P1 (bumped)"))
        path.write_text(text, encoding="utf-8")

        result = backend.validate()
        assert result["ok"] is False
        assert any(
            "Priority field 'P1 (bumped)'" in w and "doesn't match filename" in w
            for w in result["errors"]
        ), result["errors"]

    def test_validate_active_ticket_missing_from_index_is_an_error(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        # Write a ticket file WITHOUT going through create() (so no INDEX row
        # is ever added) to exercise the INDEX<->files consistency check.
        write_ticket_file(tasks_dir, make_ticket(number=50, title="orphan from index"))
        result = backend.validate()
        assert result["ok"] is False
        assert any(
            "not listed in INDEX.md" in w for w in result["errors"]
        )

    def test_validate_index_dangling_reference_is_an_error(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        result = backend.validate()
        assert result["ok"] is False
        fixture_id = "DEMO-" + "900"
        assert any(
            fixture_id in w and "doesn't exist as a file" in w for w in result["errors"]
        )

    def test_validate_index_not_found_is_an_error(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        (tasks_dir / "INDEX.md").unlink()
        result = backend.validate()
        assert result["ok"] is False
        assert "INDEX.md not found" in result["errors"]

    def test_validate_rejects_non_ticket_shaped_files(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        """Validation must expose markdown that read paths cannot represent."""
        _seed_index_fixture_tickets(tasks_dir)
        (tasks_dir / "todo" / "not-a-ticket.md").write_text("garbage", encoding="utf-8")
        result = backend.validate()
        assert result["ticket_count"] == 3
        assert result["ok"] is False
        assert "todo/not-a-ticket.md: noncanonical or unparseable task file" in result["errors"]

    def test_validate_rejects_ticket_shaped_file_outside_status_directory(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _seed_index_fixture_tickets(tasks_dir)
        (tasks_dir / "DEMO-777-loose-ticket.md").write_text(
            "# DEMO-777: Loose ticket\n", encoding="utf-8"
        )

        result = backend.validate()

        assert result["ok"] is False
        assert any(
            error.startswith(
                "DEMO-777-loose-ticket.md: ticket-shaped file outside a status directory "
                "(todo/in-progress/future/archived)"
            )
            for error in result["errors"]
        )

    def test_validate_allows_ticket_shaped_file_in_history_directory(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _seed_index_fixture_tickets(tasks_dir)
        history_dir = tasks_dir / "_history"
        history_dir.mkdir()
        (history_dir / "DEMO-777-snapshot.md").write_text(
            "# DEMO-777: Historical snapshot\n", encoding="utf-8"
        )

        result = backend.validate()

        assert result["ok"] is True, result["errors"]
        assert not any("DEMO-777-snapshot.md" in error for error in result["errors"])

    def test_validate_allows_non_ticket_markdown_outside_status_directory(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        _seed_index_fixture_tickets(tasks_dir)
        (tasks_dir / "INDEX-LIKE.md").write_text("# Task index\n", encoding="utf-8")

        result = backend.validate()

        assert result["ok"] is True, result["errors"]
        assert not any("INDEX-LIKE.md" in error for error in result["errors"])

    def test_validate_rejects_metadata_and_h1_id_mismatches(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        path = write_ticket_file(tasks_dir, make_ticket(number=1))
        text = path.read_text(encoding="utf-8")
        text = text.replace("| Ticket       | DEMO-001", "| Ticket       | DEMO-999", 1)
        text = text.replace("# DEMO-001:", "# DEMO-999:", 1)
        path.write_text(text, encoding="utf-8")

        result = backend.validate()

        assert result["ok"] is False
        assert "DEMO-001: Ticket field 'DEMO-999' doesn't match filename ID" in result["errors"]
        assert "DEMO-001: H1 ID 'DEMO-999' doesn't match filename ID" in result["errors"]

    def test_validate_requires_canonical_h1_syntax(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        path = write_ticket_file(tasks_dir, make_ticket(number=1))
        path.write_text(
            path.read_text(encoding="utf-8").replace("# DEMO-001:", "# DEMO-001 —", 1),
            encoding="utf-8",
        )

        result = backend.validate()

        assert result["ok"] is False
        assert "DEMO-001: H1 must use canonical '# DEMO-NNN: title' syntax" in result["errors"]

    def test_validate_missing_metadata_row_is_flagged_parity_with_demo(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        from tests.support import meta_row

        _seed_index_fixture_tickets(tasks_dir)
        backend.create(make_ticket(number=1))
        path = next((tasks_dir / "todo").glob("DEMO-001*.md"))
        text = path.read_text(encoding="utf-8")
        # Delete the entire `Effort` metadata row from the raw table (a row a
        # parsed Ticket would silently default to `M`).
        effort_row = meta_row("Effort", "M")
        assert effort_row in text, "test setup: Effort row not found to delete"
        text = text.replace(effort_row + "\n", "", 1)
        path.write_text(text, encoding="utf-8")

        result = backend.validate()
        assert result["ok"] is False
        assert any(
            w == ("DEMO-" + "001") + ": missing required field 'Effort'"
            for w in result["errors"]
        ), result["errors"]

    def test_validate_missing_metadata_row_matches_demo_field_list(
        self, backend: FilesBackend, tasks_dir: Path
    ):
        assert REQUIRED_ROWS == (
            "Ticket", "Title", "Type", "Priority", "Status", "Component",
            "Created", "Updated", "Depends On", "Effort", "Related",
        )

    def test_validate_parses_the_tree_only_once(
        self, backend: FilesBackend, tasks_dir: Path, monkeypatch
    ):
        """validate() must scan the store exactly ONCE (single parse pass): the
        generic seam is fed the FilesBackend scan via prescanned, never a second
        list()/scan."""
        _seed_index_fixture_tickets(tasks_dir)
        backend.create(make_ticket(number=1))

        calls = {"scan": 0}
        original = FilesBackend._scan_all_with_meta

        def _counting(self, include_archived=False):
            calls["scan"] += 1
            return original(self, include_archived=include_archived)

        monkeypatch.setattr(FilesBackend, "_scan_all_with_meta", _counting)
        backend.validate()
        assert calls["scan"] == 1, f"validate scanned the tree {calls['scan']} times, expected 1"
