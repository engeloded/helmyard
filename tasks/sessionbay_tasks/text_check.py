"""Whether a text that a caller gives can be a ticket's text, without being taken for its fields."""

from __future__ import annotations

import dataclasses
from typing import TYPE_CHECKING

from sessionbay_tasks.model import Ticket
from sessionbay_tasks.settings import Project
from sessionbay_tasks.ticket_file import inline_fields, render, starts_with_fields_table

if TYPE_CHECKING:
    from sessionbay_tasks.backend import TaskBackend

WHOLE_FILE = "the ticket: body begins like a whole ticket file. Give only the text below the table of fields"


def refuse_fields_in_text(project: Project, ticket: Ticket, *, own_id: str | None = None) -> None:
    """Refuse a body that begins with a table of fields, of the ticket *own_id* or, for a new one, of any; and one
    with bold fields where a reader of files takes them for the ticket's own, in place of those of the table."""
    if not ticket.body.strip():
        return
    if starts_with_fields_table(project.ids, ticket.body, own_id):
        raise ValueError(WHOLE_FILE)
    document = render(project.ids, ticket, body_is_document=False)
    # Only of the status the table's counts.
    if fields := [name for name, _value in inline_fields(project, document) if name != "Status"]:
        raise ValueError(
            f"the ticket: body has '**{fields[0]}:**' above its first section, where it counts as a field. "
            "Put a section above it"
        )


def refuse_new_text(backend: TaskBackend, ticket_id: str, body: str) -> None:
    """The same for the new text of a ticket that is there."""
    current = backend.read(ticket_id)
    refuse_fields_in_text(backend.project, dataclasses.replace(current, body=body), own_id=current.id)
