from __future__ import annotations

import dataclasses
import json
import os
from pathlib import Path

import pytest

from sessionbay_tasks.cli import EXIT_ERROR, EXIT_OK, main
from sessionbay_tasks.ticket_check import EXPECTED_STATUS_BY_DIR
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.model import TICKET_TEMPLATE_PLACEHOLDERS, Ticket, TicketStatus
from sessionbay_tasks.release_evidence import extract_release_evidence_section
from tests.support import (
    MAPPING,
    files_backend,
    make_ticket,
    render_ticket,
    use_board,
    write_ticket_file,
)


def _proof_ticket_with_evidence(
    *,
    number: int = 3,
    title: str = "SIGNIN proof ticket",
    status: TicketStatus = TicketStatus.DONE,
    labels: tuple[str, ...] = ("release:v1", "capability:signin", "role:proof"),
    evidence: str | None = "Shipped in `README.md`.",
) -> Ticket:
    ticket = make_ticket(number=number, title=title, status=status, labels=labels)
    body = render_ticket(ticket)
    if evidence is not None:
        body += f"\n## Release Evidence\n\n{evidence}\n"
    return dataclasses.replace(ticket, body=body)


def _contract(tmp_path: Path, *, capability: str = "signin", outcomes=("DEMO-001",),
              enablers=("DEMO-002",), proof=("DEMO-003",)) -> Path:
    path = tmp_path / "contract.json"
    path.write_text(json.dumps({
        "version": 1,
        "providers": ["nova"], "areas": ["portal"], "capabilities": [capability],
        "roles": ["outcome", "enabler", "proof"],
        "provider_capabilities": {"nova": [capability]},
        "coverage": [{
            "capability": capability,
            "outcomes": list(outcomes), "enablers": list(enablers), "proof": list(proof),
        }],
    }), encoding="utf-8")
    return path


def _mapping(tmp_path: Path, tickets: dict[str, list[str]], name: str = "mapping.json") -> Path:
    path = tmp_path / name
    path.write_text(json.dumps({"version": 1, "tickets": tickets}), encoding="utf-8")
    return path


def test_release_completeness_anchors_carry_titles_for_ok_and_missing_tickets(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, title="SIGNIN outcome ticket", status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    assert result["coverage"] == [{
        "capability": "signin",
        "metadata_complete": False,
        "implementation_complete": False,
        "proof_complete": False,
        "complete": False,  # enabler + proof tickets are missing entirely
        "missing": ["enablers:DEMO-002:missing-ticket", "proof:DEMO-003:missing-ticket"],
        "anchors": [
            {
                "role": "outcome", "ticket_id": "DEMO-001", "title": "SIGNIN outcome ticket",
                "labels_ok": True, "status": "Done", "status_verified": True,
                "terminal_ok": True,
            },
            # A missing ticket makes no status claim, so `status_verified` is
            # False here for the "no file" reason — `status: None` is what
            # separates it from an untrustworthy claim.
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


def test_release_completeness_anchor_title_surfaces_a_content_mismatch_even_when_labels_are_correct(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, title="ACME-ready composite observer-fanout contract",  # unrelated to "signin"
        status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, title="SIGNIN enabler ticket", status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3, title="SIGNIN proof ticket"))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["complete"] is True  # label-presence check cannot see the mismatch
    outcome_anchor = next(a for a in coverage["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["ticket_id"] == "DEMO-001"
    assert outcome_anchor["labels_ok"] is True
    # The title is unconditionally present — this is what makes the mismatch visible.
    assert outcome_anchor["title"] == "ACME-ready composite observer-fanout contract"


_ROLE_NUMBER = {"outcome": 1, "enabler": 2, "proof": 3}


def _write_other_roles_done(tasks_dir: Path, *, exclude_role: str) -> None:
    for other_role, number in _ROLE_NUMBER.items():
        if other_role == exclude_role:
            continue
        if other_role == "proof":
            write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
                number=number, title=f"placeholder {other_role} ticket",
            ))
            continue
        write_ticket_file(tasks_dir, make_ticket(
            number=number, title=f"placeholder {other_role} ticket", status=TicketStatus.DONE,
            labels=("release:v1", "capability:signin", f"role:{other_role}"),
        ))


def _rewrite_status_cell(path: Path, from_status: str, to_status: str) -> None:
    from tests.support import meta_row

    text = path.read_text(encoding="utf-8")
    replaced = text.replace(meta_row("Status", from_status), meta_row("Status", to_status))
    assert replaced != text
    path.write_text(replaced, encoding="utf-8")


def _assert_outcome_status_claim_unverified(coverage: dict, *, parsed_status: str) -> None:
    anchor = next(a for a in coverage["anchors"] if a["role"] == "outcome")
    assert anchor["status"] == parsed_status
    assert anchor["status_verified"] is False
    assert anchor["terminal_ok"] is False


@pytest.mark.parametrize("role", ["outcome", "enabler", "proof"])
@pytest.mark.parametrize("status,expected_reason", [
    (TicketStatus.TODO, "not-done"),
    (TicketStatus.IN_PROGRESS, "not-done"),
    (TicketStatus.FUTURE, "not-done"),
    (TicketStatus.REJECTED, "rejected"),
    (TicketStatus.DONE, None),
])
def test_release_completeness_status_gate_across_all_statuses_and_roles(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
    role: str, status: TicketStatus, expected_reason: str | None,
):
    """All five `TicketStatus` values, crossed with each of the outcome/enabler/
    proof roles: only Done satisfies coverage; Todo/In Progress/Future report
    `not-done`; Rejected reports the distinct `rejected` reason.
    """
    field = {"outcome": "outcomes", "enabler": "enablers", "proof": "proof"}[role]
    number = _ROLE_NUMBER[role]
    ticket_id = f"DEMO-{number:03d}"
    labels = ("release:v1", "capability:signin", f"role:{role}")
    if role == "proof":
        # Give the tested proof anchor valid evidence UNCONDITIONALLY (across
        # every status value) so only the status conjunct varies here — the
        # same isolation the label field already gets by always being correct.
        write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
            number=number, status=status, labels=labels,
        ))
    else:
        write_ticket_file(tasks_dir, make_ticket(number=number, status=status, labels=labels))
    _write_other_roles_done(tasks_dir, exclude_role=role)
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    anchor = next(a for a in coverage["anchors"] if a["role"] == role)
    assert anchor["status"] == status.value
    # Every ticket here carries a well-formed Status cell matching its
    # directory, so the reported status IS the file's own claim — the positive
    # pole of the `status_verified` pin the unverifiable-status tests below
    # hold at False.
    assert anchor["status_verified"] is True
    if expected_reason is None:
        assert coverage["missing"] == []
        assert coverage["complete"] is True
        assert anchor["terminal_ok"] is True
    else:
        assert coverage["missing"] == [f"{field}:{ticket_id}:{expected_reason}"]
        assert coverage["complete"] is False
        assert anchor["terminal_ok"] is False


def test_release_completeness_missing_anchor_status_is_none_not_empty_string(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    outcome_anchor = next(a for a in result["coverage"][0]["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["status"] is None
    assert outcome_anchor["title"] is None
    # `status_verified` is False here for the "no file, no claim" reason, NOT
    # for the "untrustworthy claim" reason — the two stay distinguishable
    # because only this case pairs it with `status: null`.
    assert outcome_anchor["status_verified"] is False
    assert "outcomes:DEMO-001:missing-ticket" in result["coverage"][0]["missing"]

    encoded = json.loads(json.dumps(result))
    encoded_outcome_anchor = next(
        a for a in encoded["coverage"][0]["anchors"] if a["role"] == "outcome"
    )
    assert "status" in encoded_outcome_anchor
    assert encoded_outcome_anchor["status"] is None  # json.dumps emits this as the literal `null`
    assert '"status": null' in json.dumps(result, indent=2)


def test_release_completeness_archived_done_anchor_satisfies_coverage(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """A Done ticket lives under `archived/` (its `to_dir()` target) — archival
    location must not be mistaken for failure. The archived-Done anchor still
    satisfies coverage.
    """
    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    assert path.parent.name == "archived"
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    assert coverage["complete"] is True
    outcome_anchor = next(a for a in coverage["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["status"] == "Done"
    assert outcome_anchor["terminal_ok"] is True


def test_release_completeness_archived_rejected_anchor_does_not_satisfy_coverage(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.REJECTED,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    assert path.parent.name == "archived"  # REJECTED also files under archived/
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:rejected"]
    assert coverage["complete"] is False
    outcome_anchor = next(a for a in coverage["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["status"] == "Rejected"
    assert outcome_anchor["terminal_ok"] is False


def test_release_completeness_archived_missing_status_cell_does_not_satisfy_coverage(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    from tests.support import meta_row

    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    assert path.parent.name == "archived"
    text = path.read_text(encoding="utf-8")
    # Remove the Status row entirely — no cell, not even a malformed one.
    text = text.replace(meta_row("Status", "Done") + "\n", "")
    path.write_text(text, encoding="utf-8")

    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:unverifiable-status"]
    assert coverage["complete"] is False
    # The reported `status` is `archived/`'s synthesized default, NOT the
    # file's word — the file has no Status row at all.
    _assert_outcome_status_claim_unverified(coverage, parsed_status="Done")


def test_release_completeness_archived_malformed_status_cell_does_not_satisfy_coverage(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    assert path.parent.name == "archived"
    _rewrite_status_cell(path, "Done", "Done (PR #55, ...)")

    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:unverifiable-status"]
    assert coverage["complete"] is False
    _assert_outcome_status_claim_unverified(coverage, parsed_status="Done")


@pytest.mark.parametrize("dir_status,dir_name", [
    (TicketStatus.TODO, "todo"),
    (TicketStatus.IN_PROGRESS, "in-progress"),
    (TicketStatus.FUTURE, "future"),
])
def test_release_completeness_done_cell_contradicting_its_directory_does_not_satisfy_coverage(
    tasks_dir: Path, checkout: Path, tmp_path: Path,
    dir_status: TicketStatus, dir_name: str,
):
    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=dir_status,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    assert path.parent.name == dir_name
    _rewrite_status_cell(path, dir_status.value, "Done")

    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:unverifiable-status"]
    assert coverage["complete"] is False
    # Here the cell IS the parsed status ("Done") — it recognizes, so no
    # directory fallback runs — yet the directory contradicts it, so the claim
    # is still not verified. `status_verified` tracks the CONJUNCTION, not
    # merely whether a fallback happened.
    _assert_outcome_status_claim_unverified(coverage, parsed_status="Done")


def test_release_completeness_rejected_cell_contradicting_its_directory_is_unverifiable_not_rejected(
    tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.TODO,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    assert path.parent.name == "todo"
    _rewrite_status_cell(path, "Todo", "Rejected")

    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:unverifiable-status"]
    assert coverage["complete"] is False
    _assert_outcome_status_claim_unverified(coverage, parsed_status="Rejected")


def test_release_completeness_archived_todo_cell_is_unverifiable_not_not_done(
    tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    assert path.parent.name == "archived"
    _rewrite_status_cell(path, "Done", "Todo")

    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:unverifiable-status"]
    assert coverage["complete"] is False
    # "Todo" here is the cell's word, contradicted by `archived/` — unverified
    # in the opposite direction from the cases above, same reported pair.
    _assert_outcome_status_claim_unverified(coverage, parsed_status="Todo")


def test_expected_status_by_dir_speaks_the_recognized_status_vocabulary():
    from tests.support import STATUS_DIRS, status_cell, status_of_cell

    expectations = EXPECTED_STATUS_BY_DIR
    assert set(expectations) == set(STATUS_DIRS)  # every scanned dir has an expectation
    for dir_name, expected in expectations.items():
        for value in expected:
            assert status_cell(value) == value, dir_name
            assert status_of_cell(value) is not None, dir_name


def test_release_completeness_superseded_anchor_reports_rejected_not_rescued_by_replacement(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.REJECTED,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=4, title="Replacement outcome ticket", status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:rejected"]
    assert coverage["complete"] is False
    outcome_anchors = [a for a in coverage["anchors"] if a["role"] == "outcome"]
    assert len(outcome_anchors) == 1
    assert outcome_anchors[0]["ticket_id"] == "DEMO-001"
    assert outcome_anchors[0]["status"] == "Rejected"


def test_release_completeness_multi_anchor_conjunction_one_done_one_not_fails(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """A role's contract entry can list TWO anchors (outcomes/enablers/proof are
    lists). One Done sibling must not rescue another that's still Todo — the
    check is an all-anchors conjunction, not a first-match.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, title="Done outcome", status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=4, title="Todo outcome", status=TicketStatus.TODO,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path, outcomes=("DEMO-001", "DEMO-004"))

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-004:not-done"]
    assert coverage["complete"] is False  # the Done sibling doesn't rescue the Todo one
    outcome_anchors_by_id = {
        a["ticket_id"]: a for a in coverage["anchors"] if a["role"] == "outcome"
    }
    assert outcome_anchors_by_id["DEMO-001"]["terminal_ok"] is True
    assert outcome_anchors_by_id["DEMO-004"]["terminal_ok"] is False


def test_release_completeness_mislabelled_and_not_done_anchor_reports_both_reasons(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """An anchor that is both mislabelled AND not Done must report both reasons
    — neither check may short-circuit the other.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.TODO,
        labels=("release:v1",),  # missing capability:signin and role:outcome labels
    ))
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == [
        "outcomes:DEMO-001:missing-required-labels",
        "outcomes:DEMO-001:not-done",
    ]
    outcome_anchor = next(a for a in coverage["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["labels_ok"] is False
    assert outcome_anchor["terminal_ok"] is False
    assert outcome_anchor["status"] == "Todo"


def test_release_completeness_mislabelled_and_rejected_anchor_reports_both_reasons(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """Same as above but with Rejected — the label reason and the `rejected`
    reason (not `not-done`) must both surface, still un-masked.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.REJECTED,
        labels=("release:v1",),
    ))
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == [
        "outcomes:DEMO-001:missing-required-labels",
        "outcomes:DEMO-001:rejected",
    ]
    outcome_anchor = next(a for a in coverage["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["labels_ok"] is False
    assert outcome_anchor["terminal_ok"] is False
    assert outcome_anchor["status"] == "Rejected"


def test_release_completeness_mislabelled_done_anchor_still_reports_the_label_reason(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1",),  # missing capability:signin and role:outcome labels
    ))
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:missing-required-labels"]
    assert coverage["complete"] is False
    outcome_anchor = next(a for a in coverage["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["labels_ok"] is False
    assert outcome_anchor["terminal_ok"] is True
    assert outcome_anchor["status"] == "Done"


def test_release_completeness_proof_anchor_valid_evidence_in_tree_path_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence="Shipped in `README.md`."))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    assert coverage["complete"] is True
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


def test_release_completeness_proof_anchor_explicit_relative_in_tree_path_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """The same strongest kind written with an explicit `./` prefix. Rejecting
    out-of-tree prefixes must not cost this ordinary in-tree spelling.
    """
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence="Shipped in ./README.md."))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


@pytest.mark.parametrize("evidence", [
    "Shipped in ../README.md.",
    "Shipped in docs/../../README.md.",
])
def test_release_completeness_proof_anchor_escaping_relative_path_is_rejected(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, evidence: str,
):
    (tmp_path / "README.md").write_text("outside the checkout\n")
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=evidence))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_absolute_out_of_tree_path_is_rejected(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """An absolute path to a real file outside the checkout is not the in-tree
    kind either — and it is the sharper case, since joining an absolute path
    onto the checkout root discards the root altogether.
    """
    outside = tmp_path / "outside-evidence.md"
    outside.write_text("outside the checkout\n")
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=f"Shipped in {outside}."))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


@pytest.mark.parametrize("make_evidence", [
    pytest.param(lambda d: "See https://example.invalid/result#README.md for it.",
                 id="url-fragment"),
    pytest.param(lambda d: "Run at https://evil.example/x?p=docs/tasks/README.md now.",
                 id="url-query-string"),
    pytest.param(lambda d: "Proof at https://example.invalid/a+README.md today.",
                 id="plus-joined"),
    pytest.param(lambda d: "Verified against /tmp/foo@docs/tasks/README.md only.",
                 id="at-joined"),
    pytest.param(lambda d: "Verified against evil.example@docs/tasks/README.md only.",
                 id="at-joined-relative"),
    pytest.param(lambda d: "Evidence at ädocs/tasks/README.md.",
                 id="non-ascii-prefix"),
    pytest.param(lambda d: "Shipped in https://e.invalid/a(README.md), as promised.",
                 id="paren-joined-url"),
    pytest.param(lambda d: f"Evidence at file://{d}/README.md.", id="file-url"),
    pytest.param(lambda d: "Evidence at README.md:12.", id="path-with-line-suffix"),
])
def test_release_completeness_proof_anchor_reference_inside_a_larger_token_is_rejected(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, make_evidence,
):
    (checkout / "docs" / "tasks").mkdir(parents=True)
    (checkout / "docs" / "tasks" / "README.md").write_text("in-tree\n")
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence=make_evidence(checkout),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


@pytest.mark.parametrize("make_evidence", [
    pytest.param(lambda d: "Shipped in `README.md`.", id="backticked"),
    pytest.param(lambda d: "Shipped in (README.md), as promised.",
                 id="parenthesised-trailing-comma"),
    pytest.param(lambda d: 'Shipped in "README.md".', id="quoted"),
    pytest.param(lambda d: "Shipped in **README.md**.", id="bold"),
    pytest.param(lambda d: "Shipped in .ai/../README.md.", id="walk-out-and-back"),
    pytest.param(lambda d: "Proof:\nREADME.md\nend.", id="own-line"),
    pytest.param(lambda d: f"Shipped in {d}/README.md.", id="absolute-in-tree"),
    pytest.param(lambda d: f"Shipped in `{d}/README.md`.", id="absolute-in-tree-backticked"),
])
def test_release_completeness_proof_anchor_reference_wrapped_in_prose_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, make_evidence,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence=make_evidence(checkout),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


def test_release_completeness_proof_anchor_in_tree_path_with_at_sign_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    unit = checkout / "deploy" / "agentd" / "agentd@.service"
    unit.parent.mkdir(parents=True)
    unit.write_text("[Unit]\n")
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence="Shipped as `deploy/agentd/agentd@.service`.",
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


def test_release_completeness_proof_anchor_bare_prose_word_naming_a_directory_is_rejected(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    (checkout / "docs").mkdir()
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence="See the docs; it works.",
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_unnameable_path_token_is_rejected_not_raised(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence=f"Verified against {'n' * 300}.md today.",
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_valid_evidence_demo_id_reference_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence="Proven by DEMO-001, its outcome ticket.",
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


def test_release_completeness_proof_anchor_demo_id_reference_must_resolve_in_corpus(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence="See DEMO-999 for details.",
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_self_citation_of_own_id_is_rejected(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence="DEMO-003 shipped the restore flow.",
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_valid_evidence_commit_sha_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """The weakest reference kind: a commit sha — PATTERN-MATCHED ONLY, never
    resolved against anything (there is nothing to resolve it against
    offline), yet still accepted per the per-kind strength table.
    """
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence="Landed in commit a1b2c3d4e5f6.",
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


@pytest.mark.parametrize("evidence", [
    "Verified on 20260801 during the release cut.",
    "Ran 12345678 iterations manually; works.",
    "The behaviour was defaced in review; nothing else.",
    "Reviewed by Sasha 20260801 before the cut.",
    "The megahash 20260801 was recomputed.",
    "A precommit 20260801 check ran.",
])
def test_release_completeness_proof_anchor_commit_sha_lookalikes_are_rejected(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, evidence: str,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=evidence))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_sha_context_sees_whole_preceding_text(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    evidence = "\n".join(
        f"A precommit{' ' * gap}20260801 check ran." for gap in (1, 6, 12, 18, 24)
    )
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=evidence))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


@pytest.mark.parametrize("evidence", [
    "Landed in commit 1234567.",
    "See sha: fedcafe for the change.",
])
def test_release_completeness_proof_anchor_context_introduced_single_class_sha_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, evidence: str,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=evidence))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


@pytest.mark.parametrize("evidence", [
    pytest.param("See https://github.com/example/demo/pull/42 for the merged PR.",
                 id="bare"),
    pytest.param("See https://github.com/example/demo/pull/42. It is merged.",
                 id="sentence-final"),
    pytest.param("See (https://github.com/example/demo/pull/42), merged.",
                 id="parenthesised"),
    pytest.param("Diff at https://github.com/example/demo/pull/42/files today.",
                 id="deeper-path"),
    pytest.param("Discussed at https://github.com/example/demo/pull/42#issuecomment-9 too.",
                 id="fragment"),
    pytest.param("Review at https://github.com/example/demo/pull/42?diff=split now.",
                 id="query-string"),
    pytest.param("Merged via https://gitlab.example/group/proj/-/merge_requests/7 last week.",
                 id="gitlab-merge-request"),
])
def test_release_completeness_proof_anchor_valid_evidence_pr_url_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, evidence: str,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=evidence))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


@pytest.mark.parametrize("evidence", [
    pytest.param("Planned in https://example.invalid/docs/pull/2024-plan.md, see it.",
                 id="doc-url-whose-path-contains-pull"),
    pytest.param("Merged in https://github.com/example/demo/pull/42garbage, done.",
                 id="id-joined-to-more-characters"),
    pytest.param("Merged, see-also-https://github.com/example/demo/pull/1 for it.",
                 id="url-inside-a-compound-token"),
])
def test_release_completeness_proof_anchor_pr_url_lookalikes_are_rejected(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, evidence: str,
):
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=evidence))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_missing_evidence_section_is_incomplete(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """`taskctl create` never pre-emits `## Release Evidence` — a fresh proof
    anchor legitimately fails this check until someone writes real evidence.
    """
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=None))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    assert coverage["complete"] is False
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_fenced_template_is_not_a_section(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    ticket = _proof_ticket_with_evidence(evidence=None)
    quoted_template = (
        "\n## Implementation Notes\n\nThe body template ends with:\n\n"
        "```markdown\n## Release Evidence\n\nShipped in `README.md`.\n```\n"
    )
    write_ticket_file(tasks_dir, dataclasses.replace(
        ticket, body=ticket.body + quoted_template,
    ))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_nested_fence_opener_does_not_end_the_block(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    ticket = _proof_ticket_with_evidence(evidence=None)
    quoted_doc = (
        "\n## Implementation Notes\n\nThe convention documents the template as:\n\n"
        "```text\n```markdown\n## Release Evidence\n\nShipped in `README.md`.\n```\n"
    )
    write_ticket_file(tasks_dir, dataclasses.replace(
        ticket, body=ticket.body + quoted_doc,
    ))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_fence_inside_the_section_does_not_end_it(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=(
        "The heading it lands under is:\n\n```\n## Release Evidence\n```\n\n"
        "Shipped in `README.md`."
    )))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


def test_release_completeness_proof_anchor_reference_inside_a_fenced_transcript_passes(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=(
        "Confirmed against the checked-in spec:\n\n```\n$ ls README.md\n```"
    )))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is True


@pytest.mark.parametrize("placeholder", list(TICKET_TEMPLATE_PLACEHOLDERS))
def test_release_completeness_proof_anchor_placeholder_only_section_is_incomplete(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, placeholder: str,
):
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=placeholder))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_prose_with_no_reference_is_incomplete(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        evidence="Tested manually, works great.",
    ))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:missing-release-evidence"]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_proof_anchor_not_done_still_reports_status_reason(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """Status and evidence are conjunctive: a Todo proof anchor with a VALID
    evidence section still reports its status reason — evidence never masks
    (or is masked by) the existing status check.
    """
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(status=TicketStatus.TODO))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-003:not-done"]
    assert coverage["complete"] is False
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["terminal_ok"] is False
    assert proof_anchor["evidence_ok"] is True  # the evidence itself is genuinely fine


def test_release_completeness_proof_anchor_not_done_and_missing_evidence_reports_both_reasons(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """The other direction: neither check may short-circuit the other, so a
    Todo proof anchor with NO evidence section reports both reasons.
    """
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        status=TicketStatus.TODO, evidence=None,
    ))
    _write_other_roles_done(tasks_dir, exclude_role="proof")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == [
        "proof:DEMO-003:not-done",
        "proof:DEMO-003:missing-release-evidence",
    ]
    proof_anchor = next(a for a in coverage["anchors"] if a["role"] == "proof")
    assert proof_anchor["terminal_ok"] is False
    assert proof_anchor["evidence_ok"] is False


def test_release_completeness_outcome_and_enabler_anchors_are_unaffected_by_evidence_rule(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """An outcome/enabler anchor carries no evidence requirement at all — a
    Done, correctly-labelled ticket with NO `## Release Evidence` section
    (the ordinary case) still satisfies coverage.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence())
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["missing"] == []
    assert coverage["complete"] is True


def test_release_completeness_evidence_ok_key_present_only_for_proof_anchor_in_json(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """Wire-contract pin: an outcome/enabler anchor's SERIALIZED dict has no
    `evidence_ok` key at all — never `False`, which would misreport "checked,
    absent" — while a proof anchor's dict always carries a real boolean.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence())
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)
    encoded = json.loads(json.dumps(result))

    anchors_by_role = {a["role"]: a for a in encoded["coverage"][0]["anchors"]}
    assert "evidence_ok" not in anchors_by_role["outcome"]
    assert "evidence_ok" not in anchors_by_role["enabler"]
    assert "evidence_ok" in anchors_by_role["proof"]
    assert anchors_by_role["proof"]["evidence_ok"] is True
    assert isinstance(anchors_by_role["proof"]["evidence_ok"], bool)


def _fully_satisfied_signin_ticket_files(tasks_dir: Path) -> None:
    """Write a Done, correctly-labelled, evidenced outcome+enabler+proof set —
    every axis true — so each axis test below can flip exactly ONE anchor away
    from this baseline and attribute the resulting axis failure to it alone.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence())


def test_release_completeness_all_three_axes_true_when_fully_satisfied(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _fully_satisfied_signin_ticket_files(tasks_dir)
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    result = backend.release_completeness(contract)

    coverage = result["coverage"][0]
    assert coverage["metadata_complete"] is True
    assert coverage["implementation_complete"] is True
    assert coverage["proof_complete"] is True
    assert coverage["complete"] is True
    assert result["metadata_complete"] is True
    assert result["implementation_complete"] is True
    assert result["proof_complete"] is True
    assert result["ok"] is True


def test_release_completeness_metadata_complete_false_from_a_missing_label_alone(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """Every anchor Done and evidenced, but the outcome anchor is missing
    `capability:signin` — ONLY metadata_complete goes false; implementation_complete
    and proof_complete, which never look at labels, stay true.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "role:outcome"),  # capability:signin omitted
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence())
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    coverage = backend.release_completeness(contract)["coverage"][0]

    assert coverage["metadata_complete"] is False
    assert coverage["implementation_complete"] is True
    assert coverage["proof_complete"] is True
    assert coverage["complete"] is False


def test_release_completeness_implementation_complete_false_when_enabler_not_done(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """Correctly labelled throughout, but the enabler is Todo — ONLY
    implementation_complete goes false; metadata_complete (labels are fine)
    and proof_complete (the proof anchor is untouched) stay true.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.TODO,
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence())
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    coverage = backend.release_completeness(contract)["coverage"][0]

    assert coverage["metadata_complete"] is True
    assert coverage["implementation_complete"] is False
    assert coverage["proof_complete"] is True
    assert coverage["complete"] is False


def test_release_completeness_proof_complete_false_when_evidence_missing(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    """Every anchor Done and correctly labelled, but the proof anchor carries
    no `## Release Evidence` section — ONLY proof_complete goes false.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(evidence=None))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    coverage = backend.release_completeness(contract)["coverage"][0]

    assert coverage["metadata_complete"] is True
    assert coverage["implementation_complete"] is True
    assert coverage["proof_complete"] is False
    assert coverage["complete"] is False


def test_release_completeness_top_level_axes_conjoin_across_capabilities(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    _fully_satisfied_signin_ticket_files(tasks_dir)
    write_ticket_file(tasks_dir, make_ticket(
        number=4, status=TicketStatus.DONE,
        labels=("release:v1", "role:outcome"),  # capability:auth omitted
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=5, status=TicketStatus.DONE,
        labels=("release:v1", "capability:auth", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(
        number=6, labels=("release:v1", "capability:auth", "role:proof"),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path, capability="signin")
    # Extend the contract with a second capability sharing the same corpus.
    raw = json.loads(contract.read_text(encoding="utf-8"))
    raw["capabilities"].append("auth")
    raw["provider_capabilities"]["nova"].append("auth")
    raw["coverage"].append({
        "capability": "auth", "outcomes": ["DEMO-004"], "enablers": ["DEMO-005"], "proof": ["DEMO-006"],
    })
    contract.write_text(json.dumps(raw), encoding="utf-8")

    result = backend.release_completeness(contract)

    by_capability = {c["capability"]: c for c in result["coverage"]}
    assert by_capability["signin"]["metadata_complete"] is True
    assert by_capability["signin"]["complete"] is True
    assert by_capability["auth"]["metadata_complete"] is False
    assert by_capability["auth"]["complete"] is False
    # The AGGREGATE is a conjunction over every capability, so one failing
    # capability makes the top-level axis false too.
    assert result["metadata_complete"] is False
    assert result["implementation_complete"] is True
    assert result["proof_complete"] is True


def test_extract_release_evidence_section_stops_at_the_next_h2_heading():
    body = (
        "# DEMO-003: x\n\n## Description\n\nDesc.\n\n"
        "## Release Evidence\n\nSee `README.md`.\n\n"
        "## Test Plan\n\n_(if applicable)_\n"
    )
    section = extract_release_evidence_section(body)
    assert section is not None
    assert section.strip() == "See `README.md`."


def test_extract_release_evidence_section_runs_to_end_of_body_when_last():
    body = "# DEMO-003: x\n\n## Description\n\nDesc.\n\n## Release Evidence\n\nSee `README.md`.\n"
    section = extract_release_evidence_section(body)
    assert section is not None
    assert section.strip() == "See `README.md`."


def test_extract_release_evidence_section_heading_is_case_insensitive():
    body = "## release evidence\n\nSee `README.md`.\n\n## Next Section\n\nmore\n"
    section = extract_release_evidence_section(body)
    assert section is not None
    assert section.strip() == "See `README.md`."


def test_extract_release_evidence_section_tolerates_trailing_heading_whitespace():
    body = "## Release Evidence   \n\nSee `README.md`.\n\n## Next Section\n\nmore\n"
    section = extract_release_evidence_section(body)
    assert section is not None
    assert section.strip() == "See `README.md`."


def test_extract_release_evidence_section_not_terminated_by_a_deeper_subheading():
    body = (
        "## Release Evidence\n\n### Detail\n\nSee `README.md`.\n\n"
        "## Next Section\n\nmore\n"
    )
    section = extract_release_evidence_section(body)
    assert section is not None
    assert "See `README.md`." in section
    assert "more" not in section


def test_extract_release_evidence_section_returns_none_when_heading_absent():
    body = "## Description\n\nno evidence heading anywhere in this body\n"
    assert extract_release_evidence_section(body) is None


def test_release_readiness_report_regression_fixture_correctly_labelled_but_all_todo_still_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, title="SIGNIN outcome ticket, correctly labelled, still Todo",
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, title="SIGNIN enabler ticket, correctly labelled, still Todo",
        labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    # No `## Release Evidence` section either — genuinely nothing shipped yet.
    write_ticket_file(tasks_dir, make_ticket(
        number=3, title="SIGNIN proof ticket, correctly labelled, still Todo",
        labels=("release:v1", "capability:signin", "role:proof"),
    ))
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    coverage = report["completeness"]["coverage"][0]
    assert coverage["metadata_complete"] is True
    assert coverage["implementation_complete"] is False
    assert coverage["proof_complete"] is False
    assert coverage["complete"] is False
    assert coverage["missing"] == [
        "outcomes:DEMO-001:not-done",
        "enablers:DEMO-002:not-done",
        "proof:DEMO-003:not-done",
        "proof:DEMO-003:missing-release-evidence",
    ]
    assert report["incomplete_capabilities"] == ["signin"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_groups_ticket_ids_by_provider_capability_role(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, title="SIGNIN outcome ticket", status=TicketStatus.DONE,
        labels=("release:v1", "provider:nova", "area:portal", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, title="SIGNIN enabler ticket", status=TicketStatus.DONE,
        labels=("release:v1", "provider:nova", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3, title="SIGNIN proof ticket"))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract)

    assert report["by_provider"] == {"nova": ["DEMO-001", "DEMO-002"]}
    assert report["by_capability"] == {"signin": ["DEMO-001", "DEMO-002", "DEMO-003"]}
    assert report["by_role"] == {"outcome": ["DEMO-001"], "enabler": ["DEMO-002"], "proof": ["DEMO-003"]}
    assert report["rollup"]["total"] == 3
    assert report["corpus_drift"] is None  # no --mapping supplied
    assert report["incomplete_capabilities"] == []
    assert report["untriaged_zero"] is True
    assert report["anchors_reviewed"] is False
    assert report["ready_for_v1_cut"] is False

    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)
    assert report["ready_for_v1_cut"] is True


def test_release_readiness_report_axis_groupings_normalize_identically_to_rollup(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, title="Underscore-labelled ticket",
        labels=("release:v1", "provider:builtin_host", "capability:auto_export", "role:enabler"),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract)

    # Every axis-grouping key set matches its rollup counterpart exactly — not just
    # each individually normalizing "correctly" in isolation, but agreeing with each
    # other inside the SAME report.
    assert set(report["by_provider"]) == set(report["rollup"]["by_provider"])
    assert set(report["by_capability"]) == set(report["rollup"]["by_capability"])
    assert set(report["by_role"]) == set(report["rollup"]["by_role"])

    # And both sides normalize the underscore form to the same hyphenated key.
    assert report["by_provider"] == {"builtin-host": ["DEMO-001"]}
    assert report["rollup"]["by_provider"] == {"builtin-host": 1}
    assert report["by_capability"]["auto-export"] == ["DEMO-001"]
    assert report["rollup"]["by_capability"]["auto-export"] == 1
    assert report["by_role"] == {"enabler": ["DEMO-001"]}
    assert report["rollup"]["by_role"] == {"enabler": 1}


def test_release_readiness_report_includes_area_grouping(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    """`by_area` is a declared taxonomy axis (`_TAXONOMY_AXES`) alongside
    provider/capability/role; omitting it from the ticket-id groupings forces a
    separate query for the one axis the report otherwise covers only as a count
    in `rollup["by_area"]`.
    """
    write_ticket_file(tasks_dir, make_ticket(
        number=1, title="Area-labelled ticket",
        labels=("release:v1", "area:portal", "capability:signin", "role:outcome"),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract)

    assert report["by_area"] == {"portal": ["DEMO-001"]}
    assert set(report["by_area"]) == set(report["rollup"]["by_area"])


def test_release_readiness_report_noncanonical_file_blocks_the_cut(
    tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=3, labels=("release:v1", "capability:signin", "role:proof"),
    ))
    (tasks_dir / "todo" / "junk.md").write_text("not a canonical ticket file", encoding="utf-8")
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert report["physical_corpus_errors"] == ["todo/junk.md: noncanonical or unparseable task file"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_dangling_depends_on_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, labels=("release:v1", "capability:signin", "role:outcome"),
        depends_on=("DEMO-999",),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=3, labels=("release:v1", "capability:signin", "role:proof"),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert report["corpus_integrity_errors"] == ["DEMO-001: depends on DEMO-999 which doesn't exist"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_ticket_field_filename_mismatch_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    from tests.support import meta_row

    path = write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    text = path.read_text(encoding="utf-8")
    corrupted = text.replace(meta_row("Ticket", "DEMO-001"), meta_row("Ticket", "DEMO-002"))
    assert corrupted != text
    path.write_text(corrupted, encoding="utf-8")
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {f"DEMO-{n:03d}": [] for n in range(1, 4)})

    completeness = backend.release_completeness(contract)
    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    # The false-confident pass this gap describes: label-presence-only
    # coverage reports the anchor satisfied.
    assert completeness["coverage"][0]["complete"] is True
    # But the files-only disagreement check now blocks the readiness verdict.
    assert any(
        "Ticket field 'DEMO-002' doesn't match filename ID" in error
        for error in report["corpus_integrity_errors"]
    )
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_inline_legacy_labels_conflict_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    ticket = make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:untriaged",),
    )
    path = write_ticket_file(tasks_dir, ticket)
    body = path.read_text(encoding="utf-8")
    inline_header = "**Labels:** release:v1, capability:signin, role:outcome\n\n"
    body = body.replace("## Description", inline_header + "## Description", 1)
    path.write_text(body, encoding="utf-8")
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {f"DEMO-{n:03d}": [] for n in range(1, 4)})

    completeness = backend.release_completeness(contract)
    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    # The inline header's labels win at read time, so the anchor's own labels_ok
    # is (false-confidently) satisfied.
    outcome_anchor = next(a for a in completeness["coverage"][0]["anchors"] if a["role"] == "outcome")
    assert outcome_anchor["labels_ok"] is True
    assert completeness["coverage"][0]["complete"] is True
    # But the disagreement between the table and the inline header now blocks
    # the readiness verdict.
    assert any(
        "inline legacy Labels" in error and "conflicts with metadata table value" in error
        for error in report["corpus_integrity_errors"]
    )
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_inline_legacy_depends_on_conflict_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    ticket = make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
        depends_on=("DEMO-999",),
    )
    path = write_ticket_file(tasks_dir, ticket)
    body = path.read_text(encoding="utf-8")
    inline_header = "**Depends on:** DEMO-002\n\n"
    body = body.replace("## Description", inline_header + "## Description", 1)
    path.write_text(body, encoding="utf-8")
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {f"DEMO-{n:03d}": [] for n in range(1, 4)})

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    assert not any(
        "depends on DEMO-999" in error for error in report["corpus_integrity_errors"]
        if "inline legacy" not in error
    )
    # The files-only disagreement check catches it instead.
    assert any(
        "inline legacy Depends On" in error and "conflicts with metadata table value" in error
        for error in report["corpus_integrity_errors"]
    )
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_orphaned_ticket_shaped_file_blocks_the_cut(
    tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE,
        labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    # Outside every status directory (todo/in-progress/future/archived), so
    # the normal corpus scan never sees it — only `_outside_status_ticket_errors`
    # does.
    (tasks_dir / "DEMO-777-loose-ticket.md").write_text(
        "# DEMO-777: Loose ticket\n\n| Ticket | DEMO-777 |\n", encoding="utf-8"
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {f"DEMO-{n:03d}": [] for n in range(1, 4)})

    completeness = backend.release_completeness(contract)
    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    # The false-confident pass this gap describes: the completeness layer
    # never scans outside status directories, so it reports `signin` satisfied.
    assert completeness["coverage"][0]["complete"] is True
    # But the orphaned-file check now blocks the readiness verdict.
    assert any(
        "ticket-shaped file outside a status directory" in error
        for error in report["corpus_integrity_errors"]
    )
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_duplicate_ticket_id_blocks_the_cut(
    tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=3, labels=("release:v1", "capability:signin", "role:proof"),
    ))
    duplicate = make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome"))
    write_ticket_file(tasks_dir, dataclasses.replace(duplicate, status=TicketStatus.IN_PROGRESS))
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert "DEMO-001: duplicate ticket id" in report["corpus_integrity_errors"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_legacy_ticket_with_no_release_label_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    # A pre-enforcement legacy ticket that carries NO release label at all (not even
    # release:untriaged) is invisible to release_completeness's untriaged list (which
    # only matches the literal release:untriaged label) — but it must still block
    # ready_for_v1_cut, since it would fail `validate --release-enforcement strict`.
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    write_ticket_file(tasks_dir, make_ticket(number=2, labels=("release:v1", "capability:signin", "role:enabler")))
    write_ticket_file(tasks_dir, make_ticket(number=3, labels=("release:v1", "capability:signin", "role:proof")))
    write_ticket_file(tasks_dir, make_ticket(number=4, labels=()))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert report["untriaged_zero"] is True  # release_completeness's own check is unaware
    assert report["release_label_errors"] == ["DEMO-004: exactly one release label is required; found 0"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_duplicate_release_label_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    # The cardinality-invalid MIRROR of the found-0 case above: a ticket carrying
    # TWO release labels (release:v1 AND release:pre-v1) is exactly as invalid as
    # carrying none, and `validate_ticket_labels` reports a distinct "found 2"
    # message — pin that this different STRICT-mode error also blocks the cut, not
    # only the found-0 one.
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    write_ticket_file(tasks_dir, make_ticket(number=4, labels=("release:v1", "release:pre-v1")))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert report["release_label_errors"] == ["DEMO-004: exactly one release label is required; found 2"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_invalid_taxonomy_label_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    # A ticket carries release:v1 (cardinality-valid) plus a taxonomy-axis label the
    # contract's declared vocabulary doesn't recognize (provider:typo — the contract
    # only declares "nova"). Coverage/untriaged/drift can all pass since this ticket
    # isn't a coverage anchor, but the corpus still violates the contract's required
    # vocabulary, so the cut must stay blocked.
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    write_ticket_file(tasks_dir, make_ticket(number=4, labels=("release:v1", "provider:typo")))
    mapping = _mapping(tmp_path, {f"DEMO-{n:03d}": [] for n in range(1, 5)})
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    assert report["incomplete_capabilities"] == []
    assert report["untriaged_zero"] is True
    assert report["corpus_integrity_errors"] == []
    assert len(report["release_label_errors"]) == 1
    assert report["release_label_errors"][0].startswith("DEMO-004:")
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_reports_a_label_violation_in_exactly_one_bucket(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    write_ticket_file(tasks_dir, make_ticket(number=4, labels=("release:v1", "release:pre-v1")))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    duplicate_error = "DEMO-004: exactly one release label is required; found 2"
    assert report["release_label_errors"] == [duplicate_error]
    # The whole point of the fix: the SAME string must not also appear in
    # corpus_integrity_errors, or the CLI/operator sees one violation counted
    # twice.
    assert duplicate_error not in report["corpus_integrity_errors"]
    assert report["corpus_integrity_errors"] == []
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_label_scoping_keeps_the_same_ticket_corpus_errors(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
        depends_on=("DEMO-999",),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    write_ticket_file(tasks_dir, make_ticket(
        number=4, labels=("release:v1", "release:pre-v1"), depends_on=("DEMO-999",),
    ))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    duplicate_error = "DEMO-004: exactly one release label is required; found 2"
    assert report["release_label_errors"] == [duplicate_error]
    # Both dangling-dep errors survive — the one on a label-clean ticket AND the
    # one on the SAME ticket as the label violation (sorted: scan order across
    # status directories is not part of this contract).
    assert sorted(report["corpus_integrity_errors"]) == [
        "DEMO-001: depends on DEMO-999 which doesn't exist",
        "DEMO-004: depends on DEMO-999 which doesn't exist",
    ]
    # ...while the label error is owned solely by release_label_errors.
    assert duplicate_error not in report["corpus_integrity_errors"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_reports_a_missing_metadata_row_exactly_once(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    from tests.support import meta_row

    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    path = write_ticket_file(tasks_dir, make_ticket(
        number=4, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    text = path.read_text(encoding="utf-8")
    created_row = meta_row("Created", "2026-06-27")
    assert created_row in text, "test setup: Created row not found to delete"
    path.write_text(text.replace(created_row + "\n", "", 1), encoding="utf-8")

    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert [e for e in report["corpus_integrity_errors"] if "required field" in e] == [
        "DEMO-004: missing required field 'Created'"
    ], report["corpus_integrity_errors"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_flags_a_present_but_blank_required_row(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    from tests.support import meta_row

    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    path = write_ticket_file(tasks_dir, make_ticket(
        number=4, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    text = path.read_text(encoding="utf-8")
    created_row = meta_row("Created", "2026-06-27")
    assert created_row in text, "test setup: Created row not found to blank"
    path.write_text(text.replace(created_row, meta_row("Created", ""), 1), encoding="utf-8")

    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert [e for e in report["corpus_integrity_errors"] if "required field" in e] == [
        "DEMO-004: missing required field 'Created'"
    ], report["corpus_integrity_errors"]
    assert report["ready_for_v1_cut"] is False


@pytest.mark.parametrize("placeholder", ["-", "_", "(platform)"])
def test_release_readiness_report_flags_a_required_row_that_canonicalizes_to_empty(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, placeholder: str
):
    from tests.support import meta_row
    from tests.support import normalize_component

    assert normalize_component(placeholder) == "", "test setup: value must canonicalize away"

    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    path = write_ticket_file(tasks_dir, make_ticket(
        number=4, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    text = path.read_text(encoding="utf-8")
    component_row = meta_row("Component", "Testing")
    assert component_row in text, "test setup: Component row not found to replace"
    path.write_text(
        text.replace(component_row, meta_row("Component", placeholder), 1), encoding="utf-8"
    )

    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    # Reported ONCE, under the raw-row spelling only — never also as the generic
    # layer's lowercase 'component'.
    assert [e for e in report["corpus_integrity_errors"] if "required field" in e] == [
        "DEMO-004: missing required field 'Component'"
    ], report["corpus_integrity_errors"]
    assert report["ready_for_v1_cut"] is False


def test_cli_release_readiness_report_human_output_does_not_double_count_label_error(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    write_ticket_file(tasks_dir, make_ticket(number=4, labels=("release:v1", "release:pre-v1")))
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {f"DEMO-{n:03d}": [] for n in range(1, 5)})

    code = main([
        "release-readiness-report", "--contract", str(contract), "--mapping", str(mapping),
        "--anchors-reviewed",
    ])
    out = capsys.readouterr().out

    assert code == EXIT_ERROR
    assert "NOT READY" in out
    assert "Release label errors: 1" in out
    assert "Corpus integrity" not in out


def test_release_readiness_report_uncovered_capability_and_untriaged_block_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert report["incomplete_capabilities"] == ["signin"]
    assert report["ready_for_v1_cut"] is False

    # Now add an untriaged record on top of full coverage: untriaged alone must
    # also block the cut even when every coverage relation resolves.
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    write_ticket_file(tasks_dir, make_ticket(number=4, labels=("release:untriaged",)))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    report = backend.release_readiness_report(contract, anchors_reviewed=True)

    assert report["incomplete_capabilities"] == []
    assert report["untriaged_zero"] is False
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_stale_coverage_reference_nonexistent_id_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": []})
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path, proof=("DEMO-999",))

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    coverage = report["completeness"]["coverage"][0]
    assert coverage["missing"] == ["proof:DEMO-999:missing-ticket"]
    assert report["incomplete_capabilities"] == ["signin"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_stale_coverage_reference_rejected_id_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.REJECTED, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    coverage = report["completeness"]["coverage"][0]
    assert coverage["missing"] == ["outcomes:DEMO-001:rejected"]
    assert report["incomplete_capabilities"] == ["signin"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_corpus_drift_reports_unmapped_and_removed_ids(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    write_ticket_file(tasks_dir, make_ticket(number=2, labels=("release:v1", "capability:signin", "role:enabler")))
    write_ticket_file(tasks_dir, make_ticket(number=3, labels=("release:v1", "capability:signin", "role:proof")))
    mapping = _mapping(tmp_path, {"DEMO-001": ["release:v1"], "DEMO-999": ["release:pre-v1"]})
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    assert report["corpus_drift"] == {
        "mapping": str(mapping),
        "mapping_ticket_count": 2,
        "scanned_ticket_count": 3,
        "unmapped_ticket_ids": ["DEMO-002", "DEMO-003"],
        "mapping_ids_missing_from_corpus": ["DEMO-999"],
    }
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_uncomputed_drift_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, anchors_reviewed=True)  # no mapping_path

    assert report["corpus_drift"] is None
    assert report["incomplete_capabilities"] == []
    assert report["ready_for_v1_cut"] is False

    # Supplying a clean mapping (drift genuinely computed) flips it to ready.
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    ready = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)
    assert ready["corpus_drift"] is not None
    assert ready["ready_for_v1_cut"] is True


def test_capability_less_contract_is_rejected_instead_of_vacuously_complete(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch,
):
    contract = tmp_path / "empty-contract.json"
    contract.write_text(json.dumps({
        "version": 1,
        "providers": [], "areas": [], "capabilities": [], "roles": [],
        "provider_capabilities": {},
        "coverage": [],
    }), encoding="utf-8")
    mapping = _mapping(tmp_path, {})
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")

    with pytest.raises(ValueError, match="must declare at least one capability"):
        backend.release_completeness(contract)
    with pytest.raises(ValueError, match="must declare at least one capability"):
        backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    # The CLI surfaces the refusal as a non-zero exit, never a ready verdict.

    use_board(monkeypatch, tasks_dir, checkout)
    assert main([
        "release-readiness-report", "--contract", str(contract),
        "--mapping", str(mapping), "--anchors-reviewed",
    ]) == EXIT_ERROR


def test_release_readiness_report_anchors_reviewed_cannot_flip_verdict_while_incomplete(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path,
):
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.TODO, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    without_attestation = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=False)
    with_attestation = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    assert without_attestation["incomplete_capabilities"] == ["signin"]
    assert without_attestation["ready_for_v1_cut"] is False
    assert with_attestation["incomplete_capabilities"] == ["signin"]
    assert with_attestation["anchors_reviewed"] is True
    assert with_attestation["ready_for_v1_cut"] is False


def test_release_readiness_report_missing_from_corpus_alone_blocks_the_cut(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    # Every current ticket IS mapped (unmapped_ticket_ids is empty) but the mapping
    # also references a ticket the corpus no longer has (renumbered/removed). That
    # snapshot can never be applied by migrate_release_labels (it rejects unknown
    # mapping ids), so the readiness verdict must not go true on it either.
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    write_ticket_file(tasks_dir, make_ticket(number=2, labels=("release:v1", "capability:signin", "role:enabler")))
    write_ticket_file(tasks_dir, make_ticket(number=3, labels=("release:v1", "capability:signin", "role:proof")))
    mapping = _mapping(tmp_path, {
        "DEMO-001": [], "DEMO-002": [], "DEMO-003": [], "DEMO-999": ["release:pre-v1"],
    })
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    assert report["corpus_drift"]["unmapped_ticket_ids"] == []
    assert report["corpus_drift"]["mapping_ids_missing_from_corpus"] == ["DEMO-999"]
    assert report["ready_for_v1_cut"] is False


def test_release_readiness_report_scans_the_corpus_exactly_once(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch
):
    # rollup, completeness, drift, and the release-label-error pass must all derive
    # from ONE scan taken at the top of release_readiness_report — not one scan per
    # sub-check — so a concurrent write between sub-checks can never split the report
    # across two different corpus snapshots (e.g. a ticket present for drift but
    # absent from completeness, or vice versa).
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    calls = {"n": 0}
    real_scan_all_with_meta = FilesBackend._scan_all_with_meta

    def counting_scan_all_with_meta(self, *args, **kwargs):
        calls["n"] += 1
        return real_scan_all_with_meta(self, *args, **kwargs)

    monkeypatch.setattr(FilesBackend, "_scan_all_with_meta", counting_scan_all_with_meta)

    report = backend.release_readiness_report(contract, mapping_path=mapping, anchors_reviewed=True)

    assert calls["n"] == 1
    assert report["ready_for_v1_cut"] is True


def test_release_readiness_report_holds_the_write_lock(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch
):
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    calls = {"n": 0}
    real_write_lock = FilesBackend._write_lock

    def counting_write_lock(self):
        calls["n"] += 1
        return real_write_lock(self)

    monkeypatch.setattr(FilesBackend, "_write_lock", counting_write_lock)

    backend.release_readiness_report(contract)

    assert calls["n"] == 1


def test_release_readiness_report_rejects_mapping_entry_that_is_not_a_string_list(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path
):
    # A valid top-level {"version": 1, "tickets": {...}} shape whose entry value is
    # not a list of strings (e.g. a bare string) must be rejected the same way
    # migrate_release_labels rejects it — not silently accepted for the ticket-id
    # membership check the corpus-drift computation performs.
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    mapping = tmp_path / "mapping.json"
    mapping.write_text(json.dumps({"version": 1, "tickets": {"DEMO-001": "release:v1"}}), encoding="utf-8")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    with pytest.raises(ValueError, match="DEMO-001 must be a list of strings"):
        backend.release_readiness_report(contract, mapping_path=mapping)


@pytest.mark.parametrize("malformed", [
    {"tickets": ["DEMO-001", "DEMO-002"]},  # no version; tickets is a list, not an object
    {"version": 1, "tickets": ["DEMO-001"]},  # versioned but tickets still a list
    {"version": 2, "tickets": {"DEMO-001": []}},  # wrong version
])
def test_release_readiness_report_rejects_malformed_mapping(
    opened, tasks_dir: Path, checkout: Path, tmp_path: Path, malformed: dict
):
    # A malformed mapping must not be silently coerced into a passing corpus-drift
    # check (it would otherwise report an empty unmapped set and let
    # ready_for_v1_cut go true) — release_readiness_report must reject it exactly
    # like migrate_release_labels already does, via the shared loader.
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    write_ticket_file(tasks_dir, make_ticket(number=2, labels=("release:v1", "capability:signin", "role:enabler")))
    write_ticket_file(tasks_dir, make_ticket(number=3, labels=("release:v1", "capability:signin", "role:proof")))
    mapping = tmp_path / "mapping.json"
    mapping.write_text(json.dumps(malformed), encoding="utf-8")
    backend = opened(tasks_dir, checkout=checkout, today="2026-07-17")
    contract = _contract(tmp_path)

    with pytest.raises(ValueError, match="version 1 object with a tickets object"):
        backend.release_readiness_report(contract, mapping_path=mapping)


def _run(argv: list[str], capsys) -> tuple[int, dict]:
    code = main(["--json"] + argv)
    return code, json.loads(capsys.readouterr().out)


def test_cli_release_readiness_report_smoke(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})

    code, not_ready = _run([
        "release-readiness-report", "--contract", str(contract), "--mapping", str(mapping),
    ], capsys)
    assert code == EXIT_ERROR
    assert not_ready["data"]["anchors_reviewed"] is False
    assert not_ready["data"]["ready_for_v1_cut"] is False

    code, ready = _run([
        "release-readiness-report", "--contract", str(contract), "--mapping", str(mapping),
        "--anchors-reviewed",
    ], capsys)

    assert code == EXIT_OK
    assert ready["data"]["ready_for_v1_cut"] is True
    assert ready["data"]["corpus_drift"]["unmapped_ticket_ids"] == []


def test_cli_release_readiness_report_human_output_shows_missing_from_corpus(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-999": []})

    code = main([
        "release-readiness-report", "--contract", str(contract), "--mapping", str(mapping),
        "--anchors-reviewed",
    ])
    out = capsys.readouterr().out

    assert code == EXIT_ERROR
    assert "missing from corpus: 1" in out


def _write_default_mapping(checkout: Path, tickets: dict[str, list[str]]) -> Path:
    path = checkout / MAPPING
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps({"version": 1, "tickets": tickets}), encoding="utf-8")
    return path


def test_cli_release_readiness_report_uses_default_mapping_when_omitted(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    _write_default_mapping(checkout, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    contract = _contract(tmp_path)

    code, ready = _run([
        "release-readiness-report", "--contract", str(contract), "--anchors-reviewed",
    ], capsys)

    assert code == EXIT_OK
    assert ready["data"]["corpus_drift"] is not None
    assert ready["data"]["corpus_drift"]["unmapped_ticket_ids"] == []
    assert ready["data"]["ready_for_v1_cut"] is True


def test_cli_release_readiness_report_missing_default_mapping_fails_closed(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    contract = _contract(tmp_path)

    code, result = _run([
        "release-readiness-report", "--contract", str(contract), "--anchors-reviewed",
    ], capsys)

    assert code == EXIT_ERROR
    # A refusal is an error envelope, never {"ok": true, "data": {"error": ...}}.
    assert result["ok"] is False
    assert "default release mapping not found" in result["error"]
    assert str(checkout / MAPPING) in result["error"]


@pytest.mark.skipif(os.geteuid() == 0, reason="root bypasses the read permission this test removes")
def test_cli_release_readiness_report_unreadable_default_mapping_fails_closed(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    contract = _contract(tmp_path)
    mapping = _write_default_mapping(checkout, {"DEMO-001": []})
    mapping.chmod(0o000)
    try:
        code, result = _run([
            "release-readiness-report", "--contract", str(contract), "--anchors-reviewed",
        ], capsys)
    finally:
        mapping.chmod(0o644)

    assert code == EXIT_ERROR
    assert result["ok"] is False
    assert "default release mapping not found" in result["error"]
    assert str(checkout / MAPPING) in result["error"]


def test_cli_release_readiness_report_missing_default_mapping_human_mode_clean_error(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):
    from sessionbay_tasks.cli import main as cli_main

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(number=1, labels=("release:v1", "capability:signin", "role:outcome")))
    contract = _contract(tmp_path)

    code = cli_main([
        "release-readiness-report", "--contract", str(contract), "--anchors-reviewed",
    ])
    captured = capsys.readouterr()

    assert code == EXIT_ERROR
    assert captured.out == ""
    assert "default release mapping not found" in captured.err
    assert str(checkout / MAPPING) in captured.err


def test_cli_release_readiness_report_resolves_default_mapping_from_outside_the_repo(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    _write_default_mapping(checkout, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    contract = _contract(tmp_path)

    outside = tmp_path / "elsewhere"
    outside.mkdir()
    monkeypatch.chdir(outside)

    code, ready = _run([
        "release-readiness-report", "--contract", str(contract), "--anchors-reviewed",
    ], capsys)

    assert code == EXIT_OK
    assert ready["data"]["corpus_drift"] is not None
    assert ready["data"]["ready_for_v1_cut"] is True


def test_cli_release_readiness_report_mapping_is_never_cwd_relative(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    _write_default_mapping(checkout, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})
    # A decoy the cwd-relative resolution would have read instead: same relpath,
    # but a mapping that accounts for no ticket at all.
    decoy = tmp_path / "decoy"
    (decoy / MAPPING.parent).mkdir(parents=True)
    (decoy / MAPPING).write_text("{}", encoding="utf-8")
    monkeypatch.chdir(decoy)
    contract = _contract(tmp_path)

    code, ready = _run([
        "release-readiness-report", "--contract", str(contract), "--anchors-reviewed",
    ], capsys)

    used = Path(ready["data"]["corpus_drift"]["mapping"])
    assert used.is_absolute()
    assert used == checkout / MAPPING
    assert decoy not in used.parents
    # The decoy would have reported all three tickets unmapped, blocking the cut.
    assert ready["data"]["corpus_drift"]["unmapped_ticket_ids"] == []
    assert code == EXIT_OK


def test_cli_release_completeness_human_output_shows_three_axes(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.TODO, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    _write_other_roles_done(tasks_dir, exclude_role="outcome")
    contract = _contract(tmp_path)

    code = main(["release-completeness", "--contract", str(contract)])
    out = capsys.readouterr().out

    assert code == EXIT_ERROR
    assert "metadata_complete: True" in out
    assert "implementation_complete: False" in out
    assert "proof_complete:" in out
    assert "Incomplete capabilities: signin" in out
    # The human printer must never render a bare per-anchor `status`
    # string as if it were the verdict (only `terminal_ok`-derived axes).
    assert "Todo" not in out


def test_cli_release_readiness_report_human_output_shows_three_axes(
    tasks_dir: Path, checkout: Path, tmp_path: Path, monkeypatch, capsys
):
    """The readiness-report block must also render the three axes,
    not only the flat `READY`/`NOT READY` verdict.
    """

    use_board(monkeypatch, tasks_dir, checkout)
    write_ticket_file(tasks_dir, make_ticket(
        number=1, status=TicketStatus.DONE, labels=("release:v1", "capability:signin", "role:outcome"),
    ))
    write_ticket_file(tasks_dir, make_ticket(
        number=2, status=TicketStatus.TODO, labels=("release:v1", "capability:signin", "role:enabler"),
    ))
    write_ticket_file(tasks_dir, _proof_ticket_with_evidence(number=3))
    contract = _contract(tmp_path)
    mapping = _mapping(tmp_path, {"DEMO-001": [], "DEMO-002": [], "DEMO-003": []})

    code = main([
        "release-readiness-report", "--contract", str(contract), "--mapping", str(mapping),
        "--anchors-reviewed",
    ])
    out = capsys.readouterr().out

    assert code == EXIT_ERROR
    assert "NOT READY" in out
    assert "metadata_complete: True" in out
    assert "implementation_complete: False" in out
    assert "proof_complete: True" in out
    assert "coverage ok: False" in out
    # Never a bare per-anchor status string standing in for the verdict.
    assert "Todo" not in out
