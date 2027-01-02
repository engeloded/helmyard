"""check-branch: about the caller's folder, against the project's branch."""

from __future__ import annotations

import json

import pytest

from sessionbay_tasks import cli
from sessionbay_tasks.branch import check_branch
from sessionbay_tasks.settings import FilesSettings
from tests.support import git, make_checkout, use_board


def test_on_and_off_the_branch(tmp_path):
    repo = make_checkout(tmp_path / "repo")

    assert check_branch(repo, "trunk") == {"exit_code": 0, "branch": "trunk", "on_branch": True}
    git(repo, "switch", "-c", "feature")
    off = check_branch(repo, "trunk")

    assert (off["exit_code"], off["branch"], off["on_branch"]) == (3, "feature", False)
    assert "only allowed on trunk" in off["message"]


def test_any_branch_when_none_is_set(tmp_path):
    repo = make_checkout(tmp_path / "repo", branch="whatever")

    assert check_branch(repo, "")["on_branch"] is True


def test_a_file_that_is_not_there_yet_a_linked_worktree_and_a_detached_head(tmp_path):
    repo = make_checkout(tmp_path / "repo")
    linked = tmp_path / "linked"
    git(repo, "worktree", "add", "-b", "side", str(linked))

    assert check_branch(repo / "new.md", "trunk")["on_branch"] is True
    assert check_branch(linked, "trunk")["branch"] == "side"
    git(repo, "checkout", "--detach")
    assert check_branch(repo, "trunk")["exit_code"] == 3


def test_outside_a_repository(tmp_path):
    assert check_branch(tmp_path, "trunk")["exit_code"] == 3
    assert check_branch(tmp_path, "")["exit_code"] == 0


@pytest.mark.parametrize("wanted", ["trunk", ""])
def test_the_command_asks_about_the_callers_folder(tmp_path, tasks_dir, checkout, monkeypatch, capsys, wanted):
    use_board(monkeypatch, tasks_dir, checkout, files=FilesSettings(branch=wanted))
    other = make_checkout(tmp_path / "other", branch="feature")
    monkeypatch.chdir(other)

    code = cli.main(["--json", "check-branch"])

    assert code == (3 if wanted else 0)
    assert json.loads(capsys.readouterr().out)["data"]["branch"] == "feature"
