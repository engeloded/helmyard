"""The errors of the engine. A caller shows their text and exits; nothing else is raised on
purpose, except ``ValueError`` for a wrong argument."""

from __future__ import annotations


class TaskCoreError(Exception):
    """Base class for all errors of the engine."""


class SettingsError(TaskCoreError):
    """A project's settings file is refused."""

    def __init__(self, file: str, key: str, reason: str) -> None:
        super().__init__(file, key, reason)
        self.file, self.key, self.reason = file, key, reason

    def __str__(self) -> str:
        return ": ".join(part for part in (self.file, self.key, self.reason) if part)


class SettingsRefused(TaskCoreError):
    """New settings are not taken, and nothing was written. The *code* is ``invalid``,
    ``changed``, ``busy`` or ``missing``."""

    def __init__(self, code: str, key: str, reason: str) -> None:
        super().__init__(code, key, reason)
        self.code, self.key, self.reason = code, key, reason

    def __str__(self) -> str:
        return ": ".join(part for part in (self.key, self.reason) if part)


class ProjectChoiceError(TaskCoreError):
    """No project, or more than one, is meant by a command."""


class BoardError(TaskCoreError):
    """The project's board is missing, or cannot be where the settings put it."""


class GitStateError(TaskCoreError):
    """Git did not answer. What is not known counts as unsafe, so nothing is written."""


class UnexpectedChangesError(TaskCoreError):
    """A write would not be committed as what it is: Git ignores one of its files, or has
    other files staged beside them. The write is undone."""


class CatalogError(TaskCoreError):
    """The project's command for test labels failed."""


class InvalidFilterError(TaskCoreError):
    """Raised when a caller supplies an invalid typed list filter."""


class RestructuringRefused(TaskCoreError):
    """A restructuring is not written. What it would do and what is wrong is its *answer*."""

    def __init__(self, answer: dict) -> None:
        super().__init__("; ".join(answer["problems"]))
        self.answer = answer


class TicketNotFound(TaskCoreError, KeyError):
    """Raised when a ticket_id is not found in the backend."""

    def __init__(self, ticket_id: str) -> None:
        super().__init__(ticket_id)
        self.ticket_id = ticket_id

    def __str__(self) -> str:
        return f"ticket {self.ticket_id!r} not found"


class NotAnEpicError(TaskCoreError):
    """Raised when attach_chunk_members targets a ticket that is not type Epic.

    ``attach_chunk_members`` backfills membership onto an EXISTING ticket, so
    it must reject a non-Epic target the same way ``create_chunk`` guarantees
    a fresh chunk is always ``type=Epic`` — distinct from ``TicketNotFound``
    (the ticket exists; its structural type is simply wrong).
    """

    def __init__(self, ticket_id: str, actual_type: str) -> None:
        super().__init__(ticket_id, actual_type)
        self.ticket_id = ticket_id
        self.actual_type = actual_type

    def __str__(self) -> str:
        return (
            f"ticket {self.ticket_id!r} is not an Epic (type={self.actual_type!r}) "
            "— attach_chunk_members requires an existing Epic ticket"
        )


class WrongBranchError(TaskCoreError):
    """Raised when the checkout is on another branch than the project's."""

    def __init__(self, branch: str | None, wanted: str) -> None:
        super().__init__(branch, wanted)
        self.branch = branch
        self.wanted = wanted

    def __str__(self) -> str:
        where = self.branch or "detached HEAD / unknown"
        return (
            f"ticket writes require the {self.wanted} checkout — "
            f"current branch is {where!r}"
        )


class DirtyTreeError(TaskCoreError):
    """Raised when the checkout has uncommitted changes."""

    def __init__(self, output: str) -> None:
        super().__init__(output)
        self.output = output

    def __str__(self) -> str:
        return (
            "ticket writes require a clean git working tree — "
            f"git status shows:\n{self.output}"
        )


class MergeInProgressError(TaskCoreError):
    """Raised while the checkout is in the middle of a merge, rebase, cherry-pick, revert or bisect."""

    def __init__(self, step: str) -> None:
        super().__init__(step)
        self.step = step

    def __str__(self) -> str:
        return f"ticket writes are blocked while a git {self.step} is in progress: finish or abort it first"


class CommitError(TaskCoreError):
    """Raised when committing a ticket write fails.

    The ticket file was written; only the follow-up ``git commit`` failed (so the
    working tree is now dirty).  Carries the underlying git stderr for context.
    """

    def __init__(self, detail: str) -> None:
        super().__init__(detail)
        self.detail = detail

    def __str__(self) -> str:
        return (
            "ticket was written but auto-commit failed — the working "
            f"tree is now dirty and must be committed manually:\n{self.detail}"
        )


class InvalidTransitionError(TaskCoreError):
    """Raised when a status transition is not permitted."""

    def __init__(self, ticket_id: str, from_status: str, to_status: str) -> None:
        super().__init__(ticket_id, from_status, to_status)
        self.ticket_id = ticket_id
        self.from_status = from_status
        self.to_status = to_status

    def __str__(self) -> str:
        return (
            f"cannot transition {self.ticket_id} from {self.from_status!r} "
            f"to {self.to_status!r}"
        )


class RevisionConflictError(TaskCoreError):
    """The ticket was changed since the caller read it, so nothing was written."""

    def __init__(self, ticket_id: str, expected: str, current: str) -> None:
        super().__init__(ticket_id, expected, current)
        self.ticket_id, self.expected, self.current = ticket_id, expected, current

    def __str__(self) -> str:
        return (
            f"{self.ticket_id} was changed meanwhile: you name revision {self.expected}, and it has "
            f"{self.current}. Nothing was written. Read it again"
        )


class RevisionUnsupportedError(TaskCoreError):
    """A revision was named for a board that does not count them."""

    def __str__(self) -> str:
        return "a board of files has no revisions, so none can be asked for. Nothing was written"


class BackendUnsupportedError(TaskCoreError):
    """Raised when a command is asked of a backend that cannot serve it.

    An error and not a result, so that a caller who looks at ``ok`` sees it.
    """

    def __init__(self, command: str) -> None:
        super().__init__(command)
        self.command = command

    def __str__(self) -> str:
        return f"{self.command} is only supported by the files backend"


class DefaultMappingMissingError(TaskCoreError):
    """Raised when the project's own release mapping cannot be read.

    The report compares the board with the mapping. Without one it would leave the check
    out and could call a board ready that nobody compared.
    """

    def __init__(self, mapping_path: str) -> None:
        super().__init__(mapping_path)
        self.mapping_path = mapping_path

    def __str__(self) -> str:
        return (
            f"default release mapping not found or unreadable: {self.mapping_path} "
            "— drift is mandatory, so this fails closed rather than skipping "
            "the drift check; pass --mapping explicitly if the checked-in "
            "mapping is genuinely unavailable"
        )


class IndexMissingError(TaskCoreError):
    """Raised when a command that must repair INDEX.md cannot find the file.

    The incremental writers no-op when the projection is absent (a corpus with
    no INDEX is a legitimate shape for them); an explicit repair command cannot,
    because "restored nothing" and "there was nothing to restore" would be
    indistinguishable.  A typed error keeps that failure inside the CLI's
    structured-error contract instead of surfacing a traceback.
    """

    def __init__(self, index_path: str, *, operation: str = "reconcile-index") -> None:
        super().__init__(index_path)
        self.index_path = index_path
        self.operation = operation

    def __str__(self) -> str:
        if self.operation == "migrate":
            return (
                f"INDEX.md not found at {self.index_path!r} — selective migrate "
                "requires an existing index; run a full migrate first"
            )
        return f"INDEX.md not found at {self.index_path!r} — nothing to reconcile"


class CorruptChunkSidecarError(TaskCoreError):
    """Raised when a chunk-Epic sidecar file exists but cannot be parsed.

    A MISSING sidecar is observably distinct (``chunk_members`` returns ``[]``,
    matching a hand-authored or pre-sidecar Epic); a PRESENT-but-invalid sidecar
    fails loudly so a corrupted persisted chunk is never confused with a chunk
    that genuinely has no members.  Carries the sidecar path and the underlying
    parse error for context.
    """

    def __init__(self, sidecar_path: str, detail: str) -> None:
        super().__init__(sidecar_path, detail)
        self.sidecar_path = sidecar_path
        self.detail = detail

    def __str__(self) -> str:
        return (
            f"corrupt chunk sidecar at {self.sidecar_path!r}: {self.detail} "
            f"(delete the file to regenerate from the body, or repair it)"
        )
