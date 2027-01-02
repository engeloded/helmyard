"""What can be wrong with one ticket's document, in every store."""

from __future__ import annotations

import dataclasses
import re
from collections import defaultdict
from collections.abc import Callable, Iterable, Iterator

from sessionbay_tasks.graph import canonical_root
from sessionbay_tasks.history import HistoryContractError, check_linked_detail, links_in, parse_history_reference
from sessionbay_tasks.model import Priority, Ticket
from sessionbay_tasks.settings import Project
from sessionbay_tasks.ticket_file import (
    ALL_ROWS, FIELD_RE, REPLACED_BY, REQUIRED_ROWS, fields_of, fields_table, first_table, inline_fields,
    dependency_parts, parse_inline_meta, parse_meta, parse_text, status_cell, status_of_cell, unescape_cell, unknown_word,
)

#: A run of table lines.
TABLE = re.compile(r"(?:^[ \t]*\|.*\|[ \t]*(?:\n|\Z))+", re.MULTILINE)
#: What the status cell of a ticket may say, by the folder that the file is in.
EXPECTED_STATUS_BY_DIR = {
    "todo": ("todo",), "in-progress": ("in-progress",), "future": ("future",), "archived": ("done", "rejected"),
}
LIST_CELLS = ("Depends On", "Labels", "Allowed Models", REPLACED_BY)

#: The fields that a store can hold beside the document, by their cells.
_FIELD_OF_CELL = {
    "Title": "title", "Type": "type", "Priority": "priority", "Status": "status",
    "Component": "component", "Created": "created", "Updated": "updated", "Depends On": "depends_on",
    "Effort": "effort", "Related": "related", "Classification": "classification", "Labels": "labels",
    "Allowed Models": "allowed_models", REPLACED_BY: "replaced_by",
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
    } | ({REPLACED_BY: ""} if ticket.replaced_by and REPLACED_BY not in cells else {})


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


#: The kinds of what can be wrong with one ticket for itself.
DOCUMENT, SIZE, DETAIL, PLACE, DOUBT, READER, PROOF = (
    "document", "size", "detail", "place", "doubt", "reader", "proof",
)


@dataclasses.dataclass(frozen=True)
class AsFile:
    """A ticket with the file that holds it, or would hold it."""

    ticket: Ticket
    #: The folder and the priority in the file's name.
    folder: str
    priority: str
    size: int
    #: The cells as they are in the table.
    meta: dict[str, str]
    #: Gives the detail text, None if there is none. Only asked for where it is needed.
    detail: Callable[[], str | None]


def as_file(ticket: Ticket, detail: str | None) -> AsFile:
    """The file that a ticket of a store without files would have."""
    return AsFile(
        ticket, ticket.status.to_dir(), ticket.priority.value, len(ticket.body.encode("utf-8")),
        parse_meta(ticket.body), lambda: detail,
    )


def findings(project: Project, one: AsFile, kinds: Iterable[str]) -> dict[str, list[str]]:
    """All that is asked of one ticket for itself, by kind. Every check of a single ticket is
    called from here: by ``validate`` of a board of files, by an import, by the way back, and by
    a restructuring, which asks for all of them. So none can ask for what another does not know."""
    checks: dict[str, Callable[[], Iterable[str]]] = {
        DOCUMENT: lambda: document_errors(project, one.ticket, one.meta),
        SIZE: lambda: size_errors(project, one.size),
        DETAIL: lambda: detail_errors(project, one.ticket, one.detail),
        PLACE: lambda: _place_errors(one),
        DOUBT: lambda: _doubts(project, one.ticket, one.meta),
        READER: lambda: _reader_errors(project, one),
        PROOF: lambda: _proof_errors(project, one),
    }
    return {kind: list(checks[kind]()) for kind in kinds}


ALL_KINDS = (DOCUMENT, SIZE, DETAIL, PLACE, DOUBT, READER, PROOF)


def _place_errors(one: AsFile) -> Iterator[str]:
    # The cell itself and not the ticket's status, which falls back to the folder.
    status, expected = one.meta.get("Status", ""), EXPECTED_STATUS_BY_DIR.get(one.folder, (one.folder,))
    if status_cell(status) not in expected:
        yield f"Status field '{status}' doesn't match directory '{one.folder}' (expected one of {list(expected)})"
    if one.meta.get("Priority", "") != one.priority:
        yield f"Priority field '{one.meta.get('Priority', '')}' doesn't match filename '{one.priority}'"


def _reader_errors(project: Project, one: AsFile) -> Iterator[str]:
    found, _meta = parse_text(
        project, one.ticket.body, ticket_id=one.ticket.id, title=one.ticket.title, dir_name=one.folder,
        priority=Priority(one.priority),
    )
    for field in dataclasses.fields(Ticket):
        said, meant = getattr(found, field.name), getattr(one.ticket, field.name)
        if field.compare and said != meant:
            yield f"a reader of files would find another {field.name.replace('_', ' ')}: {_shown(said)!r} for {_shown(meant)!r}"


def _proof_errors(project: Project, one: AsFile) -> Iterator[str]:
    """What the proof of an import would find, which takes the text apart by its own means."""
    from sessionbay_tasks.import_proof import judge

    ticket = one.ticket
    row = {
        "title": ticket.title, "type": ticket.type.value, "priority": ticket.priority.value,
        "status": ticket.status.value, "component": ticket.component, "created": ticket.created,
        "updated": ticket.updated, "effort": ticket.effort.value, "related": ticket.related, "body": ticket.body,
        "classification": ticket.classification.value,
    }
    lists = {cell: list(getattr(ticket, _FIELD_OF_CELL[cell])) for cell in LIST_CELLS}
    proof = judge(
        project, ticket.id, ticket.body, row, lists, priority=one.priority, folder=one.folder, detail=one.detail(),
    )
    yield from proof.discrepancies
    told = set(copies(ticket, one.meta))
    for _id, field, counts, other in sorted(told ^ {(c.ticket_id, c.field, c.counts, c.other) for c in proof.copies}):
        yield f"only one of two readers finds a further {field} in the text: {other!r} beside {counts!r}"


def detail_errors(project: Project, ticket: Ticket, detail: Callable[[], str | None]) -> list[str]:
    """What is wrong with the link to the ticket's detail text."""
    try:
        reference = parse_history_reference(project.ids, ticket.id, ticket.body)
        if reference is not None:
            check_linked_detail(project.ids, ticket.id, reference, detail())
    except HistoryContractError as exc:
        return [str(exc)]
    return []


def size_errors(project: Project, size: int) -> list[str]:
    limit = project.files.max_ticket_bytes
    return [f"ticket file exceeds the {limit}-byte cap; run taskctl migrate"] if limit is not None and size > limit else []


def _doubts(project: Project, ticket: Ticket, meta: dict[str, str]) -> Iterator[str]:
    """Where a reader chooses, or takes a default, without a word. An import refuses it."""
    ids = project.ids
    inline = parse_inline_meta(project, ticket.body)
    for cell, said in differing_cells(project, ticket).items():
        if cell not in ("Status", "Priority", *inline):  # these are errors of validate
            yield f"{cell} says {said!r}, which is read as something else"
    if "Classification" in meta and not meta["Classification"].strip():
        yield f"Classification is empty"
    for name in ticket.depends_on:
        written, meant = name.partition("(")[0].strip(), canonical_root(ids, name)
        if meant != written and ids.looks_like_id(name) and ids.parse(meant) is not None:
            yield f"depends on {name!r}, which only some commands take for {meant}. Write the id itself"
        elif ids.looks_like_id(name) and ids.parse(written) is None and not name.startswith(f"{ids.prefix}-"):
            yield f"depends on {name!r}, which is no id: they look like {ids.example}"
    table = fields_table(ticket.body) or first_table(ticket.body)
    rows = [(row["key"].strip(), row["val"].strip()) for row in FIELD_RE.finditer(table)]
    yield from (f"the row {name} is there twice, with {values}" for name, values in unequal(rows))
    for cell in LIST_CELLS:
        text = meta.get(cell, "")
        entries = dependency_parts(text) if cell == "Depends On" else [part.strip() for part in text.split(",")]
        if "None" in entries and any(part not in ("", "None") for part in entries):
            yield f"{cell} names both None and entries: {meta[cell]!r}"
    bold = [(name, value) for name, value in inline_fields(project, ticket.body) if name != "Status"]
    yield from (
        f"the bold field {name} is there twice, with {values}" for name, values in unequal(bold)
    )
    if len(links := set(links_in(ticket.body))) > 1:
        named = ", ".join(sorted(f"{link.number}.md with the digest {link.digest[:12]}..." for link in links))
        yield f"links to more than one detail text: {named}. Only the first link is ever checked"


def copies(ticket: Ticket, meta: dict[str, str]) -> Iterator[tuple[str, str, str, str]]:
    """Where the text says something else than the field that counts: the id, the field, the
    value that counts and the other one."""
    for rows in _further_tables(ticket.body):
        if ("Ticket", ticket.id) in rows:
            yield from (
                (ticket.id, cell, meta.get(cell, ""), other)
                for cell in ALL_ROWS
                for name, other in dict.fromkeys(rows)
                if name == cell and other != meta.get(cell, "")
            )
    heading = unescape_cell(ticket.body.partition("\n")[0].partition(":")[2].strip())
    if heading != ticket.title.strip():
        yield ticket.id, "heading", ticket.title, heading


def _further_tables(text: str) -> Iterator[list[tuple[str, str]]]:
    """The rows of every table of fields but the one that counts, also of those that no other
    reader takes for one, as a later row hides an earlier one."""
    counts = trimmed(fields_table(text) or first_table(text))
    for match in TABLE.finditer(text):
        table = trimmed(match[0])
        if table == counts:
            counts = None  # another one like it is a further one
            continue
        rows = [(row["key"].strip(), unescape_cell(row["val"].strip())) for row in FIELD_RE.finditer(table)]
        names = {name for name, _value in rows}
        if set(REQUIRED_ROWS) <= names or any(name == "Field" and value.casefold() == "value" for name, value in rows):
            yield rows


def trimmed(table: str) -> str:
    return "\n".join(line.strip() for line in table.strip().split("\n"))


def unequal(pairs: Iterable[tuple[str, str]]) -> list[tuple[str, str]]:
    """The names that are there with several values, and these."""
    found: dict[str, dict[str, None]] = defaultdict(dict)
    for name, value in pairs:
        found[name][value] = None
    return [(name, " and ".join(map(repr, values))) for name, values in found.items() if len(values) > 1]
