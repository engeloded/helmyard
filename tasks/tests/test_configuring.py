"""``project settings`` and ``project configure``: what the page of the settings uses."""

from __future__ import annotations

import io
import json
import os
import stat

import pytest

from helmyard_tasks import publish_process, publishing
from helmyard_tasks.configuring import MAX_BYTES, holds_login
from tests.support import git, make_checkout
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)
from tests.support_publish import published  # noqa: F401  (fixture)


@pytest.fixture()
def change(home, monkeypatch):  # noqa: F811
    """Give a whole new file, and get the exit code and the answer."""

    def configure(name, settings, *more, revision=None):
        data = settings if isinstance(settings, bytes) else json.dumps(settings).encode()
        monkeypatch.setattr("sys.stdin", io.TextIOWrapper(io.BytesIO(data)))
        revision = revision or home.data_of("project", "settings", name)["revision"]
        return home.run("project", "configure", name, "--if-revision", revision, *more)

    return configure


@pytest.fixture(params=["files", "sqlite"])
def board(request, home, shop):  # noqa: F811
    """A board with one ticket, in each store."""
    home.data_of("project", "add", "shop", "--root", shop, "--prefix", "SHOP", *(["--database"] if request.param == "sqlite" else []))
    home.data_of("create", "--title", "First", *NEW, at=shop)
    return home.places.file("shop")


def keys(home, shop):  # noqa: F811
    return [ticket["id"] for ticket in home.data_of("list", at=shop)]


def test_a_change_applies_and_keeps_the_tickets(home, shop, board, change):  # noqa: F811
    now = json.loads(board.read_text())
    axes = [{"name": "area", "values": ["web", "till"]}]
    code, answer = change("shop", {**now, "labels": {"axes": axes}, "backup": {"keep": 3}})
    assert (code, answer["data"]["saved"]) == (0, True), answer
    told = home.data_of("project", "settings", "shop")
    assert json.loads(told["text"])["labels"] == {"axes": axes}
    assert (told["revision"], told["error"]) == (answer["data"]["revision"], None)
    assert keys(home, shop) == ["SHOP-001"]
    home.data_of("create", "--title", "Second", *NEW, "--labels", "area:web", at=shop)
    assert "SHOP-002" in keys(home, shop)


@pytest.mark.parametrize("more, key", [
    ({"nonsense": 1}, "nonsense"),
    ({"version": 2}, "version"),
    ({"backup": {"keep": -1}}, "backup.keep"),
    ({"labels": {"axes": [{"name": "Area", "values": ["web"]}]}}, "labels.axes[0].name"),
    ({"labels": {"contract": "nowhere.json"}}, "labels.contract"),
    ({"ids": {"prefix": "NEW"}}, "ids.prefix"),
    ({"ids": {"prefix": "SHOP", "width": 5}}, "ids.width"),
    ({"files": {"folder": "elsewhere"}}, "files.folder"),
    ({"root": "/"}, "root"),
])
def test_a_refused_value_names_its_key_and_changes_nothing(home, shop, board, change, more, key):  # noqa: F811
    before = board.read_bytes()
    code, answer = change("shop", {**json.loads(before), **more})
    assert (code, answer["ok"], answer["code"], answer["key"]) == (1, False, "invalid", key)
    assert answer["reason"]
    assert board.read_bytes() == before
    assert keys(home, shop) == ["SHOP-001"]


def test_another_store_is_a_move_and_no_setting(home, shop, board, change, tmp_path):  # noqa: F811
    before = board.read_bytes()
    now = json.loads(before)
    other = {"backend": "files"} if now.get("backend") == "sqlite" else {
        "backend": "sqlite", "sqlite": {"path": str(tmp_path / "new.db")}}
    code, answer = change("shop", {**now, **other})
    assert (code, answer["key"]) == (1, "backend") and "project import shop" in answer["reason"]
    assert ("--undo" in answer["reason"]) == (now.get("backend") == "sqlite")
    assert board.read_bytes() == before


def test_an_empty_board_of_files_can_get_other_ids(home, shop, change):  # noqa: F811
    home.data_of("project", "add", "shop", "--root", shop)
    file = home.places.file("shop")
    assert set(home.data_of("project", "settings", "shop")["fixed"]) == {"root", "backend", "sqlite.path"}
    now = json.loads(file.read_text())
    assert change("shop", {**now, "files": {"folder": "elsewhere"}})[1]["key"] == "files.folder"
    assert change("shop", {**now, "ids": {"prefix": "SHOP", "width": 4}})[0] == 0
    assert home.data_of("create", "--title", "First", *NEW, at=shop)["id"] == "SHOP-0001"
    assert "ids.prefix" in home.data_of("project", "settings", "shop")["fixed"]


def test_a_check_writes_nothing(home, board, change):  # noqa: F811
    before = board.read_bytes()
    code, answer = change("shop", {**json.loads(before), "backup": {"keep": 1}}, "--check")
    assert (code, answer["data"]["saved"]) == (0, False)
    assert board.read_bytes() == before


def test_a_file_that_was_changed_meanwhile_is_kept(home, board, change):  # noqa: F811
    revision = home.data_of("project", "settings", "shop")["revision"]
    now = json.loads(board.read_text())
    board.write_text(json.dumps({**now, "backup": {"keep": 2}}))
    theirs = board.read_bytes()
    code, answer = change("shop", {**now, "backup": {"keep": 9}}, revision=revision)
    assert (code, answer["code"]) == (1, "changed")
    assert board.read_bytes() == theirs


def test_a_link_and_the_mode_of_the_file_stay(home, board, change, tmp_path):  # noqa: F811
    real = tmp_path / "kept.json"
    board.rename(real)
    real.chmod(0o640)
    board.symlink_to(real)
    assert change("shop", {**json.loads(real.read_text()), "backup": {"keep": 1}})[0] == 0
    assert board.is_symlink() and json.loads(real.read_text())["backup"] == {"keep": 1}
    assert stat.S_IMODE(real.stat().st_mode) == 0o640


def test_a_refused_file_can_be_put_right_if_it_says_where_the_board_is(home, shop, board, change):  # noqa: F811
    good = json.loads(board.read_text())
    board.write_text(json.dumps({**good, "typo": True}))
    told = home.data_of("project", "settings", "shop")
    assert told["error"]["key"] == "typo" and "ids.prefix" in told["fixed"]
    assert change("shop", {**good, "ids": {"prefix": "NEW"}})[1]["key"] == "ids.prefix"
    assert change("shop", good)[0] == 0
    assert keys(home, shop) == ["SHOP-001"]
    board.write_text("{")
    code, answer = change("shop", good)
    assert code == 1 and "on the machine" in answer["reason"]
    assert board.read_text() == "{"


@pytest.mark.parametrize("name", ["../secret", "a/b", "", ".hidden", "A"])
def test_a_name_that_is_a_path_reads_and_writes_nothing(home, board, change, name):  # noqa: F811
    (home.config / "secret.json").write_text("{}")
    assert home.run("project", "settings", "--", name)[0] == 1
    assert "ok" in change("shop", b"{}", revision="x")[1]
    assert (home.config / "secret.json").read_text() == "{}"


def test_an_unknown_project(home, board):  # noqa: F811
    code, answer = home.run("project", "settings", "other")
    assert (code, answer["code"]) == (1, "missing")


@pytest.mark.parametrize("address, login", [
    ("https://me:word@host.example/a.git", True), ("https://token@host.example/a.git", True),
    ("ssh://git:word@host.example/a.git", True), ("https:\\/\\/me:word@host.example/a.git", True),
    ("ssh://git@host.example/a.git", False), ("git@host.example:a.git", False), ("https://host.example/a.git", False),
])
def test_what_counts_as_a_login(address, login):
    assert holds_login(f'{{"publish": {{"remote": "{address}"}}}}') is login


def test_a_login_is_neither_shown_nor_taken(home, board, change):  # noqa: F811
    good = json.loads(board.read_text())
    bad = {**good, "publish": {"remote": "https://me:planted-word@host.example/a.git"}}
    code, answer = change("shop", bad)
    assert code == 1 and "planted-word" not in json.dumps(answer)
    board.write_text(json.dumps(bad))
    told = home.data_of("project", "settings", "shop")
    assert told["text"] is None and told["withheld"] and "planted-word" not in json.dumps(told)


@pytest.mark.parametrize("data", [b"\xff", b" " * (MAX_BYTES + 1), b"[]", b"[" * 100_000], ids=["bytes", "size", "list", "deep"])
def test_what_is_no_settings_file(home, board, change, data):  # noqa: F811
    before = board.read_bytes()
    code, answer = change("shop", data)
    assert (code, answer["ok"]) == (1, False)
    assert board.read_bytes() == before


def test_publishing_is_turned_off_here_and_never_on_or_elsewhere(published, change):  # noqa: F811
    published.ticket()
    published.on()
    home, file = published.home, published.file  # noqa: F811
    on = json.loads(file.read_text())
    off = {key: value for key, value in on.items() if key != "publish"}
    code, answer = change("shop", {**on, "publish": {**on["publish"], "branch": "other"}})
    assert (code, answer["key"]) == (1, "publish") and "project publish shop" in answer["reason"]
    project = publishing.projects.load_project(file)
    with publish_process.turn(publishing.folder_of(project), wait=True):
        code, answer = change("shop", off)
        assert (code, answer["code"]) == (1, "busy")
    assert change("shop", off)[0] == 0
    # The database still knows the address, so it is not enough to write it again.
    assert change("shop", on)[1]["key"] == "publish"
    assert json.loads(file.read_text()) == off
