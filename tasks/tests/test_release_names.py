"""Labels and the release report with none of the demo project's words."""

from __future__ import annotations

import json

import pytest

from tests.support_projects import NEW, git, home, shop  # noqa: F401  (fixtures)
from tests.test_settings import LABELS, RELEASE

CONTRACT = {
    "version": 1, "teams": ["kitchen"], "features": ["oven"], "parts": ["result", "check"],
    "team_features": {"kitchen": ["oven"]},
    "coverage": [{"feature": "oven", "results": ["TASK-001"], "checks": ["TASK-002"]}],
}
RESULT = "release:one,team:kitchen,feature:oven,part:result"
CHECK = "release:one,team:kitchen,feature:oven,part:check"


@pytest.fixture(params=["files", "sqlite"])
def kitchen(request, home, shop):
    def write(name, value):
        (shop / "docs").mkdir(exist_ok=True)
        (shop / "docs" / name).write_text(json.dumps(value))

    database = {"backend": "sqlite", "sqlite": {"path": str(home.places.boards / "shop.db")}}
    home.settings("shop", shop, labels=LABELS, release=RELEASE, **(database if request.param == "sqlite" else {}))
    write("contract.json", CONTRACT)
    home.data_of("project", "init", "shop")
    write("mapping.json", {"version": 1, "tickets": {"TASK-001": RESULT.split(","), "TASK-002": CHECK.split(",")}})
    return write


def _create(home, shop, labels, body="", status="Todo"):
    return home.data_of(
        "create", "--title", "T", *NEW, "--labels", labels, "--body", body, "--status", status, at=shop
    )["id"]


def _finish(home, shop, ticket, evidence=False):
    if evidence:
        home.data_of("update", ticket, "--body", "Done.\n\n## Release Evidence\n\nSee `README.md`.", at=shop)
    home.data_of("update", ticket, "--status", "In Progress", at=shop)
    home.data_of("archive", ticket, at=shop)


def _report(home, shop, *args):
    return home.run("release-readiness-report", "--contract", shop / "docs/contract.json", *args, at=shop)


def test_the_report_speaks_the_projects_words(home, shop, kitchen):
    first, second = _create(home, shop, RESULT), _create(home, shop, CHECK)

    code, answer = _report(home, shop)
    report = answer["data"]
    assert (code, report["ready_for_one_cut"]) == (1, False)
    assert "oven" in json.dumps(report["incomplete_features"])
    assert set(home.data_of("release-rollup", at=shop)) == {
        "total", "by_release", "by_team", "by_feature", "by_part",
    }
    words = json.dumps(report)
    assert not any(word in words for word in ("capabilit", "provider", "v1", "outcome", "enabler"))

    _finish(home, shop, first)
    _finish(home, shop, second)  # done, and still without evidence
    code, answer = _report(home, shop, "--anchors-reviewed")
    assert code == 1 and "missing-release-evidence" in json.dumps(answer["data"])


def test_ready_only_with_evidence_and_review(home, shop, kitchen):
    first, second = _create(home, shop, RESULT), _create(home, shop, CHECK)
    _finish(home, shop, first)
    _finish(home, shop, second, evidence=True)

    code, answer = _report(home, shop)
    assert (code, answer["data"]["ready_for_one_cut"]) == (1, False)
    code, answer = _report(home, shop, "--anchors-reviewed")
    assert (code, answer["data"]["ready_for_one_cut"]) == (0, True), answer["data"]


@pytest.mark.parametrize(
    ("change", "reason"),
    [
        ({"parts": ["result"]}, "'check'"),
        ({"coverage": [{"feature": "oven", "results": ["TASK-001"]}]}, "at least one check ticket"),
        ({"coverage": []}, "missing feature 'oven'"),
        ({"team_features": {}}, "team_features"),
        ({"features": []}, "at least one feature"),
        ({"coverage": [{"feature": "oven", "results": ["DEMO-1"], "checks": ["TASK-002"]}]}, "invalid result"),
    ],
)
def test_a_contract_with_a_gap_is_refused_in_the_projects_words(home, shop, kitchen, change, reason):
    kitchen("contract.json", {**CONTRACT, **change})

    assert reason in home.refusal("release-completeness", "--contract", shop / "docs/contract.json", at=shop)
    assert any(reason in p for p in home.run("project", "check", "shop")[1]["data"]["shop"])


def test_filters_use_the_projects_contract_without_an_option(home, shop, kitchen):
    first, _second = _create(home, shop, RESULT), _create(home, shop, CHECK)

    assert [t["id"] for t in home.data_of("list", "--part", "result", at=shop)] == [first]
    assert "unsupported part" in home.refusal("list", "--part", "lid", at=shop)


@pytest.mark.parametrize("kitchen", ["files"], indirect=True)  # it edits files
def test_the_required_label_on_new_relabelled_and_untouched_tickets(home, shop, kitchen):
    for labels, reason in (
        ("team:kitchen", "missing release label"),
        ("release:one,release:two", "found 2"),
        ("release:unsorted", "reserved for migration"),
        ("release:nine", "unsupported release label"),
        ("release:one,part:lid", "unsupported part"),
    ):
        assert reason in home.refusal("create", "--title", "T", *NEW, "--labels", labels, at=shop)
    ticket = _create(home, shop, " Release : ONE , own:Thing")
    assert home.data_of("read", ticket, at=shop)["labels"] == ["release:one", "own:Thing"]
    assert "reserved" in home.refusal("update", ticket, "--labels", "release:unsorted", at=shop)

    # An older ticket without the label can still be worked on, and only the modes differ.
    path = next((shop / "tasks" / "todo").glob(f"{ticket}-*"))
    path.write_text("".join(
        line for line in path.read_text().splitlines(keepends=True) if not line.startswith("| Labels")
    ))
    _commit(shop)
    home.data_of("update", ticket, "--priority", "P1", at=shop)
    modes = {}
    for mode in ("legacy-read-new-write", "transitional", "strict"):
        code, answer = home.run("validate", "--release-enforcement", mode, at=shop)
        modes[mode] = (code, len(answer["data"]["warnings"]))
    assert modes == {"legacy-read-new-write": (0, 1), "transitional": (1, 0), "strict": (1, 0)}

    # Only the migration may write the fallback, which strict refuses.
    kitchen("mapping.json", {"version": 1, "tickets": {}})
    migrate = ("release-migrate", "--mapping", shop / "docs/mapping.json",
               "--contract", shop / "docs/contract.json", "--apply")
    home.data_of(*migrate, at=shop)
    assert home.data_of("read", ticket, at=shop)["labels"] == ["release:unsorted"]
    assert [t["id"] for t in home.data_of("list", "--release", "unsorted", at=shop)] == [ticket]
    assert home.run("validate", "--release-enforcement", "transitional", at=shop)[0] == 0
    code, answer = home.run("validate", "--release-enforcement", "strict", at=shop)
    assert code == 1 and "release:unsorted is not allowed in strict mode" in json.dumps(answer["data"])


def _commit(shop):
    from tests.support import git

    git(shop, "add", "-A")
    git(shop, "commit", "--quiet", "-m", "by hand")


def test_labels_without_a_report(home, shop):
    home.settings("shop", shop, labels={"axes": [{"name": "size", "values": ["small", "big"]}]})
    home.data_of("project", "init", "shop")

    small = _create(home, shop, "size:small")
    _create(home, shop, "")

    assert [t["id"] for t in home.data_of("list", "--size", "small", at=shop)] == [small]
    assert home.data_of("release-rollup", at=shop)["by_size"] == {"small": 1}
    assert "unsupported size label" in home.refusal("create", "--title", "T", *NEW, "--labels", "size:huge", at=shop)
    done = home.process("release-readiness-report", at=shop)
    assert done.returncode == 2
    assert home.data_of("validate", at=shop)["errors"] == []


def test_a_contract_without_roles_is_refused(home, shop, kitchen):
    kitchen("contract.json", {**CONTRACT, "parts": []})

    code, answer = home.run("project", "check", "shop")

    assert code == 1 and "'result'" in json.dumps(answer)


@pytest.mark.parametrize("kitchen", ["files"], indirect=True)  # it edits files
def test_the_mapping_replaces_a_label_that_is_only_an_axis_name(home, shop, kitchen):
    """Beside it a free label stays."""
    ticket = _create(home, shop, RESULT)
    path = next((shop / "tasks/todo").glob(f"{ticket}-*"))
    path.write_text(path.read_text().replace(RESULT.split(",")[-1], "part, mine"))
    git(shop, "commit", "--quiet", "-am", "by hand")
    kitchen("mapping.json", {"version": 1, "tickets": {ticket: RESULT.split(",")}})

    home.data_of("release-migrate", "--contract", shop / "docs/contract.json",
                 "--mapping", shop / "docs/mapping.json", "--apply", at=shop)

    assert home.data_of("read", ticket, at=shop)["labels"] == ["mine", *RESULT.split(",")]
