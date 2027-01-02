"""One ticket as a Markdown file: a heading, a table of fields, and the text.

The table's cells are escaped when written and unescaped when read, each once, so that a
ticket always holds the plain text and any number of edits gives the same file.
"""

from __future__ import annotations

import dataclasses
import errno
import os
import re
import stat
from collections.abc import Collection, Iterator, Sequence
from pathlib import Path

from sessionbay_tasks.components import ComponentRules
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.markdown_fences import fenced_line_flags
from sessionbay_tasks.model import (
    TICKET_TEMPLATE_PLACEHOLDERS,
    Classification,
    Effort,
    Priority,
    Ticket,
    TicketStatus,
    TicketType,
)
from sessionbay_tasks.settings import Project

STATUS_DIRS = ("todo", "in-progress", "future", "archived")

FIELD_RE = re.compile(r"^\|\s*(?P<key>[A-Za-z ]+?)\s*\|\s*(?P<val>.*?)\s*\|$", re.MULTILINE)

#: The rows that every ticket must have.
REQUIRED_ROWS: tuple[str, ...] = (
    "Ticket", "Title", "Type", "Priority", "Status", "Component",
    "Created", "Updated", "Depends On", "Effort", "Related",
)
#: Written only where a restructuring closed the ticket.
REPLACED_BY = "Replaced By"
#: All rows that the engine knows.
ALL_ROWS: tuple[str, ...] = (*REQUIRED_ROWS, "Classification", "Labels", "Allowed Models", REPLACED_BY)
_KEY_WIDTH = 12
_VALUE_WIDTH = 30

_DIR_TO_STATUS: dict[str, TicketStatus] = {
    "todo": TicketStatus.TODO,
    "in-progress": TicketStatus.IN_PROGRESS,
    "future": TicketStatus.FUTURE,
    "archived": TicketStatus.DONE,
}
_STATUS_BY_CELL = {
    "done": TicketStatus.DONE,
    "rejected": TicketStatus.REJECTED,
    "in-progress": TicketStatus.IN_PROGRESS,
    "todo": TicketStatus.TODO,
    "future": TicketStatus.FUTURE,
}

# Tickets written by hand may have bold fields instead of a table. Only those above the first
# section count: a bold word in the text is no field.
_INLINE_KEYS: dict[str, str] = {
    "ticket": "Ticket",
    "title": "Title",
    "type": "Type",
    "pri": "Priority",
    "priority": "Priority",
    "status": "Status",
    "component": "Component",
    "area": "Component",
    "created": "Created",
    "updated": "Updated",
    "depends on": "Depends On",
    "effort": "Effort",
    "related": "Related",
    "classification": "Classification",
    "labels": "Labels",
    "allowed models": "Allowed Models",
}
_INLINE_FIELD_RE = re.compile(
    r"\*\*(?P<key>"
    + "|".join(re.escape(key) for key in _INLINE_KEYS)
    + r")\s*:\*\*\s*(?P<value>.*?)(?=\s*(?:[·|])\s*\*\*|\s*(?:\n|$))",
    re.IGNORECASE,
)
_NONE_WHEN_EMPTY = frozenset({"Depends On", "Related", "Labels", "Allowed Models"})


# ---------------------------------------------------------------------- cells and tables


def escape_cell(value: str) -> str:
    r"""Make text safe for one table cell: ``|`` would open another cell and a line break
    another row. A backslash is escaped first, so that ``\|`` is not escaped twice."""
    return (
        value.replace("\\", "\\\\")
        .replace("|", "\\|")
        .replace("\r\n", " ")
        .replace("\r", " ")
        .replace("\n", " ")
    )


def unescape_cell(value: str) -> str:
    """The inverse of :func:`escape_cell`, except for line breaks, which stay spaces."""
    out: list[str] = []
    i = 0
    while i < len(value):
        if value[i] == "\\" and i + 1 < len(value):
            i += 1
        out.append(value[i])
        i += 1
    return "".join(out)


def table_fields(table: str) -> dict[str, str]:
    """The rows of a table as they are in the file."""
    return {m.group("key").strip(): m.group("val").strip() for m in FIELD_RE.finditer(table)}


def _is_fields_table(fields: dict[str, str]) -> bool:
    """The table with the header "Field | Value", or one without it that has all rows."""
    return bool(fields.get("Ticket")) and (
        fields.get("Field", "").casefold() == "value" or set(REQUIRED_ROWS).issubset(fields)
    )


def starts_with_fields_table(ids: TicketIds, text: str, ticket_id: str | None = None) -> bool:
    """Whether the text, with or without a heading, begins with a table of a ticket's fields, of that id when one
    is given."""
    text = _trimmed(text)
    if ids.heading.match(text):
        text = _trimmed(text.partition("\n")[2])
    text = text.lstrip()
    if not text.startswith("|"):
        return False
    fields = table_fields(first_table(text))
    if not _is_fields_table(fields):
        return False
    return fields["Ticket"] == ticket_id if ticket_id is not None else ids.parse(fields["Ticket"]) is not None


def first_table(text: str) -> str:
    table_lines: list[str] = []
    for line in text.splitlines():
        stripped = line.strip()
        if stripped.startswith("|") and stripped.endswith("|"):
            table_lines.append(line)
        elif table_lines:
            break
    return "\n".join(table_lines)


def fields_table(text: str, ticket_id: str | None = None) -> str:
    """The ticket's own table, of that id when one is given. Another table may be before it."""
    return next(fields_tables(text, ticket_id), "")


def fields_tables(text: str, ticket_id: str | None = None) -> Iterator[str]:
    """All tables of a ticket's fields. Only the first is read and written."""
    for match in re.finditer(r"(?m)^(?:[ \t]*\|[^\n]*\|[ \t]*(?:\n|$))+", text):
        table = match.group(0).rstrip("\n")
        fields = table_fields(table)
        if ticket_id is not None and fields.get("Ticket") != ticket_id:
            continue
        if _is_fields_table(fields):
            yield table


def parse_meta(text: str) -> dict[str, str]:
    """The fields of the ticket's table as plain text."""
    table = fields_table(text) or first_table(text)
    return {key: unescape_cell(value) for key, value in table_fields(table).items()}


def without_repeated_tables(text: str, ticket_id: str) -> str:
    """Drop copies of the ticket's table that follow it directly. A table after any text is
    the author's."""
    first = fields_table(text, ticket_id)
    if not first:
        return text
    start = text.find(first)
    if start < 0 or "\n## " in text[:start]:
        return text
    first_fields = table_fields(first)
    cursor = start + len(first)
    while True:
        space = re.match(r"(?:[ \t]*\n)+", text[cursor:])
        candidate_start = cursor + (space.end() if space else 0)
        if not text.startswith("|", candidate_start):
            return text
        candidate = first_table(text[candidate_start:])
        fields = table_fields(candidate)
        is_copy = (
            fields.get("Ticket") == ticket_id
            and fields.get("Field", "").casefold() == "value"
            and set(REQUIRED_ROWS).issubset(fields)
            and fields == first_fields
        )
        if not is_copy:
            return text
        text = text[:cursor] + text[candidate_start + len(candidate):]


# ---------------------------------------------------------------------- headings


def demote_h1s(text: str) -> str:
    """Make first-level headings second-level ones, outside code."""
    return "".join(
        "## " + line[2:] if not inside and line.startswith("# ") else line
        for line, inside in fenced_line_flags(text.splitlines(keepends=True))
    )


def h1s_outside_code(text: str) -> list[tuple[int, int, str]]:
    """The start, the end and the text of each first-level heading."""
    headings: list[tuple[int, int, str]] = []
    offset = 0
    for line, inside in fenced_line_flags(text.splitlines(keepends=True)):
        if not inside and line.startswith("# "):
            heading = line.rstrip("\r\n")
            headings.append((offset, offset + len(heading), heading))
        offset += len(line)
    return headings


# ---------------------------------------------------------------------- reading


def parse_inline_meta(project: Project, text: str) -> dict[str, str]:
    """The bold fields with the values that a table would hold. The last of each counts."""
    result: dict[str, str] = {}
    for key, written in inline_fields(project, text):
        value = _inline_value(key, written, project.ids, project.components)
        result[key] = (value or "None") if key in _NONE_WHEN_EMPTY else value
    return result


def inline_fields(project: Project, text: str) -> list[tuple[str, str]]:
    """The bold fields as they are written, in their order: those above the first section, and those below an old heading that an
    earlier migration put into the description."""
    regions = [text.partition("\n## ")[0]]
    old_heading = project.ids.heading_in_description.search(text)
    if old_heading is not None:
        regions.append(text[old_heading.end():].partition("\n## ")[0])
    return [
        (_INLINE_KEYS[match.group("key").casefold()], match.group("value").strip())
        for region in regions for match in _INLINE_FIELD_RE.finditer(region)
    ]


def _inline_value(key: str, value: str, ids: TicketIds, components: ComponentRules) -> str:
    """Reduce a field that was written with remarks to the value the table would hold."""
    if key == "Depends On" and value.casefold() != "none":
        return ", ".join(dict.fromkeys(found.upper() for found in ids.in_text.findall(value)))
    if key == "Type":
        return _inline_type(value)
    if key == "Status":
        status = value.casefold()
        for starts, name in (
            (("done",), "Done"), (("todo", "planning"), "Todo"), (("future",), "Future"),
            (("rejected",), "Rejected"), (("in progress", "in-progress"), "In Progress"),
        ):
            if status.startswith(starts):
                return name
    if key == "Priority" and (found := re.match(r"P[0-3]\b", value, re.IGNORECASE)):
        return found.group(0).upper()
    if key == "Component":
        return components.normalize(value) or value
    if key == "Effort":
        # Of a range like "S-M" the larger one counts.
        if span := re.fullmatch(r"([SML])\s*[-–]\s*([SML])", value, re.IGNORECASE):
            return max(span.groups(), key="SML".index).upper()
        if single := re.match(r"([SML])\b", value, re.IGNORECASE):
            return single.group(1).upper()
    return value


def _inline_type(value: str) -> str:
    if known := re.match(r"(Task|Bug|Feature|Epic)\b", value, re.IGNORECASE):
        return known.group(1).title()
    if value.casefold().startswith("enhancement"):
        return "Feature"
    if re.match(r"(?:refactor|hardening|chore|generator-infrastructure)\b", value, re.IGNORECASE):
        return "Task"
    return value


def _effective_meta(project: Project, meta: dict[str, str], text: str) -> dict[str, str]:
    """The table with the bold fields over it: where both are, an earlier migration may have
    filled the table with defaults. Only the table's status counts, as the bold one is often
    from long ago. ``validate`` reports where the two differ."""
    inline = parse_inline_meta(project, text)
    if "Status" in meta:
        inline.pop("Status", None)
    return {**meta, **inline}


def split_list(raw: str) -> tuple[str, ...]:
    """The entries of a cell that holds a list, () for "None"."""
    if not raw or raw.strip() == "None":
        return ()
    return tuple(part.strip() for part in raw.split(",") if part.strip() and part.strip() != "None")


def dependency_parts(text: str) -> list[str]:
    """What the commas of a list of dependencies separate, empty parts too. A comma in parentheses belongs to the
    note: "TASK-001 (a, b)" is one. A parenthesis without its other one means nothing, so that it
    hides none of the entries after it."""
    opened: list[int] = []
    pairs: dict[int, int] = {}
    for at, char in enumerate(text):
        if char == "(":
            opened.append(at)
        elif char == ")" and opened:
            pairs[opened.pop()] = at
    parts, start, at = [], 0, 0
    while at < len(text):
        if at in pairs:
            at = pairs[at]
        elif text[at] == ",":
            parts.append(text[start:at].strip())
            start = at + 1
        at += 1
    return [*parts, text[start:].strip()]


def split_dependency_cell(raw: str) -> tuple[str, ...]:
    """As :func:`split_list`, for the cell "Depends On"."""
    return tuple(part for part in dependency_parts(raw) if part and part != "None")


def status_cell(raw: str) -> str:
    """The form in which spellings of one status are equal."""
    return raw.lower().replace(" ", "-")


def status_of_cell(raw: str) -> TicketStatus | None:
    """The status that a cell names, None when it names none exactly ("Done (see below)")."""
    return _STATUS_BY_CELL.get(status_cell(raw))


def open_own_file(path: Path, flags: int) -> int:
    """Open a regular file of this user that has no other name, and nothing else: no link,
    no pipe. The caller closes it."""
    fd = os.open(path, flags | os.O_NOFOLLOW | os.O_CLOEXEC | os.O_NONBLOCK, 0o600)
    try:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or info.st_nlink != 1:
            raise OSError(errno.EPERM, "refused: not a plain file of this user", path)
    except BaseException:
        os.close(fd)
        raise
    return fd


def read_own_file(path: Path) -> str:
    """The text of such a file. A repository can hold a link where a file of the board is expected, to a file
    outside of it, whose text would then be shown or committed."""
    fd = open_own_file(path, os.O_RDONLY)
    try:
        stream = os.fdopen(fd, encoding="utf-8")
    except BaseException:
        os.close(fd)
        raise
    with stream:
        return stream.read()


def unknown_word(cell: str, raw: str) -> bool:
    """Whether a reader takes the default for what this cell says. An empty one says nothing."""
    kind = {"Type": TicketType, "Effort": Effort, "Classification": Classification}.get(cell)
    if kind is None or not raw.strip():
        return False
    return _member(kind, _type_word(raw) if kind is TicketType else raw, None) is None


def _type_word(raw: str) -> str:
    """The first of "Task/Bug"."""
    return raw.split("/")[0]


def _member(kind, raw: str, default):
    try:
        return kind(raw.strip())
    except ValueError:
        return default


def _ticket(
    project: Project, meta: dict[str, str], *, ticket_id: str, title: str, status: TicketStatus,
    priority: Priority, body: str,
) -> Ticket:
    """A ticket of the fields, with a default for each that is missing or unknown."""
    return Ticket(
        id=ticket_id,
        title=meta.get("Title", title),
        type=_member(TicketType, _type_word(meta.get("Type", "Task")), TicketType.TASK),
        priority=_member(Priority, meta.get("Priority", priority.value), priority),
        status=status,
        component=project.components.normalize(meta.get("Component", "")),
        created=meta.get("Created", ""),
        updated=meta.get("Updated", ""),
        depends_on=split_dependency_cell(meta.get("Depends On", "None")),
        effort=_member(Effort, meta.get("Effort", "M"), Effort.M),
        related=meta.get("Related", "None"),
        body=body,
        classification=_member(
            Classification, meta.get("Classification", "other"), Classification.OTHER
        ),
        labels=split_list(meta.get("Labels", "")),
        allowed_models=split_list(meta.get("Allowed Models", "")),
        replaced_by=split_list(meta.get(REPLACED_BY, "")),
    )


def parse_file(
    project: Project, path: Path, dir_name: str, *, require_complete: bool = False
) -> tuple[Ticket, dict[str, str]] | None:
    """The ticket and the fields as they are in its table, where a missing one can still be
    seen. None when the file's name is no ticket's or the file cannot be read; the latter is
    raised with *require_complete*."""
    name = project.ids.file_name.match(path.name)
    if not name:
        return None
    try:
        text = read_own_file(path)
    except OSError:
        if require_complete:
            raise
        return None
    return parse_text(
        project, text, ticket_id=project.ids.format(int(name.group(1))), title=path.stem, dir_name=dir_name,
        priority=Priority(f"P{name.group(2)}"),
    )


def parse_text(
    project: Project, text: str, *, ticket_id: str, title: str, dir_name: str, priority: Priority
) -> tuple[Ticket, dict[str, str]]:
    """The same for a file's text. *title* and *priority* are those of its name."""
    meta = parse_meta(text)
    effective = _effective_meta(project, meta, text)
    status = status_of_cell(effective.get("Status", ""))
    ticket = _ticket(
        project, effective, ticket_id=ticket_id, title=title,
        status=status if status is not None else _DIR_TO_STATUS.get(dir_name, TicketStatus.TODO),
        priority=priority, body=text,
    )
    return ticket, meta


def parse_ticket(project: Project, path: Path, dir_name: str) -> Ticket | None:
    parsed = parse_file(project, path, dir_name)
    return parsed[0] if parsed is not None else None


def parse_legacy_file(
    project: Project, path: Path, dir_name: str
) -> tuple[Ticket, dict[str, str]] | None:
    """A ticket whose file has another name, known by its heading."""
    try:
        text = read_own_file(path)
    except OSError:
        return None
    heading = project.ids.heading.search(text)
    if heading is None:
        return None
    meta = parse_meta(text)
    effective = _effective_meta(project, meta, text)
    ticket_id = effective.get("Ticket", heading.group(1)).strip().upper()
    if project.ids.parse(ticket_id) is None:
        ticket_id = heading.group(1)
    status = status_of_cell(effective.get("Status", "").strip())
    ticket = _ticket(
        project, effective,
        ticket_id=ticket_id,
        title=path.stem,
        status=status if status is not None else _DIR_TO_STATUS.get(dir_name, TicketStatus.TODO),
        priority=Priority.P2,
        body=text,
    )
    return ticket, meta


# ---------------------------------------------------------------------- writing


#: A file system takes names of 255 bytes.
_SLUG_LENGTH = 200


def file_name(ticket: Ticket) -> str:
    """``<id>-<priority>-<first five words of the title>.md``."""
    words = re.sub(r"[^a-z0-9\s]", "", ticket.title.lower()).split()
    slug = "-".join(words[:5])[:_SLUG_LENGTH] or "task"
    return f"{ticket.id}-{ticket.priority.value}-{slug}.md"


def meta_row(key: str, value: str) -> str:
    """One row of the table. *value* is escaped already."""
    return f"| {key:<{_KEY_WIDTH}} | {value:<{_VALUE_WIDTH}} |"


def _joined(values: Sequence[str]) -> str:
    return escape_cell(", ".join(values) if values else "None")


def meta_fields(ticket: Ticket) -> dict[str, str]:
    """The rows of the table in their order, escaped."""
    return {
        "Ticket": ticket.id,
        "Title": escape_cell(ticket.title),
        "Type": ticket.type.value,
        "Priority": ticket.priority.value,
        "Status": ticket.status.value,
        "Component": escape_cell(ticket.component),
        "Created": ticket.created,
        "Updated": ticket.updated,
        "Depends On": _joined(ticket.depends_on),
        "Effort": ticket.effort.value,
        "Related": escape_cell(ticket.related),
        "Classification": ticket.classification.value,
        "Labels": _joined(ticket.labels),
        "Allowed Models": _joined(ticket.allowed_models),
        **({REPLACED_BY: _joined(ticket.replaced_by)} if ticket.replaced_by else {}),
    }


def _head(ticket: Ticket) -> str:
    rows = "\n".join(meta_row(key, value) for key, value in meta_fields(ticket).items())
    return (
        f"# {ticket.id}: {escape_cell(ticket.title)}\n\n"
        "| Field        | Value                          |\n"
        "|--------------|--------------------------------|\n"
        f"{rows}"
    )


def update_meta(
    body: str, ticket: Ticket, *, source_ticket_id: str | None = None, only: Collection[str] | None = None
) -> str:
    """Write the ticket's fields into the table of *body* and leave the rest as it is. A row
    that the table lacks is added, or the field would be lost. With *only* these rows are
    written and no other."""
    table = fields_table(body, source_ticket_id or ticket.id)
    if not table:
        return body
    fields = {key: value for key, value in meta_fields(ticket).items() if only is None or key in only}
    seen: set[str] = set()

    def replace(match: re.Match[str]) -> str:
        key = match.group("key").strip()
        if key not in fields:
            return match.group(0)
        seen.add(key)
        return meta_row(key, fields[key])

    updated = "\n".join([
        FIELD_RE.sub(replace, table),
        *(meta_row(key, value) for key, value in fields.items() if key not in seen),
    ])
    start = body.find(table)
    return body[:start] + updated + body[start + len(table):]


def render(ids: TicketIds, ticket: Ticket, *, body_is_document: bool = True) -> str:
    """The whole file of a ticket.

    A body that is the ticket's document already, with its heading and its table, is updated
    in place. Any other body is text: it goes below a new heading and table, even if it looks
    like a ticket. Only a ticket without a body gets the template's empty sections.
    """
    if body_is_document and ticket.body:
        heading = ids.canonical_heading.match(ticket.body)
        if heading and heading.group(1) == ticket.id and fields_table(ticket.body, ticket.id):
            return _update_document(ids, ticket)

    head = _head(ticket)
    if ticket.body and ticket.body.strip():
        text = _trimmed(ticket.body)
        if _is_own_heading(ids, ticket, text.partition("\n")[0].rstrip(), body_is_document):
            text = text.partition("\n")[2].lstrip()
        if re.search(r"^## Description\s*$", text, re.MULTILINE):
            return f"{head}\n\n{text}\n"
        return f"{head}\n\n## Description\n\n{text}\n"

    fill_in, to_do, if_applicable = TICKET_TEMPLATE_PLACEHOLDERS
    return (
        f"{head}\n\n"
        f"## Description\n\n{fill_in}\n\n"
        f"## Motivation\n\n{fill_in}\n\n"
        f"## Acceptance Criteria\n\n{to_do}\n\n"
        f"## Implementation Notes\n\n{if_applicable}\n\n"
        f"## Test Plan\n\n{if_applicable}\n"
    )


def without_own_heading(ids: TicketIds, ticket: Ticket, text: str) -> str:
    """A text that the caller wrote, without a first line that is exactly the ticket's own heading."""
    line, _newline, rest = _trimmed(text).partition("\n")
    return rest if _is_own_heading(ids, ticket, line.rstrip(), in_document=False) else text


def _is_own_heading(ids: TicketIds, ticket: Ticket, line: str, in_document: bool) -> bool:
    """Whether the line is this ticket's heading, which the new one takes the place of. In a text that the caller wrote
    only the exact one is: every other first line is the author's. The heading of the ticket's own file can be in an
    older form."""
    if line in (f"# {ticket.id}: {escape_cell(ticket.title)}", f"# {ticket.id}: {ticket.title}"):
        return True
    named = ids.heading.match(line)
    return in_document and named is not None and named.group(1) == ticket.id


def _trimmed(text: str) -> str:
    """Without what is blank around it. The first line keeps its indentation, which makes it code."""
    return re.sub(r"\A(?:[ \t]*\r?\n)+", "", text).rstrip()


def author_text(ids: TicketIds, ticket: Ticket) -> tuple[str, bool]:
    """What the author wrote, without the heading and the table of fields, and whether it can be
    written back as the text of the ticket: not if some of it stands above the table, where a
    change of the text leaves it."""
    table = fields_table(ticket.body, ticket.id)
    before, _, after = ticket.body.partition(table) if table else ("", "", ticket.body)
    heading = ids.heading.match(before or after)
    if heading is not None:
        line = (before or after).partition("\n")
        before, after = (line[2], after) if before else ("", line[2])
    text = "\n\n".join(part for part in (_trimmed(before), _trimmed(after)) if part)
    return text, bool(table) and not before.strip()


def as_stored(project: Project, ticket: Ticket, *, body_is_document: bool = True) -> Ticket:
    """The ticket as a file would give it back, for a store without files: its document as the
    body, and the fields as that document's table holds them. Bold fields do not count."""
    ticket = dataclasses.replace(ticket, component=project.components.normalize(ticket.component))
    document = render(project.ids, ticket, body_is_document=body_is_document)
    # Only now, as a file's line ends change when it is read and not when it is written.
    document = document.replace("\r\n", "\n").replace("\r", "\n")
    cells = {
        key: unescape_cell(value)
        for key, value in table_fields(fields_table(document, ticket.id)).items()
    }
    # A row of this name that the author wrote is no redirect.
    return dataclasses.replace(fields_of(project, ticket, cells, body=document), replaced_by=ticket.replaced_by)


def fields_of(project: Project, ticket: Ticket, cells: dict[str, str], *, body: str) -> Ticket:
    """What the cells of *ticket*'s table say. One that is missing or unknown has a default."""
    return _ticket(
        project, cells, ticket_id=ticket.id, title=ticket.title,
        status=status_of_cell(cells.get("Status", "")) or ticket.status,
        priority=ticket.priority, body=body,
    )


def _update_document(ids: TicketIds, ticket: Ticket) -> str:
    canonical = f"# {ticket.id}: {escape_cell(ticket.title)}"
    rendered = update_meta(ticket.body, ticket)
    if ids.heading.match(rendered) is None:
        return canonical + "\n\n" + rendered.lstrip()
    _heading, newline, rest = rendered.partition("\n")
    return canonical + newline + rest


def chunk_body(ticket: Ticket, members: Sequence[Ticket]) -> str:
    """The document of an Epic that bundles *members*, with a table of them as they are now.
    The members do not depend on the Epic."""
    rows = "\n".join(
        f"| G{i} | {member.id} | {member.priority.value} | {escape_cell(member.title)} |"
        for i, member in enumerate(members, 1)
    )
    return (
        f"{_head(ticket)}\n\n"
        "## Description\n\n"
        f"Implementation chunk bundling {len(members)} ticket(s) into one planned "
        "feature.  Members are listed below (snapshot at synthesis; they do "
        "NOT depend_on this Epic).\n\n"
        "| G# | Ticket | Priority | One-line |\n"
        "|----|--------|----------|----------|\n"
        f"{rows}\n"
    )


def render_migrated(ids: TicketIds, ticket: Ticket, *, source_ticket_id: str) -> str:
    """The canonical file of a ticket that is in any older form. Nothing the author wrote is
    dropped, except headings that named the ticket."""
    heading = f"# {ticket.id}: {escape_cell(ticket.title)}"
    source = without_repeated_tables(ticket.body, source_ticket_id)
    if not fields_table(source, source_ticket_id):
        # A document without a table becomes the description of a new one.
        text = ids.replaceable_heading.sub("", source, count=1).lstrip()
        return render(ids, dataclasses.replace(ticket, body=text))
    # A function, as a title may hold a backslash.
    text = ids.replaceable_heading.sub(lambda _match: heading, source, count=1)
    if ids.canonical_heading.match(text) is None:
        text = _heading_first(ids, ticket, heading, text)
    # The table still has the old id when the ticket got a new one.
    text = update_meta(text, ticket, source_ticket_id=source_ticket_id)
    return render(ids, dataclasses.replace(ticket, body=text))


def _heading_first(ids: TicketIds, ticket: Ticket, heading: str, text: str) -> str:
    """Move the heading to the top. What was above it follows it."""
    h1s = h1s_outside_code(text)
    own = [h1 for h1 in h1s if re.match(rf"#\s+{re.escape(ticket.id)}:", h1[2])]
    found = (own or h1s or [None])[0]
    if found is None:
        return heading + "\n\n" + text.lstrip()
    start, end, words = found
    named = ids.canonical_heading.match(words)
    above = demote_h1s(text[:start].strip())
    kept = "" if named is not None and named.group(1) == ticket.id else "##" + words[1:]
    parts = [heading, *(part for part in (above, kept) if part), text[end:].lstrip("\n")]
    return "\n\n".join(parts)


def split_dependencies(
    ids: TicketIds, raw: Sequence[str], known: Collection[str]
) -> tuple[list[str], list[str]]:
    """The dependencies that are tickets, each once and with its note, and the rest."""
    found: list[str] = []
    rest: list[str] = []
    seen: set[str] = set()
    for entry in raw:
        name = entry.partition("(")[0].strip()
        if ids.parse(name) is not None and name in known and name not in seen:
            seen.add(name)
            found.append(entry.strip())
        else:
            rest.append(entry)
    return found, rest
