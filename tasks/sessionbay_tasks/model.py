"""A ticket and the values that its fields can have. The same for every project."""

from __future__ import annotations

import dataclasses
from enum import Enum


class TicketStatus(str, Enum):
    TODO = "Todo"
    IN_PROGRESS = "In Progress"
    FUTURE = "Future"
    DONE = "Done"
    REJECTED = "Rejected"

    @classmethod
    def from_dir(cls, dir_name: str) -> "TicketStatus":
        """Map a board folder's name to a status."""
        mapping = {
            "todo": cls.TODO,
            "in-progress": cls.IN_PROGRESS,
            "future": cls.FUTURE,
            "archived": cls.DONE,  # archived dir holds Done + Rejected tickets
        }
        return mapping[dir_name]

    def to_dir(self) -> str:
        """Map a status to its folder on the board."""
        mapping = {
            TicketStatus.TODO: "todo",
            TicketStatus.IN_PROGRESS: "in-progress",
            TicketStatus.FUTURE: "future",
            TicketStatus.DONE: "archived",
            TicketStatus.REJECTED: "archived",
        }
        return mapping[self]


class TicketType(str, Enum):
    TASK = "Task"
    BUG = "Bug"
    FEATURE = "Feature"
    EPIC = "Epic"


class Priority(str, Enum):
    P0 = "P0"
    P1 = "P1"
    P2 = "P2"
    P3 = "P3"


class Effort(str, Enum):
    S = "S"
    M = "M"
    L = "L"


class Classification(str, Enum):
    """Strategic classification axis, ORTHOGONAL to the structural ``type``.

    ``type`` (Task/Bug/Feature/Epic) is the structural *kind* of work; this is
    the strategic *bucket* a ticket belongs to for prioritisation, board
    swimlanes, and chunk-bulking (is this tech-debt, a stability fix, a new
    feature...). ``OTHER`` is the default for legacy tickets that predate the
    field, so adding it never forces a backfill of the existing corpus.
    """

    OTHER = "other"
    TECH_DEBT = "tech_debt"
    FUTURE_ENHANCEMENT = "future_enhancement"
    STABILITY = "stability"
    FEATURE_FULLNESS = "feature_fullness"
    NEW_FEATURE = "new_feature"


# Valid status transitions: source → allowed targets.
# Tickets may not jump to arbitrary statuses.
VALID_TRANSITIONS: dict[TicketStatus, set[TicketStatus]] = {
    TicketStatus.TODO: {TicketStatus.IN_PROGRESS, TicketStatus.FUTURE, TicketStatus.REJECTED},
    TicketStatus.IN_PROGRESS: {TicketStatus.TODO, TicketStatus.FUTURE, TicketStatus.DONE, TicketStatus.REJECTED},
    TicketStatus.FUTURE: {TicketStatus.TODO, TicketStatus.IN_PROGRESS, TicketStatus.REJECTED},
    TicketStatus.DONE: set(),      # terminal
    TicketStatus.REJECTED: set(),  # terminal
}

# The terminal statuses: no outgoing transition (see VALID_TRANSITIONS above) and
# a shared ``archived/`` home on disk (see TicketStatus.to_dir).  Named once here
# so readers/writers of the archived projection share one vocabulary instead of
# re-listing the pair; test_model pins it against both derivations.
TERMINAL_STATUSES: frozenset[TicketStatus] = frozenset(
    {TicketStatus.DONE, TicketStatus.REJECTED}
)

# What the template of a new ticket writes for a section that nobody filled in. The check of
# release evidence uses the same three, so that an empty section never counts as evidence.
TICKET_TEMPLATE_PLACEHOLDERS: tuple[str, str, str] = (
    "_(fill in)_", "- [ ] TBD", "_(if applicable)_",
)


@dataclasses.dataclass(frozen=True)
class Ticket:
    """Immutable ticket record with the fields of the ticket template.

    Frozen dataclass — never mutate; produce a new copy with dataclasses.replace().
    """

    id: str                      # e.g. "TASK-042"
    title: str
    type: TicketType
    priority: Priority
    status: TicketStatus
    component: str
    created: str                 # ISO date string, e.g. "2026-06-27"
    updated: str                 # ISO date string
    depends_on: tuple[str, ...]  # empty tuple == no deps
    effort: Effort
    related: str                 # "None" or free text
    body: str                    # full raw markdown of the ticket file
    # Defaulted so adding the field never breaks legacy Ticket(...) callers or
    # forces a backfill: unparsed/old tickets resolve to OTHER + no labels.
    classification: "Classification" = Classification.OTHER
    labels: tuple[str, ...] = ()
    # Which models may work on the ticket. The engine does not read the names; empty means
    # any.
    allowed_models: tuple[str, ...] = ()
    # Where the work of a ticket is now that a restructuring closed: always the present place, so
    # nobody has to follow one redirect after another.
    replaced_by: tuple[str, ...] = ()
    # Which state of the ticket this is, on a board that counts them. It is no part of what the
    # ticket says, so two tickets are equal without it.
    revision: str | None = dataclasses.field(default=None, compare=False)

    # ------------------------------------------------------------------ helpers

    @property
    def number(self) -> int:
        """Numeric part of the ticket id, e.g. 42 for TASK-042."""
        return int(self.id.split("-")[1])

    def with_status(self, new_status: TicketStatus) -> "Ticket":
        """Return a new Ticket with the status changed (immutable copy)."""
        return dataclasses.replace(self, status=new_status)

    def with_body(self, new_body: str) -> "Ticket":
        """Return a new Ticket with the body replaced (immutable copy)."""
        return dataclasses.replace(self, body=new_body)

    def with_classification(self, new_classification: "Classification") -> "Ticket":
        """Return a new Ticket with the classification changed (immutable copy)."""
        return dataclasses.replace(self, classification=new_classification)

    def with_labels(self, new_labels: tuple[str, ...]) -> "Ticket":
        """Return a new Ticket with the labels replaced (immutable copy)."""
        return dataclasses.replace(self, labels=tuple(new_labels))

    def with_allowed_models(self, new_allowed_models: tuple[str, ...]) -> "Ticket":
        """Return a new Ticket with allowed_models replaced (immutable copy)."""
        return dataclasses.replace(self, allowed_models=tuple(new_allowed_models))
