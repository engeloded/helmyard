"""A board of Markdown files in the project's own Git repository.

One file for each ticket, in a folder for its status, and ``INDEX.md`` beside them. This
class is the only writer. Every write

1. takes the checkout's lock, so that two sessions cannot write at once,
2. checks the branch, that nothing is uncommitted, and that no merge is going on,
3. reads the tickets anew and takes the next number,
4. replaces the files, all or none, and commits exactly these.
"""

from __future__ import annotations

import dataclasses
import fcntl
import os
from collections.abc import Callable, Iterator, Sequence
from contextlib import AbstractContextManager, contextmanager
from datetime import date
from pathlib import Path
from typing import TYPE_CHECKING, Optional

from sessionbay_tasks import chunk_sidecar, git, index_file
from sessionbay_tasks.board_reader import BoardReader
from sessionbay_tasks.corpus import Scanned
from sessionbay_tasks.errors import (
    BoardError,
    CommitError,
    CorruptChunkSidecarError,
    DirtyTreeError,
    InvalidTransitionError,
    MergeInProgressError,
    NotAnEpicError,
    RevisionUnsupportedError,
    TaskCoreError,
    TicketNotFound,
    UnexpectedChangesError,
    WrongBranchError,
)
from sessionbay_tasks.history import read_detail
from sessionbay_tasks.labels import EnforcementMode
from sessionbay_tasks.migration import CorpusMigration, Plan
from sessionbay_tasks.model import (
    VALID_TRANSITIONS,
    Classification,
    Effort,
    Priority,
    Ticket,
    TicketStatus,
    TicketType,
)
from sessionbay_tasks.release_report import Examined, ReleaseReports, held
from sessionbay_tasks.settings import CLEAN_REPOSITORY, Project
from sessionbay_tasks.ticket_check import EXPECTED_STATUS_BY_DIR
from sessionbay_tasks.ticket_file import (
    chunk_body,
    file_name,
    open_own_file,
    parse_ticket,
    read_own_file,
    render,
    status_cell,
    status_of_cell,
)
from sessionbay_tasks.update_validation import refuse_replaced, validate_proposed_update

if TYPE_CHECKING:
    from sessionbay_tasks.restructure_result import Board, Result
    from sessionbay_tasks.staged_write import Place

#: In the checkout's Git folder, where it is no uncommitted file.
LOCK_NAME = "task-core-write.lock"

# What `board` calls the folders. The archive holds finished and rejected tickets.
_DIR_LABEL = {
    "in-progress": "In Progress",
    "todo": "Todo",
    "future": "Future",
    "archived": "Archived",
}


class FilesBackend(ReleaseReports, CorpusMigration, BoardReader):
    """*tasks_dir* is the board's folder and *project* its settings, whose root is the
    checkout. *today* is for tests."""

    def __init__(self, tasks_dir: Path, project: Project, *, today: str | None = None) -> None:
        self._tasks_dir = Path(tasks_dir)
        self.project = project
        self._today = today
        self._holds_lock = False

    @property
    def _checkout(self) -> Path:
        return self.project.root

    @property
    def _lock_path(self) -> Path:
        return git.git_dir(self._checkout) / LOCK_NAME

    @property
    def today(self) -> str:
        return self._today_str()

    def _today_str(self) -> str:
        return self._today if self._today is not None else date.today().isoformat()

    # ------------------------------------------------------------------ lock and checks

    def _write_lock(self) -> AbstractContextManager[None]:
        return self._locked(fcntl.LOCK_EX)

    def _read_lock(self) -> AbstractContextManager[None]:
        """Shared with other readers, for one state of several files."""
        return self._locked(fcntl.LOCK_SH)

    def held(self, *, for_write: bool) -> AbstractContextManager[None]:
        """The lock of this board, for work on all of it at once."""
        return self._write_lock() if for_write else self._read_lock()

    @contextmanager
    def _locked(self, mode: int) -> Iterator[None]:
        """Wait for the lock and hold it. The kernel frees it when the process ends. What a crash
        cut off is finished first, so that nobody works with half of it."""
        fd = open_own_file(self._lock_path, os.O_RDWR | os.O_CREAT)
        try:
            fcntl.flock(fd, mode)
            try:
                while git.unfinished_write(self._checkout):
                    fcntl.flock(fd, fcntl.LOCK_EX)
                    self._finish_write()
                    fcntl.flock(fd, mode)
                self._holds_lock = True
                yield
            finally:
                self._holds_lock = False
                fcntl.flock(fd, fcntl.LOCK_UN)
        finally:
            os.close(fd)

    def settle(self) -> None:
        """Before a read without a lock: wait for a write of several files that is going on, or
        finish one that a crash cut off."""
        if not self._holds_lock and git.unfinished_write(self._checkout):
            with self._read_lock():
                pass

    def _place(self) -> Place:
        from sessionbay_tasks.staged_write import Place

        root = self._checkout
        return Place(
            git.git_dir(root), git.worktree_root(root).resolve(), git.branch(root), git.head(root), self._tasks_dir.resolve()
        )

    def _finish_write(self) -> None:
        from sessionbay_tasks import staged_write

        staged_write.finish(self._place(), left_over=True)

    @property
    def in_checkout(self) -> bool:
        """False for a board outside the checkout, which has nothing to commit."""
        root = git.worktree_root(self._checkout).resolve()
        return self._tasks_dir.resolve().is_relative_to(root)

    def _pre_write_checks(self) -> None:
        """Refuse a write that is not safe. The lock is held."""
        self.check_settings()
        self.refuse_links()
        self._check_branch_and_merge()
        self._check_clean()

    def write_blocks(self) -> list[TaskCoreError]:
        """All that :meth:`_pre_write_checks` would refuse a write for now."""
        found: list[TaskCoreError] = []
        for check in (self.refuse_links, self._check_branch, self._check_merge, self._check_clean):
            try:
                check()
            except TaskCoreError as exc:
                found.append(exc)
        return found

    def _check_branch_and_merge(self) -> None:
        self._check_branch()
        self._check_merge()

    def _check_branch(self) -> None:
        wanted = self.project.files.branch
        if wanted and (branch := git.branch(self._checkout)) != wanted:
            raise WrongBranchError(branch, wanted)

    def _check_merge(self) -> None:
        if step := git.unfinished_step(self._checkout):
            raise MergeInProgressError(step)

    def _check_clean(self) -> None:
        everywhere = self.project.files.clean == CLEAN_REPOSITORY
        if everywhere or self.in_checkout:
            changes = git.changes(self._checkout, None if everywhere else self._tasks_dir)
            if changes:
                raise DirtyTreeError(changes)

    # ------------------------------------------------------------------ writing a plan

    def _message(self, what: str) -> str:
        return f"{self.project.files.commit_prefix}: {what}"

    def _commit_message(self, verb: str, ticket: Ticket) -> str:
        return self._message(f"{verb} {ticket.id} {ticket.title.strip()}".rstrip())

    def _write_plan(
        self, plan: Plan, message: str | None, *, undo_failed_commit: bool = False
    ) -> None:
        """Replace all files of the plan or none, and commit them with *message*.

        A commit that fails leaves the files for the user to commit, or, with
        *undo_failed_commit*, is undone with them. A commit that would hold something else
        than the plan is always undone.
        """
        in_checkout = self.in_checkout
        self._refuse_ignored(plan)
        touched = set(plan.writes) | plan.deletes
        originals = {path: path.read_bytes() if path.exists() else None for path in touched}
        self._replace_files(plan, originals)
        if message is None or not in_checkout:
            return
        changed = {
            path
            for path, original in originals.items()
            if (path.read_bytes() if path.exists() else None) != original
        }
        try:
            self._git_commit(message, changed)
        except Exception as exc:
            if undo_failed_commit or not isinstance(exc, CommitError):
                _restore(originals)
                self._restore_update_index(touched)
            raise

    def _refuse_ignored(self, plan: Plan) -> None:
        if self.in_checkout and (ignored := git.ignored(self._checkout, sorted(plan.writes))):
            raise UnexpectedChangesError(
                "Git ignores what would be written, so it could not be committed: " + ", ".join(ignored)
            )

    def write_board(self, plan: Plan) -> None:
        """All files of a board that comes from elsewhere, in one commit or not at all. Hold
        :meth:`held` for a write."""
        self._pre_write_checks()
        self._write_plan(plan, self._message("write the board from its database"), undo_failed_commit=True)

    def _replace_files(self, plan: Plan, originals: dict[Path, bytes | None]) -> None:
        temporaries: list[Path] = []
        try:
            for path in sorted(plan.writes, key=str):
                path.parent.mkdir(parents=True, exist_ok=True)
                temporary = path.with_name(f".{path.name}.taskctl-tmp")
                with temporary.open("x", encoding="utf-8") as file:  # never one that is there
                    temporaries.append(temporary)
                    file.write(plan.writes[path])
                os.replace(temporary, path)
            for path in sorted(plan.deletes - set(plan.writes), key=str):
                if path.exists():
                    path.unlink()
        except Exception:
            _restore(originals)
            raise
        finally:
            for temporary in temporaries:
                temporary.unlink(missing_ok=True)

    def _git_commit(self, message: str, changed: set[Path]) -> None:
        git.commit(self._checkout, self._tasks_dir, message, changed)

    def _restore_update_index(self, paths: set[Path]) -> None:
        if paths:
            git.unstage(self._checkout, paths)

    # ------------------------------------------------------------------ a new board

    def make_board(self) -> bool:
        """Make a board without tickets, only where there is nothing. It is prepared beside its
        place and renamed, so that a cut leaves none or a whole one, and another run commits
        that. False if there is a board already, with or without tickets, as it is committed."""
        folder = self._tasks_dir
        index = index_file.render(self.project.files.index_title, [])
        with self._write_lock():
            self.refuse_links()
            self._check_branch_and_merge()
            prepared = folder.with_name(f".{folder.name}.taskctl-tmp")
            new = not folder.exists() or not any(folder.iterdir())
            if new:
                self._check_clean()
                if ignored := git.ignored(self._checkout, [self._index_path]):
                    raise UnexpectedChangesError(f"Git ignores the board: {ignored[0]}")
                _remove_prepared(prepared, index)
                prepared.mkdir(parents=True)
                (prepared / index_file.FILE_NAME).write_text(index, encoding="utf-8")
                os.replace(prepared, folder)
            else:
                if not self._is_empty_board(index):
                    self._require_committed()
                    return False
                if not git.changes(self._checkout, folder):
                    return False
                if self.project.files.clean == CLEAN_REPOSITORY:
                    if others := git.changes_outside(self._checkout, folder):
                        raise DirtyTreeError(others)
            try:
                self._git_commit(self._message("make the board"), {self._index_path})
            except TaskCoreError:
                self._restore_update_index({self._index_path})
                if new:
                    self._index_path.unlink()
                    folder.rmdir()
                raise
            return True

    def _is_empty_board(self, index: str) -> bool:
        """True for only the index that this engine writes, False for a board with tickets.
        Anything else is refused."""
        folder = self._tasks_dir
        names = {path.name for path in folder.iterdir()}
        if names == {index_file.FILE_NAME} and self._index_path.is_file():
            if self._index_path.read_text(encoding="utf-8", errors="replace") == index:
                return True
        if not self._is_board or not any(True for _found in self._scan_all(include_archived=True)):
            raise BoardError(f"{folder} holds something else than a board: nothing was changed")
        if index_file.FILE_NAME in names:
            return False
        raise BoardError(
            f"{folder} holds tickets without an {index_file.FILE_NAME}. Make it with: "
            "sessionbay taskctl migrate --apply"
        )

    def _require_committed(self) -> None:
        """Where a part of the tickets is not there, their numbers would be given again."""
        if outside := self.tickets_out_of_sight():
            raise BoardError("\n".join(outside))
        found = self.compared_with_commit()
        if found.hidden:
            raise BoardError(f"the board at {self._tasks_dir} is not as it was committed:\n" + "\n".join(found.hidden))
        if found.id is None:
            raise BoardError(
                f"the board at {self._tasks_dir} has changes that are not committed. Commit them and try again"
            )

    # ------------------------------------------------------------------ reads

    def read(self, ticket_id: str) -> Ticket:
        found = self._find_path(ticket_id)
        ticket = parse_ticket(self.project, *found) if found is not None else None
        if ticket is None:
            raise TicketNotFound(ticket_id)
        return ticket

    def _tickets(self, *, include_archived: bool, complete: bool = False) -> list[Ticket]:
        if not complete:
            return self._scan_all(include_archived=include_archived)
        try:
            return self._scan_all(include_archived=include_archived, require_complete=True)
        except (OSError, UnicodeError) as exc:
            raise TaskCoreError("unable to read complete task list") from exc

    def next_number(self) -> int:
        """A write calls this with the lock held; without it the number is only for show."""
        return max(self._numbers(), default=0) + 1

    def board(self) -> dict:
        """Counts by what the files say: the folder, the name, and the cells of the table. The
        general count would hide where a ticket's status and its folder differ."""
        counts: dict[str, dict[str, int]] = {
            "by_status": {}, "by_priority": {}, "by_component": {}, "by_effort": {},
        }
        scanned = self._scan_all_with_meta(include_archived=True)
        for entry in scanned:
            name = self.project.ids.file_name.match(entry.path.name)
            for key, value in (
                ("by_status", _DIR_LABEL.get(entry.dir_name, entry.dir_name)),
                ("by_priority", f"P{name.group(2)}"),
                ("by_component", entry.meta.get("Component", "Unknown")),
                ("by_effort", entry.meta.get("Effort", "?")),
            ):
                counts[key][value] = counts[key].get(value, 0) + 1
        return {"total": len(scanned), **counts}

    def chunk_members(self, ticket_id: str) -> list[str]:
        """The members as they were bundled, also those that are archived since."""
        canonical = self.project.ids.canonical(ticket_id)
        if self._find_path(ticket_id) is None:
            raise TicketNotFound(canonical)
        return chunk_sidecar.read(self._tasks_dir, canonical) or []

    def _chunks(self) -> tuple[list[Ticket], dict[str, list[str]], dict[str, str]]:
        with self._read_lock():
            tickets = self.list(include_archived=True)
            members: dict[str, list[str]] = {}
            errors: dict[str, str] = {}
            for epic in (t for t in tickets if t.type == TicketType.EPIC):
                try:
                    found = chunk_sidecar.read(self._tasks_dir, epic.id)
                except CorruptChunkSidecarError as exc:
                    errors[epic.id] = str(exc)
                    continue
                if found:
                    members[epic.id] = found
        return tickets, members, errors

    def _with_detail(self, ticket_id: str) -> tuple[Ticket, str | None]:
        with self._read_lock():
            ticket = self.read(ticket_id)
            return ticket, read_detail(self.project.ids, self._tasks_dir, ticket.id)

    # ------------------------------------------------------------------ validate

    def validate(
        self, *, enforcement_mode: EnforcementMode = EnforcementMode.LEGACY_READ_NEW_WRITE
    ) -> dict:
        """The general checks, and those of files: a field that is missing or empty, a folder,
        name, heading or detail file that does not fit the ticket, a file that no reader
        sees, a link, for which every write is refused, and an index that lists other tickets than there are."""
        return self.validate_scanned(
            self._scan_all_with_meta(include_archived=True), enforcement_mode=enforcement_mode
        )

    def validate_scanned(
        self, scanned: Sequence[Scanned],
        *, enforcement_mode: EnforcementMode = EnforcementMode.LEGACY_READ_NEW_WRITE,
    ) -> dict:
        with self._one_test_catalog():
            general = super().validate(
                prescanned=[entry.ticket for entry in scanned],
                check_required_fields=False,
                enforcement_mode=enforcement_mode,
            )
        errors = [
            *general["errors"],
            *self.link_errors(),
            *self._physical_corpus_errors(scanned),
            *self._outside_status_ticket_errors(),
            *self._per_ticket_disagreement_errors(scanned),
            *self._index_errors(scanned),
        ]
        return {
            "errors": errors,
            "warnings": general["warnings"],
            "ticket_count": len(scanned),
            "ok": not errors,
        }

    # ------------------------------------------------------------------ for the release report

    def _examine(
        self, evidence: Callable[[Sequence[Ticket]], dict[str, bool]], *, thorough: bool
    ) -> Examined:
        with self._write_lock() if thorough else self._read_lock():
            scanned = self._scan_all_with_meta(include_archived=True)
            tickets = [entry.ticket for entry in scanned]
            return Examined(
                tickets=tickets,
                statuses={entry.ticket.id: _verified_status(entry) for entry in scanned},
                # Under the lock, as evidence can be a file of the board itself.
                evidence=evidence(tickets),
                physical_errors=self._physical_corpus_errors(scanned) if thorough else [],
                content_errors=held(lambda: [
                    *self._per_ticket_disagreement_errors(scanned),
                    *self._outside_status_ticket_errors(),
                ] if thorough else []),
            )

    def _relabel(
        self, change: Callable[[dict[str, Ticket]], list[Ticket]], *, dry_run: bool, commit: bool
    ) -> list[Ticket]:
        with self._write_lock():
            if not dry_run:
                self._pre_write_checks()
            updates = change({t.id: t for t in self._scan_all(include_archived=True)})
            if not dry_run and updates:
                self._write_plan(
                    self._relabelled(updates),
                    self._message("migrate release labels") if commit else None,
                )
            return updates

    # ------------------------------------------------------------------ a restructuring

    def _whole_board(self) -> Board:
        from sessionbay_tasks.restructure_files import read_board

        with self._read_lock():
            return read_board(self, self._tasks_dir)

    def _cannot_hold(self, result: Result) -> list[str]:
        from sessionbay_tasks.restructure_files import cannot_hold

        return cannot_hold(self, result)

    def _write_restructured(self, work: Callable[[Board], Result]) -> tuple[Result, dict]:
        from sessionbay_tasks.restructure_files import files_of, read_board

        with self._write_lock():
            self._pre_write_checks()
            result = work(read_board(self, self._tasks_dir))
            before = git.head(self._checkout)
            named = ", ".join(sorted(result.touched, key=lambda one: int(one.split("-")[1]))[:5])
            more = f" and {len(result.touched) - 5} more" if len(result.touched) > 5 else ""
            self._write_staged(files_of(self, self._tasks_dir, result), self._message(f"restructure {named}{more}"))
            return result, {"commit_before": before}

    def _write_staged(self, plan: Plan, message: str) -> None:
        """Like :meth:`_write_plan`, and also whole after a crash. The commit comes when the
        files are in their places and the staging folder is gone, so that finishing needs no
        Git, and a commit hook can read the board."""
        from sessionbay_tasks.staged_write import Change, undo, write

        self._refuse_ignored(plan)
        place = self._place()
        contents = {path: text.encode("utf-8") for path, text in plan.writes.items()}
        changes = {
            path: change for path in {*contents, *plan.deletes}
            if (change := Change(path.read_bytes() if path.exists() else None, contents.get(path))).old != change.new
        }
        commits = self.in_checkout  # asked before, as an error after the write would leave it half done
        write(place, changes)
        if not commits:
            return
        try:
            self._git_commit(message, set(changes))
        except Exception as exc:
            try:
                committed = git.head(self._checkout) not in (None, place.commit)
                if not committed:
                    self._restore_update_index(set(changes))
                    undo(place, changes)
            except Exception as second:
                raise BoardError(
                    f"{exc}. Going back failed too: {second}. The restructured tickets may be there, not committed; "
                    f"if {place.git} holds {git.BACK}, the next command for tickets puts the old ones back"
                ) from exc
            if committed:
                raise BoardError(f"the tickets are restructured and there is a new commit, and then this went wrong: {exc}") from exc
            raise

    def _relabelled(self, tickets: Sequence[Ticket]) -> Plan:
        plan = Plan({})
        index = (
            read_own_file(self._index_path) if self._index_path.exists() else None
        )
        for ticket in tickets:
            path, _dir_name = self._find_path(ticket.id)
            plan.writes[path] = render(self.project.ids, ticket)
            if index is not None:
                index = index_file.replace_row(self.project.ids, index, ticket.id, ticket, before=ticket, file=self._name(path))
        if index is not None:
            plan.writes[self._index_path] = index
        return plan

    # ------------------------------------------------------------------ new tickets

    def create(self, ticket: Ticket, *, commit: bool = True) -> Ticket:
        with self.asked_for_test_names(ticket.labels), self._write_lock():
            self._pre_write_checks()
            ticket = self._checked_labels(ticket)
            if ticket.number in self._numbers():
                raise ValueError(
                    f"Ticket {ticket.id} already exists — use next_number() under the lock"
                )
            self._refuse_replaced(ticket.depends_on)
            return self._write_new(ticket, "create", commit=commit)

    def create_next(self, ticket: Ticket, *, commit: bool = True) -> Ticket:
        with self.asked_for_test_names(ticket.labels), self._write_lock():
            self._pre_write_checks()
            ticket = self._checked_labels(ticket)
            self._refuse_replaced(ticket.depends_on)
            ticket = dataclasses.replace(ticket, id=self.project.ids.format(self.next_number()))
            return self._write_new(ticket, "create", commit=commit)

    def _refuse_replaced(self, given: Sequence[str], already: Sequence[str] = ()) -> None:
        def find(ticket_id: str) -> Ticket | None:
            found = self._find_path(ticket_id)
            return parse_ticket(self.project, *found) if found is not None else None

        refuse_replaced(self.project.ids, find, given, already=already)

    def create_chunk(
        self,
        member_ids: Sequence[str],
        title: str,
        *,
        component: str,
        priority: Priority = Priority.P1,
        effort: Effort = Effort.L,
        classification: Classification = Classification.OTHER,
        labels: Sequence[str] = (),
        allowed_models: Sequence[str] = (),
        related: str = "None",
        commit: bool = True,
    ) -> Ticket:
        """The Epic and the list of its members go into one commit."""
        with self.asked_for_test_names(labels), self._write_lock():
            self._pre_write_checks()
            members = self._members(member_ids)
            epic = Ticket(
                id=self.project.ids.format(self.next_number()),
                title=title,
                type=TicketType.EPIC,
                priority=priority,
                status=TicketStatus.TODO,
                component=self.project.components.normalize(component),
                created="",
                updated="",
                depends_on=(),
                effort=effort,
                related=related,
                body="",
                classification=classification,
                labels=tuple(labels),
                allowed_models=tuple(allowed_models),
            )
            epic = self._checked_labels(dataclasses.replace(epic, body=chunk_body(epic, members)))
            return self._write_new(epic, "create chunk", members=members, commit=commit)

    def attach_chunk_members(
        self, epic_id: str, member_ids: Sequence[str], *, commit: bool = True,
        if_revision: Optional[str] = None,
    ) -> Ticket:
        """Only the list of members is written; the Epic's text stays."""
        _refuse_revision(if_revision)
        with self._write_lock():
            self._pre_write_checks()
            epic = self.read(epic_id)
            if epic.type is not TicketType.EPIC:
                raise NotAnEpicError(epic.id, epic.type.value)
            plan = Plan(self._sidecar(epic.id, self._members(member_ids)))
            message = self._commit_message("attach chunk members", epic)
            self._write_plan(plan, message if commit else None)
            return epic

    def _members(self, member_ids: Sequence[str]) -> list[Ticket]:
        if not member_ids:
            raise ValueError("chunk membership requires at least one member id")
        return [self.read(member_id) for member_id in member_ids]

    def _sidecar(self, epic_id: str, members: Sequence[Ticket]) -> dict[Path, str]:
        content = chunk_sidecar.render(epic_id, [m.id for m in members], self._today_str())
        return {chunk_sidecar.path_for(self._tasks_dir, epic_id): content}

    def _write_new(
        self, ticket: Ticket, verb: str, *, members: Sequence[Ticket] = (), commit: bool
    ) -> Ticket:
        """Write a ticket that is not there yet. Without dates it gets today's."""
        today = self._today_str()
        ticket = dataclasses.replace(
            ticket,
            component=self.project.components.normalize(ticket.component),
            created=ticket.created or today,
            updated=ticket.updated or today,
        )
        # Only a chunk's body is a document already. A caller's is text.
        body = render(self.project.ids, ticket, body_is_document=bool(members))
        ticket = dataclasses.replace(ticket, body=body)
        plan = Plan({self._status_dir(ticket.status.to_dir()) / file_name(ticket): body})
        if self._index_path.exists():
            plan.writes[self._index_path] = index_file.insert_row(
                self.project.ids,
                read_own_file(self._index_path),
                index_file.build_row(ticket),
                ticket.status,
            )
        if members:
            plan.writes.update(self._sidecar(ticket.id, members))
        self._write_plan(plan, self._commit_message(verb, ticket) if commit else None)
        return ticket

    # ------------------------------------------------------------------ changed tickets

    def update(
        self,
        ticket_id: str,
        *,
        body: Optional[str] = None,
        status: Optional[TicketStatus] = None,
        priority: Optional[Priority] = None,
        depends_on: Optional[Sequence[str]] = None,
        updated: Optional[str] = None,
        component: Optional[str] = None,
        classification: Optional[Classification] = None,
        labels: Optional[Sequence[str]] = None,
        allowed_models: Optional[Sequence[str]] = None,
        commit: bool = True,
        if_revision: Optional[str] = None,
    ) -> Ticket:
        _refuse_revision(if_revision)
        with self.asked_for_test_names(labels or ()), self._write_lock():
            self._pre_write_checks()
            current = self.read(ticket_id)
            if status is not None and status != current.status:
                self._check_transition(ticket_id, current, status)
            self._refuse_replaced(depends_on or (), current.depends_on)
            given = {
                "body": body,
                "status": status,
                "priority": priority,
                "depends_on": tuple(depends_on) if depends_on is not None else None,
                "component": (
                    self.project.components.normalize(component) if component is not None else None
                ),
                "classification": classification,
                "labels": tuple(labels) if labels is not None else None,
                "allowed_models": tuple(allowed_models) if allowed_models is not None else None,
            }
            new = dataclasses.replace(
                current,
                updated=updated if updated is not None else self._today_str(),
                **{field: value for field, value in given.items() if value is not None},
            )
            if labels is not None:
                new = self._checked_labels(new)
            new = validate_proposed_update(
                self.project.ids,
                {t.id: t for t in self._scan_all(include_archived=True)},
                new,
                validate_full_graph=priority is not None or depends_on is not None,
            )
            rendered = render(self.project.ids, new, body_is_document=body is None)
            return self._write_changed(
                current, new, rendered, file_name(new), "update", commit=commit, undo=True
            )

    def archive(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        _refuse_revision(if_revision)
        return self._end(ticket_id, TicketStatus.DONE, "archive", commit=commit)

    def reject(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        _refuse_revision(if_revision)
        return self._end(ticket_id, TicketStatus.REJECTED, "reject", commit=commit)

    def _end(self, ticket_id: str, status: TicketStatus, verb: str, *, commit: bool) -> Ticket:
        with self._write_lock():
            self._pre_write_checks()
            current = self.read(ticket_id)
            self._check_transition(ticket_id, current, status)
            new = dataclasses.replace(current, status=status, updated=self._today_str())
            path, _dir_name = self._find_path(current.id)
            # The file keeps its name, whatever the title is by now.
            self._write_changed(
                current, new, render(self.project.ids, new), path.name, verb,
                commit=commit, undo=False,
            )
            return new

    def reopen(self, ticket_id: str, *, commit: bool = True, if_revision: Optional[str] = None) -> Ticket:
        """The one way out of a final status, and only out of ``Done``."""
        _refuse_revision(if_revision)
        with self._write_lock():
            self._pre_write_checks()
            current = self.read(ticket_id)
            if current.status is not TicketStatus.DONE:
                raise InvalidTransitionError(
                    ticket_id, current.status.value, TicketStatus.IN_PROGRESS.value
                )
            new = dataclasses.replace(
                current, status=TicketStatus.IN_PROGRESS, updated=self._today_str()
            )
            return self._write_changed(
                current, new, render(self.project.ids, new), file_name(new), "reopen",
                commit=commit, undo=True,
            )

    @staticmethod
    def _check_transition(ticket_id: str, current: Ticket, status: TicketStatus) -> None:
        if status not in VALID_TRANSITIONS.get(current.status, set()):
            raise InvalidTransitionError(ticket_id, current.status.value, status.value)

    def _write_changed(
        self, current: Ticket, new: Ticket, rendered: str, name: str, verb: str,
        *, commit: bool, undo: bool,
    ) -> Ticket:
        old_path, _dir_name = self._find_path(current.id)
        new_path = self._status_dir(new.status.to_dir()) / name
        plan = Plan({new_path: rendered}, {old_path} - {new_path})
        if self._index_path.exists():
            plan.writes[self._index_path] = index_file.replace_row(
                self.project.ids, read_own_file(self._index_path), current.id, new, before=current,
                file=self._name(old_path),
            )
        message = self._commit_message(verb, new) if commit else None
        self._write_plan(plan, message, undo_failed_commit=undo)
        return dataclasses.replace(new, body=rendered)


def _verified_status(entry: Scanned) -> TicketStatus | None:
    """The status that the file's cell and its folder agree on, else None."""
    cell = entry.meta.get("Status", "")
    if status_cell(cell) not in EXPECTED_STATUS_BY_DIR.get(entry.dir_name, ()):
        return None
    return status_of_cell(cell)


def _remove_prepared(folder: Path, index: str) -> None:
    """Remove what a cut-off :meth:`FilesBackend.make_board` left, the index or its beginning,
    and nothing else."""
    if folder.is_symlink() or not folder.is_dir():
        return
    file = folder / index_file.FILE_NAME
    if any(path != file for path in folder.iterdir()):
        return
    if file.exists():
        if not file.is_file() or not index.encode("utf-8").startswith(file.read_bytes()):
            return
        file.unlink()
    folder.rmdir()


def _restore(originals: dict[Path, bytes | None]) -> None:
    for path, original in originals.items():
        if original is None:
            path.unlink(missing_ok=True)
        else:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(original)


def _refuse_revision(if_revision: str | None) -> None:
    if if_revision is not None:
        raise RevisionUnsupportedError()
