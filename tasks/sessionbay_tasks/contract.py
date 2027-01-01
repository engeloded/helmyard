"""The contract file: the values of a project's label axes and, for its release report, the
tickets that must be finished.

The file is data that the project keeps with its code. It names tickets, and the report
looks up what they are.
"""

from __future__ import annotations

import dataclasses
import json
import re
from collections.abc import Mapping, Sequence
from pathlib import Path

from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.labels import LabelRules, Vocabulary, normal

IMPLEMENTATION = "implementation"
PROOF = "proof"


@dataclasses.dataclass(frozen=True)
class Anchor:
    """One list of tickets that the contract gives for each subject.

    ``field`` is the list's key, ``role`` the role that its tickets are labelled with. A
    ticket that counts as proof needs evidence besides being done.
    """

    field: str
    role: str
    counts_as: str


@dataclasses.dataclass(frozen=True)
class ReleaseReport:
    """What the release report reads and how it names things."""

    axis: str
    target: str
    mapping: Path
    subject: str
    #: The contract's key for the list of all subjects.
    subjects: str
    group: str
    groups: str
    role_axis: str
    anchors: tuple[Anchor, ...]

    @property
    def relation(self) -> str:
        """The contract's key for the subjects of each group."""
        return f"{self.group}_{self.subjects}"

    @property
    def ready_key(self) -> str:
        return f"ready_for_{re.sub(r'[^A-Za-z0-9]', '_', self.target)}_cut"

    @property
    def incomplete_key(self) -> str:
        return f"incomplete_{self.subjects}"

    def required_labels(self, subject: str, role: str) -> frozenset[str]:
        return frozenset(
            {f"{self.axis}:{self.target}", f"{self.subject}:{subject}", f"{self.role_axis}:{role}"}
        )


def load_contract(
    path: Path, rules: LabelRules, report: ReleaseReport | None, ids: TicketIds
) -> tuple[dict[str, object], Vocabulary]:
    """Read a contract. Its coverage is checked only for a project with a report."""
    try:
        raw = json.loads(path.read_text(encoding="utf-8"))
    except OSError as exc:
        raise ValueError(f"cannot read release contract {path}: {exc}") from exc
    except json.JSONDecodeError as exc:
        raise ValueError(f"invalid release contract JSON {path}: {exc.msg}") from exc
    if not isinstance(raw, dict):
        raise ValueError("release contract must be a JSON object")
    vocabulary = Vocabulary.from_contract(raw, rules)
    errors = coverage_errors(raw, vocabulary, report, ids) if report is not None else []
    if errors:
        raise ValueError("invalid release contract: " + "; ".join(errors))
    return raw, vocabulary


def _is_list(value: object) -> bool:
    return isinstance(value, Sequence) and not isinstance(value, (str, bytes))


def coverage_errors(
    raw: Mapping[str, object], vocabulary: Vocabulary, report: ReleaseReport, ids: TicketIds
) -> list[str]:
    """What is wrong with the contract's relation from subjects to tickets.

    Every verdict of the report is an "all of them", which holds for nothing at all. So an
    empty contract, or one that leaves out a subject or a list, is refused here, where every
    reader comes by.
    """
    coverage = raw.get("coverage")
    if not _is_list(coverage):
        return ["release contract coverage must be a list"]
    subjects = vocabulary.values[report.subject]
    errors: list[str] = []
    if not subjects:
        errors.append(f"release contract must declare at least one {report.subject}")
    roles = vocabulary.values[report.role_axis]
    errors.extend(
        f"release contract {report.role_axis}s do not list {anchor.role!r}, which the settings name"
        for anchor in report.anchors
        if anchor.role not in roles
    )
    errors.extend(_group_errors(raw.get(report.relation), vocabulary, report))
    covered: set[str] = set()
    for entry in coverage:
        errors.extend(_entry_errors(entry, subjects, covered, report, ids))
    errors.extend(f"coverage is missing {report.subject} {s!r}" for s in sorted(subjects - covered))
    return errors


def _group_errors(relation: object, vocabulary: Vocabulary, report: ReleaseReport) -> list[str]:
    if not isinstance(relation, Mapping):
        return [f"release contract {report.relation} must be an object"]
    groups, subjects = vocabulary.values[report.group], vocabulary.values[report.subject]
    errors: list[str] = []
    if {normal(str(group)) for group in relation} != groups:
        errors.append(f"release contract {report.relation} must cover exactly the supported {report.groups}")
    declared: set[str] = set()
    for group, members in relation.items():
        if not isinstance(group, str) or normal(group) not in groups:
            continue
        if not _is_list(members) or not members:
            errors.append(f"{report.group} {normal(group)!r} requires at least one {report.subject}")
            continue
        for member in members:
            if not isinstance(member, str) or normal(member) not in subjects:
                errors.append(
                    f"{report.group} {normal(group)!r} references unsupported {report.subject} {member!r}"
                )
            else:
                declared.add(normal(member))
    errors.extend(
        f"{report.subject} {subject!r} is not declared by any supported {report.group}"
        for subject in sorted(subjects - declared)
    )
    return errors


def _entry_errors(
    entry: object, subjects: frozenset[str], covered: set[str], report: ReleaseReport, ids: TicketIds
) -> list[str]:
    """What is wrong with one entry. Adds its subject to *covered*."""
    if not isinstance(entry, Mapping):
        return ["release contract coverage entries must be objects"]
    name = entry.get(report.subject)
    if not isinstance(name, str) or not name.strip():
        return [f"release contract coverage entry requires a {report.subject}"]
    subject = normal(name)
    if subject not in subjects:
        return [f"coverage references unsupported {report.subject} {subject!r}"]
    if subject in covered:
        return [f"coverage contains duplicate {report.subject} {subject!r}"]
    covered.add(subject)
    errors: list[str] = []
    for anchor in report.anchors:
        tickets = entry.get(anchor.field)
        where = f"coverage for {report.subject} {subject!r}"
        if not _is_list(tickets) or not tickets:
            errors.append(f"{where} requires at least one {anchor.role} ticket")
        elif any(not isinstance(t, str) or ids.parse(t.upper()) is None for t in tickets):
            errors.append(f"{where} has an invalid {anchor.role} ticket id")
    return errors


def load_mapping(path: Path) -> dict[str, list[str]]:
    """Read a reviewed label mapping: the labels of each ticket, by its id.

    Only the file's form is checked here, for the migration and the report alike. Whether
    the tickets and labels exist needs the board.
    """
    try:
        raw = json.loads(path.read_text(encoding="utf-8"))
    except OSError as exc:
        raise ValueError(f"cannot read release mapping {path}: {exc}") from exc
    except json.JSONDecodeError as exc:
        raise ValueError(f"invalid release mapping JSON {path}: {exc.msg}") from exc
    if not isinstance(raw, dict) or raw.get("version") != 1 or not isinstance(raw.get("tickets"), dict):
        raise ValueError("release mapping must be a version 1 object with a tickets object")
    tickets = raw["tickets"]
    for ticket_id, supplied in tickets.items():
        if not isinstance(supplied, list) or any(not isinstance(label, str) for label in supplied):
            raise ValueError(f"release mapping for {ticket_id} must be a list of strings")
    return tickets
