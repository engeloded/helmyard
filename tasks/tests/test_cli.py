from __future__ import annotations

import json
import os
import subprocess
from pathlib import Path

import pytest

from sessionbay_tasks import projects
from sessionbay_tasks.cli import EXIT_ERROR, EXIT_NOT_FOUND, EXIT_OK, main
from sessionbay_tasks.model import Priority, TicketStatus
from tests.support import (
    CONTRACT,
    files_backend,
    label_command,
    make_ticket,
    use_board,
    use_database,
    write_ticket_file,
)


@pytest.fixture()
def cli_env(tasks_dir: Path, checkout: Path, monkeypatch):
    """Patch the module-level dir/checkout vars so CLI uses temp dirs."""
    import sessionbay_tasks.cli as cli_mod
    use_board(monkeypatch, tasks_dir, checkout)
    return tasks_dir


def run(argv: list[str], capsys) -> tuple[int, dict]:
    """Run main() and return (exit_code, parsed_json)."""
    code = main(["--json"] + argv)
    captured = capsys.readouterr()
    parsed = json.loads(captured.out)
    return code, parsed


def run_human(argv: list[str], capsys) -> tuple[int, str, str]:
    """Run main() WITHOUT --json; return (exit_code, stdout, stderr)."""
    code = main(argv)
    captured = capsys.readouterr()
    return code, captured.out, captured.err


def test_next_number_empty(cli_env, capsys):
    code, parsed = run(["next-number"], capsys)
    assert code == EXIT_OK
    assert parsed["ok"] is True
    assert parsed["data"]["next_number"] == 1


def test_next_number_with_existing(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=42))
    code, parsed = run(["next-number"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["next_number"] == 43


def test_create_basic(cli_env, capsys):
    code, parsed = run([
        "create",
        "--title", "My new ticket",
        "--type", "Task",
        "--priority", "P2",
        "--component", "Testing",
        "--effort", "M",
        "--labels", "release:v1",
    ], capsys)
    assert code == EXIT_OK
    data = parsed["data"]
    assert data["id"] == "DEMO-001"
    assert data["title"] == "My new ticket"
    assert data["status"] == "Todo"
    assert data["priority"] == "P2"


def test_create_rejects_missing_release_label(cli_env, capsys):
    code, parsed = run([
        "create", "--title", "Missing release", "--type", "Task",
        "--priority", "P2", "--component", "Testing", "--effort", "M",
    ], capsys)
    assert code == EXIT_ERROR
    assert "missing release label" in parsed["error"]


def test_create_rejects_migration_only_release_label(cli_env, capsys):
    code, parsed = run([
        "create", "--title", "Untriaged release", "--type", "Task",
        "--priority", "P2", "--component", "Testing", "--effort", "M",
        "--labels", "release:untriaged",
    ], capsys)
    assert code == EXIT_ERROR
    assert "release:untriaged is reserved for migration only" in parsed["error"]


def test_create_with_depends_on(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    code, parsed = run([
        "create",
        "--title", "Dep ticket",
        "--type", "Task",
        "--priority", "P1",
        "--component", "Testing",
        "--effort", "S",
        "--depends-on", "DEMO-001",
        "--labels", "release:v1",
    ], capsys)
    assert code == EXIT_OK
    assert "DEMO-001" in parsed["data"]["depends_on"]


def test_create_sets_next_number_automatically(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=5))
    code, parsed = run([
        "create",
        "--title", "Auto number",
        "--type", "Bug",
        "--priority", "P0",
        "--component", "Core",
        "--effort", "L",
        "--labels", "release:v1",
    ], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["id"] == "DEMO-006"


def test_read_existing(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=7, title="Hello ticket"))
    code, parsed = run(["read", "DEMO-007"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["title"] == "Hello ticket"


def test_read_not_found(cli_env, capsys):
    code, parsed = run(["read", "DEMO-999"], capsys)
    assert code == EXIT_NOT_FOUND
    assert parsed["ok"] is False
    assert "999" in parsed["error"]


def test_update_status(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=3, status=TicketStatus.TODO))
    code, parsed = run([
        "update", "DEMO-003",
        "--status", "In Progress",
    ], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["status"] == "In Progress"


def test_update_priority_and_dependencies(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-001",)))

    code, parsed = run(
        ["update", "DEMO-003", "--priority", "P0", "--depends-on", "DEMO-002"], capsys
    )

    assert code == EXIT_OK
    assert parsed["data"]["priority"] == "P0"
    assert parsed["data"]["depends_on"] == ["DEMO-002"]


@pytest.mark.parametrize("depends_on", [",", "DEMO-001,,DEMO-002"])
def test_update_rejects_malformed_dependency_separators_without_mutation(
    cli_env, tasks_dir: Path, capsys, depends_on
):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-001",)))
    ticket_path = next((tasks_dir / "todo").glob("DEMO-003-*.md"))
    before_ticket = ticket_path.read_bytes()
    before_index = (tasks_dir / "INDEX.md").read_bytes()

    code, parsed = run(
        ["update", "DEMO-003", "--depends-on", depends_on, "--no-commit"], capsys
    )

    assert code == EXIT_ERROR
    assert parsed["ok"] is False
    assert ticket_path.read_bytes() == before_ticket
    assert (tasks_dir / "INDEX.md").read_bytes() == before_index


def test_update_explicit_empty_dependencies_clears(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-001",)))

    code, parsed = run(
        ["update", "DEMO-003", "--depends-on", "", "--no-commit"], capsys
    )

    assert code == EXIT_OK
    assert parsed["data"]["depends_on"] == []


def test_update_dependency_replacement_and_clear_are_visible_to_graph_and_blocked(
    cli_env, tasks_dir: Path, capsys
):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    write_ticket_file(tasks_dir, make_ticket(number=3, depends_on=("DEMO-001",)))

    code, parsed = run(
        ["update", "DEMO-003", "--depends-on", "DEMO-002", "--no-commit"], capsys
    )
    assert code == EXIT_OK
    assert parsed["data"]["depends_on"] == ["DEMO-002"]
    code, graph = run(
        ["graph", "--ticket-id", "DEMO-003", "--direction", "depends_on"], capsys
    )
    assert code == EXIT_OK
    assert graph["data"]["edges"] == [{"from": "DEMO-003", "to": "DEMO-002"}]
    code, blocked = run(["is-blocked", "DEMO-003"], capsys)
    assert code == EXIT_OK
    assert blocked["data"] == {
        "blocked": True,
        "blocked_by": [{"id": "DEMO-002", "status": "Todo"}],
    }

    code, parsed = run(
        ["update", "DEMO-003", "--depends-on", "", "--no-commit"], capsys
    )
    assert code == EXIT_OK
    assert parsed["data"]["depends_on"] == []
    code, graph = run(
        ["graph", "--ticket-id", "DEMO-003", "--direction", "depends_on"], capsys
    )
    assert code == EXIT_OK
    assert graph["data"]["edges"] == []
    code, blocked = run(["is-blocked", "DEMO-003"], capsys)
    assert code == EXIT_OK
    assert blocked["data"] == {"blocked": False, "blocked_by": []}


def test_update_invalid_transition(cli_env, tasks_dir: Path, checkout: Path, capsys):
    # Done is terminal — cannot transition out
    write_ticket_file(tasks_dir, make_ticket(number=3, status=TicketStatus.IN_PROGRESS))
    # First archive it
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
    backend.archive("DEMO-003")

    code, parsed = run([
        "update", "DEMO-003",
        "--status", "Todo",
    ], capsys)
    assert code == EXIT_ERROR
    assert parsed["ok"] is False


def test_archive(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=4, status=TicketStatus.IN_PROGRESS))
    code, parsed = run(["archive", "DEMO-004"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["status"] == "Done"


def test_reject(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=5, status=TicketStatus.TODO))
    code, parsed = run(["reject", "DEMO-005"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["status"] == "Rejected"


def test_reopen_done_ticket(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=6, status=TicketStatus.DONE))
    code, parsed = run(["reopen", "DEMO-006", "--no-commit"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["status"] == "In Progress"
    assert any((tasks_dir / "in-progress").glob("DEMO-006*.md"))
    assert not any((tasks_dir / "archived").glob("DEMO-006*.md"))


@pytest.mark.parametrize("status", [TicketStatus.REJECTED, TicketStatus.TODO])
def test_reopen_rejects_non_done_source(
    cli_env, tasks_dir: Path, capsys, status: TicketStatus
):
    write_ticket_file(tasks_dir, make_ticket(number=6, status=status))
    code, parsed = run(["reopen", "DEMO-006", "--no-commit"], capsys)
    assert code == EXIT_ERROR
    assert parsed["ok"] is False


def test_list_empty(cli_env, capsys):
    code, parsed = run(["list"], capsys)
    assert code == EXIT_OK
    assert parsed["data"] == []


def test_list_filters_and_rolls_up_release_labels(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "provider:nova")))
    write_ticket_file(tasks_dir, make_ticket(number=2, labels=("release:v2", "provider:orion")))
    code, parsed = run(["list", "--release", "v1"], capsys)
    assert code == EXIT_OK
    assert [ticket["id"] for ticket in parsed["data"]] == ["DEMO-001"]
    code, parsed = run(["list", "--release", "v1", "--release", "v2"], capsys)
    assert code == EXIT_OK
    assert [ticket["id"] for ticket in parsed["data"]] == ["DEMO-001", "DEMO-002"]
    code, parsed = run(["release-rollup"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["by_release"] == {"v1": 1, "v2": 1}


def test_list_taxonomy_filters_validate_against_contract(cli_env, tasks_dir: Path, checkout: Path, tmp_path: Path, capsys):
    contract = tmp_path / "release-contract.json"
    contract.write_text(json.dumps({
        "version": 1,
        "providers": ["nova"],
        "areas": ["portal"],
        "capabilities": ["portal.signin"],
        "roles": ["outcome", "enabler", "proof"],
        "provider_capabilities": {"nova": ["portal.signin"]},
        "coverage": [{
            "capability": "portal.signin",
            "outcomes": ["DEMO-001"],
            "enablers": ["DEMO-002"],
            "proof": ["DEMO-003"],
        }],
    }), encoding="utf-8")
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "provider:nova", "area:portal", "capability:portal.signin", "role:outcome")))

    code, parsed = run(["list", "--provider", "nova", "--contract", str(contract)], capsys)
    assert code == EXIT_OK
    assert [ticket["id"] for ticket in parsed["data"]] == ["DEMO-001"]

    code, parsed = run(["list", "--provider", "not-a-provider", "--contract", str(contract)], capsys)
    assert code == EXIT_ERROR
    assert parsed["ok"] is False
    assert "unsupported provider taxonomy value" in parsed["error"]

    # Without --contract the project's own contract is meant, which is not there yet.
    code, parsed = run(["list", "--provider", "nova"], capsys)
    assert code == EXIT_ERROR
    assert parsed["ok"] is False
    assert str(CONTRACT) in parsed["error"]
    (checkout / CONTRACT).parent.mkdir(parents=True)
    (checkout / CONTRACT).write_bytes(contract.read_bytes())
    code, parsed = run(["list", "--provider", "nova"], capsys)
    assert code == EXIT_OK
    assert [ticket["id"] for ticket in parsed["data"]] == ["DEMO-001"]

    code, parsed = run(["validate-release-filter", "--provider", "nova", "--contract", str(tmp_path / "missing.json")], capsys)
    assert code == EXIT_ERROR
    assert parsed["ok"] is False
    assert "invalid filter arguments" not in parsed["error"]


def test_validate_release_filter_normalizes_contract_axes(cli_env, tmp_path: Path, capsys):
    contract = tmp_path / "release-contract.json"
    contract.write_text(json.dumps({
        "version": 1,
        "providers": ["nova"],
        "areas": ["portal"],
        "capabilities": ["portal.signin"],
        "roles": ["outcome", "enabler", "proof"],
        "provider_capabilities": {"nova": ["portal.signin"]},
        "coverage": [{
            "capability": "portal.signin",
            "outcomes": ["DEMO-001"],
            "enablers": ["DEMO-002"],
            "proof": ["DEMO-003"],
        }],
    }), encoding="utf-8")

    code, parsed = run([
        "validate-release-filter", "--release", "V1", "--provider", " NOVA ",
        "--area", "PORTAL", "--capability", "portal.signin", "--role", "PROOF",
        "--contract", str(contract),
    ], capsys)

    assert code == EXIT_OK
    assert parsed["data"] == {
        "release": ["v1"], "provider": ["nova"], "area": ["portal"],
        "capability": ["portal.signin"], "role": ["proof"],
    }


def test_list_returns_all(cli_env, tasks_dir: Path, capsys):
    for n in (1, 2, 3):
        write_ticket_file(tasks_dir, make_ticket(number=n))
    code, parsed = run(["list"], capsys)
    assert code == EXIT_OK
    assert len(parsed["data"]) == 3


def test_list_filter_status(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO))
    write_ticket_file(tasks_dir, make_ticket(number=2, status=TicketStatus.IN_PROGRESS))
    code, parsed = run(["list", "--status", "Todo"], capsys)
    assert code == EXIT_OK
    assert len(parsed["data"]) == 1
    assert parsed["data"][0]["id"] == "DEMO-001"


def test_list_include_archived(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.DONE))
    code_no_arch, parsed_no = run(["list"], capsys)
    assert len(parsed_no["data"]) == 0

    code_with_arch, parsed_with = run(["list", "--include-archived"], capsys)
    assert len(parsed_with["data"]) == 1


def test_search_by_title(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="Database migration"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="Web refactor"))
    code, parsed = run(["search", "database"], capsys)
    assert code == EXIT_OK
    assert len(parsed["data"]) == 1
    assert parsed["data"][0]["id"] == "DEMO-001"


def test_search_exclude_archived(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="old done", status=TicketStatus.DONE))
    code, parsed = run(["search", "old", "--exclude-archived"], capsys)
    assert code == EXIT_OK
    assert parsed["data"] == []


def test_deps_empty(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    code, parsed = run(["deps", "DEMO-001"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["depends_on"] == []
    assert parsed["data"]["depended_on_by"] == []


def test_deps_chain(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))
    code, parsed = run(["deps", "DEMO-001"], capsys)
    assert code == EXIT_OK
    assert len(parsed["data"]["depended_on_by"]) == 1


@pytest.fixture()
def label_catalog(cli_env, monkeypatch, tasks_dir: Path, checkout: Path, tmp_path: Path):
    rule = label_command(tmp_path)
    use_board(monkeypatch, tasks_dir, checkout, test_labels=rule)
    return rule


def test_test_labels_no_declared_labels(cli_env, tasks_dir: Path, label_catalog, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1",)))
    code, parsed = run(["test-labels", "DEMO-001"], capsys)
    assert code == EXIT_OK
    assert parsed["data"] == {
        "ticket_id": "DEMO-001", "atoms": [], "marker_expr": "", "errors": [],
    }


def test_test_labels_resolves_declared_atoms(cli_env, tasks_dir: Path, label_catalog, capsys):
    write_ticket_file(
        tasks_dir, make_ticket(number=1, labels=("release:v1", "test:auth", "test:stock:ct"))
    )
    code, parsed = run(["test-labels", "DEMO-001"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["atoms"] == ["auth", "stock:ct"]
    assert parsed["data"]["marker_expr"] == "auth or stock:ct"
    assert parsed["data"]["errors"] == []


def test_test_labels_unknown_atom_is_a_structured_error_and_exit_error(
    cli_env, tasks_dir: Path, label_catalog, capsys
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "test:bogus")))
    code, parsed = run(["test-labels", "DEMO-001"], capsys)
    assert code == EXIT_ERROR
    assert parsed["data"]["marker_expr"] == ""
    assert parsed["data"]["errors"]


def test_test_labels_human_output(cli_env, tasks_dir: Path, label_catalog, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "test:auth")))
    code, out, _err = run_human(["test-labels", "DEMO-001"], capsys)
    assert code == EXIT_OK
    assert "Declared: auth" in out
    # A single bare atom needs no quoting to survive the shell, and
    # shlex.quote adds none — the guarantee is paste-safety, not a uniform
    # shape. The compound case below is where the quoting has to appear.
    assert "-m auth" in out


def test_test_labels_human_output_quotes_a_compound_expression(
    cli_env, tasks_dir: Path, label_catalog, capsys
):
    write_ticket_file(
        tasks_dir,
        make_ticket(number=1, labels=("release:v1", "test:auth", "test:stock:ct")),
    )
    code, out, _err = run_human(["test-labels", "DEMO-001"], capsys)
    assert code == EXIT_OK
    marker_line = next(line for line in out.splitlines() if line.startswith("-m "))
    # The whole expression inside one pair of quotes, operators included.
    # (The rendering itself is the stubbed seam's; what this pins is that
    # whatever the renderer produced reaches the shell as a single argument.)
    assert marker_line == "-m 'auth or stock:ct'"


def test_chunk_members_round_trip(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="m2"))

    code, parsed = run(
        ["chunk-create", "--members", "DEMO-001,DEMO-002",
            "--title", "cli chunk", "--component", "Testing", "--labels", "release:v1"],
        capsys,
    )
    assert code == EXIT_OK
    epic_id = parsed["data"]["id"]

    code, parsed = run(["chunk-members", epic_id], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["members"] == ["DEMO-001", "DEMO-002"]


def test_chunk_members_empty_for_non_chunk(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))

    code, parsed = run(["chunk-members", "DEMO-001"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["members"] == []


def test_chunk_attach_members_round_trip(cli_env, tasks_dir: Path, capsys):
    from tests.support import file_name, render_ticket
    from sessionbay_tasks.model import Ticket, TicketType, Effort, TicketStatus as TS

    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="m2"))
    epic = Ticket(
        id="DEMO-003", title="prose-bundled epic", type=TicketType.EPIC,
        priority=Priority.P1, status=TS.TODO, component="orders",
        created="2026-06-30", updated="2026-06-30", depends_on=(),
        effort=Effort.L, related="None", body="",
    )
    (tasks_dir / "todo" / file_name(epic)).write_text(
        render_ticket(epic), encoding="utf-8",
    )

    code, parsed = run(
        ["chunk-attach-members", "DEMO-003", "--members", "DEMO-001,DEMO-002"],
        capsys,
    )
    assert code == EXIT_OK
    assert parsed["data"]["id"] == "DEMO-003"

    code, parsed = run(["chunk-members", "DEMO-003"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["members"] == ["DEMO-001", "DEMO-002"]


def test_chunk_attach_members_unknown_epic_errors(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))

    code, parsed = run(
        ["chunk-attach-members", "DEMO-999", "--members", "DEMO-001"], capsys,
    )
    assert code != EXIT_OK
    assert "not found" in parsed["error"].lower()


def test_chunk_attach_members_non_epic_errors(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="m1"))
    write_ticket_file(tasks_dir, make_ticket(number=2, title="a plain task"))

    code, parsed = run(
        ["chunk-attach-members", "DEMO-002", "--members", "DEMO-001"], capsys,
    )
    assert code != EXIT_OK
    assert "epic" in parsed["error"].lower()


def test_is_blocked_not_blocked_when_dep_done(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.DONE))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    code, parsed = run(["is-blocked", "DEMO-002"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["blocked"] is False
    assert parsed["data"]["blocked_by"] == []


def test_is_blocked_returns_blocker_with_status(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    code, parsed = run(["is-blocked", "DEMO-002"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["blocked"] is True
    assert parsed["data"]["blocked_by"] == [{"id": "DEMO-001", "status": "Todo"}]


def test_is_blocked_rejected_dep_surfaces_distinctly(cli_env, tasks_dir: Path, capsys):
    """The load-bearing CLI policy test: a Rejected dep BLOCKS and the status
    carries 'Rejected' distinctly."""
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.REJECTED))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    code, parsed = run(["is-blocked", "DEMO-002"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["blocked"] is True
    assert parsed["data"]["blocked_by"] == [{"id": "DEMO-001", "status": "Rejected"}]


def test_is_blocked_human_output(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.REJECTED))
    write_ticket_file(tasks_dir, make_ticket(number=2, depends_on=("DEMO-001",)))

    code, out, err = run_human(["is-blocked", "DEMO-002"], capsys)
    assert code == EXIT_OK
    assert "Blocked by:" in out
    assert "DEMO-001" in out
    assert "Rejected" in out


def test_is_blocked_missing_ticket_errors(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))

    code, parsed = run(["is-blocked", "DEMO-999"], capsys)
    assert code == EXIT_NOT_FOUND
    assert parsed["ok"] is False


def test_human_list(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, title="Human ticket"))
    code, out, err = run_human(["list"], capsys)
    assert code == EXIT_OK
    assert "DEMO-001" in out
    assert "Human ticket" in out


def test_human_next_number(cli_env, capsys):
    code, out, err = run_human(["next-number"], capsys)
    assert code == EXIT_OK
    assert "1" in out


def test_human_error_goes_to_stderr(cli_env, capsys):
    code, out, err = run_human(["read", "DEMO-999"], capsys)
    assert code == EXIT_NOT_FOUND
    assert "999" in err
    assert out == ""


def test_board_empty(cli_env, capsys):
    code, parsed = run(["board"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["total"] == 0


def test_board_aggregates(cli_env, tasks_dir: Path, capsys):
    from sessionbay_tasks.model import Priority

    write_ticket_file(tasks_dir, make_ticket(number=1, status=TicketStatus.TODO, priority=Priority.P0))
    write_ticket_file(tasks_dir, make_ticket(number=2, status=TicketStatus.IN_PROGRESS, priority=Priority.P1))

    code, parsed = run(["board"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["total"] == 2
    assert parsed["data"]["by_status"]["Todo"] == 1


def test_status_aliases_board(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    code, parsed = run(["status"], capsys)

    assert code == EXIT_OK
    assert parsed["data"]["total"] == 1
    assert parsed["data"]["by_status"]["Todo"] == 1


def test_board_human_output(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    code, out, _err = run_human(["board"], capsys)
    assert code == EXIT_OK
    assert "Total tickets: 1" in out


def test_validate_clean_board_exits_0(cli_env, tasks_dir: Path, capsys):
    for num, title in ((900, "already done"), (901, "also done")):
        write_ticket_file(tasks_dir, make_ticket(number=num, title=title, status=TicketStatus.DONE))
    write_ticket_file(tasks_dir, make_ticket(number=902, title="existing active"))
    # Create through the CLI (not write_ticket_file) so the new ticket ALSO
    # gets its INDEX.md row — otherwise INDEX<->files consistency would flag it.
    run(["create", "--title", "Clean board ticket", "--type", "Task",
         "--priority", "P2", "--component", "Testing", "--effort", "M", "--labels", "release:v1"], capsys)
    code, parsed = run(["validate"], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["ok"] is True


def test_validate_with_errors_exits_nonzero(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, priority=Priority.P1))
    ticket_id = "DEMO-" + "001"
    (tasks_dir / "todo" / f"{ticket_id}-P2-dup.md").write_text(
        (tasks_dir / "todo" / f"{ticket_id}-P1-test-ticket.md").read_text(encoding="utf-8"),
        encoding="utf-8",
    )
    code, parsed = run(["validate"], capsys)
    assert code == EXIT_ERROR
    assert parsed["data"]["ok"] is False
    assert parsed["data"]["errors"]


def test_validate_human_output_reports_errors(cli_env, tasks_dir: Path, capsys):
    write_ticket_file(tasks_dir, make_ticket(number=1, priority=Priority.P1))
    ticket_id = "DEMO-" + "001"
    (tasks_dir / "todo" / f"{ticket_id}-P2-dup.md").write_text(
        (tasks_dir / "todo" / f"{ticket_id}-P1-test-ticket.md").read_text(encoding="utf-8"),
        encoding="utf-8",
    )
    code, out, _err = run_human(["validate"], capsys)
    assert code == EXIT_ERROR
    assert "ERRORS" in out


def _archived_ticket_missing_its_row(tasks_dir: Path) -> str:
    """Plant an archived ticket file with no INDEX row — the state a lost row
    leaves behind."""
    ticket = make_ticket(number=910, title="row went missing",
                         status=TicketStatus.DONE)
    write_ticket_file(tasks_dir, ticket)
    return ticket.id


def test_reconcile_index_dry_run_reports_without_writing(
    cli_env, tasks_dir: Path, capsys
):
    ticket_id = _archived_ticket_missing_its_row(tasks_dir)
    index = tasks_dir / "INDEX.md"
    before = index.read_text(encoding="utf-8")

    code, parsed = run(["reconcile-index"], capsys)

    assert code == EXIT_OK
    assert parsed["data"] == {"apply": False, "rows_added": [ticket_id]}
    assert index.read_text(encoding="utf-8") == before


def test_reconcile_index_apply_restores_the_row(cli_env, tasks_dir: Path, capsys):
    ticket_id = _archived_ticket_missing_its_row(tasks_dir)

    code, parsed = run(["reconcile-index", "--apply", "--no-commit"], capsys)

    assert code == EXIT_OK
    assert parsed["data"] == {"apply": True, "rows_added": [ticket_id]}
    assert ticket_id in (tasks_dir / "INDEX.md").read_text(encoding="utf-8")


def test_reconcile_index_human_output_states_the_row_count(
    cli_env, tasks_dir: Path, capsys
):
    _archived_ticket_missing_its_row(tasks_dir)
    code, out, _err = run_human(["reconcile-index"], capsys)
    assert code == EXIT_OK
    assert "1 row(s) would be restored" in out


def test_reconcile_index_on_a_non_files_backend_reports_a_structured_error(
    monkeypatch, tmp_path: Path, capsys
):
    """A refusal must be an error envelope too — `{"ok": true, "data": {"error"}}`
    reads as success to every --json consumer."""
    use_database(monkeypatch, tmp_path / "tasks.db")

    code, parsed = run(["reconcile-index"], capsys)

    assert code == EXIT_ERROR
    assert parsed["ok"] is False
    assert "only supported by the files backend" in parsed["error"]


def test_reconcile_index_without_an_index_reports_a_structured_error(
    cli_env, tasks_dir: Path, capsys
):
    """A missing INDEX must come back as the CLI's error envelope, not a
    traceback — every consumer of --json parses that envelope."""
    (tasks_dir / "INDEX.md").unlink()

    code, parsed = run(["reconcile-index"], capsys)

    assert code == EXIT_ERROR
    assert parsed["ok"] is False
    assert "not found" in parsed["error"]


def test_check_branch_on_branch_exits_0(cli_env, checkout: Path, capsys):
    code, parsed = run(["check-branch", str(checkout)], capsys)
    assert code == 0
    assert parsed["data"]["on_branch"] is True


def test_check_branch_off_trunk_exits_3(cli_env, tmp_path: Path, capsys):
    repo = tmp_path / "feature"
    repo.mkdir()
    subprocess.run(["git", "init", "-b", "feature/x", str(repo)], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.email", "t@t.com"],
                   check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.name", "T"],
                   check=True, capture_output=True)
    (repo / "README.md").write_text("x\n")
    subprocess.run(["git", "-C", str(repo), "add", "README.md"], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "commit", "-m", "init"], check=True, capture_output=True)

    code, parsed = run(["check-branch", str(repo)], capsys)
    assert code == 3
    assert parsed["data"]["on_branch"] is False


def test_check_branch_human_output_off_trunk_goes_to_stderr(cli_env, tmp_path: Path, capsys):
    repo = tmp_path / "feature2"
    repo.mkdir()
    subprocess.run(["git", "init", "-b", "feature/y", str(repo)], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.email", "t@t.com"],
                   check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.name", "T"],
                   check=True, capture_output=True)
    (repo / "README.md").write_text("x\n")
    subprocess.run(["git", "-C", str(repo), "add", "README.md"], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "commit", "-m", "init"], check=True, capture_output=True)

    code, out, err = run_human(["check-branch", str(repo)], capsys)
    assert code == 3
    assert out == ""
    assert "trunk" in err


def test_check_branch_does_not_construct_a_task_backend(cli_env, monkeypatch, checkout: Path, capsys):
    """check-branch is a git verdict independent of the store — main() must
    dispatch it before it opens the board, so a broken backend can never block
    the branch verdict."""

    def _boom(*_args) -> None:
        raise RuntimeError("the board must not be opened for check-branch")

    monkeypatch.setattr(projects, "open_backend", _boom)
    code, parsed = run(["check-branch", str(checkout)], capsys)
    assert code == 0
    assert parsed["data"]["on_branch"] is True


def test_check_branch_bare_from_feature_worktree_cwd_reports_off_trunk(
    cli_env, tmp_path: Path, monkeypatch, capsys
):
    repo = tmp_path / "worktree"
    repo.mkdir()
    subprocess.run(["git", "init", "-b", "feature/x", str(repo)], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.email", "t@t.com"], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "config", "user.name", "T"], check=True, capture_output=True)
    (repo / "README.md").write_text("x\n")
    subprocess.run(["git", "-C", str(repo), "add", "README.md"], check=True, capture_output=True)
    subprocess.run(["git", "-C", str(repo), "commit", "-m", "init"], check=True, capture_output=True)

    monkeypatch.chdir(repo)
    code, parsed = run(["check-branch"], capsys)  # bare — no path argument
    assert code == 3
    assert parsed["data"]["on_branch"] is False


def test_check_branch_bare_from_trunk_cwd_is_clean(
    cli_env, checkout: Path, monkeypatch, capsys
):
    monkeypatch.chdir(checkout)
    code, parsed = run(["check-branch"], capsys)  # bare — no path argument
    assert code == 0
    assert parsed["data"]["on_branch"] is True


def test_create_exits_0_on_success(cli_env, capsys):
    code, parsed = run([
            "create", "--title", "Exit test",
            "--type", "Task", "--priority", "P3",
            "--component", "CI", "--effort", "S", "--labels", "release:v1",
    ], capsys)
    assert code == 0


def test_read_not_found_exits_2(cli_env, capsys):
    code, _ = run(["read", "DEMO-888"], capsys)
    assert code == EXIT_NOT_FOUND


def test_cli_honours_sqlite_backend(tmp_path: Path, monkeypatch, capsys):
    db = tmp_path / "tasks.db"
    use_database(monkeypatch, db)

    code, parsed = run([
            "create", "--title", "Sqlite-backed ticket",
            "--type", "Task", "--priority", "P1",
            "--component", "demo-dev", "--effort", "S", "--labels", "release:v1",
    ], capsys)
    assert code == EXIT_OK
    assert parsed["ok"] is True
    created_id = parsed["data"]["id"]
    assert db.exists()

    # The same id is readable back through the same sqlite backend.
    code, parsed = run(["read", created_id], capsys)
    assert code == EXIT_OK
    assert parsed["data"]["title"] == "Sqlite-backed ticket"


@pytest.mark.parametrize("failure", ["open", "read"])
def test_list_archived_read_failure_is_not_partial_success(cli_env, tasks_dir, capsys, monkeypatch, failure):
    import errno
    from sessionbay_tasks import ticket_file

    active = write_ticket_file(tasks_dir, make_ticket(number=1))
    archived = write_ticket_file(tasks_dir, make_ticket(number=2, status=TicketStatus.DONE))
    paths = [active, archived, active.parent, archived.parent, tasks_dir]

    def metadata():
        return [(st.st_dev, st.st_ino, st.st_size, st.st_mtime_ns, st.st_ctime_ns)
                for st in (path.stat() for path in paths)]

    before = metadata()
    original_open = ticket_file.open_own_file
    original_fdopen = os.fdopen
    archived_fd = None

    def open_ticket(path, flags):
        nonlocal archived_fd
        if path == archived and failure == "open":
            raise OSError(errno.EIO, "injected open failure")
        fd = original_open(path, flags)
        if path == archived:
            archived_fd = fd
        return fd

    class FailingRead:
        def __init__(self, stream):
            self.stream = stream

        def __enter__(self):
            return self

        def __exit__(self, *args):
            self.stream.close()

        def read(self):
            raise OSError(errno.EIO, "injected read failure")

    def fdopen(fd, *args, **kwargs):
        stream = original_fdopen(fd, *args, **kwargs)
        return FailingRead(stream) if failure == "read" and fd == archived_fd else stream

    with monkeypatch.context() as patch:
        patch.setattr(ticket_file, "open_own_file", open_ticket)
        patch.setattr(ticket_file.os, "fdopen", fdopen)
        code, result = run(["list", "--include-archived"], capsys)
        assert code == EXIT_ERROR
        assert result["ok"] is False
        assert "data" not in result
    assert metadata() == before
    code, result = run(["list", "--include-archived"], capsys)
    assert code == EXIT_OK
    assert {row["id"] for row in result["data"]} == {"DEMO-001", "DEMO-002"}
    assert metadata() == before
