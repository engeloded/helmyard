"""``taskctl backup`` and the copy before the first write of a day."""

from __future__ import annotations

import os
import shutil
import sqlite3
from contextlib import closing
from pathlib import Path

import pytest

from sessionbay_tasks import backups, cli
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)


@pytest.fixture()
def clock(monkeypatch):
    now = ["20260101T100000Z"]
    monkeypatch.setattr(backups, "now", lambda: now[0])
    return now


@pytest.fixture()
def database(home, shop, clock):
    home.data_of("project", "add", "shop", "--root", shop, "--database")
    return home.places.boards / "shop.db"


def add(home, shop, title="x"):
    return home.data_of("create", "--title", title, *NEW, at=shop)


def titles(path) -> list[str]:
    with closing(sqlite3.connect(f"file:{path}?mode=ro&immutable=1", uri=True)) as connection:
        return [title for (title,) in connection.execute("SELECT title FROM tickets ORDER BY id")]


def listed(home) -> list[dict]:
    return home.data_of("project", "restore", "shop")["backups"]


def test_one_before_the_first_write_of_each_day(home, shop, database, clock):
    add(home, shop, "one")
    add(home, shop, "two")
    assert [titles(one["file"]) for one in listed(home)] == [[]]

    clock[0] = "20260102T000001Z"
    add(home, shop, "three")
    add(home, shop, "four")
    found = listed(home)
    assert [titles(one["file"]) for one in found] == [["one", "two"], []]
    assert [one["kind"] for one in found] == ["daily", "daily"]
    folder = database.with_name("shop.backups")
    assert len(list(folder.iterdir())) == 2 and folder.stat().st_mode & 0o777 == 0o700
    assert all(path.stat().st_mode & 0o777 == 0o600 for path in folder.iterdir())


def test_only_the_newest_ones_of_this_board_are_kept(home, shop, database, clock):
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(database)}, backup={"keep": 2})
    add(home, shop)
    first = home.data_of("backup", at=shop)["file"]
    folder = database.with_name("shop.backups")
    shutil.copy(first, folder / f"daily-20250101T000000Z-{'a' * 12}-{'b' * 32}.db")
    for day in range(2, 6):
        clock[0] = f"202601{day:02d}T100000Z"
        add(home, shop)

    assert [(one["kind"], one["at"][:8]) for one in listed(home)] == [
        ("daily", "20260105"), ("daily", "20260104"), ("manual", "20260101"), ("daily", "20250101"),
    ]


@pytest.mark.parametrize("how", ["registered", "by a link", "left", "written", "a file beside it", "unreadable settings"])
def test_a_backup_that_became_a_database_is_never_deleted(home, shop, database, clock, tmp_path, how):
    """The owner gave it to another project, or has gone on with it."""
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(database)}, backup={"keep": 1})
    add(home, shop, "one")
    (taken,) = (Path(one["file"]) for one in listed(home))
    other, path = tmp_path / "other", taken
    other.mkdir()
    if how == "by a link":
        (tmp_path / "there").symlink_to(taken.parent)
        path = tmp_path / "there" / taken.name
    if how in ("registered", "by a link", "left"):
        home.settings("other", other, backend="files" if how == "left" else "sqlite", sqlite={"path": str(path)})
    elif how == "written":
        with closing(sqlite3.connect(taken)) as connection, connection:
            connection.execute("UPDATE tickets SET title = 'mine'")
            connection.execute("PRAGMA user_version = 77")
    elif how == "a file beside it":
        taken.with_name(f"{taken.name}-wal").write_bytes(b"x")
    else:
        home.settings("other", other, backend="no such one")
    for day in (2, 3, 4):
        clock[0] = f"202601{day:02d}T100000Z"
        assert home.data_of("--project", "shop", "create", "--title", "x", *NEW)
    assert taken.is_file()
    days = [one["at"][:8] for one in listed(home) if one["kind"] == "daily"]
    assert days == ["20260104", *(["20260103", "20260102"] if how == "unreadable settings" else []), "20260101"]


def test_none_when_turned_off_and_none_for_a_read(home, shop, database):
    home.data_of("board", at=shop)
    assert listed(home) == []
    home.settings("shop", shop, backend="sqlite", sqlite={"path": str(database)}, backup={"keep": 0})
    add(home, shop)
    assert listed(home) == []


def test_a_failure_is_told_and_stops_no_write(home, shop, database, monkeypatch, capsys):
    database.with_name("shop.backups").write_text("in the way")
    monkeypatch.chdir(shop)
    assert cli.main(["create", "--title", "x", *NEW]) == 0
    assert "daily backup" in capsys.readouterr().err
    assert home.data_of("board", at=shop)["total"] == 1


def test_a_copy_into_another_folder(home, shop, database, tmp_path):
    add(home, shop, "one")
    file = home.data_of("backup", tmp_path / "copies", at=shop)["file"]
    assert file.startswith(str(tmp_path / "copies/manual-")) and titles(file) == ["one"]


def test_a_board_of_files_has_none(home, shop):
    home.data_of("project", "add", "shop", "--root", shop)
    assert "in files" in home.refusal("backup", at=shop)


def test_only_unfinished_copies_of_the_program_are_deleted(home, shop, database, tmp_path):
    folder = database.with_name("shop.backups")
    folder.mkdir(mode=0o700)
    left = {".backup-ab_12xyz.tmp", ".backup-ab_12xyz.tmp-wal", ".backup-ab_12xyz.tmp-journal"}
    kept = {".backup-local.db", ".backup-mine.tmp", ".backup-ab_12xyz.tmp.db", ".backup-young000.tmp", ".backup-folder00.tmp"}
    for name in left | kept:
        (folder / name).mkdir() if "folder" in name else (folder / name).write_text("x")
        if "young" not in name:
            os.utime(folder / name, (1, 1))
    target = tmp_path / "target"
    target.write_text("x")
    os.utime(target, (1, 1))
    (folder / ".backup-alink000.tmp").symlink_to(target)
    add(home, shop)
    there = {path.name for path in folder.iterdir() if path.name.startswith(".")}
    assert there == kept | {".backup-alink000.tmp"} and len(listed(home)) == 1


def test_a_folder_that_is_a_link_is_refused(home, shop, database, tmp_path, monkeypatch, capsys):
    """Another board can be behind it."""
    other = tmp_path / "other"
    other.mkdir(mode=0o700)
    (other / ".backup-ab_12xyz.tmp").write_text("x")
    os.utime(other / ".backup-ab_12xyz.tmp", (1, 1))
    database.with_name("shop.backups").symlink_to(other)
    monkeypatch.chdir(shop)
    assert cli.main(["create", "--title", "x", *NEW]) == 0
    assert "is a link" in capsys.readouterr().err
    assert "is a link" in home.refusal("backup", at=shop)
    assert [path.name for path in other.iterdir()] == [".backup-ab_12xyz.tmp"]
    # One that somebody names is theirs, and nothing is deleted there.
    (tmp_path / "named").symlink_to(other)
    assert home.data_of("backup", tmp_path / "named", at=shop)["file"]
    assert len(list(other.iterdir())) == 2
