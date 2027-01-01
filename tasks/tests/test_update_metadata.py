"""What an update does to the files of a board. What it does to a ticket is in
``test_every_store.py``."""

from __future__ import annotations

import multiprocessing
import re
import subprocess
from pathlib import Path

import pytest

import sessionbay_tasks.files_backend as files_backend_module

from sessionbay_tasks import git
from sessionbay_tasks.errors import CommitError, DirtyTreeError
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.model import Priority, TicketStatus
from tests.support import files_backend, make_ticket, write_ticket_file


def _nested_metadata_backend(checkout: Path) -> FilesBackend:
    """Return a real, clean checkout with three canonical ticket projections."""
    tasks_dir = checkout / "docs" / "tasks"
    for directory in ("todo", "in-progress", "future", "archived"):
        (tasks_dir / directory).mkdir(parents=True, exist_ok=True)
    from tests.support import make_index

    make_index(tasks_dir)
    subprocess.run(["git", "-C", str(checkout), "add", "-A"], check=True)
    subprocess.run(
        ["git", "-C", str(checkout), "commit", "-m", "scaffold"], check=True
    )
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
    for ticket in (
        make_ticket(number=1),
        make_ticket(number=2),
        make_ticket(number=3, depends_on=("DEMO-001",)),
    ):
        backend.create(ticket)
    return backend


def _files_bytes(backend: FilesBackend) -> dict[str, bytes]:
    return {
        str(path.relative_to(backend._tasks_dir)): path.read_bytes()
        for path in sorted(backend._tasks_dir.rglob("*"))
        if path.is_file() and ".taskctl-tmp" not in path.name
    }


def _git_status(trunk: Path) -> str:
    return subprocess.run(
        ["git", "-C", str(trunk), "status", "--porcelain"],
        check=True,
        capture_output=True,
        text=True,
    ).stdout


def _concurrent_update_worker(
    tasks_dir: str,
    trunk: str,
    ticket_id: str,
    dependency: str,
    start: multiprocessing.synchronize.Event,
    result: multiprocessing.queues.Queue,
) -> None:
    """Run the real FilesBackend transaction from an independent process."""
    backend = files_backend(
        Path(tasks_dir), checkout=Path(trunk), today="2026-06-27"
    )
    start.wait(timeout=10)
    try:
        backend.update(ticket_id, depends_on=(dependency,))
    except Exception as exc:  # sent to the parent for its exact assertion
        result.put(("error", type(exc).__name__, str(exc)))
    else:
        result.put(("ok", ticket_id, dependency))


@pytest.fixture()
def metadata_backend(tasks_dir, checkout):
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
    backend.create(make_ticket(number=900, status=TicketStatus.DONE))
    backend.create(make_ticket(number=901, status=TicketStatus.REJECTED))
    write_ticket_file(tasks_dir, make_ticket(number=902, title="existing active"))
    backend.create(make_ticket(number=1))
    backend.create(make_ticket(number=2))
    backend.create(make_ticket(number=3, depends_on=("DEMO-001",)))
    return backend


@pytest.mark.parametrize("priority", list(Priority))
def test_update_replaces_every_typed_priority_and_dependencies(
    metadata_backend, priority
):
    updated = metadata_backend.update(
        "DEMO-003", priority=priority, depends_on=("demo-002",), commit=False
    )

    assert updated.priority is priority
    assert updated.depends_on == ("DEMO-002",)
    assert metadata_backend.read("DEMO-003") == updated
    assert list(
        (metadata_backend._tasks_dir / "todo").glob(
            f"DEMO-003-{priority.value}-*.md"
        )
    )
    index = (metadata_backend._tasks_dir / "INDEX.md").read_text(encoding="utf-8")
    assert index.count("[DEMO-003]") == 1


def test_update_combines_status_priority_and_dependencies(metadata_backend):
    updated = metadata_backend.update(
        "DEMO-003",
        status=TicketStatus.IN_PROGRESS,
        priority=Priority.P1,
        depends_on=("DEMO-002",),
        commit=False,
    )

    assert updated.status is TicketStatus.IN_PROGRESS
    assert updated.priority is Priority.P1
    assert updated.depends_on == ("DEMO-002",)
    assert metadata_backend.read("DEMO-003") == updated
    destination = metadata_backend._tasks_dir / "in-progress"
    paths = list(destination.glob("DEMO-003-P1-*.md"))
    assert len(paths) == 1
    rendered = paths[0].read_text(encoding="utf-8")
    assert re.search(r"\|\s*Priority\s*\|\s*P1\s*\|", rendered)
    assert re.search(r"\|\s*Depends On\s*\|\s*DEMO-002\s*\|", rendered)
    index = (metadata_backend._tasks_dir / "INDEX.md").read_text(encoding="utf-8")
    assert index.count("[DEMO-003]") == 1


def test_update_dependency_replacement_and_clear_update_all_read_models(
    metadata_backend,
):
    replaced = metadata_backend.update(
        "DEMO-003", depends_on=("DEMO-002",), commit=False
    )
    assert replaced.depends_on == ("DEMO-002",)
    assert metadata_backend.graph(
        roots=["DEMO-003"], direction="depends_on"
    )["edges"] == [{"from": "DEMO-003", "to": "DEMO-002"}]
    assert metadata_backend.is_blocked("DEMO-003") == {
        "blocked": True,
        "blocked_by": [{"id": "DEMO-002", "status": "Todo"}],
    }

    cleared = metadata_backend.update("DEMO-003", depends_on=(), commit=False)
    assert cleared.depends_on == ()
    assert metadata_backend.graph(
        roots=["DEMO-003"], direction="depends_on"
    )["edges"] == []
    assert metadata_backend.is_blocked("DEMO-003") == {
        "blocked": False,
        "blocked_by": [],
    }
    validation = metadata_backend.validate()
    assert validation["ok"] is True, validation


@pytest.mark.parametrize(
    ("ticket_id", "dependencies"),
    [
        ("DEMO-003", ("not-a-ticket",)),
        ("DEMO-003", ("demo-002", "DEMO-002")),
        ("DEMO-003", ("DEMO-999",)),
        ("DEMO-003", ("DEMO-003",)),
        ("DEMO-001", ("DEMO-003",)),
    ],
    ids=["malformed", "duplicate-after-normalization", "unknown", "self", "cycle"],
)
def test_update_rejects_every_invalid_dependency_shape_without_mutation(
    metadata_backend, ticket_id, dependencies
):
    before = tuple(metadata_backend.list(include_archived=True))
    before_files = _files_bytes(metadata_backend)

    with pytest.raises(ValueError):
        metadata_backend.update(ticket_id, depends_on=dependencies, commit=False)

    assert tuple(metadata_backend.list(include_archived=True)) == before
    assert _files_bytes(metadata_backend) == before_files


def test_update_rejects_invalid_priority_without_mutation(metadata_backend):
    before = tuple(metadata_backend.list(include_archived=True))
    before_files = _files_bytes(metadata_backend)

    with pytest.raises(ValueError):
        metadata_backend.update("DEMO-003", priority="P0", commit=False)

    assert tuple(metadata_backend.list(include_archived=True)) == before
    assert _files_bytes(metadata_backend) == before_files


@pytest.mark.parametrize(
    "update_kwargs",
    [{"depends_on": ("DEMO-001",)}, {"priority": Priority.P0}],
    ids=["dependency-replacement", "priority-only"],
)
def test_update_rejects_preexisting_dangling_graph_without_partial_mutation(
    update_kwargs, tasks_dir, checkout
):
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
    write_ticket_file(tasks_dir, make_ticket(number=1, depends_on=("DEMO-999",)))
    write_ticket_file(tasks_dir, make_ticket(number=2))
    before_files = _files_bytes(backend)

    with pytest.raises(ValueError, match="existing dependency is unknown: DEMO-999"):
        backend.update("DEMO-002", commit=False, **update_kwargs)

    assert _files_bytes(backend) == before_files


def test_update_rejects_dirty_touched_path_without_changing_user_work(checkout):
    backend = _nested_metadata_backend(checkout)
    old_path = next((backend._tasks_dir / "todo").glob("DEMO-003-P2-*.md"))
    old_path.write_text(
        old_path.read_text(encoding="utf-8") + "\nuser edit\n", encoding="utf-8"
    )
    subprocess.run(["git", "-C", str(checkout), "add", str(old_path)], check=True)
    before = _files_bytes(backend)
    staged_before = _git_status(checkout)

    with pytest.raises(DirtyTreeError):
        backend.update("DEMO-003", priority=Priority.P0)

    assert _files_bytes(backend) == before
    assert _git_status(checkout) == staged_before


def test_restore_update_index_with_no_paths_preserves_unrelated_staged_work(
    checkout, monkeypatch
):
    backend = _nested_metadata_backend(checkout)
    unrelated = checkout / "unrelated.md"
    unrelated.write_text("keep staged work\n", encoding="utf-8")
    subprocess.run(["git", "-C", str(checkout), "add", "--", unrelated], check=True)
    staged_before = _git_status(checkout)
    original_run = git.subprocess.run
    restore_commands = []

    def record_restore(command, *args, **kwargs):
        if command[3:5] == ["reset", "--quiet"]:
            restore_commands.append(command)
        return original_run(command, *args, **kwargs)

    monkeypatch.setattr(git.subprocess, "run", record_restore)

    backend._restore_update_index(set())

    assert _git_status(checkout) == staged_before
    assert restore_commands == []


def test_restore_update_index_surfaces_an_unavailable_worktree_root(
    checkout, monkeypatch
):
    backend = _nested_metadata_backend(checkout)
    path = next((backend._tasks_dir / "todo").glob("DEMO-003-P2-*.md"))
    (checkout / ".git").rename(checkout / "not-git")

    with pytest.raises(CommitError, match="cannot restore staged update paths"):
        backend._restore_update_index({path})


def test_restore_update_index_skips_out_of_root_paths_but_restores_valid_paths(
    checkout, tmp_path
):
    backend = _nested_metadata_backend(checkout)
    ticket_path = next((backend._tasks_dir / "todo").glob("DEMO-003-P2-*.md"))
    ticket_path.write_text(
        ticket_path.read_text(encoding="utf-8") + "\nupdate staging\n",
        encoding="utf-8",
    )
    unrelated = checkout / "unrelated.md"
    unrelated.write_text("keep staged work\n", encoding="utf-8")
    subprocess.run(
        ["git", "-C", str(checkout), "add", "--", ticket_path, unrelated],
        check=True,
    )

    backend._restore_update_index({ticket_path, tmp_path / "outside.md"})

    status = _git_status(checkout)
    assert f" M {ticket_path.relative_to(checkout)}" in status
    assert "A  unrelated.md" in status


def test_update_surfaces_restore_failure_with_original_failure_as_context(
    checkout, monkeypatch
):
    backend = _nested_metadata_backend(checkout)
    original_run = git.subprocess.run

    def fail_restore(command, *args, **kwargs):
        if command[3:5] == ["reset", "--quiet"]:
            return subprocess.CompletedProcess(command, 1, "", "injected restore failure")
        if command[:4] == ["git", "-C", str(checkout), "commit"]:
            return subprocess.CompletedProcess(command, 1, "", "injected commit failure")
        return original_run(command, *args, **kwargs)

    monkeypatch.setattr(git.subprocess, "run", fail_restore)

    with pytest.raises(CommitError, match="injected restore failure") as exc_info:
        backend.update("DEMO-003", priority=Priority.P0)

    assert isinstance(exc_info.value.__context__, CommitError)
    assert "injected commit failure" in str(exc_info.value.__context__)


@pytest.mark.parametrize(
    "failure_point",
    [
        "temp-write-index",
        "temp-write-ticket",
        "replace-index",
        "replace-ticket",
        "delete",
        "git-add",
        "git-commit",
    ],
)
def test_update_failure_restores_files_index_and_git_state(
    checkout, monkeypatch, failure_point
):
    backend = _nested_metadata_backend(checkout)
    before = _files_bytes(backend)
    original_open = Path.open
    original_replace = files_backend_module.os.replace
    original_unlink = Path.unlink
    original_run = git.subprocess.run

    if failure_point.startswith("temp-write"):
        target = 1 if failure_point == "temp-write-index" else 2
        writes = 0

        def open_then_fail(path, *args, **kwargs):
            """The file is made, and writing to it fails, as on a full disk."""
            nonlocal writes
            file = original_open(path, *args, **kwargs)
            if path.name.endswith(".taskctl-tmp"):
                writes += 1
                if writes == target:
                    def fail(_text):
                        raise OSError("injected temp write failure")

                    file.write = fail
            return file

        monkeypatch.setattr(Path, "open", open_then_fail)
    elif failure_point.startswith("replace"):
        target = 1 if failure_point == "replace-index" else 2
        replaces = 0

        def fail_replace(source, destination):
            nonlocal replaces
            replaces += 1
            if replaces == target:
                raise OSError("injected replace failure")
            return original_replace(source, destination)

        monkeypatch.setattr(files_backend_module.os, "replace", fail_replace)
    elif failure_point == "delete":
        old_path = next((backend._tasks_dir / "todo").glob("DEMO-003-P2-*.md"))

        def fail_old_delete(path, *args, **kwargs):
            if path == old_path:
                raise OSError("injected delete failure")
            return original_unlink(path, *args, **kwargs)

        monkeypatch.setattr(Path, "unlink", fail_old_delete)
    else:

        def fail_git(command, *args, **kwargs):
            if (
                command[:4] == ["git", "-C", str(checkout), "add"]
                and failure_point == "git-add"
            ):
                return subprocess.CompletedProcess(
                    command, 1, "", "injected git add failure"
                )
            if (
                command[:4] == ["git", "-C", str(checkout), "commit"]
                and failure_point == "git-commit"
            ):
                return subprocess.CompletedProcess(
                    command, 1, "", "injected git commit failure"
                )
            return original_run(command, *args, **kwargs)

        monkeypatch.setattr(git.subprocess, "run", fail_git)

    with pytest.raises(Exception, match="injected"):
        backend.update("DEMO-003", priority=Priority.P0, depends_on=("DEMO-002",))

    assert _files_bytes(backend) == before
    assert not list(backend._tasks_dir.rglob("*.taskctl-tmp"))
    assert _git_status(checkout) == ""
    assert list((backend._tasks_dir / "todo").glob("DEMO-003-P2-*.md"))
    assert not list((backend._tasks_dir / "todo").glob("DEMO-003-P0-*.md"))
    assert (backend._tasks_dir / "INDEX.md").read_bytes() == before["INDEX.md"]


def test_concurrent_process_updates_serialize_and_cannot_commit_a_cycle(checkout):
    backend = _nested_metadata_backend(checkout)
    context = multiprocessing.get_context("spawn")
    start = context.Event()
    results = context.Queue()
    first = context.Process(
        target=_concurrent_update_worker,
        args=(
            str(backend._tasks_dir),
            str(checkout),
            "DEMO-001",
            "DEMO-002",
            start,
            results,
        ),
    )
    second = context.Process(
        target=_concurrent_update_worker,
        args=(
            str(backend._tasks_dir),
            str(checkout),
            "DEMO-002",
            "DEMO-001",
            start,
            results,
        ),
    )
    first.start()
    second.start()
    start.set()
    first.join(timeout=20)
    second.join(timeout=20)
    assert first.exitcode == 0 and second.exitcode == 0
    outcomes = [results.get(timeout=5), results.get(timeout=5)]

    assert sum(result[0] == "ok" for result in outcomes) == 1
    assert (
        sum(result[1] == "ValueError" for result in outcomes if result[0] == "error")
        == 1
    )
    reloaded = files_backend(
        backend._tasks_dir, checkout=checkout, today="2026-06-27"
    )
    one = reloaded.read("DEMO-001").depends_on
    two = reloaded.read("DEMO-002").depends_on
    assert not (one == ("DEMO-002",) and two == ("DEMO-001",))
    index = (backend._tasks_dir / "INDEX.md").read_text(encoding="utf-8")
    assert index.count("[DEMO-001]") == 1
    assert index.count("[DEMO-002]") == 1
    assert _git_status(checkout) == ""
