"""``INDEX.md``, the overview of a board: one row for each ticket, in a table by its status.

The tickets are the truth and the index follows them. A write changes only the rows of its
tickets; the migration writes the whole file anew.
"""

from __future__ import annotations

import re
from collections.abc import Callable, Iterable, Sequence
from pathlib import PurePosixPath

from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.markdown_fences import fenced_line_flags
from sessionbay_tasks.model import TERMINAL_STATUSES, Ticket, TicketStatus
from sessionbay_tasks.ticket_file import escape_cell, file_name

FILE_NAME = "INDEX.md"

_IN_PROGRESS = "## In Progress"
_FUTURE = "## Future (Parked)"
_ARCHIVED = "## Recently Archived"
_SEPARATOR_RE = re.compile(r"^\s*\|\s*:?-{2,}.*\|\s*$")

_CELL_BORDER_RE = re.compile(r"(?<!\\)\|(?=.*\S)")  # the one at the end of a line may be missing
_PRIORITY_CELL_RE = re.compile(r"(?<!\\)\|\s*P[0-3]\s*\|")

_ACTIVE_HEAD = (
    "| Ticket | Type | Pri | Component | Title | Effort | Depends On |\n"
    "|--------|------|-----|-----------|-------|--------|------------|\n"
)
_FUTURE_HEAD = (
    "| Ticket | Type | Pri | Component | Title | Notes |\n"
    "|--------|------|-----|-----------|-------|-------|\n"
)


def is_archived_heading(line: str) -> bool:
    return line.rstrip("\n").startswith(_ARCHIVED)


def row_key(ticket_id: str) -> tuple[int, str]:
    """The order of rows: by number, then by id. The same as ``(ticket.number, ticket.id)``."""
    return int(ticket_id.split("-")[1]), ticket_id


def build_row(ticket: Ticket, link: str | None = None) -> str:
    """The ticket's row, with a *link* to another place than its file. The table of parked tickets has six columns, the others seven, so
    the row's form follows from the status, as its table does."""
    dependencies = ", ".join(ticket.depends_on) if ticket.depends_on else "None"
    cells = [ticket.type.value, ticket.priority.value, ticket.component, ticket.title]
    if ticket.status != TicketStatus.FUTURE:
        cells.append(ticket.effort.value)
    cells.append(dependencies)
    link = link if link is not None else f"{ticket.status.to_dir()}/{file_name(ticket)}"
    return " | ".join([f"| [{ticket.id}]({link})", *(escape_cell(cell) for cell in cells)]) + " |"


class UnclearRow(ValueError):
    """Nobody can tell which row of the index is the ticket's own."""


def _rows(ids: TicketIds, lines: list[str]) -> dict[str, list[int]]:
    """Where the rows of each ticket are: table lines outside code whose first link is to it. Another row that only
    names it is none."""
    found: dict[str, list[int]] = {}
    for at, (line, fenced) in enumerate(fenced_line_flags(lines)):
        if not fenced and (row := ids.index_row.match(line)):
            found.setdefault(row.group(1), []).append(at)
    return found


def _own_rows(lines: list[str], mine: list[int], before: Ticket | None, file: str | None) -> list[int]:
    """Those of its rows that a change of the ticket replaces. With the ticket as it was *before*, and the *file* that it
    is in, a row in another form than the engine writes stays, as in a table of somebody's own.

    A merge of two branches can leave several rows in the engine's form. All go that lead to the ticket's own file or
    are there twice. One that leads elsewhere could be anybody's, so then nothing is taken."""
    if before is None or len(mine) < 2:
        return mine
    written = build_row(before)
    places = {file, f"{before.status.to_dir()}/{file_name(before)}"}
    texts = {at: lines[at].strip() for at in mine}
    own = [
        at for at, text in texts.items()
        if len(_CELL_BORDER_RE.findall(text)) == len(_CELL_BORDER_RE.findall(written)) and _PRIORITY_CELL_RE.search(text)
    ]
    if not own or any(
        _link(texts[at], before.id) not in places and list(texts.values()).count(texts[at]) == 1 for at in own
    ):
        raise UnclearRow(
            f"{FILE_NAME} has {len(mine)} rows with a link to {before.id}, and it is not clear which is its own. Take the "
            f"link out of all but this one: {written} Or write the whole index anew, without what somebody else put into it, "
            "and the tickets with it: sessionbay taskctl migrate --apply"
        )
    return own


def _link(row: str, ticket_id: str) -> str:
    return PurePosixPath(row.partition(f"[{ticket_id}](")[2].partition(")")[0].strip()).as_posix()


def unclear_rows(ids: TicketIds, text: str, tickets: Iterable[tuple[Ticket, str]]) -> list[str]:
    """Why a change of some of these *tickets*, each with its file, would be refused."""
    lines = text.splitlines(keepends=True)
    rows, found = _rows(ids, lines), []
    for ticket, file in tickets:
        try:
            _own_rows(lines, rows.get(ticket.id, []), ticket, file)
        except UnclearRow as exc:
            found.append(str(exc))
    return found


def _without(lines: list[str], gone: list[int]) -> str:
    return "".join(line for at, line in enumerate(lines) if at not in gone)


def with_row(ids: TicketIds, text: str, ticket: Ticket, before: Ticket | None, *, file: str | None = None) -> str:
    """The index with the ticket's row as it is now. Only its row changes, and one that fits
    stays at its place. Which row is the ticket's own, :func:`_own_rows` tells."""
    row = build_row(ticket)
    lines = text.splitlines(keepends=True)
    mine = _own_rows(lines, _rows(ids, lines).get(ticket.id, []), before, file)
    if [lines[at].rstrip("\r\n") for at in mine] == [row]:
        return text
    return insert_row(ids, _without(lines, mine), row, ticket.status)


def remove_row(
    ids: TicketIds, text: str, ticket_id: str, before: Ticket | None = None, *, file: str | None = None
) -> str:
    lines = text.splitlines(keepends=True)
    return _without(lines, _own_rows(lines, _rows(ids, lines).get(ticket_id, []), before, file))


def _separator_of(lines: list[str], section: str) -> int | None:
    """The line below the head of the section's own table, not of a table in a subsection."""
    inside = False
    for i, line in enumerate(lines):
        if line.startswith("## "):
            inside = line.rstrip("\n").startswith(section)
        elif line.startswith("### "):
            inside = False
        elif inside and _SEPARATOR_RE.match(line):
            return i
    return None


def _first_active_separator(lines: list[str]) -> int | None:
    """The first table outside the archive, for an index without an "In Progress" table."""
    archived = False
    for i, line in enumerate(lines):
        if line.startswith("## "):
            archived = is_archived_heading(line)
        elif not archived and _SEPARATOR_RE.match(line):
            return i
    return None


def _rows_before(ids: TicketIds, lines: list[str], separator: int, key: tuple[int, str]) -> int:
    """How many rows of the table come before *key*, up to the first that does not."""
    count = 0
    for line in lines[separator + 1:]:
        row = ids.index_row.match(line) if line.lstrip().startswith("|") else None
        if row is None or row_key(row.group(1)) > key:
            break
        count += 1
    return count


def insert_row(
    ids: TicketIds, text: str, row: str, status: TicketStatus, *, canonical_order: bool = False
) -> str:
    """Put the row into the table of its status; the tables may be in any order.

    An active or parked ticket goes to the top, so that these tables show first what was
    touched last. The archive stays in the order of the numbers, and so does every table with
    *canonical_order*. Without a fitting table the row goes to the end of the file, so that
    none is lost.
    """
    lines = text.splitlines(keepends=True)
    if status == TicketStatus.FUTURE:
        separator = _separator_of(lines, _FUTURE)
    elif status in TERMINAL_STATUSES:
        separator = _separator_of(lines, _ARCHIVED)
    else:
        separator = _separator_of(lines, _IN_PROGRESS)
        if separator is None:
            separator = _first_active_separator(lines)
    if separator is None:
        return "".join([*lines, row + "\n"])
    skipped = 0
    if canonical_order or status in TERMINAL_STATUSES:
        skipped = _rows_before(ids, lines, separator, row_key(ids.index_row.match(row).group(1)))
    at = separator + 1 + skipped
    return "".join([*lines[:at], row + "\n", *lines[at:]])


def replace_row(
    ids: TicketIds, text: str, old_id: str, ticket: Ticket, *, before: Ticket | None = None,
    file: str | None = None, canonical_order: bool = False,
) -> str:
    """Remove the row of *old_id*, wherever it is, and add the ticket's row. *before* is the ticket
    as its row was written, and *file* where it is, such as ``todo/TASK-001-P2-words.md``."""
    return insert_row(
        ids, remove_row(ids, text, old_id, before, file=file), build_row(ticket), ticket.status,
        canonical_order=canonical_order,
    )


_REMARK = "Generated by `taskctl migrate`; ticket files are the source of truth."


def render(
    title: str, tickets: Sequence[Ticket], *, remark: str = _REMARK,
    link: Callable[[Ticket], str] | None = None,
) -> str:
    """The whole index. The same tickets always give the same file."""
    ordered = sorted(tickets, key=lambda t: (t.number, t.id))

    def rows(*statuses: TicketStatus) -> str:
        return "\n".join(
            build_row(t, link(t) if link is not None else None) for t in ordered if t.status in statuses
        )

    return (
        f"# {title}\n\n"
        f"> {remark}\n\n"
        f"## Active\n\n{_ACTIVE_HEAD}{rows(TicketStatus.TODO, TicketStatus.IN_PROGRESS)}\n\n"
        f"{_FUTURE}\n\n{_FUTURE_HEAD}{rows(TicketStatus.FUTURE)}\n\n"
        f"{_ARCHIVED}\n\n{_ACTIVE_HEAD}{rows(*TERMINAL_STATUSES)}\n"
    )
