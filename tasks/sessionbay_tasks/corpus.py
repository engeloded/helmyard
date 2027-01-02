"""Reading a board of files, and what can be wrong with it."""

from __future__ import annotations

import os
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import NamedTuple

from sessionbay_tasks import chunk_sidecar, index_file
from sessionbay_tasks.errors import BoardError
from sessionbay_tasks.history import DIR_NAME as HISTORY_DIR, read_detail
from sessionbay_tasks.model import Ticket
from sessionbay_tasks.settings import Project
from sessionbay_tasks.ticket_check import DETAIL, DOCUMENT, PLACE, SIZE, AsFile, findings
from sessionbay_tasks.ticket_file import STATUS_DIRS, parse_file, parse_legacy_file, read_own_file

_PRIORITY_ORDER = {"P0": 0, "P1": 1, "P2": 2, "P3": 3}


class Scanned(NamedTuple):
    """One ticket, its file, and the fields as they are in the file's table."""

    ticket: Ticket
    path: Path
    dir_name: str
    meta: dict[str, str]


class CorpusReader:
    """The files of one board. Part of the files backend."""

    project: Project
    _tasks_dir: Path

    @property
    def _index_path(self) -> Path:
        return self._tasks_dir / index_file.FILE_NAME

    def _status_dir(self, name: str) -> Path:
        return self._tasks_dir / name

    @property
    def _is_board(self) -> bool:
        """An index or a folder for a status. Another file alone, like a README, is none."""
        return self._index_path.exists() or any(self._status_dir(name).is_dir() for name in STATUS_DIRS)

    def refuse_linked_folders(self) -> None:
        """Behind a link a write would change or remove files of somebody else."""
        for error in self._linked_folders():
            raise BoardError(error)

    def _linked_folders(self) -> Iterator[str]:
        for folder in self._folders():
            if folder.is_symlink():
                yield f"every part of the board must be a real folder, and {folder} is a link"

    def refuse_links(self) -> None:
        """The same for the folders and for what is in them, as a linked file would be read and what it holds
        committed. Every write asks first."""
        for error in self.link_errors():
            raise BoardError(error)

    def link_errors(self) -> Iterator[str]:
        """Every link for which a write is refused."""
        yield from self._linked_folders()
        within = (
            Path(at) / name
            for folder in self._folders()[1:] for at, names, files in os.walk(folder) for name in (*names, *files)
            # The engine's own, which it only makes where nothing is.
            if not name.endswith(".taskctl-tmp")
        )
        for path in (self._index_path, *within):
            if path.is_symlink():
                yield f"every part of the board must be a real file or folder, and {path} is a link"

    def _folders(self) -> list[Path]:
        return [self._tasks_dir / name for name in ("", *STATUS_DIRS, chunk_sidecar.DIR_NAME, HISTORY_DIR)]

    def _require_board(self) -> None:
        """A board that is gone must not look like one without tickets."""
        self.settle()
        if not self._is_board:
            raise BoardError(
                f"there is no board at {self._tasks_dir}. If this project never had one, make it: "
                f"sessionbay taskctl project init {self.project.name}"
            )

    def settle(self) -> None:
        """Called before files are read. See the files backend."""

    def _scan_all_with_meta(
        self, include_archived: bool = False, *, require_complete: bool = False
    ) -> list[Scanned]:
        """Read every ticket once, by priority and number. A file with another name is left
        out. One that cannot be read is too, unless *require_complete*."""
        self._require_board()
        entries: list[Scanned] = []
        for dir_name in STATUS_DIRS:
            if dir_name == "archived" and not include_archived:
                continue
            for path in self._files_of(dir_name, require_complete=require_complete):
                self._number_of(path)
                if path.suffix == ".md":
                    parsed = parse_file(
                        self.project, path, dir_name, require_complete=require_complete
                    )
                    if parsed is not None:
                        entries.append(Scanned(parsed[0], path, dir_name, parsed[1]))
        entries.sort(
            key=lambda e: (_PRIORITY_ORDER.get(e.ticket.priority.value, 9), e.ticket.number)
        )
        return entries

    def _number_of(self, path: Path) -> int | None:
        """The number in a ticket's file name, None for another file. With other digits than
        the settings give an id, no reader would find the ticket, and its number would be
        given again."""
        ids = self.project.ids
        name = ids.file_name_any_width.match(path.name)
        if name is None:
            return None
        number = int(name.group(1))
        if name.group(1) != ids.pad(number):
            raise BoardError(
                f"{path} does not fit the setting ids.width, {ids.width}: its id would be {ids.format(number)}"
            )
        return number

    def require_readable_names(self) -> None:
        """That the board is there, and that the names of its tickets fit the settings."""
        self._numbers()

    def _numbers(self) -> set[int]:
        """The numbers that are taken, also by a ticket that cannot be read."""
        self._require_board()
        found = (
            self._number_of(path)
            for dir_name in STATUS_DIRS
            for path in self._files_of(dir_name, require_complete=False)
        )
        return {number for number in found if number is not None}

    def _files_of(self, dir_name: str, *, require_complete: bool) -> Sequence[Path]:
        folder = self._status_dir(dir_name)
        if not require_complete and not folder.is_dir():
            return ()
        try:
            return sorted(folder.iterdir())
        except FileNotFoundError:
            # A status without tickets has no folder. The board itself must still be there.
            if not require_complete:
                raise
            os.stat(self._tasks_dir)
            return ()

    def _scan_all(
        self, include_archived: bool = False, *, require_complete: bool = False
    ) -> list[Ticket]:
        return [
            entry.ticket
            for entry in self._scan_all_with_meta(
                include_archived=include_archived, require_complete=require_complete
            )
        ]

    def _markdown_paths(self) -> list[tuple[Path, str]]:
        """Every Markdown file in a status folder, whatever its name."""
        self._require_board()
        return [
            (path, dir_name)
            for dir_name in STATUS_DIRS
            if self._status_dir(dir_name).is_dir()
            for path in sorted(self._status_dir(dir_name).rglob("*.md"))
        ]

    def _find_path(self, ticket_id: str) -> tuple[Path, str] | None:
        """The ticket's file and folder. Only the whole name tells: another file or folder can
        begin with the id, like ``TASK-001-notes.txt``."""
        self._require_board()
        ids = self.project.ids
        wanted = ids.canonical(ticket_id)
        for dir_name in STATUS_DIRS:
            folder = self._status_dir(dir_name)
            if not folder.is_dir():
                continue
            for path in folder.iterdir():
                self._number_of(path)
                name = ids.file_name.match(path.name)
                if name is not None and f"{ids.prefix}-{name.group(1)}" == wanted:
                    return path, dir_name
        return None

    # ------------------------------------------------------------------ what is wrong

    def _physical_corpus_errors(self, scanned: Sequence[Scanned]) -> list[str]:
        """Files in a status folder that no reader sees."""
        errors: list[str] = []
        seen = {entry.path for entry in scanned}
        for path, dir_name in self._markdown_paths():
            if path in seen:
                continue
            relative = path.relative_to(self._tasks_dir)
            if self.project.ids.file_name.match(path.name):
                errors.append(f"{relative}: unparseable canonical task file")
            elif _is_legacy(self.project, path, dir_name):
                errors.append(f"{relative}: legacy task file requires migration")
            else:
                errors.append(f"{relative}: noncanonical or unparseable task file")
        return errors

    def _outside_status_ticket_errors(self) -> list[str]:
        """Tickets that lie elsewhere on the board, where no reader looks. The detail files of
        shortened tickets belong there."""
        errors: list[str] = []
        in_status = {path for path, _dir_name in self._markdown_paths()}
        for path in sorted(self._tasks_dir.rglob("*.md")):
            relative = path.relative_to(self._tasks_dir)
            if path in in_status or "_history" in relative.parts[:-1]:
                continue
            try:
                text = path.read_text(encoding="utf-8")
            except (OSError, UnicodeError) as exc:
                errors.append(f"{relative}: cannot be read: {exc}")
                continue
            if self.project.ids.heading.search(text):
                errors.append(
                    f"{relative}: ticket-shaped file outside a status directory "
                    "(todo/in-progress/future/archived) — canonicalize it (move + "
                    "taskctl migrate) or rename its heading if it is not actually a ticket"
                )
        return errors

    def _per_ticket_disagreement_errors(self, scanned: Sequence[Scanned]) -> list[str]:
        """Where a ticket's name, folder, heading, table and bold fields do not agree, or a
        field is missing. ``validate`` and the readiness report both use this."""
        return [error for entry in scanned for error in self._ticket_errors(entry)]

    def _ticket_errors(self, entry: Scanned) -> list[str]:
        found = findings(self.project, self.as_file(entry), (DOCUMENT, SIZE, DETAIL, PLACE))
        return [f"{entry.ticket.id}: {error}" for errors in found.values() for error in errors]

    def as_file(self, entry: Scanned) -> AsFile:
        name = self.project.ids.file_name.match(entry.path.name)
        return AsFile(
            entry.ticket, entry.dir_name, f"P{name.group(2)}", entry.path.stat().st_size, entry.meta,
            lambda: read_detail(self.project.ids, self._tasks_dir, entry.ticket.id),
        )

    def _index_errors(self, scanned: Sequence[Scanned]) -> list[str]:
        """Where the index and the tickets do not agree. A row is a line whose link is the
        ticket's; an id among another ticket's dependencies is none."""
        if not self._index_path.exists():
            return ["INDEX.md not found"]
        try:
            text = read_own_file(self._index_path)
        except (OSError, UnicodeError) as exc:
            return [f"INDEX.md cannot be read: {exc}"]
        return [
            *self.index_errors(text, {entry.ticket.id: entry.dir_name for entry in scanned}),
            *self.unclear_index_rows(scanned),
        ]

    def unclear_index_rows(self, scanned: Sequence[Scanned]) -> list[str]:
        """Why a write to some tickets would be refused because of their rows. Nothing else depends on them."""
        try:
            text = read_own_file(self._index_path)
        except (OSError, UnicodeError):
            return []  # the other checks of the index say so
        return index_file.unclear_rows(
            self.project.ids, text, ((entry.ticket, f"{entry.dir_name}/{entry.path.name}") for entry in scanned)
        )

    def index_errors(self, text: str, folders: Mapping[str, str]) -> list[str]:
        """The same for an index that is not written yet. *folders* are by ticket id."""
        listed: set[str] = set()
        in_archive: set[str] = set()
        archive = False
        for line in text.splitlines():
            if line.startswith("## "):
                archive = index_file.is_archived_heading(line)
            elif row := self.project.ids.index_row.match(line):
                listed.add(row.group(1))
                if archive:
                    in_archive.add(row.group(1))
        errors = [
            f"{ticket_id}: active ticket not listed in INDEX.md; run taskctl reconcile-index"
            for ticket_id, folder in folders.items() if folder != "archived" and ticket_id not in listed
        ]
        archived = {ticket_id for ticket_id, folder in folders.items() if folder == "archived"}
        for ref in sorted(listed):
            if ref not in folders:
                errors.append(f"INDEX.md lists {ref} which doesn't exist as a file")
            elif ref in archived and ref not in in_archive:
                errors.append(f"INDEX.md lists archived ticket {ref}")
        errors.extend(
            f"{ref}: archived ticket not listed in INDEX.md; run taskctl reconcile-index"
            for ref in sorted(archived - listed)
        )
        return errors


def _is_legacy(project: Project, path: Path, dir_name: str) -> bool:
    try:
        return parse_legacy_file(project, path, dir_name) is not None
    except UnicodeError:
        return False
