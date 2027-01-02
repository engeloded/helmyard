"""Which tickets a caller asks for, the same for every store, the command line and the MCP server."""

from __future__ import annotations

from collections.abc import Iterable, Mapping, Sequence
from pathlib import Path

from sessionbay_tasks.contract import load_contract
from sessionbay_tasks.errors import InvalidFilterError
from sessionbay_tasks.graph import meant
from sessionbay_tasks.labels import InvalidLabelFilter, LabelFilter
from sessionbay_tasks.model import Classification, Effort, Priority, Ticket, TicketStatus, TicketType
from sessionbay_tasks.settings import Project


def label_filter(
    project: Project, wanted: Mapping[str, Iterable[str]], contract: Path | None = None
) -> LabelFilter:
    """*wanted* has values by axis. The contract is the project's, unless another is given, and
    is read only when a value needs it."""
    rules = project.labels
    wanted = {axis: tuple(values or ()) for axis, values in wanted.items()}
    try:
        # What needs no contract is checked first, so that it is refused without one too.
        rules.filter({axis.name: wanted.get(axis.name, ()) for axis in rules.axes if axis.values})
        vocabulary = None
        path = contract or rules.contract
        if path is not None and any(wanted.get(axis.name) for axis in rules.contract_axes):
            vocabulary = load_contract(path, rules, project.release, project.ids)[1]
        return rules.filter(wanted, vocabulary)
    except InvalidLabelFilter as exc:
        raise InvalidFilterError(f"invalid filter arguments: {exc}") from exc


def matching(
    project: Project,
    tickets: Iterable[Ticket],
    *,
    status: TicketStatus | None = None,
    priority: Priority | None = None,
    component: str | None = None,
    type: TicketType | None = None,
    effort: Effort | None = None,
    depends_on: str | None = None,
    classification: Classification | None = None,
    labels: Sequence[str] | None = None,
    label_filter: LabelFilter | None = None,
) -> list[Ticket]:
    """The tickets that fit all that is given, in their order."""
    wanted = {label.lower() for label in labels or ()}
    dependency = meant(project.ids, depends_on) if depends_on is not None else None
    rules = project.components
    return [
        t
        for t in tickets
        if (status is None or t.status == status)
        and (priority is None or t.priority == priority)
        and (component is None or rules.matches(t.component, component))
        and (type is None or t.type == type)
        and (effort is None or t.effort == effort)
        and (dependency is None or dependency in {meant(project.ids, entry) for entry in t.depends_on})
        and (classification is None or t.classification == classification)
        and wanted <= {label.lower() for label in t.labels}
        and (label_filter is None or label_filter.matches(t.labels))
    ]


def holding(tickets: Iterable[Ticket], term: str) -> list[Ticket]:
    """The tickets with *term* in their title or document, in any case."""
    wanted = term.lower()
    return [t for t in tickets if wanted in t.body.lower() or wanted in t.title.lower()]
