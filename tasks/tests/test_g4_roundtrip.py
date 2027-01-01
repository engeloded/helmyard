from __future__ import annotations

import json
import re
import sys
from pathlib import Path

from sessionbay_tasks.cli import main
from tests.support import use_board


REQUIRED_META_FIELDS = (
    "Ticket",
    "Title",
    "Type",
    "Priority",
    "Status",
    "Component",
    "Created",
    "Updated",
    "Depends On",
    "Effort",
    "Related",
)


def _find_ticket_file(tasks_dir: Path, ticket_id: str) -> Path | None:
    """Search all status subdirs for the ticket file."""
    for sub in ("todo", "in-progress", "future", "archived"):
        for p in (tasks_dir / sub).iterdir():
            if p.name.startswith(ticket_id):
                return p
    return None


def _assert_template_conformant(path: Path, expected_status: str) -> None:
    """Assert the ticket file has all required metadata fields and that
    Status matches the directory the file lives in."""
    text = path.read_text(encoding="utf-8")
    for field in REQUIRED_META_FIELDS:
        assert f"| {field}" in text, f"Missing field '{field}' in {path}"
    # Status field value must be present
    assert "| Status" in text, f"Status row absent in {path}"
    # Verify the Status value is present in the metadata table
    status_match = re.search(r"\|\s*Status\s*\|\s*([^|]+?)\s*\|", text)
    assert status_match is not None, f"Could not parse Status field in {path}"
    # Directory name encodes the lifecycle stage
    dir_name = path.parent.name
    expected_dir = {
        "Todo": "todo",
        "In Progress": "in-progress",
        "Future": "future",
        "Done": "archived",
        "Rejected": "archived",
    }.get(expected_status, "todo")
    assert dir_name == expected_dir, (
        f"Ticket {path.name} is in {dir_name!r} but expected {expected_dir!r} "
        f"for status {expected_status!r}"
    )


def _index_has_ticket(tasks_dir: Path, ticket_id: str) -> bool:
    index = tasks_dir / "INDEX.md"
    return ticket_id in index.read_text(encoding="utf-8")


def _section_row_ids(index_text: str, heading: str) -> set[str]:
    """Ticket ids whose row sits directly under ``## <heading>``."""
    ids: set[str] = set()
    in_section = False
    for line in index_text.splitlines():
        if line.startswith("## "):
            in_section = line.strip() == heading
            continue
        m = re.match(r"^\|\s*\[(DEMO-\d{3,})\]", line)
        if in_section and m:
            ids.add(m.group(1))
    return ids


def _run(argv: list[str], tasks_dir: Path, checkout: Path, monkeypatch) -> dict:
    """Run CLI with patched env vars and return the parsed JSON response."""
    if argv and argv[0] == "create" and "--labels" not in argv:
        argv = [*argv, "--labels", "release:v1"]
    import sessionbay_tasks.cli as cli_mod
    use_board(monkeypatch, tasks_dir, checkout)

    class _Capture:
        out = ""

    import sys
    from io import StringIO
    buf = StringIO()
    old_stdout = sys.stdout
    sys.stdout = buf
    try:
        code = main(["--json"] + argv)
    finally:
        sys.stdout = old_stdout
    _Capture.out = buf.getvalue()
    data = json.loads(_Capture.out)
    assert data.get("ok") is True, f"CLI returned error: {data}"
    return data["data"]


class TestG4RoundTrip:
    """End-to-end create→read→update(in-progress)→archive lifecycle."""

    def test_create_produces_template_conformant_file(
        self, tasks_dir: Path, checkout: Path, monkeypatch
    ):
        data = _run(
            [
                "create",
                "--title", "G4 round-trip test ticket",
                "--type", "Task",
                "--priority", "P2",
                "--component", "Testing",
                "--effort", "M",
            ],
            tasks_dir, checkout, monkeypatch,
        )
        ticket_id = data["id"]
        assert ticket_id.startswith("DEMO-")

        path = _find_ticket_file(tasks_dir, ticket_id)
        assert path is not None, f"{ticket_id} file not found after create"
        _assert_template_conformant(path, "Todo")

    def test_create_adds_valid_index_row(
        self, tasks_dir: Path, checkout: Path, monkeypatch
    ):
        data = _run(
            [
                "create",
                "--title", "Index row test",
                "--type", "Task",
                "--priority", "P1",
                "--component", "Testing",
                "--effort", "S",
            ],
            tasks_dir, checkout, monkeypatch,
        )
        ticket_id = data["id"]
        assert _index_has_ticket(tasks_dir, ticket_id), (
            f"{ticket_id} not found in INDEX.md after create"
        )

    def test_read_after_create_returns_correct_fields(
        self, tasks_dir: Path, checkout: Path, monkeypatch
    ):
        create_data = _run(
            [
                "create",
                "--title", "Read test ticket",
                "--type", "Bug",
                "--priority", "P0",
                "--component", "Planning",
                "--effort", "L",
            ],
            tasks_dir, checkout, monkeypatch,
        )
        ticket_id = create_data["id"]
        read_data = _run(["read", ticket_id], tasks_dir, checkout, monkeypatch)
        assert read_data["id"] == ticket_id
        assert read_data["title"] == "Read test ticket"
        assert read_data["type"] == "Bug"
        assert read_data["priority"] == "P0"
        assert read_data["status"] == "Todo"
        assert read_data["component"] == "Planning"
        assert read_data["effort"] == "L"

    def test_update_to_in_progress_moves_file(
        self, tasks_dir: Path, checkout: Path, monkeypatch
    ):
        create_data = _run(
            [
                "create",
                "--title", "Update status test",
                "--type", "Task",
                "--priority", "P2",
                "--component", "Testing",
                "--effort", "M",
            ],
            tasks_dir, checkout, monkeypatch,
        )
        ticket_id = create_data["id"]
        _run(
            ["update", ticket_id, "--status", "In Progress"],
            tasks_dir, checkout, monkeypatch,
        )
        path = _find_ticket_file(tasks_dir, ticket_id)
        assert path is not None
        _assert_template_conformant(path, "In Progress")
        assert path.parent.name == "in-progress"

    def test_archive_moves_file_to_archived(
        self, tasks_dir: Path, checkout: Path, monkeypatch
    ):
        create_data = _run(
            [
                "create",
                "--title", "Archive test ticket",
                "--type", "Task",
                "--priority", "P3",
                "--component", "Testing",
                "--effort", "S",
            ],
            tasks_dir, checkout, monkeypatch,
        )
        ticket_id = create_data["id"]
        # Move to in-progress first (Todo→In Progress→Done)
        _run(
            ["update", ticket_id, "--status", "In Progress"],
            tasks_dir, checkout, monkeypatch,
        )
        archive_data = _run(
            ["archive", ticket_id],
            tasks_dir, checkout, monkeypatch,
        )
        assert archive_data["status"] == "Done"
        path = _find_ticket_file(tasks_dir, ticket_id)
        assert path is not None
        _assert_template_conformant(path, "Done")
        assert path.parent.name == "archived"

    def test_archive_moves_row_to_the_archived_section(
        self, tasks_dir: Path, checkout: Path, monkeypatch
    ):
        create_data = _run(
            [
                "create",
                "--title", "Index cleanup test",
                "--type", "Task",
                "--priority", "P2",
                "--component", "Testing",
                "--effort", "M",
            ],
            tasks_dir, checkout, monkeypatch,
        )
        ticket_id = create_data["id"]
        assert _index_has_ticket(tasks_dir, ticket_id)

        _run(
            ["update", ticket_id, "--status", "In Progress"],
            tasks_dir, checkout, monkeypatch,
        )
        _run(["archive", ticket_id], tasks_dir, checkout, monkeypatch)

        # Archiving relocates the row: out of the active table, into
        # "## Recently Archived" — never dropped from the projection.
        index_text = (tasks_dir / "INDEX.md").read_text(encoding="utf-8")
        assert ticket_id not in _section_row_ids(index_text, "## In Progress")
        assert ticket_id in _section_row_ids(index_text, "## Recently Archived")
        assert index_text.count(f"[{ticket_id}]") == 1

        # And the lifecycle is complete on disk.
        path = _find_ticket_file(tasks_dir, ticket_id)
        assert path is not None and path.parent.name == "archived"

    def test_full_create_read_update_archive_lifecycle(
        self, tasks_dir: Path, checkout: Path, monkeypatch
    ):
        """Full lifecycle: create → read → update (in-progress) → archive."""
        # 1. Create
        create_data = _run(
            [
                "create",
                "--title", "Lifecycle test",
                "--type", "Feature",
                "--priority", "P1",
                "--component", "Infra",
                "--effort", "L",
                "--related", "IDEA-001",
            ],
            tasks_dir, checkout, monkeypatch,
        )
        ticket_id = create_data["id"]
        path = _find_ticket_file(tasks_dir, ticket_id)
        assert path is not None and path.parent.name == "todo"
        _assert_template_conformant(path, "Todo")
        assert _index_has_ticket(tasks_dir, ticket_id)

        # 2. Read
        read_data = _run(["read", ticket_id], tasks_dir, checkout, monkeypatch)
        assert read_data["title"] == "Lifecycle test"
        assert read_data["status"] == "Todo"

        # 3. Update → in-progress
        update_data = _run(
            ["update", ticket_id, "--status", "In Progress"],
            tasks_dir, checkout, monkeypatch,
        )
        assert update_data["status"] == "In Progress"
        path = _find_ticket_file(tasks_dir, ticket_id)
        assert path is not None and path.parent.name == "in-progress"
        _assert_template_conformant(path, "In Progress")
        # Still indexed (active state)
        assert _index_has_ticket(tasks_dir, ticket_id)

        # 4. Archive
        archive_data = _run(["archive", ticket_id], tasks_dir, checkout, monkeypatch)
        assert archive_data["status"] == "Done"
        path = _find_ticket_file(tasks_dir, ticket_id)
        assert path is not None and path.parent.name == "archived"
        _assert_template_conformant(path, "Done")
