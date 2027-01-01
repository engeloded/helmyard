"""A published board whose surroundings change: another name, another board, the way back to files."""

from __future__ import annotations

import json
import subprocess

import pytest

from sessionbay_tasks import projects
from tests.support import git, make_checkout
from tests.support_projects import commits
from tests.support_publish import home, make_remote, published, run_git, shop  # noqa: F401  (fixtures)


def test_another_name_is_sent_like_other_settings(published):  # noqa: F811
    published.ticket()
    published.on()
    file = published.home.places.file("store")
    published.file.rename(file)
    published.home.data_of("project", "init", "store", "--adopt")

    code, answer = published.home.run("--project", "store", "publish")
    assert (code, answer["data"]["state"]) == (0, "current"), answer
    assert published.log()[-1] == "Settings"
    assert json.loads(published.there("board.json"))["project"] == "store"


def test_the_board_of_another_project_is_named_before_it_is_replaced(published, tmp_path):  # noqa: F811
    published.ticket()
    published.on()
    other = make_checkout(tmp_path / "other")
    published.home.data_of("project", "add", "other", "--root", other, "--prefix", "OTH", "--database")
    published.publish("--off")

    def publish(*more):
        return published.home.run("project", "publish", "other", "--remote", published.remote, "--private", *more)

    code, answer = publish()
    assert code == 0 and "the board of project 'shop'" in " ".join(answer["data"]["warnings"])
    assert publish("--onto", published.tip(), "--apply")[0] == 0
    names = run_git(published.remote, "ls-tree", "-r", "--name-only", "main").stdout.splitlines()
    assert names == ["INDEX.md", "board.json"]


def test_a_history_that_is_not_complete_is_a_failed_look(published, tmp_path):  # noqa: F811
    published.ticket()
    make_remote(published.remote)
    published.foreign()
    published.foreign("two", "2")
    shallow = tmp_path / "shallow.git"
    subprocess.run(["git", "clone", "-q", "--bare", "--depth", "1", f"file://{published.remote}", str(shallow)], check=True)
    code, answer = published.publish("--remote", shallow, "--private", onto=published.tip())
    assert code == 1 and "nothing was changed" in answer["error"]
    assert published.status()["state"] == "off"


def test_a_filled_repository_with_longer_ids(published, tmp_path):  # noqa: F811
    published.ticket()
    long = tmp_path / "long.git"
    subprocess.run(["git", "init", "-q", "--bare", "-b", "main", "--object-format=sha256", str(long)], check=True)
    run_git(long, "fast-import", "--quiet",
            input="commit refs/heads/main\ncommitter a <a> 1700000000 +0000\ndata 1\nx\n")
    code, answer = published.publish("--remote", long, "--private", onto="none")
    assert code == 1 and "sha256" in answer["error"]


@pytest.fixture()
def moved(home, tmp_path, monkeypatch):  # noqa: F811
    """A board of files that was imported, and is published."""
    root = make_checkout(tmp_path / "files", branch="main")
    home.data_of("project", "add", "shop", "--root", root, "--prefix", "SHOP")
    home.data_of("project", "init", "shop")
    home.data_of("--project", "shop", "create", "--title", "One", "--type", "Task", "--priority", "P2",
                 "--component", "Till", "--effort", "S")
    monkeypatch.setattr(projects.publish_process, "supervised", lambda work, **_more: work())
    monkeypatch.setattr(projects.publish_process, "start", lambda _name: None)
    assert "is in files" in home.refusal("project", "publish", "shop", "--remote", "/nowhere", "--private")
    assert "is in files" in home.refusal("--project", "shop", "publish")
    assert home.data_of("--project", "shop", "publication") == {"state": "off", "reason": None}
    assert commits(root) and git(root, "status", "--porcelain") == ""
    home.data_of("project", "import", "shop", "--apply")
    return home, tmp_path / "remote.git"


def test_from_files_to_published_and_back(moved):
    home, remote = moved
    make_remote(remote)
    home.data_of("project", "publish", "shop", "--remote", remote, "--private", "--onto", "none", "--apply")
    assert "Publishing ends with it" in " ".join(home.data_of("project", "import", "shop", "--undo")["notes"])
    done = home.data_of("project", "import", "shop", "--undo", "--apply")
    assert "Publishing ends with it" in " ".join(done["notes"])
    assert home.data_of("--project", "shop", "publication")["state"] == "off"
    file = home.places.file("shop")
    file.write_text(file.read_text().replace('"branch"', '"nonsense"'))
    for more in ((), ("--apply",)):
        assert "is in files" in home.refusal("project", "publish", "shop", "--off", *more)
    assert "nonsense" in file.read_text()
