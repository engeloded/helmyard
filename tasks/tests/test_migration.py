"""Corpus migration tests for the files-backed task board."""
from __future__ import annotations

import json
from pathlib import Path

import pytest

from sessionbay_tasks.cli import EXIT_ERROR, EXIT_OK, main
from sessionbay_tasks.labels import EnforcementMode
from sessionbay_tasks.model import TicketStatus
from tests.support import (
    MAX_TICKET_BYTES,
    file_name,
    files_backend,
    first_table,
    git,
    make_index,
    make_ticket,
    render_history_reference,
    render_ticket,
    use_board,
    validate_release_contract,
    vocabulary,
    write_ticket_file,
)


def _run(argv: list[str], capsys) -> tuple[int, dict]:
    code = main(["--json"] + argv)
    return code, json.loads(capsys.readouterr().out)


def _seed_legacy_corpus(tasks_dir: Path) -> None:
    ticket = make_ticket(number=1, status=TicketStatus.TODO, depends_on=("DEMO-999",))
    path = write_ticket_file(tasks_dir, ticket)
    path.write_text(
        path.read_text(encoding="utf-8")
        .replace("| Status       | Todo", "| Status       | Todo (legacy)")
        .replace("| Depends On   | DEMO-999", "| Depends On   | DEMO-999 (retired prerequisite)"),
        encoding="utf-8",
    )
    (tasks_dir / "INDEX.md").write_text(
        "# legacy index\n\n| [DEMO-404](todo/DEMO-404-P1-stale.md) | stale |\n",
        encoding="utf-8",
    )


def _release_mapping(tmp_path: Path, tickets: dict[str, list[str]]) -> Path:
    path = tmp_path / "release-mapping.json"
    path.write_text(json.dumps({"version": 1, "tickets": tickets}), encoding="utf-8")
    return path


def test_release_migration_is_dry_run_atomic_idempotent_and_preserves_topics(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("topic:keep",)))
    write_ticket_file(tasks_dir, make_ticket(number=2, status=TicketStatus.DONE, labels=("topic:history",)))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-16")
    mapping = _release_mapping(tmp_path, {
        "DEMO-001": ["release:v1", "provider:Nova", "area:Portal", "capability:signin", "role:outcome"],
        "DEMO-002": ["release:pre-v1", "role:enabler"],
    })
    board = backend.board_snapshot()
    before = {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}

    preview = backend.migrate_release_labels(mapping, dry_run=True)
    assert preview["apply"] is False
    assert preview["tickets_changed"] == ["DEMO-001", "DEMO-002"]
    assert before == {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}
    assert backend.board_snapshot() == board

    applied = backend.migrate_release_labels(mapping, dry_run=False, commit=False)
    assert applied["apply"] is True
    assert backend.read("DEMO-001").labels == (
        "topic:keep", "release:v1", "provider:nova", "area:portal", "capability:signin", "role:outcome",
    )
    assert backend.read("DEMO-002").labels == ("topic:history", "release:pre-v1", "role:enabler")
    assert not any("release" in error for error in backend.validate(enforcement_mode=EnforcementMode.STRICT)["errors"])
    assert backend.migrate_release_labels(mapping, dry_run=True)["tickets_changed"] == []


def test_release_migration_rejects_invalid_mapping_without_partial_write(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=()))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-16")
    mapping = _release_mapping(tmp_path, {
        "DEMO-001": ["release:v1"],
        "DEMO-999": ["release:v1"],
    })
    board = backend.board_snapshot()
    before = {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}

    with pytest.raises(ValueError, match="unknown ticket DEMO-999"):
        backend.migrate_release_labels(mapping, dry_run=False, commit=False)
    assert before == {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}
    assert backend.board_snapshot() == board


def test_release_migration_marks_unmapped_legacy_records_untriaged(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=()))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-16")
    mapping = _release_mapping(tmp_path, {})

    backend.migrate_release_labels(mapping, dry_run=False, commit=False)
    assert backend.read("DEMO-001").labels == ("release:untriaged",)
    assert not any("release" in error for error in backend.validate(enforcement_mode=EnforcementMode.TRANSITIONAL)["errors"])
    assert backend.validate(enforcement_mode=EnforcementMode.STRICT)["ok"] is False


@pytest.mark.parametrize(
    ("labels", "error"),
    [
        (("release:v1", "release:v2"), "exactly one release label is required; found 2"),
        (("release:unknown",), "unsupported release label 'release:unknown'"),
    ],
)
def test_release_migration_validates_omitted_existing_release_labels(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, labels: tuple[str, ...], error: str
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=labels))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-16")
    mapping = _release_mapping(tmp_path, {})

    with pytest.raises(ValueError, match=error):
        backend.migrate_release_labels(mapping, dry_run=False, commit=False)
    assert backend.read("DEMO-001").labels == labels


def test_release_migration_preserves_omitted_untriaged_label(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    labels = ("topic:keep", "release:untriaged")
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=labels))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-16")

    result = backend.migrate_release_labels(_release_mapping(tmp_path, {}), dry_run=False, commit=False)

    assert result["tickets_changed"] == []
    assert backend.read("DEMO-001").labels == labels


def test_release_contract_requires_outcome_enabler_and_proof_links():
    contract = {
        "version": 1,
        "providers": ["nova"], "areas": ["portal"], "capabilities": ["signin"],
        "roles": ["outcome", "enabler", "proof"],
        "provider_capabilities": {"nova": ["signin"]},
        "coverage": [{"capability": "signin", "outcomes": ["DEMO-001"], "enablers": ["DEMO-002"], "proof": ["DEMO-003"]}],
    }
    taxonomy = vocabulary(contract)
    assert validate_release_contract(contract, taxonomy=taxonomy) == []
    contract["coverage"][0]["proof"] = []
    assert validate_release_contract(contract, taxonomy=taxonomy) == [
        "coverage for capability 'signin' requires at least one proof ticket"
    ]


def test_cli_release_migration_and_completeness_report(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=()))
    mapping = _release_mapping(tmp_path, {"DEMO-001": ["release:v1", "capability:signin", "role:outcome"]})
    contract = tmp_path / "contract.json"
    contract.write_text(json.dumps({
        "version": 1, "providers": ["nova"], "areas": [], "capabilities": ["signin"],
        "provider_capabilities": {"nova": ["signin"]},
        "roles": ["outcome", "enabler", "proof"],
        "coverage": [{"capability": "signin", "outcomes": ["DEMO-001"], "enablers": ["DEMO-002"], "proof": ["DEMO-003"]}],
    }), encoding="utf-8")

    code, preview = _run(["release-migrate", "--mapping", str(mapping), "--contract", str(contract)], capsys)
    assert code == EXIT_OK
    assert preview["data"]["apply"] is False
    code, applied = _run(["release-migrate", "--apply", "--no-commit", "--mapping", str(mapping), "--contract", str(contract)], capsys)
    assert code == EXIT_OK
    assert applied["data"]["tickets_changed"] == ["DEMO-001"]
    code, report = _run(["release-completeness", "--contract", str(contract)], capsys)
    assert code == EXIT_ERROR
    assert report["data"]["coverage"] == [{
        "capability": "signin",
        "metadata_complete": False,
        "implementation_complete": False,
        "proof_complete": False,
        "complete": False,
        "missing": [
            "outcomes:DEMO-001:not-done",
            "enablers:DEMO-002:missing-ticket",
            "proof:DEMO-003:missing-ticket",
        ],
        "anchors": [
            {
                "role": "outcome", "ticket_id": "DEMO-001", "title": "Test ticket",
                "labels_ok": True, "status": "Todo", "status_verified": True,
                "terminal_ok": False,
            },
            {
                "role": "enabler", "ticket_id": "DEMO-002", "title": None,
                "labels_ok": False, "status": None, "status_verified": False,
                "terminal_ok": False,
            },
            {
                "role": "proof", "ticket_id": "DEMO-003", "title": None,
                "labels_ok": False, "status": None, "status_verified": False,
                "terminal_ok": False, "evidence_ok": False,
            },
        ],
    }]


def test_migrate_dry_run_is_deterministic_and_does_not_write(
    tasks_dir: Path, checkout: Path
):
    _seed_legacy_corpus(tasks_dir)
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")
    before = {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}

    first = backend.migrate_corpus(dry_run=True)
    second = backend.migrate_corpus(dry_run=True)

    assert first == second
    assert first["apply"] is False
    assert first["tickets_changed"] == ["DEMO-001"]
    assert first["dropped_dependencies"] == {
        "DEMO-001": ["DEMO-999 (retired prerequisite)"]
    }
    assert before == {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}


def test_migrate_apply_canonicalizes_files_index_and_validation(
    tasks_dir: Path, checkout: Path
):
    _seed_legacy_corpus(tasks_dir)
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.migrate_corpus(dry_run=False, commit=False)

    assert result["apply"] is True
    assert result["tickets_changed"] == ["DEMO-001"]
    assert backend.validate() == {
        "errors": [], "warnings": [], "ticket_count": 1, "ok": True,
    }
    migrated = backend.read("DEMO-001")
    assert migrated.depends_on == ()
    assert "DEMO-999 (retired prerequisite)" in migrated.related
    assert "## Active" in (tasks_dir / "INDEX.md").read_text(encoding="utf-8")


def test_targeted_migrate_dry_run_reports_only_selected_ticket_without_writing(
    tasks_dir: Path, checkout: Path
):
    first = write_ticket_file(tasks_dir, make_ticket(number=1))
    second = write_ticket_file(tasks_dir, make_ticket(number=2))
    first.write_text(
        first.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )
    second.write_text(
        second.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )
    before = {path: path.read_bytes() for path in tasks_dir.rglob("*") if path.is_file()}
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.migrate_corpus(ticket_ids=("DEMO-001",), dry_run=True)

    assert result["apply"] is False
    assert result["tickets_changed"] == ["DEMO-001"]
    assert result["selected_ticket_ids"] == ["DEMO-001"]
    assert before == {
        path: path.read_bytes() for path in tasks_dir.rglob("*") if path.is_file()
    }


def test_targeted_migrate_noop_preserves_index_order(
    tasks_dir: Path, checkout: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")
    index_before = (tasks_dir / "INDEX.md").read_bytes()

    result = backend.migrate_corpus(ticket_ids=("DEMO-002",), dry_run=True)

    assert result["tickets_changed"] == []
    assert result["index_changed"] is False
    assert (tasks_dir / "INDEX.md").read_bytes() == index_before


def test_targeted_migrate_changed_ticket_preserves_canonical_index_order(
    tasks_dir: Path, checkout: Path
):
    first = write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    write_ticket_file(tasks_dir, make_ticket(number=3))
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")
    backend.migrate_corpus(dry_run=False, commit=False)
    first.write_text(
        first.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )

    result = backend.migrate_corpus(
        ticket_ids=("DEMO-001",), dry_run=False, commit=False
    )
    index_after = (tasks_dir / "INDEX.md").read_text()

    assert result["tickets_changed"] == ["DEMO-001"]
    assert index_after.index("DEMO-001") < index_after.index("DEMO-002")
    assert index_after.index("DEMO-002") < index_after.index("DEMO-003")
    assert backend.migrate_corpus(dry_run=True)["index_changed"] is False


def test_targeted_migrate_apply_preserves_unselected_ticket_bytes(
    tasks_dir: Path, checkout: Path
):
    first = write_ticket_file(tasks_dir, make_ticket(number=1))
    second = write_ticket_file(tasks_dir, make_ticket(number=2))
    first.write_text(
        first.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )
    second.write_text(
        second.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )
    second_before = second.read_bytes()
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.migrate_corpus(
        ticket_ids=("DEMO-001",), dry_run=False, commit=False
    )

    assert result["apply"] is True
    assert backend.read("DEMO-001").status == TicketStatus.TODO
    assert second.read_bytes() == second_before
    assert "Todo (legacy)" in second.read_text()


def test_targeted_migrate_uses_targeted_commit_message(
    checkout: Path, monkeypatch
):
    tasks_dir = checkout / "docs" / "tasks"
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    path.write_text(
        path.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )
    make_index(tasks_dir)
    git(checkout, "add", "-A")
    git(checkout, "commit", "-m", "board")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")
    messages: list[str] = []
    monkeypatch.setattr(backend, "_git_commit", lambda message, _changed: messages.append(message))

    backend.migrate_corpus(
        ticket_ids=("DEMO-001",), dry_run=False, commit=True
    )

    assert messages == ["docs(tasks): migrate selected tickets"]


def test_targeted_migrate_rejects_unknown_ticket_without_mutation(
    tasks_dir: Path, checkout: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    before = {path: path.read_bytes() for path in tasks_dir.rglob("*") if path.is_file()}
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    with pytest.raises(ValueError, match="unknown ticket DEMO-999"):
        backend.migrate_corpus(ticket_ids=("DEMO-999",), dry_run=False, commit=False)

    assert before == {
        path: path.read_bytes() for path in tasks_dir.rglob("*") if path.is_file()
    }


def test_cli_targeted_migrate_requires_existing_index(
    tasks_dir: Path, checkout: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1))
    (tasks_dir / "INDEX.md").unlink()

    code, payload = _run(["migrate", "--ticket", "1"], capsys)

    assert code == EXIT_ERROR
    assert payload["ok"] is False
    assert "selective migrate requires an existing index" in payload["error"]
    assert "run a full migrate first" in payload["error"]


def test_cli_targeted_migrate_apply(
    tasks_dir: Path, checkout: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    first = write_ticket_file(tasks_dir, make_ticket(number=1))
    second = write_ticket_file(tasks_dir, make_ticket(number=2))
    first.write_text(
        first.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )
    second.write_text(
        second.read_text().replace("| Status       | Todo", "| Status       | Todo (legacy)")
    )
    second_before = second.read_bytes()

    code, result = _run(
        ["migrate", "--ticket", "1", "--apply", "--no-commit"], capsys
    )

    assert code == EXIT_OK
    assert result["data"]["selected_ticket_ids"] == ["DEMO-001"]
    assert second.read_bytes() == second_before


def test_targeted_migrate_removes_duplicate_canonical_head_metadata_table(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    original = path.read_text(encoding="utf-8")
    lines = original.splitlines()
    table_start = next(i for i, line in enumerate(lines) if line.startswith("| Field"))
    table_end = table_start
    while table_end < len(lines) and lines[table_end].startswith("|"):
        table_end += 1
    table = "\n".join(lines[table_start:table_end])
    duplicated = (
        "\n".join(lines[:table_end])
        + "\n\n"
        + table
        + "\n"
        + "\n".join(lines[table_end:])
    )
    path.write_text(duplicated, encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    preview = backend.migrate_corpus(ticket_ids=("DEMO-001",), dry_run=True)
    assert preview["tickets_changed"] == ["DEMO-001"]
    assert path.read_text(encoding="utf-8") == duplicated

    backend.migrate_corpus(ticket_ids=("DEMO-001",), dry_run=False, commit=False)

    migrated_path = next((tasks_dir / "todo").glob("DEMO-001-*.md"))
    migrated = migrated_path.read_text(encoding="utf-8")
    assert migrated.count("| Field        | Value") == 1
    assert migrated.count("| Ticket       | DEMO-001") == 1


def test_targeted_migrate_preserves_divergent_adjacent_metadata_table(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    original = path.read_text(encoding="utf-8")
    table = first_table(original)
    divergent = table.replace("| Related      | None", "| Related      | DEMO-434")
    path.write_text(original.replace(table, table + "\n\n" + divergent, 1), encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(ticket_ids=("DEMO-001",), dry_run=False, commit=False)

    migrated = path.read_text(encoding="utf-8")
    assert "| Related      | DEMO-434" in migrated
    assert migrated.count("| Ticket       | DEMO-001") == 2


def test_targeted_migrate_never_removes_metadata_after_authored_head_table(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    original = path.read_text(encoding="utf-8")
    authored = "| Risk | Mitigation |\n|---|---|\n| outage | retry |"
    path.write_text(
        original.replace("\n\n| Field", f"\n\n{authored}\n\n| Field", 1),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(ticket_ids=("DEMO-001",), dry_run=False, commit=False)

    migrated_path = next((tasks_dir / "todo").glob("DEMO-001-*.md"))
    migrated = migrated_path.read_text(encoding="utf-8")
    assert authored in migrated
    assert "| Created      | 2026-06-27" in migrated
    assert "| Component    | Testing" in migrated
    assert "| Labels       | release:v1" in migrated
    assert migrated.count("| Ticket       | DEMO-001") == 1
    parsed = backend.read("DEMO-001")
    assert parsed.title == "Test ticket"
    assert parsed.component == "Testing"
    assert parsed.created == "2026-06-27"
    assert parsed.labels == ("release:v1",)


def test_targeted_migrate_preserves_authored_body_table(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    original = path.read_text(encoding="utf-8")
    authored_table = (
        "| Field        | Value"
        + original.split("| Field        | Value", maxsplit=1)[1].split(
            "\n\n## Description", maxsplit=1
        )[0]
    )
    path.write_text(
        original.replace(
            "## Description\n\n_(fill in)_",
            f"## Description\n\nAuthored analysis.\n\n{authored_table}",
        ),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(ticket_ids=("DEMO-001",), dry_run=False, commit=False)

    assert authored_table in path.read_text(encoding="utf-8")


def test_targeted_migrate_deduplicates_metadata_while_renumbering_duplicate_id(
    tasks_dir: Path, checkout: Path
):
    keeper_path = write_ticket_file(
        tasks_dir,
        make_ticket(number=1, status=TicketStatus.DONE, title="history"),
    )
    keeper_path.write_text(
        keeper_path.read_text().replace(
            "| Status       | Done", "| Status       | Done (legacy)"
        ),
        encoding="utf-8",
    )
    active_path = write_ticket_file(
        tasks_dir,
        make_ticket(number=1, status=TicketStatus.TODO, title="replacement"),
    )
    original = active_path.read_text(encoding="utf-8")
    lines = original.splitlines()
    table_start = next(i for i, line in enumerate(lines) if line.startswith("| Field"))
    table_end = table_start
    while table_end < len(lines) and lines[table_end].startswith("|"):
        table_end += 1
    table = "\n".join(lines[table_start:table_end])
    active_path.write_text(
        "\n".join(lines[:table_end])
        + "\n\n"
        + table
        + "\n"
        + "\n".join(lines[table_end:]),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.migrate_corpus(
        ticket_ids=("DEMO-001",), dry_run=False, commit=False
    )

    assert result["renumbered_tickets"] == {
        "todo/DEMO-001-P2-replacement.md": "DEMO-002"
    }
    renumbered = backend.read("DEMO-002").body
    assert renumbered.count("| Field        | Value") == 1
    assert renumbered.count("| Ticket       | DEMO-002") == 1
    index = (tasks_dir / "INDEX.md").read_text(encoding="utf-8")
    assert index.count("[DEMO-001]") == 1
    assert index.count("[DEMO-002]") == 1
    validation = backend.validate()
    assert not any("DEMO-001:" in error for error in validation["errors"])
    assert not any("DEMO-002:" in error for error in validation["errors"])
    assert "| Ticket       | DEMO-001" not in renumbered
    index = (tasks_dir / "INDEX.md").read_text(encoding="utf-8")
    assert "todo/DEMO-001-P2-replacement.md" not in index
    assert "todo/DEMO-002-P2-replacement.md" in index
    validation = backend.validate()
    assert not any("DEMO-001" in error or "DEMO-002" in error for error in validation["errors"])


def test_migrate_renumbers_active_duplicate_ids_after_archived_history(
    tasks_dir: Path, checkout: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.DONE, title="history"))
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, title="replacement"))
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.migrate_corpus(dry_run=False, commit=False)

    assert result["renumbered_tickets"] == {"todo/DEMO-001-P2-replacement.md": "DEMO-002"}
    assert backend.validate()["ok"] is True
    assert backend.read("DEMO-001").title == "history"
    assert backend.read("DEMO-002").title == "replacement"


def test_migrate_consolidates_legacy_phase_documents_with_canonical_ticket(
    tasks_dir: Path, checkout: Path
):
    canonical = make_ticket(number=1, status=TicketStatus.DONE, title="canonical")
    canonical_path = write_ticket_file(tasks_dir, canonical)
    legacy = tasks_dir / "archived" / "DEMO-001-A-foundation.md"
    legacy.write_text("# DEMO-001: foundation\n\nLegacy phase detail.\n", encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.migrate_corpus(dry_run=False, commit=False)

    assert result["ticket_count"] == 1
    assert result["consolidated_legacy_files"] == {
        str(canonical_path.relative_to(tasks_dir)): ["archived/DEMO-001-A-foundation.md"]
    }
    assert not legacy.exists()
    assert "Legacy phase detail." in backend.read("DEMO-001").body


def test_migrate_standalone_legacy_phase_file_rewrites_its_h1(
    tasks_dir: Path, checkout: Path
):
    legacy = tasks_dir / "archived" / "DEMO-001-A-foundation.md"
    legacy.parent.mkdir(parents=True, exist_ok=True)
    legacy.write_text("# DEMO-001-A: foundation\n\nLegacy phase detail.\n", encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.migrate_corpus(dry_run=False, commit=False)

    assert result["ticket_count"] == 1
    migrated = backend.read("DEMO-001")
    assert migrated.body.startswith("# DEMO-001: DEMO-001-A-foundation")
    assert "# DEMO-001-A:" not in migrated.body
    validation = backend.validate()
    # Format migration doesn't assign release labels; a legacy record's missing
    # label is non-blocking migration debt under the default LEGACY_READ_NEW_WRITE
    # mode (a warning, not an error), so the migrated ticket validates clean.
    assert validation["ok"] is True, validation["errors"]
    assert any("missing release label (migration debt)" in w for w in validation["warnings"])


def test_validate_fails_closed_for_every_noncanonical_status_markdown(
    tasks_dir: Path, checkout: Path
):
    legacy = tasks_dir / "todo" / "DEMO-001-A-foundation.md"
    legacy.parent.mkdir(parents=True, exist_ok=True)
    legacy.write_text("# DEMO-001-A: foundation\n", encoding="utf-8")
    junk = tasks_dir / "todo" / "notes.md"
    junk.write_text("# Notes\n", encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.validate()

    assert result["ok"] is False
    assert result["ticket_count"] == 0
    assert "todo/DEMO-001-A-foundation.md: legacy task file requires migration" in result["errors"]
    assert "todo/notes.md: noncanonical or unparseable task file" in result["errors"]


def test_migrate_rejects_noncanonical_markdown_without_mutation(
    tasks_dir: Path, checkout: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    notes = tasks_dir / "todo" / "notes.md"
    notes.parent.mkdir(parents=True, exist_ok=True)
    notes.write_text("# Notes\n", encoding="utf-8")
    before = {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}

    for argv in (["migrate"], ["migrate", "--apply", "--no-commit"]):
        code, response = _run(argv, capsys)
        assert code == EXIT_ERROR
        assert "cannot migrate noncanonical or unparseable task files" in response["error"]
        assert "todo/notes.md" in response["error"]
        assert before == {p: p.read_bytes() for p in tasks_dir.rglob("*") if p.is_file()}


def test_migrate_compacts_oversized_ticket_into_lossless_history_sidecar(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1, body="historical detail\n" + "x" * 13_000)
    path = write_ticket_file(tasks_dir, ticket)
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    assert any("exceeds the 12288-byte cap" in error for error in backend.validate()["errors"])
    preview = backend.migrate_corpus(dry_run=True)
    assert preview["compacted_tickets"] == {"DEMO-001": "_history/001.md"}

    backend.migrate_corpus(dry_run=False, commit=False)

    compacted_path = next((tasks_dir / "todo").glob("DEMO-001-*.md"))
    compacted = compacted_path.read_text(encoding="utf-8")
    detail = (tasks_dir / "_history" / "001.md").read_text(encoding="utf-8")
    assert len(compacted.encode("utf-8")) <= 12_288
    assert "../_history/001.md" in compacted
    assert "Digest: `sha256:" in compacted
    assert "historical detail" in detail
    assert "x" * 13_000 in detail
    validation = backend.validate()
    # Missing release label is non-blocking migration debt under LEGACY (a
    # warning); the format migration itself leaves the ticket otherwise clean.
    assert validation["ok"] is True, validation["errors"]
    assert validation["errors"] == []
    assert validation["warnings"] == ["DEMO-001: missing release label (migration debt)"]
    assert backend.migrate_corpus(dry_run=True)["tickets_changed"] == []


_REAL_RELEASE_EVIDENCE = (
    "The authoritative auth-mode E2E matrix this ticket promised — deploy each "
    "`auth.mode`, assert the IdP-side artifact, the access-observer `wired` "
    "projection, and (for `oidc_client`) the generic OIDC snippet round-trip — "
    "lives at `tests/e2e/tests/auth/test_auth_modes.py`. The finalized "
    "operator/architecture reference for the shipped mode matrix, snippet "
    "engine, and rotation/replacement primitives is "
    "`docs/behavioral/authentication.md`."
)


def test_migrate_preserves_release_evidence_across_compaction_passes(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    path.write_text(
        path.read_text(encoding="utf-8").rstrip()
        + "\n\n## Historical bulk\n\n"
        + "x" * 13_000
        + f"\n\n## Release Evidence\n\n{_REAL_RELEASE_EVIDENCE}\n",
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    compacted_path = next((tasks_dir / "todo").glob("DEMO-001-*.md"))
    compacted = compacted_path.read_text(encoding="utf-8")
    assert "../_history/001.md" in compacted, "expected the ticket to be compacted"
    assert compacted.count("## Release Evidence") == 1
    assert _REAL_RELEASE_EVIDENCE in compacted
    assert "x" * 13_000 in (tasks_dir / "_history" / "001.md").read_text(encoding="utf-8")

    # The destroy sequence: migrate re-renders every ticket carrying
    # `## Historical detail`, which is every compacted ticket.
    assert backend.migrate_corpus(dry_run=True)["tickets_changed"] == []
    backend.migrate_corpus(dry_run=False, commit=False)
    remigrated = compacted_path.read_text(encoding="utf-8")
    assert remigrated == compacted
    assert _REAL_RELEASE_EVIDENCE in remigrated


def test_migrate_raises_when_recompaction_release_evidence_exceeds_cap(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1)
    # The exact H1 + metadata-table bytes the canonical renderer regenerates,
    # so the only structural difference between the source and the re-render
    # is the `## Description` wrapper the re-render always adds.
    prefix, _, _rest = render_ticket(ticket).partition("\n\n## Description")

    history_text = (
        "# DEMO-001: Test ticket\n\n| Ticket | DEMO-001 |\n\n"
        "Historical detail preserved here.\n"
    )
    history_file = tasks_dir / "_history" / "001.md"
    history_file.parent.mkdir(parents=True, exist_ok=True)
    history_file.write_text(history_text, encoding="utf-8")
    detail_section = render_history_reference("DEMO-001", history_text)

    def source_body(evidence_len: int) -> str:
        return (
            prefix
            + "\n\n"
            + detail_section
            + f"\n\n## Release Evidence\n\n{'y' * evidence_len}\n"
        )

    # Binary-search the largest Release Evidence payload whose raw source
    # document still fits under the cap.
    lo, hi = 0, MAX_TICKET_BYTES
    while lo < hi:
        mid = (lo + hi + 1) // 2
        if len(source_body(mid).encode("utf-8")) <= MAX_TICKET_BYTES:
            lo = mid
        else:
            hi = mid - 1
    body = source_body(lo)
    assert len(body.encode("utf-8")) <= MAX_TICKET_BYTES

    path = tasks_dir / ticket.status.to_dir() / file_name(ticket)
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(body, encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    with pytest.raises(ValueError, match=r"DEMO-001 exceeds the 12288-byte cap"):
        backend.migrate_corpus(dry_run=False, commit=False)

    # Fail-closed direction preserved regardless: a silently over-cap write
    # would still be caught later by validate()'s file-size check.
    compacted_candidates = list((tasks_dir / "todo").glob("DEMO-001-*.md"))
    assert compacted_candidates == [] or all(
        path.stat().st_size <= MAX_TICKET_BYTES for path in compacted_candidates
    )


def test_validate_fails_closed_for_missing_or_tampered_history_sidecar(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1, body="historical detail\n" + "x" * 13_000)
    write_ticket_file(tasks_dir, ticket)
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")
    backend.migrate_corpus(dry_run=False, commit=False)
    compacted_path = next((tasks_dir / "todo").glob("DEMO-001-*.md"))
    sidecar = tasks_dir / "_history" / "001.md"
    detail = sidecar.read_text(encoding="utf-8")

    sidecar.unlink()
    assert "DEMO-001: historical detail sidecar is missing" in backend.validate()["errors"]

    sidecar.write_text(detail.replace("# DEMO-001:", "# DEMO-999:", 1), encoding="utf-8")
    assert (
        "DEMO-001: historical detail sidecar H1 does not match ticket identity"
        in backend.validate()["errors"]
    )

    sidecar.write_text(detail[:-1], encoding="utf-8")
    assert "DEMO-001: historical detail sidecar digest does not match" in backend.validate()["errors"]

    sidecar.write_text(detail, encoding="utf-8")
    compacted_path.write_text(
        compacted_path.read_text(encoding="utf-8").replace(
            "../_history/001.md", "../_history/999.md", 1
        ),
        encoding="utf-8",
    )
    assert (
        "DEMO-001: historical detail link must target ../_history/001.md"
        in backend.validate()["errors"]
    )


def test_migration_does_not_rewrite_metadata_like_tables_after_ticket_metadata(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1, status=TicketStatus.DONE, title="canonical")
    path = write_ticket_file(tasks_dir, ticket)
    nested = "| Ticket | legacy-record |\n| Title | preserve me |\n"
    path.write_text(path.read_text(encoding="utf-8") + "\n## Evidence\n\n" + nested, encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    assert nested in backend.read("DEMO-001").body


def test_migrate_promotes_legacy_inline_header_metadata(
    tasks_dir: Path, checkout: Path
):
    prerequisite = make_ticket(number=2, status=TicketStatus.TODO, title="prerequisite")
    write_ticket_file(tasks_dir, prerequisite)
    legacy = tasks_dir / "todo" / "DEMO-001-P3-inline-header.md"
    legacy.parent.mkdir(parents=True, exist_ok=True)
    legacy.write_text(
        "# DEMO-001: inline header\n\n"
        "**Type:** Task · **Pri:** P3 · **Status:** Todo · "
        "**Component:** Agent Framework · **Effort:** S · "
        "**Depends on:** DEMO-002 (path-config prerequisite)\n\n"
        "## Description\n\nMigrated from the legacy board.\n",
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    migrated = backend.read("DEMO-001")
    assert migrated.priority.value == "P3"
    assert migrated.component == "Agent Framework"
    assert migrated.effort.value == "S"
    assert migrated.depends_on == ("DEMO-002",)
    validation = backend.validate()
    # Missing release label is non-blocking migration debt under LEGACY (a warning).
    assert validation["ok"] is True, validation["errors"]
    assert validation["warnings"] == ["DEMO-001: missing release label (migration debt)"]


def test_migrate_preserves_leading_prose_table_as_description(
    tasks_dir: Path, checkout: Path
):
    legacy = tasks_dir / "todo" / "DEMO-001-P2-risks.md"
    legacy.parent.mkdir(parents=True, exist_ok=True)
    legacy.write_text(
        "# DEMO-001: Risks\n\n"
        "| Risk | Mitigation |\n"
        "|------|------------|\n"
        "| outage | retry |\n\n"
        "## Description\n\nKeep this table intact.\n",
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    body = backend.read("DEMO-001").body
    assert body.count("| Ticket       | DEMO-001") == 1
    assert "| Risk | Mitigation |\n|------|------------|\n| outage | retry |" in body
    assert "| outage | retry |\n| Ticket" not in body


def test_migrate_canonicalizes_non_ticket_h1_without_duplicate_metadata(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1, status=TicketStatus.TODO, title="canonical title")
    path = write_ticket_file(tasks_dir, ticket)
    original = path.read_text(encoding="utf-8")
    duplicate = first_table(original)
    path.write_text(
        original.replace(
            "# DEMO-001: canonical title", "# Legacy design note", 1
        ).replace("\n\n## Description", "\n\n" + duplicate + "\n\n## Description", 1),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    body = backend.read("DEMO-001").body
    assert body.startswith("# DEMO-001: canonical title\n")
    assert "## Legacy design note" in body
    assert body.count("| Field        | Value") == 1
    assert body.count("| Ticket       | DEMO-001") == 1


def test_migrate_canonicalizes_non_ticket_h1_after_preamble_without_duplicate_heading(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1, status=TicketStatus.TODO, title="canonical title")
    path = write_ticket_file(tasks_dir, ticket)
    original = path.read_text(encoding="utf-8")
    path.write_text(
        "<!-- retained preamble -->\n\n"
        + original.replace("# DEMO-001: canonical title", "# Legacy design note", 1),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    body = backend.read("DEMO-001").body
    assert body.startswith("# DEMO-001: canonical title\n")
    assert "<!-- retained preamble -->" in body
    assert "## Legacy design note" in body
    assert body.count("# DEMO-001: canonical title") == 1
    assert body.count("| Ticket       | DEMO-001") == 1
    first_migration = path.read_bytes()
    backend.migrate_corpus(dry_run=False, commit=False)
    assert path.read_bytes() == first_migration


def test_migrate_does_not_demote_canonical_h1_after_preamble(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(
        tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, title="canonical title")
    )
    path.write_text("<!-- note -->\n\n" + path.read_text(encoding="utf-8"), encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    body = backend.read("DEMO-001").body
    assert "<!-- note -->" in body
    assert body.count("DEMO-001: canonical title") == 1
    assert "## DEMO-001" not in body


def test_migrate_relocates_authored_h1_before_ticket_identity_without_duplicate_h1(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(
        tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, title="canonical title")
    )
    path.write_text(
        "# Deployment notes\n\nKeep this context.\n\n" + path.read_text(encoding="utf-8"),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    body = backend.read("DEMO-001").body
    assert body.startswith("# DEMO-001: canonical title\n")
    assert "## Deployment notes" in body
    assert "Keep this context." in body
    assert sum(line.startswith("# ") for line in body.splitlines()) == 1


def test_migrate_does_not_demote_hash_comment_inside_preamble_code_fence(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(
        tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, title="canonical title")
    )
    path.write_text(
        "```bash\n# set the flag\nexport FLAG=1\n```\n\n"
        + path.read_text(encoding="utf-8"),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    body = backend.read("DEMO-001").body
    assert "```bash\n# set the flag\nexport FLAG=1\n```" in body


def test_migrate_no_identity_h1_ignores_hash_comment_inside_leading_fence(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(
        tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, title="canonical title")
    )
    source = path.read_text(encoding="utf-8").replace(
        "# DEMO-001: canonical title", "# Deployment notes", 1
    )
    path.write_text(
        "```bash\n# set the flag\nexport FLAG=1\n```\n\n" + source,
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    body = backend.read("DEMO-001").body
    assert body.startswith("# DEMO-001: canonical title\n")
    assert "```bash\n# set the flag\nexport FLAG=1\n```" in body
    assert "## Deployment notes" in body
    assert sum(line.startswith("# ") for line in body.splitlines()) == 2


def test_migrate_corrects_drifted_ticket_row_without_adding_metadata_table(
    tasks_dir: Path, checkout: Path
):
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    path.write_text(
        path.read_text(encoding="utf-8").replace(
            "| Ticket       | DEMO-001", "| Ticket       | DEMO-042", 1
        ),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    migrated = path.read_text(encoding="utf-8")
    assert migrated.count("| Field        | Value") == 1
    assert migrated.count("| Ticket       | DEMO-001") == 1
    assert "| Ticket       | DEMO-042" not in migrated
    assert backend.validate()["ok"] is True


def test_migrate_promotes_legacy_area_header_as_component(
    tasks_dir: Path, checkout: Path
):
    legacy = tasks_dir / "future" / "DEMO-001-P3-area-header.md"
    legacy.parent.mkdir(parents=True, exist_ok=True)
    legacy.write_text(
        "# DEMO-001: area header\n\n"
        "**Type:** Task · **Pri:** P3 · **Area:** Testing (E2E) · "
        "**Status:** Future\n\n"
        "## Description\n\nMigrated from the legacy board.\n",
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    assert backend.read("DEMO-001").component == "Testing"
    validation = backend.validate()
    # Missing release label is non-blocking migration debt under LEGACY (a warning).
    assert validation["ok"] is True, validation["errors"]
    assert validation["warnings"] == ["DEMO-001: missing release label (migration debt)"]


def test_validate_rejects_conflicting_legacy_inline_header_metadata(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1, status=TicketStatus.TODO, component="Ordering")
    path = write_ticket_file(tasks_dir, ticket)
    path.write_text(
        path.read_text(encoding="utf-8").replace(
            "## Description",
            "**Component:** Agent Framework\n\n## Description",
            1,
        ),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    result = backend.validate()

    assert result["ok"] is False
    assert (
        "DEMO-001: inline legacy Component 'Agent Framework' conflicts with "
        "metadata table value 'Ordering'"
    ) in result["errors"]


def test_migrate_does_not_resurrect_stale_inline_status(
    tasks_dir: Path, checkout: Path
):
    ticket = make_ticket(number=1, status=TicketStatus.FUTURE)
    path = write_ticket_file(tasks_dir, ticket)
    path.write_text(
        path.read_text(encoding="utf-8").replace(
            "## Description",
            "# DEMO-001 — legacy title\n\n**Status:** Todo\n\n## Description",
            1,
        ),
        encoding="utf-8",
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-15")

    backend.migrate_corpus(dry_run=False, commit=False)

    assert backend.read("DEMO-001").status is TicketStatus.FUTURE
    assert list((tasks_dir / "future").glob("DEMO-001-*"))
    assert backend.validate()["ok"] is True


def test_cli_migrate_requires_explicit_apply_and_returns_manifest(
    tasks_dir: Path, checkout: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    _seed_legacy_corpus(tasks_dir)

    code, dry_run = _run(["migrate"], capsys)

    assert code == EXIT_OK
    assert dry_run["data"]["apply"] is False
    code, applied = _run(["migrate", "--apply", "--no-commit"], capsys)
    assert code == EXIT_OK
    assert applied["data"]["apply"] is True
    code, validation = _run(["validate"], capsys)
    assert code == EXIT_OK
    assert validation["data"]["warnings"] == []
