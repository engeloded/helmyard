"""Changing a ticket's document in place, for a restructuring, and the proof that nothing else
of it changed.

The program has no undo, so a text that an author wrote stays letter for letter. Each step is
done by one function and then looked at by another one, which compares the two documents and
knows nothing of how the first one works.
"""

from __future__ import annotations

from collections.abc import Collection, Sequence

from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.markdown_fences import fenced_line_flags
from sessionbay_tasks.model import Ticket
from sessionbay_tasks.ticket_file import FIELD_RE, escape_cell, fields_table, meta_fields, meta_row, update_meta

MERGED = "## Merged tickets"
_DESCRIPTION = "## Description"


class DocumentError(ValueError):
    """The document cannot be changed without changing more of it than was asked."""


def plain_line_ends(text: str) -> str:
    return text.replace("\r\n", "\n").replace("\r", "\n")


# ---------------------------------------------------------------------- the three changes


def with_fields(ids: TicketIds, document: str, ticket: Ticket, rows: Collection[str]) -> str:
    """The document with these *rows* as *ticket* has them, and with its title in the heading if
    the title is one of them."""
    _parts(document, ticket.id)
    changed = update_meta(document, ticket, only=rows)
    if "Title" in rows:
        heading = ids.canonical_heading.match(changed)
        if heading is None or heading.group(1) != ticket.id:
            raise DocumentError("its text does not begin with its own heading, which the title would change")
        _old, newline, rest = changed.partition("\n")
        changed = f"# {ticket.id}: {escape_cell(ticket.title)}{newline}{rest}"
    _check_fields(document, changed, ticket, rows)
    return changed


def with_text(document: str, ticket_id: str, text: str) -> str:
    """The document with *text* below its table in place of what was there."""
    above, table, _below = _parts(document, ticket_id)
    given = without_blank_ends(text)
    section = given if _has_description(given) else f"{_DESCRIPTION}\n\n{given}"
    changed = f"{above}{table}\n\n{section}\n"
    _check_text(document, changed, ticket_id, text)
    return changed


def with_merged(document: str, ticket_id: str, entries: Sequence[str]) -> str:
    """The document with a line for each ticket that was merged into it."""
    lines = document.splitlines(keepends=True)
    flags = [inside for _line, inside in fenced_line_flags(lines)]
    at = next((n for n, line in enumerate(lines) if not flags[n] and line.rstrip() == MERGED), None)
    added = "".join(f"- {entry}\n" for entry in entries)
    if at is None:
        end = "" if document.endswith("\n") else "\n"
        changed = f"{document}{end}\n{MERGED}\n\n{added}"
    else:
        last = at + 1
        while last < len(lines) and not lines[last].strip():
            last += 1
        listed = last < len(lines) and lines[last].startswith("- ")
        while listed and last < len(lines) and lines[last].startswith("- "):
            last += 1
        if listed:
            before = "".join(lines[:last])
            changed = f"{before}{'' if before.endswith(chr(10)) else chr(10)}{added}{''.join(lines[last:])}"
        else:
            before = "".join(lines[:at + 1])
            changed = f"{before}{'' if before.endswith(chr(10)) else chr(10)}\n{added}{''.join(lines[at + 1:])}"
    _check_merged(document, changed, entries)
    return changed


def without_blank_ends(text: str) -> str:
    """A given text without blank lines at its start and end. Its first line stays indented."""
    lines = plain_line_ends(text).split("\n")
    while lines and not lines[0].strip():
        lines.pop(0)
    while lines and not lines[-1].strip():
        lines.pop()
    return "\n".join(lines)


def between(document: str, ticket_id: str) -> str:
    """What stands between the heading and the table."""
    return _parts(document, ticket_id)[0].partition("\n")[2].strip()


def _has_description(text: str) -> bool:
    return any(line.rstrip() == _DESCRIPTION for line in text.split("\n"))


def _parts(document: str, ticket_id: str) -> tuple[str, str, str]:
    """What is above the ticket's table, the table, and what is below it."""
    table = fields_table(document, ticket_id)
    if not table:
        raise DocumentError("its text has no table of its fields")
    start = document.index(table)
    return document[:start], table, document[start + len(table):]


# ---------------------------------------------------------------------- what changed is looked at


def _check_fields(before: str, after: str, ticket: Ticket, rows: Collection[str]) -> None:
    (above, table, below), (new_above, new_table, new_below) = _parts(before, ticket.id), _parts(after, ticket.id)
    if "Title" in rows:
        above, new_above = above.partition("\n")[2], new_above.partition("\n")[2]
    wanted = {meta_row(key, value) for key, value in meta_fields(ticket).items() if key in rows}
    if (above, below) != (new_above, new_below) or _other_rows(table, rows) != _other_rows(new_table, rows):
        raise DocumentError("more of its text would change than the fields")
    written = {line for line in new_table.split("\n") if _key(line) in rows}
    if written != wanted:
        raise DocumentError("its fields would not be written as they are")


def _other_rows(table: str, rows: Collection[str]) -> list[str]:
    return [line for line in table.split("\n") if _key(line) not in rows]


def _key(line: str) -> str | None:
    found = FIELD_RE.match(line)
    return found["key"].strip() if found else None


def _check_text(before: str, after: str, ticket_id: str, text: str) -> None:
    (above, table, _old), (new_above, new_table, below) = _parts(before, ticket_id), _parts(after, ticket_id)
    given = [line for line in plain_line_ends(text).split("\n")]
    while given and not given[0].strip():
        del given[0]
    while given and not given[-1].strip():
        del given[-1]
    wanted = "\n".join(given)
    if (above, table) != (new_above, new_table) or below not in (
        f"\n\n{wanted}\n", f"\n\n{_DESCRIPTION}\n\n{wanted}\n"
    ):
        raise DocumentError("the given text would not be written as it is")


def _check_merged(before: str, after: str, entries: Sequence[str]) -> None:
    """Only whole lines were put in, at one place, outside of code: these and one heading."""
    old, new = before.split("\n"), after.split("\n")
    start = next((n for n, (a, b) in enumerate(zip(old, new)) if a != b), min(len(old), len(new)))
    lines = [f"- {entry}" for entry in entries]
    for first in range(start, -1, -1):  # an added line can be like the one before it
        added = new[first:first + len(new) - len(old)]
        if new[:first] == old[:first] and new[first + len(added):] == old[first:] and (
            [line for line in added if line and line != MERGED] == lines and added.count(MERGED) <= 1
        ):
            flags = [inside for _line, inside in fenced_line_flags(new)]
            if any(flags[n] for n in range(first, first + len(added)) if new[n]):
                break
            return
    raise DocumentError("a line for the merged tickets cannot be added to its text without changing more of it")
