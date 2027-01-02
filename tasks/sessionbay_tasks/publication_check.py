"""Whether a published or exported board is what the database holds, field by field.

It judges the modules that write it, so it uses none of them: it reads the rows with its own
SQL, takes the files apart by itself, and tells every difference by name.
"""

from __future__ import annotations

import hashlib
import json
import re
from collections.abc import Iterator, Mapping, Sequence
from itertools import starmap
from pathlib import Path
from typing import Any

from sessionbay_tasks.database import Transaction
from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.markdown_fences import fenced_line_flags
from sessionbay_tasks.publication_git import FAILURES, Failure, Repository

_OURS = ("tickets/", "json/", "_history/")
_HEADS = ("INDEX.md", "board.json")
_COLUMNS = (
    "id", "title", "type", "priority", "status", "component", "created", "updated", "effort", "related",
    "classification", "revision",
)
_LISTS = {
    "depends_on": "SELECT ticket_id, depends_on FROM ticket_dependencies ORDER BY ticket_id, position",
    "labels": "SELECT ticket_id, label FROM ticket_labels ORDER BY ticket_id, position",
    "allowed_models": "SELECT ticket_id, model FROM ticket_allowed_models ORDER BY ticket_id, position",
    "replaced_by": "SELECT ticket_id, replaced_by FROM ticket_replacements ORDER BY ticket_id, position",
    "members": "SELECT epic_id, member_id FROM chunk_members ORDER BY epic_id, position",
}
_HEAD = ["Ticket", "Type", "Pri", "Component", "Title", "Effort", "Depends On"]
#: The tables of the index: the heading, the statuses in it, and the names of its columns.
_TABLES = {
    "Active": (("Todo", "In Progress"), _HEAD),
    "Future (Parked)": (("Future",), ["Ticket", "Type", "Pri", "Component", "Title", "Notes"]),
    "Recently Archived": (("Done", "Rejected"), _HEAD),
}


_LINE = re.compile(r":?-+:?")
_LINK = re.compile(r"\[([^\]]+)\]\(")


class _Wanted:
    """The board as its rows are, at one moment."""

    def __init__(self, tx: Transaction, portable: str) -> None:
        self.fields: dict[str, dict[str, Any]] = {}
        self.documents: dict[str, bytes] = {}
        for row in tx.execute(f"SELECT {', '.join(_COLUMNS)}, body FROM tickets"):
            self.fields[row["id"]] = {name: row[name] for name in _COLUMNS} | {name: [] for name in _LISTS}
            self.documents[row["id"]] = row["body"].encode("utf-8")
        for name, statement in _LISTS.items():
            for ticket_id, value in tx.execute(statement):
                self.fields[ticket_id][name].append(value)
        self.details = {
            ticket_id: text.encode("utf-8") for ticket_id, text in tx.execute("SELECT ticket_id, text FROM ticket_details")
        }
        for ticket_id, fields in self.fields.items():
            if not fields["replaced_by"]:
                del fields["replaced_by"]  # only a ticket that was replaced has the key
            detail = self.details.get(ticket_id)
            fields["document_sha256"] = hashlib.sha256(self.documents[ticket_id]).hexdigest()
            fields["detail_sha256"] = hashlib.sha256(detail).hexdigest() if detail is not None else None
        board = tx.execute("SELECT id, project, prefix, width FROM board").fetchone()
        (self.change, self.expected) = tuple(tx.execute("SELECT changes, expected FROM publication").fetchone())
        self.board = {
            "format": 1, "board": board["id"], "project": board["project"], "prefix": board["prefix"],
            "width": board["width"], "tickets": len(self.fields), "change": self.change,
            "settings": json.loads(portable),
        }


def check_remote(backend: Any, folder: Path) -> dict[str, Any]:
    """Compare the branch, fetched anew into *folder*, with the database."""
    with backend.publication_read() as tx:  # ends before Git is asked
        wanted = _Wanted(tx, backend.project.portable)
    try:
        repository = Repository(folder / "repository.git", backend.project.publish)
        if repository.addresses() != {backend.project.publish.remote}:
            raise BoardError("nothing was compared: your Git configuration changes this address")
        look = repository.look()
        tip = look.tip
        if look.leads_to:
            return _answer(wanted, "the repository", [f"the branch only points to {look.leads_to}"])
        if not tip:
            return _answer(wanted, "the repository", ["the branch is gone"])
        repository.fetch(tip)
        files = repository.files(tip, [*(folder.rstrip("/") for folder in _OURS), *_HEADS])
    except Failure as failure:
        raise BoardError(
            "nothing was compared. "
            + FAILURES[failure.kind].format(check=f"git ls-remote '{backend.project.publish.remote}'", name=backend.project.name)
        ) from None
    found = [] if tip == wanted.expected else [
        f"the branch is at commit {tip[:12]}, and {wanted.expected[:12] or 'no commit'} was confirmed last"
    ]
    return _answer(wanted, f"commit {tip[:12]}", [*found, *_differences(wanted, files), *_meanwhile(backend, wanted)])


def check_folder(backend: Any, folder: Path) -> dict[str, Any]:
    if not folder.is_dir():
        raise BoardError(f"there is no folder {folder}")
    with backend.publication_read() as tx:
        wanted = _Wanted(tx, backend.project.portable)
    files = {
        path.relative_to(folder).as_posix(): path.read_bytes() for path in folder.rglob("*") if path.is_file()
    }
    return _answer(wanted, str(folder), [*_differences(wanted, files), *_meanwhile(backend, wanted)])


def check_restored(tx: Transaction, portable: str, files: Mapping[str, bytes | None]) -> list[str]:
    """Compare the *files* of a published board with the database that was made from them, which
    is another board and may have other settings."""
    wanted = _Wanted(tx, portable)
    head = json.loads(files["board.json"])
    wanted.board |= {key: head[key] for key in ("board", "project", "change", "settings") if key in head}
    return list(_differences(wanted, files))


def _meanwhile(backend: Any, wanted: _Wanted) -> list[str]:
    with backend.publication_read() as tx:
        now = tuple(tx.execute("SELECT board.id, publication.changes FROM board, publication").fetchone())
    return [] if now == (wanted.board["board"], wanted.change) else ["the board has changed meanwhile: run it again"]


def _answer(wanted: _Wanted, place: str, differences: list[str]) -> dict[str, Any]:
    return {"ok": not differences, "with": place, "tickets": len(wanted.fields), "differences": differences}


def _differences(wanted: _Wanted, files: Mapping[str, bytes | None]) -> Iterator[str]:
    texts = {f"tickets/{ticket_id}.md": text for ticket_id, text in wanted.documents.items()}
    texts |= {f"_history/{ticket_id.rpartition('-')[2]}.md": text for ticket_id, text in wanted.details.items()}
    records = {f"json/{ticket_id}.json": fields for ticket_id, fields in wanted.fields.items()}
    strange = {name for name, data in files.items() if data is None}
    for name in sorted(strange):
        yield f"{name} is no ordinary file"
    files = {name: data for name, data in files.items() if data is not None}
    here = {name for name in files if name.startswith(_OURS)}
    for name in sorted({*texts, *records, *_HEADS} - set(files) - strange):
        yield f"{name} is missing"
    for name in sorted(here - set(texts) - set(records)):
        yield f"{name} belongs to no ticket"
    for name in sorted(set(texts) & set(files)):
        if files[name] != texts[name]:
            yield f"{name} has another text"
    for name in sorted(set(records) & set(files)):
        yield from _record(name, files[name], records[name])
    if "board.json" in files:
        yield from _record("board.json", files["board.json"], wanted.board)
    if "INDEX.md" in files:
        yield from _index(files["INDEX.md"], wanted.fields)


def _record(name: str, data: bytes, wanted: Mapping[str, Any]) -> Iterator[str]:
    try:
        found = json.loads(data)
    except ValueError:
        found = None
    if not isinstance(found, dict):
        yield f"{name} is no JSON object"
        return
    for key in sorted({*found, *wanted}):
        if key not in found:
            yield f"{name}: {key} is missing"
        elif key not in wanted:
            yield f"{name}: {key} is unknown"
        elif type(found[key]) is not type(wanted[key]) or found[key] != wanted[key]:
            yield f"{name}: {key} is {found[key]!r}, and {wanted[key]!r} in the database"


# ---------------------------------------------------------------------- the index


def _index(data: bytes, tickets: Mapping[str, Mapping[str, Any]]) -> Iterator[str]:
    seen: dict[str, int] = {}
    for heading, line, is_row in _rows(data.decode("utf-8", "replace")):
        if line is None:
            yield f"INDEX.md: the table {heading!r} is missing, or has another head"
            continue
        if not is_row:
            yield f"INDEX.md: a line is outside of the tables: {line[:60]!r}"
            continue
        cells = _cells(line)
        link = _LINK.match(cells[0])
        if link is None:
            yield f"INDEX.md: a row names no ticket: {line[:60]!r}"
            continue
        ticket_id = link[1]
        seen[ticket_id] = seen.get(ticket_id, 0) + 1
        if ticket_id not in tickets:
            yield f"INDEX.md: {ticket_id} is no ticket"
            continue
        yield from (f"INDEX.md: {ticket_id}: {what}" for what in _row(heading, cells, tickets[ticket_id]))
    for ticket_id in sorted(tickets):
        if seen.get(ticket_id, 0) != 1:
            yield f"INDEX.md: {ticket_id} has {seen.get(ticket_id, 0)} rows"


def _rows(text: str) -> Iterator[tuple[str, str | None, bool]]:
    """Each line that is a row, or looks like one, with its heading, and whether it is in the
    table of that heading. A table begins once, with its own head, and ends at an empty line,
    or at one that is code. A comment, which could hide what follows, is in no index. None in
    place of a line for a table that does not begin."""
    parts: list[tuple[str, list[str]]] = [("", [])]
    for line in starmap(_trimmed, fenced_line_flags(text.split("\n"))):
        if line.startswith("## "):
            parts.append((line[3:].strip(), []))
        else:
            parts[-1][1].append(line)
    begun = set()
    for heading, lines in parts:
        while lines and not lines[0]:
            lines = lines[1:]
        size = _table(lines, _TABLES[heading][1]) if heading in _TABLES and heading not in begun else 0
        if size:
            begun.add(heading)
        yield from ((heading, line, True) for line in lines[2:size])
        yield from (
            (heading, line, False) for line in lines[size:]
            if line and (
                heading in _TABLES or line.strip().startswith(("|", "<!--")) or _LINK.match(_cells(line)[0])
            )
        )
    yield from ((heading, None, False) for heading in _TABLES if heading not in begun)


def _trimmed(line: str, is_fenced: bool) -> str:
    """Without the spaces that mean nothing: four before the text make it code, as a fence does."""
    text = line.strip()
    return f"    {text}" if text and (is_fenced or line.expandtabs(4).startswith("    ")) else text


def _table(lines: Sequence[str], names: Sequence[str]) -> int:
    """How many lines the table at the start has, 0 if there is none with these columns."""
    end = next((at for at, line in enumerate(lines) if not line or line[0].isspace()), len(lines))
    if end < 2 or _cells(lines[0]) != names:
        return 0
    below = _cells(lines[1])
    if len(below) != len(names) or not all(map(_LINE.fullmatch, below)):
        return 0
    return end


def _row(heading: str, cells: Sequence[str], ticket: Mapping[str, Any]) -> Iterator[str]:
    statuses, names = _TABLES.get(heading, ((), _HEAD))
    if ticket["status"] not in statuses:
        yield f"is in the table {heading!r}, and is {ticket['status']}"
        return
    wanted = {
        "link": f"[{ticket['id']}](tickets/{ticket['id']}.md)", "type": ticket["type"], "priority": ticket["priority"],
        "component": ticket["component"], "title": ticket["title"],
        **({"effort": ticket["effort"]} if "Effort" in names else {}),
        "depends on": ", ".join(ticket["depends_on"]) or "None",
    }
    if len(cells) != len(wanted):
        yield f"has {len(cells)} cells, not {len(wanted)}"
        return
    for (name, value), cell in zip(wanted.items(), cells):
        if cell != " ".join(value.split()):
            yield f"{name} is {cell!r}, and {value!r} in the database"


def _cells(line: str) -> list[str]:
    """A row's cells, at least one, where a backslash takes a line or a backslash as it is. The
    lines at both ends can be missing."""
    cells, cell, escaped = [], "", False
    for char in line.strip().removeprefix("|"):
        if escaped:
            cell += char if char in "|\\" else f"\\{char}"
            escaped = False
        elif char == "\\":
            escaped = True
        elif char == "|":
            cells.append(" ".join(cell.split()))
            cell = ""
        else:
            cell += char
    rest = " ".join(cell.split()) + ("\\" if escaped else "")
    return [*cells, rest] if rest or not cells else cells
