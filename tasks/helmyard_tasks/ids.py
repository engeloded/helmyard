"""How a project writes its ticket ids. No other module spells one."""

from __future__ import annotations

import re
from dataclasses import dataclass
from functools import cached_property


@dataclass(frozen=True)
class TicketIds:
    """The prefix of a project's ids and how many digits a number has at least.

    Numbers grow past the width ("TASK-999" is followed by "TASK-1000"), so every
    pattern takes that many digits or more.
    """

    prefix: str
    width: int

    def format(self, number: int) -> str:
        return f"{self.prefix}-{self.pad(number)}"

    def pad(self, number: int) -> str:
        return f"{number:0{self.width}d}"

    @cached_property
    def example(self) -> str:
        """The form of an id, for messages: "TASK-NNN"."""
        return f"{self.prefix}-{'N' * self.width}"

    @cached_property
    def placeholder(self) -> str:
        """The id of a ticket that has none yet; the backend replaces it."""
        return self.format(0)

    def canonical(self, ticket_id: str) -> str:
        """The id a caller means with "42", "task-042" or "TASK-042"."""
        tid = ticket_id.upper().strip()
        if tid.isdigit():
            return self.format(int(tid))
        if not tid.startswith(f"{self.prefix}-"):
            return f"{self.prefix}-{tid}"
        return tid

    def looks_like_id(self, value: str) -> bool:
        """True for a number or something with the prefix. A dependency may also be
        free text, which stays as it is."""
        text = value.strip()
        return text.isdigit() or text.upper().startswith(f"{self.prefix}-")

    def parse(self, value: str) -> int | None:
        """The number of a canonical id, None for anything else."""
        match = self.whole.fullmatch(value)
        return int(match.group(1)) if match else None

    def is_plain(self, value: str) -> bool:
        """True for an id exactly as the engine writes it."""
        number = self.parse(value)
        return number is not None and self.format(number) == value

    # ------------------------------------------------------------------ patterns

    @cached_property
    def pattern(self) -> str:
        """An id as part of a larger pattern."""
        return rf"{self.prefix}-\d{{{self.width},}}"

    @cached_property
    def whole(self) -> re.Pattern[str]:
        return re.compile(rf"{self.prefix}-(\d{{{self.width},}})")

    @cached_property
    def any_width(self) -> re.Pattern[str]:
        """An id with any number of digits."""
        return re.compile(rf"{self.prefix}-(\d+)")

    @cached_property
    def in_text(self) -> re.Pattern[str]:
        return re.compile(rf"\b{self.pattern}\b", re.IGNORECASE)

    @cached_property
    def file_name(self) -> re.Pattern[str]:
        """``<id>-P<n>-<short-name>.md``: the number, the priority, the name."""
        return re.compile(rf"^{self.prefix}-(\d{{{self.width},}})-P([0-3])-(.+)\.md$")

    @cached_property
    def file_name_any_width(self) -> re.Pattern[str]:
        """The same with any number of digits."""
        return re.compile(rf"^{self.prefix}-(\d+)-P[0-3]-.+\.md$")

    @cached_property
    def heading(self) -> re.Pattern[str]:
        """A first-level heading that names a ticket, in any form ever used."""
        return re.compile(rf"^#\s+({self.pattern})(?:\s*[:—-]|\s|$)", re.MULTILINE)

    @cached_property
    def canonical_heading(self) -> re.Pattern[str]:
        """The heading that the renderer writes, at the very start. Validation uses it:
        a suffix, another separator or a later heading there would hide that a file's
        name and its content disagree."""
        return re.compile(rf"\A#\s+({self.pattern}):(?:\s|$)")

    @cached_property
    def heading_in_description(self) -> re.Pattern[str]:
        return re.compile(
            rf"^## Description\s*\n+(#\s+{self.pattern}(?:\s*[:—-]|\s|$).*)$", re.MULTILINE
        )

    @cached_property
    def replaceable_heading(self) -> re.Pattern[str]:
        """A heading that the migration replaces, with or without a suffix after the id."""
        return re.compile(
            rf"^#\s+{self.pattern}(?:\s*:|(?:-[A-Za-z0-9]+)+(?:\s*[:—-]|\s|$)).*$", re.MULTILINE
        )

    @cached_property
    def index_row(self) -> re.Pattern[str]:
        """A ticket's row in any table of INDEX.md: a table line with a linked id.

        The id need not be in the first cell, as a table may begin with another column. A
        link is required, so that an id in another row's dependencies is not taken for a
        row; and only the row's first link counts."""
        return re.compile(rf"^\s*\|[^\n]*?\[({self.pattern})\]\([^)]+\)", re.MULTILINE)

    @cached_property
    def index_link(self) -> re.Pattern[str]:
        return re.compile(rf"\[({self.pattern})\]")

    @cached_property
    def ticket_field(self) -> re.Pattern[str]:
        return re.compile(rf"^\|\s*Ticket\s*\|\s*({self.pattern})\s*\|$", re.MULTILINE)
