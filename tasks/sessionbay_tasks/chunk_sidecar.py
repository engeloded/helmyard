"""The members of an Epic that bundles tickets, in ``chunks/<epic id>.json``.

This file is the only record of them, in the order they are to be worked on. The table in the
Epic's text is made from it and never read. The folder is the same for every status of the
Epic, so that the file never moves.
"""

from __future__ import annotations

import json
from collections.abc import Sequence
from pathlib import Path

from sessionbay_tasks.errors import CorruptChunkSidecarError
from sessionbay_tasks.ticket_file import read_own_file

DIR_NAME = "chunks"


def path_for(tasks_dir: Path, epic_id: str) -> Path:
    return Path(tasks_dir) / DIR_NAME / f"{epic_id}.json"


def render(epic_id: str, member_ids: Sequence[str], today: str) -> str:
    payload = {"epic_id": epic_id, "members": list(member_ids), "created_at": today}
    return json.dumps(payload, indent=2, ensure_ascii=False) + "\n"


def with_epic(text: str, epic_id: str) -> str:
    """The same file for the Epic's new id."""
    return json.dumps({**json.loads(text), "epic_id": epic_id}, indent=2, ensure_ascii=False) + "\n"


def with_members(text: str, member_ids: Sequence[str]) -> str:
    """The same file with other members."""
    return json.dumps({**json.loads(text), "members": list(member_ids)}, indent=2, ensure_ascii=False) + "\n"


def read(tasks_dir: Path, epic_id: str) -> list[str] | None:
    """The members, None without a file: an Epic that somebody wrote by hand has none. A file
    that cannot be read is an error, as it must not look like an Epic without members."""
    sidecar = path_for(tasks_dir, epic_id)
    if not sidecar.is_file():
        return None
    try:
        payload = json.loads(read_own_file(sidecar))
    except (OSError, ValueError) as exc:
        raise CorruptChunkSidecarError(str(sidecar), f"invalid JSON ({exc})") from exc
    members = payload.get("members") if isinstance(payload, dict) else None
    if not isinstance(members, list):
        raise CorruptChunkSidecarError(str(sidecar), "missing or non-list 'members' field")
    return [str(member) for member in members]
