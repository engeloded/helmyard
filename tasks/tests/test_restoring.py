"""``project restore``: a board made again from a backup and from its published repository."""

from __future__ import annotations

import json
import shutil
import threading
from pathlib import Path

import pytest

from sessionbay_tasks import projects, publish_commands, publish_process, publishing, restoring
from sessionbay_tasks.errors import BoardError
from tests.support import git
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)
from tests.support_publish import published, run_git  # noqa: F401  (fixtures)

BODY = "## Description\n\nTwo  spaces, a tab\t, ümlaut and `code`.\n"


def path_of(board) -> Path:
    return Path(json.loads(board.file.read_text())["sqlite"]["path"])


def snapshot(board) -> list:
    """All that the tickets say, without the revisions, which name the board."""
    backend = board.open()
    with backend.publication_read() as tx:
        return backend.stored(tx)


def filled(board) -> list:
    one = board.ticket("One | two", body=BODY, labels=("b", "a"))
    board.ticket("Two", depends_on=(one.id,), related="the printer")
    board.home.data_of(
        "chunk-create", "--title", "Both", "--members", "1,2", "--priority", "P1", "--component", "Till", "--effort", "M",
        at=board.root,
    )
    board.home.data_of("update", "1", "--priority", "P0", at=board.root)
    return snapshot(board)


def restore(board, *args, name="shop") -> dict:
    code, answer = board.home.run("project", "restore", name, *args)
    assert code == 0, answer
    return answer["data"]


def lose(path: Path) -> None:
    for name in (path, *(Path(f"{path}{end}") for end in ("-wal", "-shm"))):
        name.unlink(missing_ok=True)


@pytest.mark.parametrize("lost", ["deleted", "damaged", "there"])
def test_from_a_backup(published, lost):
    before = filled(published)
    backup = published.home.data_of("backup", at=published.root)["file"]
    old = published.path
    if lost == "there":
        published.home.data_of("update", "1", "--component", "Other", at=published.root)
        published.ticket("Later")
    else:
        lose(old)
        if lost == "damaged":
            old.write_bytes(b"x" * 5000)
            old.chmod(0o600)
    settings = published.file.read_text()

    told = restore(published, "--backup", backup)
    assert told["ok"] and not told["applied"] and told["tickets"] == 3
    assert published.file.read_text() == settings
    if lost == "there":
        assert told["compared"] == {
            "only_now": ["SHOP-004"], "only_restored": [], "different": ["SHOP-001"],
        }
    else:
        assert told["compared"] is None and str(old) in told["not_readable"]

    done = restore(published, "--backup", backup, "--apply")
    assert done["applied"] and path_of(published) == Path(done["database"]) != old
    assert snapshot(published) == before
    assert published.ticket("Next").id == "SHOP-004"
    if lost == "there":
        settings = json.loads(published.file.read_text())
        published.file.write_text(json.dumps({**settings, "sqlite": {"path": str(old)}}))
        assert "was replaced" in published.home.refusal("board", at=published.root)


def test_a_backup_that_has_changed_is_refused(published):
    filled(published)
    backup = Path(published.home.data_of("backup", at=published.root)["file"])
    backup.write_bytes(backup.read_bytes().replace(b"printer", b"plotter"))
    assert "has changed since" in published.home.refusal("project", "restore", "shop", "--backup", backup)


def test_from_the_repository_and_published_again(published):
    before = filled(published)
    published.on()
    published.ticket("Four")
    published.run_pass()
    before = snapshot(published)
    lose(published.path)

    assert restore(published, "--published")["tickets"] == 4
    done = restore(published, "--published", "--apply")
    assert snapshot(published) == before

    tip, count = published.tip(), len(published.log())
    published.path = Path(done["database"])
    published.ticket("Five")
    assert published.run_pass() == "stopped" and published.tip() == tip
    code, _answer = published.publish("--private", onto=tip)
    assert code == 0 and len(published.log()) > count
    numbers = published.numbers()
    assert numbers == sorted(numbers)


def test_an_older_commit_and_only_a_complete_one(published):
    filled(published)
    published.on()
    older, before = published.tip(), snapshot(published)
    published.ticket("Four")
    published.ticket("Five")
    published.run_pass()

    between = run_git(published.remote, "rev-parse", "main~1").stdout.strip()
    said = published.home.refusal("project", "restore", "shop", "--published", between)
    assert "different moments" in said
    newest = published.tip()
    published.foreign()
    told = restore(published, "--published")
    assert told["source"].startswith(f"commit {newest[:12]} ") and told["tickets"] == 5
    restore(published, "--published", older, "--apply")
    assert snapshot(published) == before


def test_the_branch_of_the_settings_counts_with_an_address_too(published):
    filled(published)
    published.on("--branch", "tickets")
    assert restore(published, "--published", "--remote", published.remote)["tickets"] == 3
    assert "no branch main" in published.home.refusal("project", "restore", "shop", "--published", "--branch", "main")


def test_an_address_that_git_changes_is_refused(published, monkeypatch):
    filled(published)
    published.on()
    config = published.home.folder / "gitconfig"
    config.write_text(f'[url "/elsewhere/"]\n insteadOf = {published.remote.parent}/\n')
    monkeypatch.setenv("GIT_CONFIG_GLOBAL", str(config))
    assert "changes this address" in published.home.refusal("project", "restore", "shop", "--published")


def test_a_name_that_no_project_can_have(published):
    filled(published)
    backup = published.home.data_of("backup", at=published.root)["file"]
    for apply in ([], ["--apply"]):
        said = published.home.refusal("project", "restore", "Shop", "--root", published.root, "--backup", backup, *apply)
        assert "is no project name" in said
    assert not published.home.places.file("Shop").exists()


def test_a_repository_that_somebody_changed(published):
    filled(published)
    published.on()
    published.foreign("tickets/SHOP-001.md", "other")
    run_git(published.remote, "fast-import", "--quiet", "--force", input=(
        "commit refs/heads/main\ncommitter S <s@example.org> 1700000001 +0000\n"
        f"data 18\nx\n\nComplete: yes\n\n\nfrom {published.tip()}\n"
    ))
    said = published.home.refusal("project", "restore", "shop", "--published")
    assert "SHOP-001" in said and "not sound" in said


def test_changes_that_wait_are_not_left_unasked(published):
    filled(published)
    published.on()
    published.ticket("Waits")
    code, answer = published.home.run("project", "restore", "shop", "--published")
    assert code == 1 and "--leave-waiting" in answer["data"]["blocked_by"][0]
    files = set(published.path.parent.iterdir())
    assert "--leave-waiting" in published.home.refusal("project", "restore", "shop", "--published", "--apply")
    assert set(published.path.parent.glob("*.db")) == {f for f in files if f.suffix == ".db"}

    restore(published, "--published", "--leave-waiting", "--apply")
    assert len(snapshot(published)) == 3


def test_a_lost_computer(published):
    published.settings(components={"aliases": {"till": "Till"}}, test_labels={"command": ["x"], "axis": "suite"},
                       labels={"axes": [{"name": "team", "values": ["a"]}]})
    before = filled(published)
    published.on()
    before = snapshot(published)
    backup = Path(published.home.data_of("backup", at=published.root)["file"])
    kept = shutil.copy(backup, published.home.folder / backup.name)
    boards = published.path.parent
    for source in (("--published", "--remote", published.remote), ("--backup", kept)):
        published.file.unlink()
        shutil.rmtree(boards)
        told = restore(published, *source, "--root", published.root)
        assert told["settings"]["components"] == {"aliases": {"till": "Till"}} and "test_labels" not in told["settings"]
        assert "may be old" in told["notes"][0] and not published.file.exists()

        restore(published, *source, "--root", published.root, "--apply")
        assert snapshot(published) == before
        assert published.home.data_of("board", at=published.root)["total"] == 3


def test_a_switch_that_was_cut_off(published, monkeypatch):
    before = filled(published)
    backup = published.home.data_of("backup", at=published.root)["file"]
    with monkeypatch.context() as patch:
        patch.setattr(projects, "replace_settings", lambda *_args: (_ for _ in ()).throw(KeyboardInterrupt))
        with pytest.raises(KeyboardInterrupt):
            published.home.run("project", "restore", "shop", "--backup", backup, "--apply")
    said = published.home.refusal("create", "--title", "x", *NEW, at=published.root)
    assert "cut off: run it again" in said

    restore(published, "--backup", backup, "--apply")
    assert snapshot(published) == before


def test_what_goes_together(published):
    filled(published)
    refusal = published.home.refusal
    assert "either" in refusal("project", "restore", "shop", "--apply")
    assert "--root" in refusal("project", "restore", "other", "--published")
    assert "--remote" in refusal("project", "restore", "shop", "--published")
    assert "without --root" in refusal(
        "project", "restore", "shop", "--root", published.root, "--backup",
        published.home.data_of("backup", at=published.root)["file"],
    )
    assert git(published.root, "status", "--porcelain") == ""
    assert restoring.backups_of(published.home.places, "shop")["backups"]


def test_a_new_project_does_not_hide_a_restored_board(published):
    filled(published)
    backup = published.home.data_of("backup", at=published.root)["file"]
    restore(published, "--backup", backup, "--apply")
    lose(published.path)
    published.file.unlink()
    said = published.home.refusal("project", "add", "shop", "--root", published.root, "--prefix", "SHOP", "--database")
    assert "there is a database for a project of this name" in said


# ---------------------------------------------------------------------- beside a pass


def test_a_restore_waits_for_a_push(published, monkeypatch):
    """What the owner leaves behind is not sent after the restore has answered."""
    filled(published)
    published.on()
    published.ticket("Left behind")
    backup = Path(published.home.data_of("backup", at=published.root)["file"])
    args = (published.home.places, "shop", restoring.Wish(backup=backup, leave_waiting=True))
    settings, restorer = published.file.read_text(), []

    def meanwhile():
        with monkeypatch.context() as patch:
            patch.setattr(restoring, "_WAIT_SECONDS", 0.1, raising=False)
            with pytest.raises(BoardError, match="being published right now"):
                restoring.restore(*args, apply=True)
        restorer.append(threading.Thread(target=restoring.restore, args=args, kwargs={"apply": True}))
        restorer[0].start()
        restorer[0].join(0.5)
        assert restorer[0].is_alive() and published.file.read_text() == settings

    published.git.before["push"] = meanwhile
    with publish_process.turn(publishing.folder_of(published.open().project), wait=True):
        publishing.run_pass(published.open())
        tip = published.tip()
        assert published.file.read_text() == settings
    restorer[0].join(30)
    assert not restorer[0].is_alive() and path_of(published) != published.path
    assert published.run_pass() == "stopped" and published.tip() == tip


@pytest.mark.parametrize("command", ["publish", "background", "accept", "off"])
def test_a_restore_while_a_command_waits_for_its_turn(published, monkeypatch, command):
    """The new board has a lock of its own, and the old one keeps nobody from publishing it."""
    filled(published)
    published.on()
    backup, tip = published.home.data_of("backup", at=published.root)["file"], published.tip()
    turn, taken = publish_process.turn, []

    def after_a_restore(folder, **more):
        if not taken:
            taken.append(folder)
            restoring.restore(published.home.places, "shop", restoring.Wish(backup=Path(backup)), apply=True)
            taken.clear()
            monkeypatch.setattr(publish_process, "turn", recorded)
        return recorded(folder, **more)

    def recorded(folder, **more):
        taken.append(folder)
        return turn(folder, **more)

    monkeypatch.setattr(publish_process, "turn", after_a_restore)
    old = published.path.with_suffix(".publish")
    if command == "accept":
        code, answer = published.publish("--private", onto=tip)
    elif command == "off":
        code, answer = published.publish("--off")
    else:
        more = ("--background",) if command == "background" else ()
        code, answer = published.home.run("--project", "shop", "publish", *more) if not more else (
            publish_commands._in_background(published.home.places, "shop"), None)
    new = path_of(published).with_suffix(".publish")
    assert taken == [old, new] and old != new
    assert code == (0 if command in ("accept", "off") else 1), answer
    assert (published.tip() == tip) is (command != "accept")


def test_a_hand_copy_with_changes_in_its_side_file_is_refused(published, tmp_path):
    filled(published)
    copy = tmp_path / "copied.db"
    shutil.copy(published.path, copy)
    side = Path(f"{copy}-wal")
    side.write_bytes(b"what is not in the file yet")
    told = published.home.refusal("project", "restore", "shop", "--backup", str(copy))
    assert str(side) in told and "wal_checkpoint" in told
    side.write_bytes(b"")
    copy.unlink()
    shutil.copy(published.home.data_of("backup", at=published.root)["file"], copy)
    assert restore(published, "--backup", str(copy))["ok"]
