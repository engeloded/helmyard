"""The detail text of a ticket that was shortened.

A board may limit the size of its tickets. The migration then moves a long one's text into
``_history/<number>.md`` and leaves a link with the file's digest. The format, its writer
and its check are only here. A store without files keeps the same text beside its tickets.
"""

from __future__ import annotations

import hashlib
import re
from dataclasses import dataclass
from pathlib import Path

from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.ticket_file import read_own_file

DIR_NAME = "_history"
_DETAIL_LINK_RE = re.compile(
    r"^## Historical detail\n\nThe full historical record is preserved in "
    r"\[the task detail sidecar\]\(\.\./_history/(\d+)\.md\)\.\n\n"
    r"Digest: `sha256:([0-9a-f]{64})`\.$",
    re.MULTILINE,
)


class HistoryContractError(ValueError):
    """A compact ticket or its sidecar violates the managed-history contract."""


@dataclass(frozen=True)
class HistoryReference:
    number: str
    digest: str


def _number(ids: TicketIds, ticket_id: str) -> str:
    number = ids.parse(ticket_id)
    if number is None:
        raise HistoryContractError(f"{ticket_id!r} is not a ticket id")
    return ids.pad(number)


def history_path(ids: TicketIds, tasks_dir: Path, ticket_id: str) -> Path:
    return Path(tasks_dir) / DIR_NAME / f"{_number(ids, ticket_id)}.md"


def render_history_reference(ids: TicketIds, ticket_id: str, history: str) -> str:
    """The link that the shortened ticket holds."""
    path = history_path(ids, Path("."), ticket_id)
    digest = hashlib.sha256(history.encode("utf-8")).hexdigest()
    return (
        "## Historical detail\n\n"
        "The full historical record is preserved in "
        f"[the task detail sidecar](../_history/{path.name}).\n\n"
        f"Digest: `sha256:{digest}`."
    )


def parse_history_reference(
    ids: TicketIds, ticket_id: str, ticket_text: str
) -> HistoryReference | None:
    """Parse and validate the compact-ticket pointer, if the ticket has one."""
    if "## Historical detail" not in ticket_text:
        return None
    match = _DETAIL_LINK_RE.search(ticket_text)
    expected = _number(ids, ticket_id)
    if match is None or match.group(1) != expected:
        raise HistoryContractError(
            f"historical detail link must target ../_history/{expected}.md"
        )
    return HistoryReference(number=match.group(1), digest=match.group(2))


def links_in(ticket_text: str) -> list[HistoryReference]:
    """Every link to a detail text, of which the readers use the first."""
    return [HistoryReference(*match.groups()) for match in _DETAIL_LINK_RE.finditer(ticket_text)]


def check_detail(ids: TicketIds, ticket_id: str, history: str) -> None:
    """Refuse a detail text that names another ticket than its own."""
    heading = ids.canonical_heading.match(history)
    if heading is None or heading.group(1) != ticket_id:
        raise HistoryContractError("historical detail sidecar H1 does not match ticket identity")
    field = ids.ticket_field.search(history)
    if field is None or field.group(1) != ticket_id:
        raise HistoryContractError("historical detail sidecar Ticket field does not match ticket identity")


def check_linked_detail(
    ids: TicketIds, ticket_id: str, reference: HistoryReference, history: str | None
) -> str:
    """The detail text that the ticket's link means. None as *history* is one that is gone."""
    if history is None:
        raise HistoryContractError("historical detail sidecar is missing")
    check_detail(ids, ticket_id, history)
    if hashlib.sha256(history.encode("utf-8")).hexdigest() != reference.digest:
        raise HistoryContractError("historical detail sidecar digest does not match")
    return history


def read_detail(ids: TicketIds, tasks_dir: Path, ticket_id: str) -> str | None:
    """The detail file as it is, None if there is none."""
    path = history_path(ids, tasks_dir, ticket_id)
    if not path.is_file():
        return None
    try:
        return read_own_file(path)
    except (OSError, UnicodeError) as exc:
        raise HistoryContractError("historical detail sidecar is unreadable") from exc


def read_verified_history(
    ids: TicketIds, tasks_dir: Path, ticket_id: str, ticket_text: str
) -> str | None:
    """Return verified detail content or raise if the managed contract drifts."""
    reference = parse_history_reference(ids, ticket_id, ticket_text)
    if reference is None:
        return None
    return check_linked_detail(ids, ticket_id, reference, read_detail(ids, tasks_dir, ticket_id))
