"""A write is made only when Git can tell that it is safe, and is committed alone."""

from __future__ import annotations

import fcntl
import subprocess
import sys

import pytest

from tests.support import make_checkout
from tests.support_projects import NEW, START, commits, git, home, shop, status  # noqa: F401  (fixtures)

CREATE = ("create", "--title", "A ticket", *NEW)


@pytest.fixture()
def board(home, shop):
    home.data_of("project", "add", "shop", "--root", shop)
    return shop


def _refused_without_a_trace(home, board, *args, at=None) -> str:
    files = {p: p.read_bytes() for p in (board / "tasks").rglob("*") if p.is_file()}
    before = commits(board), git(board, "diff", "--cached", "--name-only")
    reason = home.refusal(*(args or CREATE), at=at or board)
    assert {p: p.read_bytes() for p in (board / "tasks").rglob("*") if p.is_file()} == files
    assert (commits(board), git(board, "diff", "--cached", "--name-only")) == before
    return reason


# ---------------------------------------------------------------------- what may be uncommitted


def test_other_changes_neither_block_nor_enter_the_commit(home, board):
    (board / "staged.py").write_text("1")
    git(board, "add", "staged.py")
    (board / "README.md").write_text("changed")
    (board / "untracked.py").write_text("1")
    before = status(board)

    home.data_of(*CREATE, at=board)

    assert status(board) == before
    assert set(git(board, "show", "--name-only", "--pretty=", "HEAD").split()) == {
        "tasks/INDEX.md", "tasks/todo/TASK-001-P2-a-ticket.md",
    }


@pytest.mark.parametrize("stage", [True, False])
@pytest.mark.parametrize("name", ["INDEX.md", "new.md"])
def test_changes_in_the_board_block(home, board, stage, name):
    path = board / "tasks" / name
    path.write_text("mine\n")
    if stage:
        git(board, "add", "-A")

    assert "clean git working tree" in _refused_without_a_trace(home, board)
    assert path.read_text() == "mine\n"


def test_with_clean_repository_any_change_blocks(home, board):
    home.settings("shop", board, files={"clean": "repository"})
    (board / "code.py").write_text("1")

    assert "clean git working tree" in _refused_without_a_trace(home, board)


def test_another_branch_and_a_merge_block(home, board):
    home.settings("shop", board, files={"branch": "main"})
    git(board, "switch", "--quiet", "-c", "feature")
    assert "main" in _refused_without_a_trace(home, board)
    git(board, "switch", "--quiet", "main")
    head = git(board, "rev-parse", "HEAD").strip()
    (board / ".git" / "MERGE_HEAD").write_text(f"{head}\n")
    assert "merge" in _refused_without_a_trace(home, board).lower()
    assert home.data_of("list", at=board) == []


# ---------------------------------------------------------------------- when Git cannot tell


@pytest.mark.parametrize("command", ["status", "symbolic-ref", "rev-parse", "check-ignore"])
def test_a_failed_question_is_no_answer(home, board, monkeypatch, command):
    home.settings("shop", board, files={"branch": "main"})
    original = subprocess.run

    def fail(argv, *args, **kwargs):
        if argv[0] == "git" and argv[3] == command:
            return subprocess.CompletedProcess(argv, 128, "", "fatal: broken")
        return original(argv, *args, **kwargs)

    with monkeypatch.context() as patched:
        patched.setattr("sessionbay_tasks.git.subprocess.run", fail)
        code, answer = home.run(*CREATE, at=board)

    assert code == 1 and "broken" in answer["error"]
    assert not list((board / "tasks").rglob("TASK-*"))
    assert len(commits(board)) == 2


def test_no_git_program(home, board, monkeypatch):
    monkeypatch.setenv("PATH", "/nonexistent")
    code, answer = home.run(*CREATE, at=board)
    assert code == 1 and "cannot run git" in answer["error"]


def test_a_root_that_is_no_checkout(home, tmp_path):
    plain = tmp_path / "plain"
    (plain / "tasks").mkdir(parents=True)
    home.settings("plain", plain)

    assert "cannot tell the state" in home.refusal(*CREATE, at=plain)
    assert "cannot tell the state" in home.refusal("project", "init", "plain")
    assert list((plain / "tasks").iterdir()) == []


# ---------------------------------------------------------------------- whose repository


def test_a_linked_worktree_as_root_writes_and_commits_there(home, board, tmp_path):
    linked = tmp_path / "linked"
    git(board, "worktree", "add", "--quiet", "-b", "side", str(linked))
    home.settings("shop", linked)

    home.data_of(*CREATE, at=linked)

    assert len(commits(linked)) == 3 and status(linked) == []
    assert len(commits(board)) == 2 and status(board) == []


def test_inherited_variables_do_not_send_git_elsewhere(home, board, tmp_path, monkeypatch):
    other = make_checkout(tmp_path / "other")
    monkeypatch.setenv("GIT_DIR", str(other / ".git"))
    monkeypatch.setenv("GIT_WORK_TREE", str(other))
    monkeypatch.setenv("GIT_INDEX_FILE", str(other / ".git" / "index"))

    home.data_of(*CREATE, at=board)

    for name in ("GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE"):
        monkeypatch.delenv(name)
    assert (len(commits(board)), status(board)) == (3, [])
    assert (len(commits(other)), status(other)) == (1, [])


def test_the_board_must_be_in_the_projects_own_repository(home, shop, tmp_path):
    nested = make_checkout(shop / "tasks")
    home.settings("shop", shop)
    assert "another repository" in home.refusal("list", at=shop)
    outside = tmp_path / "outside"
    outside.mkdir()
    (shop / "linked").symlink_to(outside)
    home.settings("shop", shop, files={"folder": "linked/tasks"})
    assert "is a link" in home.refusal("project", "init", "shop")
    assert list(outside.iterdir()) == [] and len(commits(nested)) == 1


# ---------------------------------------------------------------------- what Git ignores


def test_an_ignored_board_is_refused(home, shop):
    (shop / ".gitignore").write_text("tasks/\n")
    assert "ignores" in home.refusal("project", "add", "shop", "--root", shop)
    assert not (shop / "tasks").exists()


@pytest.mark.parametrize("pattern", ["tasks/todo/", "tasks/chunks/", "*.md"])
def test_an_ignored_file_refuses_the_write_before_it_is_made(home, board, pattern):
    first = home.data_of(*CREATE, at=board)["id"]
    (board / ".gitignore").write_text(f"{pattern}\n")
    git(board, "add", ".gitignore")
    git(board, "commit", "--quiet", "-m", "ignore")
    write = CREATE if "chunks" not in pattern else (
        "chunk-create", "--members", first, "--title", "All", "--component", "Till",
    )

    assert "ignores" in _refused_without_a_trace(home, board, *write)
    assert not list((board / "tasks").rglob("*.taskctl-tmp"))


# ---------------------------------------------------------------------- the lock


def test_the_lock_is_the_one_an_older_engine_takes(home, board):
    """Both write to the same board for a while, so one has to wait for the other."""
    lock = board / ".git" / "task-core-write.lock"
    with lock.open("w") as held:
        fcntl.flock(held, fcntl.LOCK_EX)
        writer = subprocess.Popen(
            [sys.executable, "-I", "-B", str(START), *CREATE], cwd=board,
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
        )
        with pytest.raises(subprocess.TimeoutExpired):
            writer.wait(0.6)
        assert len(commits(board)) == 2
        fcntl.flock(held, fcntl.LOCK_UN)
        _out, err = writer.communicate(timeout=20)
    assert (writer.returncode, err) == (0, "")
    assert len(commits(board)) == 3


def test_a_hook_that_refuses_the_commit_leaves_the_ticket_for_the_user(home, board):
    hook = board / ".git" / "hooks" / "pre-commit"
    hook.parent.mkdir(exist_ok=True)
    hook.write_text("#!/bin/sh\necho 'not today' >&2\nexit 1\n")
    hook.chmod(0o755)

    code, answer = home.run(*CREATE, at=board)

    assert code == 1 and "not today" in answer["error"]
    assert (board / "tasks" / "todo" / "TASK-001-P2-a-ticket.md").exists()
