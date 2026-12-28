"""Reading a whole board of files at once, for a move into another store.

The commands read a ticket with a default for what they do not know, and take the first or the
last of what is there twice. That is good for a list and too little for a move, after which
the files no longer count. So reading is one step here, and what is in doubt another.
"""

from __future__ import annotations

import dataclasses
import json
import re
from collections import defaultdict
from collections.abc import Iterable, Iterator, Sequence
from pathlib import Path, PurePosixPath
from typing import TYPE_CHECKING

from helmyard_tasks import chunk_sidecar, git, index_file
from helmyard_tasks.corpus import CorpusReader, Scanned
from helmyard_tasks.errors import BoardError
from helmyard_tasks.history import DIR_NAME as HISTORY_DIR, HistoryContractError, check_detail, links_in
from helmyard_tasks.model import TicketType
from helmyard_tasks.ticket_check import differing_cells
from helmyard_tasks.ticket_file import (
    FIELD_RE,
    REQUIRED_ROWS,
    STATUS_DIRS,
    fields_table,
    first_table,
    inline_fields,
    meta_fields,
    parse_file,
    parse_inline_meta,
    split_list,
    unescape_cell,
)

if TYPE_CHECKING:
    from helmyard_tasks.sqlite_backend import SqliteBackend

_LIST_CELLS = ("Depends On", "Labels", "Allowed Models")
_MEMBERS_KEYS = {"epic_id", "members", "created_at"}
_TABLE = re.compile(r"(?:^[ \t]*\|.*\|[ \t]*(?:\n|\Z))+", re.MULTILINE)


@dataclasses.dataclass(frozen=True)
class WholeBoard:
    """All that a board of files holds, as one state if its lock is held."""

    tickets: tuple[Scanned, ...]
    #: By the id in the file's name, also of one that is no ticket.
    members: dict[str, list[str]]
    details: dict[str, str]
    #: What could not be read, or not without a doubt.
    problems: tuple[str, ...]
    #: What somebody added to a list of members, and no command shows.
    further_keys: tuple[str, ...] = ()

    @property
    def labels(self) -> list[str]:
        return [label for entry in self.tickets for label in entry.ticket.labels]

    def copy_to(self, database: SqliteBackend) -> None:
        """Fill an empty database. What belongs to no ticket is left out."""
        known = {entry.ticket.id for entry in self.tickets}
        database.fill(
            [entry.ticket for entry in self.tickets],
            {epic: listed for epic, listed in self.members.items() if epic in known},
            {ticket: text for ticket, text in self.details.items() if ticket in known},
        )


@dataclasses.dataclass(frozen=True)
class Commit:
    """How the files that are read stand to the checked-out commit."""

    #: The commit that holds exactly these files, None if there is none.
    id: str | None
    #: Differences that ``git status`` does not show.
    hidden: tuple[str, ...]


class BoardReader(CorpusReader):
    """The whole board and what is in doubt. Part of the files backend."""

    def whole(self) -> WholeBoard:
        """Read everything. One file that cannot be read does not hide the others."""
        self._require_board()
        problems: list[str] = []
        further_keys: list[str] = []
        return WholeBoard(
            tuple(self._all_tickets(problems)), self._all_members(problems, further_keys),
            self._all_details(problems), tuple(problems), tuple(further_keys),
        )

    def _name(self, path: Path) -> str:
        return path.relative_to(self._tasks_dir).as_posix()

    def _listed(self, name: str, problems: list[str]) -> Sequence[Path]:
        try:
            return self._files_of(name, require_complete=True)
        except OSError as exc:
            problems.append(f"{name}: cannot be read: {exc}")
            return ()

    def _all_tickets(self, problems: list[str]) -> Iterator[Scanned]:
        for dir_name in STATUS_DIRS:
            for path in self._listed(dir_name, problems):
                try:
                    self._number_of(path)
                    parsed = parse_file(self.project, path, dir_name, require_complete=True)
                except (OSError, UnicodeError, BoardError) as exc:
                    problems.append(f"{self._name(path)}: cannot be read: {exc}")
                    continue
                if parsed is not None:
                    yield Scanned(parsed[0], path, dir_name, parsed[1])

    def _texts_in(self, name: str, problems: list[str]) -> Iterator[tuple[Path, str]]:
        for path in self._listed(name, problems):
            if path.is_symlink() or not path.is_file():
                problems.append(f"{self._name(path)}: is no file of the board")
                continue
            try:
                yield path, path.read_text(encoding="utf-8")
            except (OSError, UnicodeError) as exc:
                problems.append(f"{self._name(path)}: cannot be read: {exc}")

    def _all_members(self, problems: list[str], further_keys: list[str]) -> dict[str, list[str]]:
        found: dict[str, list[str]] = {}
        ids = self.project.ids
        for path, text in self._texts_in(chunk_sidecar.DIR_NAME, problems):
            name, epic_id = self._name(path), path.name.removesuffix(".json")
            if path.suffix != ".json" or ids.parse(epic_id) is None:
                problems.append(f"{name}: is no list of members")
                continue
            twice: list[str] = []
            try:
                content = json.loads(text, object_pairs_hook=lambda pairs: _noting_twice(pairs, twice))
            except ValueError as exc:
                problems.append(f"{name}: is no valid JSON: {exc}")
                continue
            problems += [f"{name}: the key {key!r} is there twice" for key in twice]
            content = content if isinstance(content, dict) else {}
            members = content.get("members")
            if not isinstance(members, list):
                problems.append(f"{name}: has no list of members")
                continue
            further_keys += [f"{name}: the key {key!r}" for key in content if key not in _MEMBERS_KEYS]
            if content.get("epic_id") != epic_id:
                problems.append(f"{name}: is the list of members of {content.get('epic_id')!r}")
            if not members:
                problems.append(f"{name}: the list of members is empty")
            problems += [
                f"{name}: the member {member!r} is no text" for member in members if not isinstance(member, str)
            ]
            found[epic_id] = [str(member) for member in members]
        return found

    def _all_details(self, problems: list[str]) -> dict[str, str]:
        found: dict[str, str] = {}
        ids = self.project.ids
        for path, text in self._texts_in(HISTORY_DIR, problems):
            ticket_id = f"{ids.prefix}-{path.name.removesuffix('.md')}"
            if path.suffix != ".md" or ids.parse(ticket_id) is None:
                problems.append(f"{self._name(path)}: is no detail text")
                continue
            try:
                check_detail(ids, ticket_id, text)
            except HistoryContractError as exc:
                problems.append(f"{self._name(path)}: {exc}")
            if len(named := _named_in_first_table(text)) > 1:
                problems.append(f"{self._name(path)}: the row Ticket is there twice, with {' and '.join(named)}")
            found[ticket_id] = text
        return found

    # ------------------------------------------------------------------ what is in doubt

    def problems_of(self, whole: WholeBoard) -> list[str]:
        """Everything that keeps the board from being moved, but for :meth:`compared_with_commit`."""
        twice = self._files_by_id()
        found = [
            *whole.problems,
            *(error for error in self.validate_scanned(whole.tickets)["errors"]
              if not error.endswith(": duplicate ticket id")),
            *self._unlike_one_by_one(whole, twice),
            *self._several_files(whole, twice),
            *(error for entry in whole.tickets for error in self._doubts(entry)),
            *self._without_ticket(whole),
        ]
        return list(dict.fromkeys(found))

    def problems_of_the_files(self, whole: WholeBoard) -> list[str]:
        """Only what keeps the files from being this board again: no reader would find it."""
        twice = self._files_by_id()
        found = [
            *whole.problems, *self._physical_corpus_errors(whole.tickets), *self.tickets_out_of_sight(),
            *self._unlike_one_by_one(whole, twice), *self._several_files(whole, twice),
        ]
        return list(dict.fromkeys(found))

    def tickets_out_of_sight(self) -> list[str]:
        """Tickets by their heading or their file's name where no command looks for one. Their
        numbers would be given again."""
        nested = [
            path.relative_to(self._tasks_dir) for path in sorted(self._tasks_dir.rglob("*.md"))
            if self.project.ids.file_name_any_width.match(path.name)
        ]
        return self._outside_status_ticket_errors() + [
            f"{path}: has the name of a ticket, and no command looks for one there. Move it or rename it"
            for path in nested if len(path.parts) != 2 or path.parts[0] not in STATUS_DIRS
        ]

    def _files_by_id(self) -> dict[str, list[str]]:
        """The files of each id, also those that cannot be read, where there are several."""
        found: dict[str, list[str]] = defaultdict(list)
        for dir_name in STATUS_DIRS:
            for path in self._files_of(dir_name, require_complete=False):
                if name := self.project.ids.file_name.match(path.name):
                    found[f"{self.project.ids.prefix}-{name.group(1)}"].append(self._name(path))
        return {ticket_id: names for ticket_id, names in found.items() if len(names) > 1}

    def _unlike_one_by_one(self, whole: WholeBoard, twice: Iterable[str]) -> Iterator[str]:
        """A command reads one ticket by its id, and not by going through all files."""
        for entry in whole.tickets:
            if entry.ticket.id not in twice:
                try:
                    same = self.read(entry.ticket.id) == entry.ticket
                except KeyError:
                    same = False
                except BoardError:  # a file's name that whole() has named
                    continue
                if not same:
                    yield f"{entry.ticket.id}: read by its id it is another ticket than {self._name(entry.path)}"

    def _several_files(self, whole: WholeBoard, twice: dict[str, list[str]]) -> Iterator[str]:
        """Only the owner knows which of the tickets a reference means."""
        in_text = self.project.ids.in_text
        for ticket_id, names in sorted(twice.items()):
            referring = [
                f"{field} of {entry.ticket.id}"
                for entry in whole.tickets
                for field, named in (
                    ("Depends On", entry.ticket.depends_on), ("Related", in_text.findall(entry.ticket.related)),
                )
                if ticket_id in {name.upper() for name in named}
            ] + [f"the members of {epic}" for epic, listed in whole.members.items() if ticket_id in listed]
            referring += [f"the list of its members, {chunk_sidecar.DIR_NAME}/{ticket_id}.json"] * (
                ticket_id in whole.members
            )
            referring += ["its detail text"] * (ticket_id in whole.details)
            yield (
                f"{ticket_id}: is the id of {len(names)} files: {', '.join(names)}. "
                + (f"It is not clear which one is meant by: {', '.join(referring)}. " if referring else "")
                + "Give all but one another id and correct what refers to them. taskctl migrate would choose the "
                "id itself, and would leave Depends On, Related and the lists of members of others as they are"
            )

    def _doubts(self, entry: Scanned) -> Iterator[str]:
        """Where a reader chooses, or takes a default, without a word."""
        ticket, meta, ids = entry.ticket, entry.meta, self.project.ids
        inline = parse_inline_meta(self.project, ticket.body)
        for cell, said in differing_cells(self.project, ticket).items():
            if cell not in ("Status", "Priority", *inline):  # these are errors of validate
                yield f"{ticket.id}: {cell} says {said!r}, which is read as something else"
        if "Classification" in meta and not meta["Classification"].strip():
            yield f"{ticket.id}: Classification is empty"
        for name in ticket.depends_on:
            meant = ids.canonical(name)
            if meant != name and ids.looks_like_id(name) and ids.parse(meant.partition("(")[0].strip()) is not None:
                yield f"{ticket.id}: depends on {name!r}, which only some commands take for {meant}. Write the id itself"
            elif ids.looks_like_id(name) and ids.parse(name) is None and not name.startswith(f"{ids.prefix}-"):
                yield f"{ticket.id}: depends on {name!r}, which is no id: they look like {ids.example}"
        table = fields_table(ticket.body) or first_table(ticket.body)
        rows = [(row["key"].strip(), row["val"].strip()) for row in FIELD_RE.finditer(table)]
        yield from (f"{ticket.id}: the row {name} is there twice, with {values}" for name, values in _unequal(rows))
        for cell in _LIST_CELLS:
            entries = [part.strip() for part in meta.get(cell, "").split(",") if part.strip()]
            if "None" in entries and split_list(meta[cell]):
                yield f"{ticket.id}: {cell} names both None and entries: {meta[cell]!r}"
        bold = [(name, value) for name, value in inline_fields(self.project, ticket.body) if name != "Status"]
        yield from (
            f"{ticket.id}: the bold field {name} is there twice, with {values}" for name, values in _unequal(bold)
        )
        if len(links := set(links_in(ticket.body))) > 1:
            named = ", ".join(sorted(f"{link.number}.md with the digest {link.digest[:12]}..." for link in links))
            yield f"{ticket.id}: links to more than one detail text: {named}. Only the first link is ever checked"

    def _without_ticket(self, whole: WholeBoard) -> Iterator[str]:
        types = {entry.ticket.id: entry.ticket.type for entry in whole.tickets}
        for epic_id, members in whole.members.items():
            name = f"{chunk_sidecar.DIR_NAME}/{epic_id}.json"
            if epic_id not in types:
                yield f"{name}: there is no ticket {epic_id}"
            elif types[epic_id] is not TicketType.EPIC:
                yield f"{name}: {epic_id} is no Epic"
            yield from (
                f"{name}: the member {member} is no ticket" for member in dict.fromkeys(members) if member not in types
            )
        for ticket_id in whole.details:
            if ticket_id not in types:
                yield f"{HISTORY_DIR}/{ticket_id.partition('-')[2]}.md: there is no ticket {ticket_id}"

    # ------------------------------------------------------------------ told, and no problem

    def copies_in(self, whole: WholeBoard) -> list[tuple[str, str, str, str]]:
        """Where a ticket's text says something else than the field that counts: its id, the
        field, the value that counts and the other one. What ties tickets together is first."""
        found: list[tuple[str, str, str, str]] = []
        for ticket, _path, _dir_name, meta in whole.tickets:
            for rows in _further_tables(ticket.body):
                if ("Ticket", ticket.id) in rows:
                    found += [
                        (ticket.id, cell, meta.get(cell, ""), other)
                        for cell in meta_fields(ticket)
                        for name, other in dict.fromkeys(rows)
                        if name == cell and other != meta.get(cell, "")
                    ]
            heading = unescape_cell(ticket.body.partition("\n")[0].partition(":")[2].strip())
            if heading != ticket.title.strip():
                found.append((ticket.id, "heading", ticket.title, heading))
        return sorted(found, key=lambda copy: copy[1] not in ("Depends On", "Related"))

    def left_out(self, whole: WholeBoard) -> list[str]:
        """What a move does not take along: the files and folders beside the tickets, and what
        only a list of members holds."""
        folders = (*STATUS_DIRS, chunk_sidecar.DIR_NAME, HISTORY_DIR)
        beside = [path for path in sorted(self._tasks_dir.iterdir()) if path.name not in folders]
        among = [
            path for name in STATUS_DIRS for path in self._files_of(name, require_complete=False)
            if not self.project.ids.file_name.match(path.name)
        ]
        return [
            self._name(path) + "/" * path.is_dir() for path in (*beside, *among) if path != self._index_path
        ] + list(whole.further_keys)

    # ------------------------------------------------------------------ and the commit

    def compared_with_commit(self) -> Commit:
        """Compare every file that is read, by name and content. A difference that
        ``git status`` shows is an uncommitted change, and only takes the commit away."""
        checkout, folder = self.project.root, self._tasks_dir
        known = {name: found for name, found in git.committed(checkout, folder).items() if self._is_read(name)}
        here = {self._name(path) for path in self.board_files()}
        differing = git.inventory(checkout, folder, here, known)
        shown = git.changed_files(checkout, folder)
        place = folder.resolve()

        def hidden(names: Iterable[str]) -> list[str]:
            return [name for name in names if not shown & {place / name, *(place / name).parents}]

        problems = [
            *(f"{name}: is in the commit and not in the folder, as in a sparse checkout. Get it back with: "
              "git sparse-checkout disable" for name in hidden(differing.missing)),
            *(f"{name}: is not in the commit, as Git ignores it" for name in hidden(differing.added)),
            *(f"{name}: has another content than in the commit, and Git does not tell. It may be marked with "
              "git update-index --assume-unchanged, or a filter of Git changes it" for name in hidden(differing.changed)),
        ]
        clean = not shown and differing == git.Inventory((), (), ())
        return Commit(git.head(checkout) if clean else None, tuple(problems))

    def board_files(self) -> set[Path]:
        """Every file that a reader of the board looks at."""
        found = {
            path for part in (*STATUS_DIRS, chunk_sidecar.DIR_NAME, HISTORY_DIR)
            for path in self._files_of(part, require_complete=False)
            if path.is_file() and self._is_read(self._name(path))
        }
        return found | {path for path in (self._index_path,) if path.is_file()}

    def _is_read(self, name: str) -> bool:
        parts = PurePosixPath(name).parts
        return name == index_file.FILE_NAME or len(parts) == 2 and (
            parts[0] in (chunk_sidecar.DIR_NAME, HISTORY_DIR)
            or parts[0] in STATUS_DIRS and self.project.ids.file_name_any_width.match(parts[1]) is not None
        )


def _noting_twice(pairs: list[tuple[str, object]], twice: list[str]) -> dict[str, object]:
    found: dict[str, object] = {}
    for key, value in pairs:
        if key in found:
            twice.append(key)
        found[key] = value
    return found


def _further_tables(text: str) -> Iterator[list[tuple[str, str]]]:
    """The rows of every table of fields but the one that counts, also of those that no other
    reader takes for one, as a later row hides an earlier one."""
    counts = _trimmed(fields_table(text) or first_table(text))
    for match in _TABLE.finditer(text):
        table = _trimmed(match[0])
        if table == counts:
            counts = None  # another one like it is a further one
            continue
        rows = [(row["key"].strip(), unescape_cell(row["val"].strip())) for row in FIELD_RE.finditer(table)]
        names = {name for name, _value in rows}
        if set(REQUIRED_ROWS) <= names or any(name == "Field" and value.casefold() == "value" for name, value in rows):
            yield rows


def _trimmed(table: str) -> str:
    return "\n".join(line.strip() for line in table.strip().split("\n"))


def _named_in_first_table(text: str) -> list[str]:
    """The tickets that a detail text says it is of. Later tables are the author's."""
    for table in _TABLE.finditer(text):
        named = [row["val"].strip() for row in FIELD_RE.finditer(_trimmed(table[0])) if row["key"].strip() == "Ticket"]
        if named:
            return list(dict.fromkeys(named))
    return []


def _unequal(pairs: Iterable[tuple[str, str]]) -> list[tuple[str, str]]:
    """The names that are there with several values, and these."""
    found: dict[str, dict[str, None]] = defaultdict(dict)
    for name, value in pairs:
        found[name][value] = None
    return [(name, " and ".join(map(repr, values))) for name, values in found.items() if len(values) > 1]
