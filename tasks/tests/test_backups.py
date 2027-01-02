"""``taskctl backup`` and the copy before the first write of a day."""

from __future__ import annotations

import shutil
import sqlite3
from contextlib import closing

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
