"""The release report: is the work done that the project's contract asks for?

The contract lists, for each of its subjects, the tickets that build it and those that prove
it. The report checks these tickets and the board around them, and gives one verdict. What
the subjects, labels and roles are called is in the project's settings; without them the
report does not exist.
"""

from __future__ import annotations

import dataclasses
from abc import abstractmethod
from collections.abc import Callable, Mapping, Sequence
from pathlib import Path
from typing import TypeVar

from sessionbay_tasks.backend import TaskBackend
from sessionbay_tasks.contract import (
    IMPLEMENTATION,
    PROOF,
    Anchor,
    ReleaseReport,
    load_contract,
    load_mapping,
)
from sessionbay_tasks.errors import TaskCoreError
from sessionbay_tasks.labels import EnforcementMode, LabelAxis, Vocabulary, normal
from sessionbay_tasks.model import Ticket, TicketStatus
from sessionbay_tasks.release_evidence import proof_anchor_has_release_evidence

T = TypeVar("T")


@dataclasses.dataclass(frozen=True)
class _Checked:
    """One ticket that the contract names, and what is wrong with it."""

    entry: dict[str, object]
    problems: tuple[str, ...]
    labels_ok: bool
    finished: bool


@dataclasses.dataclass(frozen=True)
class Examined:
    """One state of a board, with all that a report needs to know of it. Nothing else is read
    from the store, so that no report mixes two states."""

    #: By priority and number.
    tickets: list[Ticket]
    #: By id: the status that a ticket's document and its place agree on, else None.
    statuses: Mapping[str, TicketStatus | None]
    #: By id, for the tickets that the contract counts as proof.
    evidence: Mapping[str, bool]
    physical_errors: list[str]
    #: Gives the errors of the tickets' documents, or raises what kept them from being known.
    content_errors: Callable[[], list[str]]


def held(work: Callable[[], T]) -> Callable[[], T]:
    """Do *work* now, and give its result or raise its error when it is asked for. So faults
    are told in one order, whatever has to be read first."""
    try:
        result = work()
    except Exception as exc:
        error = exc

        def fail() -> T:
            raise error

        return fail
    return lambda: result


class ReleaseReports(TaskBackend):
    """The release commands, for every store that can give :class:`Examined`."""

    @abstractmethod
    def _examine(
        self, evidence: Callable[[Sequence[Ticket]], dict[str, bool]], *, thorough: bool
    ) -> Examined:
        """The board as it is now. *evidence* is called with its tickets, while files that are
        part of the board cannot change. Without *thorough* both kinds of errors stay empty."""

    @abstractmethod
    def _relabel(
        self, change: Callable[[dict[str, Ticket]], list[Ticket]], *, dry_run: bool, commit: bool
    ) -> list[Ticket]:
        """Write the tickets that *change* returns for the tickets by id, all or none, with
        their other fields and dates as they are."""

    @property
    def _report(self) -> ReleaseReport:
        if self.project.release is None:
            raise TaskCoreError(f"project {self.project.name} has no release report in its settings")
        return self.project.release

    @property
    def default_mapping_path(self) -> Path:
        """The mapping of the board's own project, never one that lies in the caller's folder."""
        return self._report.mapping

    def _contract(self, path: Path) -> tuple[dict[str, object], Vocabulary]:
        return load_contract(path, self.project.labels, self._report, self.project.ids)

    # ------------------------------------------------------------------ labels by a mapping

    def migrate_release_labels(
        self,
        mapping_path: Path,
        *,
        dry_run: bool = True,
        commit: bool = True,
        contract_path: Path | None = None,
    ) -> dict:
        """Give every ticket the labels of a reviewed mapping, and the fallback label to those
        that the mapping leaves out. Labels of no axis stay as they are."""
        mapping = load_mapping(mapping_path)
        vocabulary = self._contract(contract_path)[1] if contract_path is not None else None

        def change(current: dict[str, Ticket]) -> list[Ticket]:
            unknown = sorted(set(mapping) - set(current))
            if unknown:
                raise ValueError("release mapping references unknown ticket " + ", ".join(unknown))
            updates = []
            for ticket_id in sorted(current):
                ticket = current[ticket_id]
                labels = self._mapped_labels(ticket, mapping.get(ticket_id), vocabulary)
                if labels != ticket.labels:
                    updates.append(dataclasses.replace(ticket, labels=labels))
            return updates

        updates = self._relabel(change, dry_run=dry_run, commit=commit)
        fallback = self._fallback_label
        return {
            "apply": not dry_run,
            "mapping": str(mapping_path),
            "tickets_changed": [ticket.id for ticket in updates],
            "untriaged": [ticket.id for ticket in updates if fallback in ticket.labels],
        }

    @property
    def _fallback_label(self) -> str:
        required = self.project.labels.required
        return required.fallback_label if required is not None else ""

    def _mapped_labels(
        self, ticket: Ticket, supplied: Sequence[str] | None, vocabulary: Vocabulary | None
    ) -> tuple[str, ...]:
        rules = self.project.labels
        if supplied is None:
            required = rules.required
            labels = ticket.labels
            if self._fallback_label and not any(
                rules.axis(label.partition(":")[0]) == required for label in labels
            ):
                labels += (self._fallback_label,)
        else:
            if any(rules.axis_of(label) is None for label in supplied):
                raise ValueError(
                    f"release mapping for {ticket.id} may contain only release/taxonomy labels"
                )
            labels = rules.free(ticket.labels) + rules.canonical(supplied, vocabulary)
        errors = rules.write_errors(labels, vocabulary, allow_fallback=True)
        if errors:
            raise ValueError(f"invalid release mapping for {ticket.id}: " + "; ".join(errors))
        return labels

    # ------------------------------------------------------------------ completeness

    def release_completeness(self, contract_path: Path) -> dict:
        """Check every ticket that the contract names.

        Three answers for each subject and for all together: the tickets have the right labels
        (``metadata_complete``), those that build it are done (``implementation_complete``),
        and those that prove it are done and say what shows it (``proof_complete``).

        A ticket counts as done only if the store says so twice, in the document's status cell
        and by the file's folder or the stored status. When these differ or the cell says
        nothing clear, the status is reported as ``unverifiable-status``. The ``status`` in the
        answer may then be a guess, which ``status_verified`` tells.

        ``ok`` means that these checks passed. Whether the release can be cut is only in
        :meth:`release_readiness_report`.
        """
        raw, _vocabulary = self._contract(contract_path)
        return self._completeness(contract_path, raw, self._examine(self._evidence_for(raw), thorough=False))

    def _evidence_for(
        self, raw: Mapping[str, object]
    ) -> Callable[[Sequence[Ticket]], dict[str, bool]]:
        """Tells of each ticket that the contract counts as proof whether it says what shows it."""
        report = self._report
        proofs = {
            ticket_id
            for entry in raw["coverage"]
            for anchor in report.anchors
            if anchor.counts_as == PROOF
            for ticket_id in entry[anchor.field]
        }

        def evidence(tickets: Sequence[Ticket]) -> dict[str, bool]:
            by_id = {ticket.id: ticket for ticket in tickets}
            return {
                ticket_id: proof_anchor_has_release_evidence(
                    self.project.ids, by_id[ticket_id], by_id.keys(), self.project.root
                )
                for ticket_id in proofs & by_id.keys()
            }

        return evidence

    def _completeness(self, contract_path: Path, raw: Mapping, board: Examined) -> dict:
        report = self._report
        tickets = {ticket.id: ticket for ticket in board.tickets}
        fallback = self._fallback_label
        untriaged = sorted(t.id for t in tickets.values() if fallback and fallback in t.labels)

        coverage: list[dict[str, object]] = []
        errors: list[str] = []
        for entry in raw["coverage"]:
            subject = normal(str(entry[report.subject]))
            checked: dict[str, list[_Checked]] = {IMPLEMENTATION: [], PROOF: []}
            in_order: list[_Checked] = []
            for anchor in report.anchors:
                for ticket_id in entry[anchor.field]:
                    result = self._check_anchor(anchor, subject, ticket_id, tickets, board)
                    checked[anchor.counts_as].append(result)
                    in_order.append(result)
            missing = [problem for result in in_order for problem in result.problems]
            complete = {
                "metadata_complete": all(result.labels_ok for result in in_order),
                "implementation_complete": all(result.finished for result in checked[IMPLEMENTATION]),
                "proof_complete": all(result.finished for result in checked[PROOF]),
            }
            coverage.append({
                report.subject: subject,
                **complete,
                "complete": all(complete.values()),
                "missing": missing,
                "anchors": [result.entry for result in in_order],
            })
            errors.extend(f"{subject}: {problem}" for problem in missing)
        if untriaged:
            errors.append(f"{self.project.labels.required.fallback} release records remain")
        return {
            "contract": str(contract_path),
            "ticket_count": len(tickets),
            "untriaged": untriaged,
            "coverage": coverage,
            "errors": errors,
            "ok": not errors,
            # The contract has at least one subject, so none of these is true for nothing.
            "metadata_complete": all(c["metadata_complete"] for c in coverage),
            "implementation_complete": all(c["implementation_complete"] for c in coverage),
            "proof_complete": all(c["proof_complete"] for c in coverage),
        }

    def _check_anchor(
        self,
        anchor: Anchor,
        subject: str,
        ticket_id: str,
        tickets: Mapping[str, Ticket],
        board: Examined,
    ) -> _Checked:
        """All that is wrong with one ticket. No problem hides another."""
        ticket = tickets.get(ticket_id)
        status = board.statuses.get(ticket_id)
        labels_ok = ticket is not None and self._report.required_labels(
            subject, anchor.role
        ).issubset(ticket.labels)
        done = status == TicketStatus.DONE
        is_proof = anchor.counts_as == PROOF
        evidence_ok = is_proof and board.evidence.get(ticket_id, False)
        problems: list[str] = []
        if ticket is None:
            problems.append("missing-ticket")
        else:
            if not labels_ok:
                problems.append("missing-required-labels")
            if status is None:
                problems.append("unverifiable-status")
            elif status == TicketStatus.REJECTED:
                problems.append("rejected")
            elif not done:
                problems.append("not-done")
            if is_proof and not evidence_ok:
                problems.append("missing-release-evidence")
        entry: dict[str, object] = {
            "role": anchor.role,
            "ticket_id": ticket_id,
            "title": ticket.title if ticket is not None else None,
            "labels_ok": labels_ok,
            "status": ticket.status.value if ticket is not None else None,
            "status_verified": status is not None,
            "terminal_ok": done,
        }
        if is_proof:
            entry["evidence_ok"] = evidence_ok
        return _Checked(
            entry,
            tuple(f"{anchor.field}:{ticket_id}:{problem}" for problem in problems),
            labels_ok,
            done and (evidence_ok or not is_proof),
        )

    # ------------------------------------------------------------------ readiness

    def release_readiness_report(
        self,
        contract_path: Path,
        mapping_path: Path | None = None,
        *,
        anchors_reviewed: bool = False,
    ) -> dict:
        """Everything that must hold before the release is cut, and whether it does.

        Besides completeness: the board has no errors, every ticket has its label, and the
        reviewed mapping names exactly the tickets of the board. Without a mapping that is
        not known, so the verdict is no. It is also no until somebody has looked at the
        tickets that the contract names and says so with *anchors_reviewed*, as no program can
        tell whether they are the right ones.
        """
        report = self._report
        # The contract tells which evidence to look at while the board is locked. What is wrong
        # with it is told only after what is wrong with the board.
        contract = held(lambda: self._contract(contract_path))
        try:
            evidence = self._evidence_for(contract()[0])
        except (TaskCoreError, ValueError, OSError):
            evidence = _no_evidence
        board = self._examine(evidence, thorough=True)
        tickets = board.tickets
        # Fields and labels are checked below by stricter means, and each fault is to be
        # reported once. This may run a command of the project's, so nothing is locked by now.
        with self._one_test_catalog():
            general = TaskBackend.validate(
                self, prescanned=tickets, check_required_fields=False, check_labels=False
            )
        integrity_errors = [*general["errors"], *board.content_errors()]
        raw, vocabulary = contract()
        completeness = self._completeness(contract_path, raw, board)
        drift = _drift(mapping_path, tickets) if mapping_path is not None else None
        incomplete = [c[report.subject] for c in completeness["coverage"] if not c["complete"]]
        untriaged_zero = not completeness["untriaged"]
        label_errors = sorted(
            f"{ticket.id}: {error}"
            for ticket in tickets
            for error in self.project.labels.errors(
                ticket.labels, EnforcementMode.STRICT, vocabulary
            )[0]
        )
        ready = (
            not board.physical_errors
            and not integrity_errors
            and not general["warnings"]
            and untriaged_zero
            and not label_errors
            and not incomplete
            and drift is not None
            and not drift["unmapped_ticket_ids"]
            and not drift["mapping_ids_missing_from_corpus"]
            and anchors_reviewed
        )
        return {
            "contract": str(contract_path),
            "rollup": self.project.labels.rollup(tickets),
            **{
                f"by_{axis.name}": self._ids_by_value(axis, tickets)
                for axis in self.project.labels.contract_axes
            },
            "completeness": completeness,
            "corpus_drift": drift,
            "physical_corpus_errors": board.physical_errors,
            "corpus_integrity_errors": integrity_errors,
            "corpus_integrity_warnings": general["warnings"],
            "untriaged_zero": untriaged_zero,
            "release_label_errors": label_errors,
            report.incomplete_key: incomplete,
            "anchors_reviewed": anchors_reviewed,
            report.ready_key: ready,
        }

    def _ids_by_value(self, axis: LabelAxis, tickets: Sequence[Ticket]) -> dict[str, list[str]]:
        found: dict[str, list[str]] = {}
        for ticket in tickets:
            for label in ticket.labels:
                if self.project.labels.axis_of(label) == axis:
                    found.setdefault(normal(label.partition(":")[2]), []).append(ticket.id)
        return {value: sorted(ids) for value, ids in found.items()}


def _no_evidence(_tickets: Sequence[Ticket]) -> dict[str, bool]:
    return {}


def _drift(mapping_path: Path, tickets: Sequence[Ticket]) -> dict[str, object]:
    mapped = set(load_mapping(mapping_path))
    on_board = {ticket.id for ticket in tickets}
    return {
        "mapping": str(mapping_path),
        "mapping_ticket_count": len(mapped),
        "scanned_ticket_count": len(on_board),
        "unmapped_ticket_ids": sorted(on_board - mapped),
        "mapping_ids_missing_from_corpus": sorted(mapped - on_board),
    }
