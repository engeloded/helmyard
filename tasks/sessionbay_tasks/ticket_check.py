"""What can be wrong with one ticket's document, in every store."""

from __future__ import annotations

from sessionbay_tasks.model import Ticket
from sessionbay_tasks.settings import Project
from sessionbay_tasks.ticket_file import (
    REQUIRED_ROWS, fields_of, parse_inline_meta, parse_meta, status_of_cell, unknown_word
)

#: The fields that a store can hold beside the document, by their cells.
_FIELD_OF_CELL = {
    "Title": "title", "Type": "type", "Priority": "priority", "Status": "status",
    "Component": "component", "Created": "created", "Updated": "updated", "Depends On": "depends_on",
    "Effort": "effort", "Related": "related", "Classification": "classification", "Labels": "labels",
    "Allowed Models": "allowed_models",
}


def document_errors(project: Project, ticket: Ticket, meta: dict[str, str]) -> list[str]:
    """Where heading, table and bold fields do not agree, or a field is missing. *meta* holds
    the cells as they are in the table."""
    ids = project.ids
    errors: list[str] = []
    for field in REQUIRED_ROWS:
        cell = meta.get(field, "")
        # A component can be there and still name none, like "-".
        value = project.components.normalize(cell) if field == "Component" else cell
        if not value.strip():
            errors.append(f"missing required field '{field}'")
    for field, inline in parse_inline_meta(project, ticket.body).items():
        if field == "Status" and field in meta:
            continue
        if meta.get(field) != inline:
            errors.append(
                f"inline legacy {field} '{inline}' conflicts with "
                f"metadata table value '{meta.get(field, '')}'"
            )
    if meta.get("Ticket", "") != ticket.id:
        errors.append(f"Ticket field '{meta.get('Ticket', '')}' doesn't match filename ID")
    heading = ids.canonical_heading.match(ticket.body)
    if heading is None:
        errors.append(f"H1 must use canonical '# {ids.example}: title' syntax")
    elif heading.group(1) != ticket.id:
        errors.append(f"H1 ID '{heading.group(1)}' doesn't match filename ID")
    return errors


def differing_cells(project: Project, ticket: Ticket) -> dict[str, str]:
    """The cells of the document that say something else than the ticket's fields."""
    cells = parse_meta(ticket.body)
    said = fields_of(project, ticket, cells, body=ticket.body)
    return {
        cell: cells[cell]
        for cell, field in _FIELD_OF_CELL.items()
        if cell in cells and (
            getattr(said, field) != getattr(ticket, field)
            # An unknown word would pass, as a reader falls back to what it knows.
            or cell == "Status" and status_of_cell(cells[cell]) is not ticket.status
            or cell == "Priority" and cells[cell] != ticket.priority.value
            or unknown_word(cell, cells[cell])
        )
    }


def stored_field_errors(project: Project, ticket: Ticket) -> list[str]:
    """For a store that holds the fields beside the document."""
    return [
        f"{cell} field '{said}' doesn't match the stored value '{_shown(getattr(ticket, _FIELD_OF_CELL[cell]))}'"
        for cell, said in differing_cells(project, ticket).items()
    ]


def _shown(value: object) -> str:
    if isinstance(value, tuple):
        return ", ".join(value) or "None"
    return str(getattr(value, "value", value))
