"""A published board whose surroundings change: another name, another board, the way back to files."""

from __future__ import annotations

import json
import os
import subprocess

import pytest

from sessionbay_tasks import projects, publishing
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


@pytest.mark.parametrize("name", ["shop.publish/look-backup.git", "shop.publish/repository.git", "shop.backups/mine.git"])
def test_a_repository_among_the_programs_own_files_is_refused(published, tmp_path, name):  # noqa: F811
    """Things are made and deleted in there, also in the folders of another project."""
    database = tmp_path / "data/shop.db"
    database.parent.mkdir(mode=0o700)
    other = make_checkout(tmp_path / "other")
    published.home.data_of("project", "add", "other", "--root", other, "--prefix", "OTH", "--database", database)
    published.home.data_of("project", "add", "third", "--root", make_checkout(tmp_path / "third"), "--prefix", "THI",
                           "--database", tmp_path / "data/third.db")
    remote = database.parent / name.replace("shop.backups", "other.backups")
    remote.parent.mkdir(mode=0o700)
    make_remote(remote)
    for project in ("other", "third"):
        for more in ((), ("--onto", "none", "--apply")):
            said = published.home.refusal("project", "publish", project, "--remote", remote, "--private", *more)
            assert "where SessionBay keeps its own files" in said
    # Also if the settings were written by hand, and accepted by an older version.
    file = published.home.places.file("other")
    file.write_text(json.dumps({**json.loads(file.read_text()), "publish": {"remote": str(remote)}}))
    project = projects.Registry.read(published.home.places).projects["other"]
    with pytest.raises(publishing.Stop, match="its own files"):
        publishing._refuse_own_places(project.publish.local_path, [project])


def test_only_marked_folders_of_old_looks_are_deleted(published, tmp_path):  # noqa: F811
    published.ticket()
    published.on()
    folder = published.cache.parent
    look, elsewhere = folder / "look-abcd1234", tmp_path / "elsewhere"
    for path in (look, elsewhere, folder / "look-backup.git", folder / "look-nomark00", folder / "look-young000",
                 folder / "look-badmark0", folder / "look-linkmark"):
        path.mkdir()
        (path / "ticket.md").write_text("x")
    for path in (look, elsewhere, folder / "look-backup.git", folder / "look-young000"):
        publishing.mark_scratch(path)
    (folder / "look-badmark0" / publishing._MARK).write_text("mine")
    (folder / "look-linkmark" / publishing._MARK).symlink_to(elsewhere / publishing._MARK)
    (folder / "look-alink000").symlink_to(elsewhere)
    before = {path.name for path in folder.glob("look-*")}
    for path in folder.glob("look-*"):
        if path.name != "look-young000":
            os.utime(path, (1, 1))
    os.utime(elsewhere, (1, 1))

    published.run_pass()
    assert before - {path.name for path in folder.glob("look-*")} == {look.name}
    assert (elsewhere / "ticket.md").exists()


def test_a_look_is_marked_while_it_lasts(published, monkeypatch):  # noqa: F811
    published.ticket()
    make_remote(published.remote)
    seen = []
    rehearse = publishing.rehearse
    monkeypatch.setattr(publishing, "rehearse", lambda *args: (
        seen.append((publishing._SCRATCH_NAME.fullmatch(args[-1].name), (args[-1] / publishing._MARK).read_text())), rehearse(*args)
    )[1])
    assert published.publish("--remote", published.remote, "--private", apply=False)[0] == 0
    ((named, text),) = seen
    assert named and text == publishing._MARKED
