"""The settings file: what is accepted, and that every other thing is refused with its key."""

from __future__ import annotations

import hashlib
import json

import pytest

from sessionbay_tasks.cli_parser import build_parser
from sessionbay_tasks.errors import SettingsError
from sessionbay_tasks.mcp_tools import tools_for
from sessionbay_tasks.settings import RESERVED_AXES, load_project, parse_project
from tests.support import PROJECT, demo_project

AXES = [
    {"name": "release", "values": ["one", "two"], "required": True, "fallback": "unsorted"},
    {"name": "team", "contract_key": "teams"},
    {"name": "feature", "contract_key": "features"},
    {"name": "part", "contract_key": "parts"},
]
LABELS = {"contract": "docs/contract.json", "axes": AXES}
RELEASE = {
    "axis": "release", "target": "one", "mapping": "docs/mapping.json", "subject": "feature",
    "group": "team", "role_axis": "part",
    "anchors": [
        {"field": "results", "role": "result", "counts_as": "implementation"},
        {"field": "checks", "role": "check", "counts_as": "proof"},
    ],
}


def _parse(**settings):
    return parse_project("shop", json.dumps({"root": "/srv/shop", **settings}), file="shop.json")


def _axis(**changes):
    return {"labels": {"contract": "c.json", "axes": [{**AXES[0], **changes}]}}


def test_a_root_is_enough():
    project = _parse()

    assert (project.name, str(project.root), project.backend) == ("shop", "/srv/shop", "files")
    assert (project.ids.prefix, project.ids.width) == ("TASK", 3)
    assert str(project.tasks_dir) == "/srv/shop/tasks"
    assert (project.files.branch, project.files.clean, project.files.commit_prefix) == ("", "folder", "tasks")
    assert project.files.max_ticket_bytes is None
    assert (project.labels.axes, project.labels.contract, project.release, project.test_labels) == (
        (), None, None, None,
    )
    assert project.components.normalize("As written") == "As written"


def test_everything_set():
    project = _parse(
        version=1, ids={"prefix": "SHOP", "width": 4}, backend="sqlite", sqlite={"path": "/srv/shop.db"},
        files={"folder": "docs/tickets", "branch": "main", "clean": "repository", "commit_prefix": "docs",
               "index_title": "Shop", "max_ticket_bytes": 2048},
        components={"aliases": {"till": "Payment"}, "acronyms": ["api"],
                    "container": {"word": "server", "alone": "Core"}},
        labels=LABELS, release=RELEASE, test_labels={"axis": "test", "command": ["tools/labels"]},
    )

    assert project.ids.format(7) == "SHOP-0007"
    assert str(project.release.mapping) == "/srv/shop/docs/mapping.json"
    assert (project.release.subjects, project.release.groups) == ("features", "teams")
    assert project.test_labels.command == ("tools/labels",)


REFUSED = {
    "unknown key": ({"colour": 1}, "colour"),
    "unknown inner key": ({"files": {"dir": "x"}}, "files.dir"),
    "version": ({"version": 2}, "version"),
    "version is a flag": ({"version": True}, "version"),
    "relative root": ({"root": "shop"}, "root"),
    "root is a number": ({"root": 3}, "root"),
    "section is a list": ({"files": []}, "files"),
    "backend": ({"backend": "postgres"}, "backend"),
    "sqlite without a path": ({"backend": "sqlite"}, "sqlite.path"),
    "sqlite path is relative": ({"sqlite": {"path": "a.db"}}, "sqlite.path"),
    "small prefix": ({"ids": {"prefix": "task"}}, "ids.prefix"),
    "prefix with a dash": ({"ids": {"prefix": "A-B"}}, "ids.prefix"),
    "prefix starts with a digit": ({"ids": {"prefix": "1A"}}, "ids.prefix"),
    "long prefix": ({"ids": {"prefix": "A" * 17}}, "ids.prefix"),
    "width 0": ({"ids": {"width": 0}}, "ids.width"),
    "width 10": ({"ids": {"width": 10}}, "ids.width"),
    "folder is the root": ({"files": {"folder": "."}}, "files.folder"),
    "folder is absolute": ({"files": {"folder": "/srv/x"}}, "files.folder"),
    "folder leaves the root": ({"files": {"folder": "a/../../b"}}, "files.folder"),
    "folder in .git": ({"files": {"folder": ".Git/tasks"}}, "files.folder"),
    "folder is empty": ({"files": {"folder": " "}}, "files.folder"),
    "branch is an option": ({"files": {"branch": "-f"}}, "files.branch"),
    "clean": ({"files": {"clean": "never"}}, "files.clean"),
    "two lines": ({"files": {"commit_prefix": "a\nb"}}, "files.commit_prefix"),
    "size cap": ({"files": {"max_ticket_bytes": 10}}, "files.max_ticket_bytes"),
    "size cap is text": ({"files": {"max_ticket_bytes": "12k"}}, "files.max_ticket_bytes"),
    "alias for two families": (
        {"components": {"aliases": {"web ui": "Web", "Web-UI": "Pages"}}}, "components.aliases",
    ),
    "family that is read as another": (
        {"components": {"aliases": {"till": "Payment", "payment": "Money"}}}, "components.aliases",
    ),
    "half a container": ({"components": {"container": {"word": "server"}}}, "components.container"),
    "axis named as an option": (_axis(name="status"), "labels.axes[0].name"),
    "axis with capitals": (_axis(name="Release"), "labels.axes[0].name"),
    "axis with values and contract": (_axis(contract_key="releases"), "labels.axes[0]"),
    "axis with neither": (_axis(values=[]), "labels.axes[0]"),
    "axis value with a space": (_axis(values=["v 1"]), "labels.axes[0].values"),
    "axis value twice": (_axis(values=["a", "a"]), "labels.axes[0].values"),
    "fallback is a value": (_axis(fallback="one"), "labels.axes[0].values"),
    "fallback of a free axis": (_axis(required=False), "labels.axes[0].fallback"),
    "axis twice": ({"labels": {"contract": "c", "axes": [AXES[1], AXES[1]]}}, "labels.axes[1].name"),
    "contract list twice": (
        {"labels": {"contract": "c", "axes": [AXES[1], {**AXES[2], "contract_key": "teams"}]}},
        "labels.axes[1].contract_key",
    ),
    "two required": (
        {"labels": {"axes": [AXES[0], {"name": "size", "values": ["s"], "required": True}]}},
        "labels.axes[1].required",
    ),
    "contract axis without a contract": ({"labels": {"axes": [AXES[1]]}}, "labels.axes[0].contract_key"),
    "contract axis is required": (
        {"labels": {"contract": "c", "axes": [{**AXES[1], "required": True}]}}, "labels.axes[0].required",
    ),
    "contract list is no list": (
        {"labels": {"contract": "c", "axes": [{**AXES[1], "contract_key": "coverage"}]}},
        "labels.axes[0].contract_key",
    ),
    "report without labels": ({"release": RELEASE}, "release.axis"),
    "report target": ({"labels": LABELS, "release": {**RELEASE, "target": "three"}}, "release.target"),
    "report on the fallback": (
        {"labels": LABELS, "release": {**RELEASE, "target": "unsorted"}}, "release.target",
    ),
    "report subject": ({"labels": LABELS, "release": {**RELEASE, "subject": "size"}}, "release.subject"),
    "report group is the subject": (
        {"labels": LABELS, "release": {**RELEASE, "group": "feature"}}, "release.group",
    ),
    "report without a mapping": (
        {"labels": LABELS, "release": {k: v for k, v in RELEASE.items() if k != "mapping"}},
        "release.mapping",
    ),
    "report without proof": (
        {"labels": LABELS, "release": {**RELEASE, "anchors": RELEASE["anchors"][:1]}}, "release.anchors",
    ),
    "report without implementation": (
        {"labels": LABELS, "release": {**RELEASE, "anchors": RELEASE["anchors"][1:]}}, "release.anchors",
    ),
    "report field twice": (
        {"labels": LABELS, "release": {**RELEASE, "anchors": [*RELEASE["anchors"], RELEASE["anchors"][0]]}},
        "release.anchors[2].field",
    ),
    "test label is an axis": (
        {"labels": LABELS, "test_labels": {"axis": "team"}}, "test_labels.axis",
    ),
    "test label command is text": (
        {"test_labels": {"axis": "test", "command": "run"}}, "test_labels.command",
    ),
    "test label command is empty": (
        {"test_labels": {"axis": "test", "command": []}}, "test_labels.command",
    ),
}


@pytest.mark.parametrize("name", REFUSED)
def test_refused_with_the_file_and_the_key(name):
    settings, key = REFUSED[name]

    with pytest.raises(SettingsError) as refused:
        _parse(**settings)

    assert str(refused.value).startswith(f"shop.json: {key}: ")


def test_a_missing_root_a_repeated_key_and_bad_json_are_refused():
    for text, words in (("{}", "root"), ('{"root": "/a", "root": "/b"}', "twice"), ("{", "JSON"), ("[]", "object")):
        with pytest.raises(SettingsError, match=words):
            parse_project("shop", text, file="shop.json")


def test_the_files_name_is_the_projects(tmp_path):
    good, bad = tmp_path / "shop.json", tmp_path / "My Shop.json"
    for file in (good, bad):
        file.write_text('{"root": "/srv/shop"}')

    assert load_project(good).name == "shop"
    with pytest.raises(SettingsError, match="name"):
        load_project(bad)


def test_no_axis_can_hide_an_option_of_the_filter_commands():
    """An axis becomes an option of these commands and a property of these tools."""
    plain = demo_project(PROJECT.root, labels=type(PROJECT.labels)(), release=None)
    commands = next(a for a in build_parser(plain)._actions if a.dest == "command").choices
    options = {
        option.removeprefix("--")
        for name in ("list", "validate-release-filter") if name in commands
        for action in commands[name]._actions for option in action.option_strings
        if option.startswith("--")
    }
    listing = next(tool for tool in tools_for(plain) if tool.name == "task_list") if _has_mcp() else None
    if listing is not None:
        options |= {name.replace("_", "-") for name in listing.inputSchema["properties"]}

    assert options - RESERVED_AXES == set()


def _has_mcp() -> bool:
    import importlib.util

    return importlib.util.find_spec("mcp") is not None


DATABASE = {"backend": "sqlite", "sqlite": {"path": "/srv/a.db"}}


@pytest.mark.parametrize("remote", [
    "https://example.org/me/tickets.git", "https://example.org:8443/tickets", "ssh://git@example.org/me/tickets.git",
    "ssh://example.org:2222/tickets", "git@example.org:me/tickets.git", "work:tickets.git", "/srv/tickets.git",
    "file:///srv/tickets.git",
])
def test_where_a_board_is_published(remote):
    found = _parse(**DATABASE, publish={"remote": remote}).publish
    assert (found.remote, found.branch) == (remote, "main")
    assert (found.local_path is not None) == ("srv" in remote)
    assert json.loads(found.target) == [remote, "main"]


@pytest.mark.parametrize("publish, key", [
    ({}, "publish.remote"), ({"remote": "/a", "x": 1}, "publish.x"),
    *(({"remote": remote}, "publish.remote") for remote in (
        "http://example.org/a", "git://example.org/a", "ext::sh -c x", "ext::sh", "tickets.git", "../a", "-u:x",
        "https://me@example.org/a", "https://me:s3cret@example.org/a", "ssh://me:s3cret@example.org/a",
        "https://example.org/a?token=s3cret", "https://example.org/a#s3cret", "https://example.org", "https://-x/a",
        "ssh://-oProxyCommand=x/a", "file://host/a", "file:///a/%62", "git@alias:repo?label=x", "alias:repo#x", "/a/../b", "a b:c", "host:-x", "/srv/shop",
        "/srv/shop/tickets.git", "file:///srv/shop/x", "https://example.org:port/a", "/a\u0007",
    )),
    *(({"remote": "/a", "branch": branch}, "publish.branch") for branch in (
        "-x", "a..b", "a b", "a//b", "x.lock", "a/", "HEAD", "a:b", "a~1", ".a", "a/.b", "refs/heads/@{1}",
    )),
])
def test_an_address_that_is_refused_is_not_repeated(publish, key):
    with pytest.raises(SettingsError) as refused:
        _parse(**DATABASE, publish=publish)
    assert _parse(publish=publish).publish is None  # a board of files does not look at it
    assert f"{key} " in str(refused.value).replace(":", " ") and "s3cret" not in str(refused.value)


def test_what_a_board_tells_of_its_settings_and_their_digest(tmp_path):
    file = tmp_path / "shop.json"
    file.write_text(json.dumps({"root": "/srv/shop", "ids": {"prefix": "SHOP"}, "sqlite": {"path": "/srv/a.db"}}))
    first = load_project(file)
    assert json.loads(first.portable) == {"ids": {"prefix": "SHOP"}}
    file.write_text(file.read_text() + "\n")
    second = load_project(file)
    assert second == first and second.digest != first.digest
    assert first.digest == hashlib.sha256(b"shop\0" + file.read_bytes()[:-1]).hexdigest()


def test_how_many_backups_are_kept():
    assert _parse().backup_keep == 7 and _parse(backup={"keep": 0}).backup_keep == 0
    for wrong in (-1, 1001, "7"):
        with pytest.raises(SettingsError, match="backup.keep"):
            _parse(backup={"keep": wrong})
