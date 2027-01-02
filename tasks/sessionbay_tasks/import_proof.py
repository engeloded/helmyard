"""Compares a database with the ticket files that it was filled from.

It judges the engine's readers and writers of tickets, so it uses none of them: it lists the
folders, takes names, tables and links apart and reads the tables of the database itself. What
it shares with them is the settings, with the present names of components. A test keeps it so.

Everything that differs is a discrepancy, but for what :attr:`Proof.explained` names and counts.
"""

from __future__ import annotations

import hashlib
import json
import re
from collections import Counter, defaultdict
from collections.abc import Iterable, Iterator
from dataclasses import dataclass, field
from pathlib import Path

from sessionbay_tasks.database import Transaction, broken_parts
from sessionbay_tasks.settings import Project

#: The folder of a ticket, and the statuses that a ticket in there can have.
_FOLDERS = {
    "todo": ("Todo",), "in-progress": ("In Progress",), "future": ("Future",), "archived": ("Done", "Rejected"),
}
_TYPES = ("Task", "Bug", "Feature", "Epic")
_EFFORTS = ("S", "M", "L")
_CLASSIFICATIONS = (
    "other", "tech_debt", "future_enhancement", "stability", "feature_fullness", "new_feature",
)
_REQUIRED = (
    "Ticket", "Title", "Type", "Priority", "Status", "Component", "Created", "Updated", "Depends On",
    "Effort", "Related",
)
#: The cells whose column holds the same text, and the lists with their table and column.
_AS_WRITTEN = {"Title": "title", "Created": "created", "Updated": "updated", "Related": "related"}
_LISTS = {
    "Depends On": ("ticket_dependencies", "depends_on"),
    "Labels": ("ticket_labels", "label"),
    "Allowed Models": ("ticket_allowed_models", "model"),
    "Replaced By": ("ticket_replacements", "replaced_by"),
}
_FIELDS = (*_REQUIRED[1:], "Classification", "Labels", "Allowed Models", "Replaced By")
#: A ticket without this row has none, which is the rule and nothing to explain.
_RARE = "Replaced By"

_ROW = re.compile(r"\|\s*([A-Za-z ]*[A-Za-z])\s*\|(.*)\|")
_BOLD = re.compile(
    r"\*\*(ticket|title|type|pri|priority|status|component|area|created|updated|depends on|effort|related"
    r"|classification|labels|allowed models)\s*:\*\*[^\S\n]*(.*?)[^\S\n]*(?=[·|][^\S\n]*\*\*|\n|\Z)",
    re.IGNORECASE,
)
_BOLD_NAMES = {"pri": "priority", "area": "component"}
_LINK = re.compile(
    r"^## Historical detail\n\nThe full historical record is preserved in "
    r"\[the task detail sidecar\]\(([^)\n]*)\)\.\n\nDigest: `sha256:([0-9a-f]+)`\.$",
    re.MULTILINE,
)

#: What may differ, by the names that the answer uses.
LINE_ENDS = "line ends that became \\n"
COMPONENT_NAME = "an older name of a component"
FIRST_TYPE = "the first word of a type like Task/Bug"
STATUS_SPELLING = "another spelling of a status"
FURTHER_KEY = "a further key in a list of members, which is left out"
MISSING_ROW = "a default for an optional row that is missing or empty"


@dataclass(frozen=True, order=True)
class Copy:
    """A place in a ticket that says something else than the field that counts."""

    ticket_id: str
    field: str
    counts: str
    other: str


@dataclass
class Proof:
    discrepancies: list[str] = field(default_factory=list)
    explained: Counter[str] = field(default_factory=Counter)
    copies: list[Copy] = field(default_factory=list)
    #: The next number that the names of the files give.
    next_number: int = 1

    def differs(self, where: str, what: str, files: object, database: object) -> None:
        self.discrepancies.append(
            f"{where}: {what} is {_short(files)} in the files and {_short(database)} in the database"
        )


def prove(
    tx: Transaction, project: Project, folder: Path, *, next_numbers: dict[str, int],
    first_revisions: bool = True,
) -> Proof:
    """Compare the board in *folder* with the database. *next_numbers* is what each store
    answers. Only a database that nobody wrote to since has *first_revisions*."""
    proof = Proof()
    _board(proof, tx, project)
    texts = _tickets(proof, tx, project, folder, first_revisions)
    details = _details(proof, tx, project, folder)
    _links(proof, project, texts, details)
    _members(proof, tx, folder)
    for store, number in next_numbers.items():
        if number != proof.next_number:
            proof.discrepancies.append(
                f"the next number is {number} in the {store}, and the names of the files give {proof.next_number}"
            )
    proof.explained = +proof.explained
    return proof


def fingerprint(tx: Transaction) -> str:
    """A digest of all that the database holds, without the random id and the revisions, so
    that the same tickets under the same settings always give the same one."""
    digest = hashlib.sha256()
    for table, columns in {
        "board": "project, root, prefix, width",
        "tickets": "id, title, type, priority, status, component, created, updated, effort, related, body, "
                   "classification",
        "ticket_dependencies": "ticket_id, position, depends_on",
        "ticket_labels": "ticket_id, position, label",
        "ticket_allowed_models": "ticket_id, position, model",
        "ticket_replacements": "ticket_id, position, replaced_by",
        "chunk_members": "epic_id, position, member_id",
        "ticket_details": "ticket_id, text",
    }.items():
        rows = sorted(tuple(row) for row in tx.execute(f"SELECT {columns} FROM {table}"))
        digest.update(json.dumps([table, rows], ensure_ascii=True).encode("ascii"))
    return digest.hexdigest()


# ---------------------------------------------------------------------- the parts


def _board(proof: Proof, tx: Transaction, project: Project) -> None:
    wanted = (project.name, str(project.root.resolve()), project.ids.prefix, project.ids.width)
    for row in tx.execute("SELECT project, root, prefix, width FROM board"):
        if tuple(row) != wanted:
            proof.differs("the board", "its project, root, prefix and width", wanted, tuple(row))
    proof.discrepancies += [f"the database is damaged: {part}" for part in broken_parts(tx)]


def _tickets(
    proof: Proof, tx: Transaction, project: Project, folder: Path, first_revisions: bool
) -> dict[str, str]:
    """Compares every ticket. The texts of the files, by id."""
    name = re.compile(rf"{re.escape(project.ids.prefix)}-(\d+)-(P[0-3])-.+\.md")
    rows = {row["id"]: row for row in tx.execute("SELECT * FROM tickets")}
    lists = {cell: _entries(tx, table, "ticket_id", column) for cell, (table, column) in _LISTS.items()}
    texts: dict[str, str] = {}
    for status in _FOLDERS:
        for path in _files(folder / status):
            if not (found := name.fullmatch(path.name)):
                continue
            number = int(found[1])
            proof.next_number = max(proof.next_number, number + 1)
            ticket_id = f"{project.ids.prefix}-{found[1]}"
            if found[1] != str(number).zfill(project.ids.width):
                proof.discrepancies.append(f"{path}: its id does not have {project.ids.width} digits")
            if ticket_id in texts:
                proof.discrepancies.append(f"{ticket_id} is there twice, also as {path}")
                continue
            text = _text(proof, path)
            if text is None:
                continue
            texts[ticket_id] = text
            if (row := rows.get(ticket_id)) is None:
                proof.discrepancies.append(f"{ticket_id} is not in the database")
                continue
            entries = {cell: lists[cell].get(ticket_id, []) for cell in _LISTS}
            _Ticket(proof, project, ticket_id, text).compare(row, entries, found[2], status)
            if first_revisions and row["revision"] != 1:
                proof.discrepancies.append(f"{ticket_id} was written in the database since it was filled")
    for ticket_id in sorted(set(rows) - set(texts)):
        proof.discrepancies.append(f"{ticket_id} is in the database and not in the files")
    return texts


def judge(
    project: Project, ticket_id: str, text: str, row, lists: dict[str, list[str]], *, priority: str, folder: str,
    detail: str | None,
) -> Proof:
    """What the proof would say of one ticket alone: its *text* as a file, and the *row* and the
    *lists* (by their cells) as the database would hold them."""
    proof = Proof()
    _Ticket(proof, project, ticket_id, text).compare(row, lists, priority, folder)
    _links(proof, project, {ticket_id: text}, {ticket_id: detail} if detail is not None else {})
    return proof


class _Ticket:
    """One ticket's file, taken apart."""

    def __init__(self, proof: Proof, project: Project, ticket_id: str, text: str) -> None:
        self._proof, self._project, self._id, self._text = proof, project, ticket_id, text
        tables = [table for lines in _runs(text) if (table := _rows(lines))]
        fields = [table for table in tables if _is_fields_table(table)]
        first = (fields or tables or [[]])[0]
        self._cells = self._once(first, "row")
        self._further = [
            table for table in tables if table is not first and ("Ticket", ticket_id) in table and _has_fields(table)
        ]

    def _wrong(self, what: str) -> None:
        self._proof.discrepancies.append(f"{self._id}: {what}")

    def _once(self, pairs: Iterable[tuple[str, str]], what: str) -> dict[str, str]:
        """The pairs by name. A name that is there with two values is a discrepancy."""
        found: dict[str, str] = {}
        for name, value in pairs:
            if found.setdefault(name, value) != value:
                self._wrong(f"the {what} {name} is there with {_short(found[name])} and with {_short(value)}")
        return found

    def compare(self, row, lists: dict[str, list[str]], priority: str, folder: str) -> None:
        if row["body"] != self._text:
            at = next(
                (n for n, (a, b) in enumerate(zip(self._text, row["body"])) if a != b),
                min(len(self._text), len(row["body"])),
            )
            self._wrong(f"its text differs from character {at + 1} on")
        for cell in _REQUIRED:
            if not self._cells.get(cell, "").strip():
                self._wrong(f"the row {cell} is missing or empty")
        self._bold()
        self._same("Ticket", self._cells.get("Ticket"), self._id)
        for cell, column in _AS_WRITTEN.items():
            self._same(cell, self._cells.get(cell), row[column])
        self._words(row, priority, folder)
        self._component(row["component"])
        for cell, stored in lists.items():
            self._list(cell, stored)
        self._copies(row["title"])

    def _same(self, what: str, files: object, database: object) -> None:
        if files != database:
            self._proof.differs(self._id, what, files, database)

    def _words(self, row, priority: str, folder: str) -> None:
        """The fields that can have only certain words."""
        said = self._cells.get("Type", "")
        first = said.split("/")[0].strip()
        self._same("Type", first if first in _TYPES else said, row["type"])
        self._explain(FIRST_TYPE, "/" in said)
        self._same("Priority", self._cells.get("Priority"), row["priority"])
        self._same("Priority in the file's name", priority, row["priority"])
        said = self._cells.get("Status", "")
        meant = [word for word in _FOLDERS[folder] if _plain(word) == _plain(said)]
        self._same("Status", meant[0] if meant else said, row["status"])
        self._explain(STATUS_SPELLING, bool(meant) and meant[0] != said)
        said = self._cells.get("Effort", "")
        self._same("Effort", said, row["effort"] if row["effort"] in _EFFORTS else None)
        said = self._cells.get("Classification")
        self._explain(MISSING_ROW, said is None)
        wanted = "other" if said is None else said if said in _CLASSIFICATIONS else None
        self._same("Classification", wanted, row["classification"])

    def _component(self, stored: str) -> None:
        said = self._cells.get("Component", "")
        normal = self._project.components.normalize
        if normal(said) != normal(stored):
            self._proof.differs(self._id, "Component", said, stored)
            self._proof.discrepancies[-1] += " (the settings of components may have changed)"
        self._explain(COMPONENT_NAME, said != stored)

    def _list(self, cell: str, stored: list[str]) -> None:
        said = self._cells.get(cell)
        entries = [entry for part in _parts(cell, said or "") if (entry := part.strip())]
        named = [entry for entry in entries if entry != "None"]
        if named and named != entries:
            self._wrong(f"{cell} names both None and entries: {_short(said)}")
        self._explain(MISSING_ROW, cell not in ("Depends On", _RARE) and not entries)
        self._same(cell, named, stored)

    def _explain(self, name: str, holds: bool) -> None:
        if holds:
            self._proof.explained[name] += 1

    def _bold(self) -> None:
        """Bold fields above the first section, or below an old heading in the description."""
        ids = self._project.ids
        regions = [self._text.partition("\n## ")[0]]
        old = re.search(
            rf"^## Description\s*\n+#\s+{re.escape(ids.prefix)}-\d{{{ids.width},}}\b[^\n]*$", self._text, re.MULTILINE
        )
        if old:
            regions.append(self._text[old.end():].partition("\n## ")[0])
        pairs = [
            (_BOLD_NAMES.get(found[1].lower(), found[1].lower()), found[2])
            for region in regions for found in _BOLD.finditer(region)
        ]
        self._once(((name, value) for name, value in pairs if name != "status"), "bold field")

    def _copies(self, title: str) -> None:
        """Further tables of this ticket, and a heading with another title."""
        for table in self._further:
            for cell in ("Ticket", *_FIELDS):
                counts = self._cells.get(cell, "")
                for other in {value for name, value in table if name == cell} - {counts}:
                    self._proof.copies.append(Copy(self._id, cell, counts, other))
        heading = self._text.partition("\n")[0].partition(":")[2].strip()
        if (said := _plain_cell(heading)) != title.strip():
            self._proof.copies.append(Copy(self._id, "heading", title, said))


def _details(proof: Proof, tx: Transaction, project: Project, folder: Path) -> dict[str, str]:
    """Compares the detail texts. Those of the files, by the id of their ticket."""
    stored = {row["ticket_id"]: row["text"] for row in tx.execute("SELECT ticket_id, text FROM ticket_details")}
    found: dict[str, str] = {}
    for path in _files(folder / "_history"):
        ticket_id = f"{project.ids.prefix}-{path.name.removesuffix('.md')}"
        if (text := _text(proof, path)) is None:
            continue
        found[ticket_id] = text
        if stored.get(ticket_id) != text:
            proof.discrepancies.append(f"{ticket_id}: its detail text is not that of {path}")
        tables = ([value for name, value in _rows(lines) if name == "Ticket"] for lines in _runs(text))
        if set(next(filter(None, tables), [])) != {ticket_id}:
            proof.discrepancies.append(f"{path} does not say that it is of {ticket_id} alone")
    for ticket_id in sorted(set(stored) - set(found)):
        proof.discrepancies.append(f"{ticket_id}: its detail text is in the database and not in the files")
    return found


def _links(proof: Proof, project: Project, texts: dict[str, str], details: dict[str, str]) -> None:
    for ticket_id, text in texts.items():
        number = ticket_id.removeprefix(f"{project.ids.prefix}-")
        links = set(_LINK.findall(text))
        if len(links) > 1:
            proof.discrepancies.append(f"{ticket_id}: it links to different detail texts")
        for target, digest in sorted(links):
            detail = details.get(ticket_id)
            if target != f"../_history/{number}.md" or detail is None or _sha256(detail) != digest:
                proof.discrepancies.append(f"{ticket_id}: its link to {target} does not fit a detail text")


def _members(proof: Proof, tx: Transaction, folder: Path) -> None:
    stored = _entries(tx, "chunk_members", "epic_id", "member_id")
    found: dict[str, list[str]] = {}
    for path in _files(folder / "chunks"):
        if (text := _text(proof, path)) is None:
            continue
        try:
            content = json.loads(text, object_pairs_hook=_no_key_twice)
            members, epic_id = content["members"], content["epic_id"]
        except (ValueError, KeyError, TypeError) as exc:
            proof.discrepancies.append(f"{path} is no list of members: {exc}")
            continue
        if path.name != f"{epic_id}.json":
            proof.discrepancies.append(f"{path} is the list of members of {epic_id}")
        proof.explained[FURTHER_KEY] += len(set(content) - {"epic_id", "members", "created_at"})
        found[path.name.removesuffix(".json")] = members
    for epic_id in sorted(set(found) | set(stored)):
        if found.get(epic_id) != stored.get(epic_id):
            proof.differs(epic_id, "the list of members", found.get(epic_id), stored.get(epic_id))


# ---------------------------------------------------------------------- taking things apart


def _files(folder: Path) -> list[Path]:
    return sorted(folder.iterdir()) if folder.is_dir() else []


def _text(proof: Proof, path: Path) -> str | None:
    try:
        text = path.read_bytes().decode("utf-8")
    except (OSError, UnicodeError) as exc:
        proof.discrepancies.append(f"{path} cannot be read: {exc}")
        return None
    plain = text.replace("\r\n", "\n").replace("\r", "\n")
    if plain != text:
        proof.explained[LINE_ENDS] += 1
    return plain


def _runs(text: str) -> Iterator[list[str]]:
    """Lines of a table that follow each other."""
    run: list[str] = []
    for line in [*text.split("\n"), ""]:
        if len(line := line.strip(" \t")) > 1 and line[0] == line[-1] == "|":
            run.append(line)
        elif run:
            yield run
            run = []


def _rows(lines: list[str]) -> list[tuple[str, str]]:
    return [(row[1], _plain_cell(row[2].strip())) for line in lines if (row := _ROW.fullmatch(line))]


def _is_fields_table(rows: list[tuple[str, str]]) -> bool:
    names = dict(rows)
    return bool(names.get("Ticket")) and (
        names.get("Field", "").casefold() == "value" or all(name in names for name in _REQUIRED)
    )


def _has_fields(rows: list[tuple[str, str]]) -> bool:
    """Like the above for all rows, not only the last one of each name."""
    return any(name == "Field" and value.casefold() == "value" for name, value in rows) or (
        set(_REQUIRED) <= {name for name, _value in rows}
    )


def _plain_cell(cell: str) -> str:
    return re.sub(r"\\(.)", r"\1", cell)


def _parts(cell: str, said: str) -> list[str]:
    """The entries of a list. In "Depends On" a comma in parentheses belongs to a note: what is in a pair is
    blanked from the inside out, until only the commas between entries are left."""
    plain, before = said, ""
    while cell == "Depends On" and plain != before:
        plain, before = re.sub(r"\([^()]*\)", lambda pair: "." * len(pair[0]), plain), plain
    commas = [at for at, char in enumerate(plain) if char == ","]
    return [said[start:end] for start, end in zip([0, *(at + 1 for at in commas)], [*commas, len(said)])]


def _plain(word: str) -> str:
    return word.lower().replace(" ", "-")


def _entries(tx: Transaction, table: str, owner: str, column: str) -> dict[str, list[str]]:
    found: dict[str, list[str]] = defaultdict(list)
    for ticket_id, entry in tx.execute(f"SELECT {owner}, {column} FROM {table} ORDER BY {owner}, position"):
        found[ticket_id].append(entry)
    return dict(found)


def _no_key_twice(pairs: list[tuple[str, object]]) -> dict[str, object]:
    if len(dict(pairs)) != len(pairs):
        raise ValueError("a key is there twice")
    return dict(pairs)


def _sha256(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def _short(value: object, limit: int = 80) -> str:
    shown = repr(value) if value is not None else "nothing"
    return shown if len(shown) <= limit else f"{shown[:limit]}..."
