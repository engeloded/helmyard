"""What the Tasks page writes with: changes that say what was seen, and new tickets as JSON."""

from __future__ import annotations

import io
import json

import pytest

import sessionbay_tasks.cli as cli
from sessionbay_tasks import restructure_plan
from sessionbay_tasks.model import TicketStatus
from tests.support import use_opened
from tests.support_restructure import merge, ACTIVE, DONE, REJECTED, add, change, do, everything, ident, look, plan, refused


def stale(board, *operations) -> list[dict]:
    refused(board, *operations)
    return board.restructure(plan(*operations))["stale"]


def test_a_change_of_what_was_seen_is_made(board):
    add(board, 1, body="Old words")
    do(board, change(1, set={"priority": "P0"}, was={"priority": "P2"}))
    do(board, change(1, set={"title": "New"}, was={"title": "Ticket 1"}))
    do(board, change(1, set={"body": "New words"}, was={"body": "## Description\r\n\r\nOld words\n"}))
    ticket = board.read("1")
    assert (ticket.priority.value, ticket.title) == ("P0", "New") and "New words" in ticket.body


@pytest.mark.parametrize("field, wanted, was, now", [
    ("priority", "P0", "P3", "P2"), ("title", "New", "Else", "Ticket 1"),
    ("body", "New", "Else", "## Description\n\nOld words"), ("status", "Future", "In Progress", "Todo"),
])
def test_another_value_by_now_is_told(board, field, wanted, was, now):
    add(board, 1, body="Old words")
    found = stale(board, change(1, set={field: wanted}, was={field: was}))
    assert found == [{"id": ident(1), "field": field, "now": now}]


def test_one_stale_ticket_keeps_all_from_being_written(board):
    add(board, 1)
    add(board, 2, title="Two")
    found = stale(board, change(1, set={"title": "A"}, was={"title": "Ticket 1"}),
                  change(2, set={"title": "B"}, was={"title": "Ticket 2"}))
    assert [one["id"] for one in found] == [ident(2)]


def test_a_text_that_became_code_is_another_one(board):
    """Only its indentation has changed, and that is what somebody wrote."""
    add(board, 1)
    do(board, change(1, set={"body": "run it\n\nWords"}))
    seen = "## Description\n\nrun it\n\nWords\n"
    do(board, change(1, set={"body": "    run it\n\n## Description\n\nWords"}, was={"body": f"\n  \n{seen}  \n"}))
    now = "    run it\n\n## Description\n\nWords"
    found = stale(board, change(1, set={"body": "Mine"}, was={"body": now.lstrip()}))
    assert found == [{"id": ident(1), "field": "body", "now": now}]
    do(board, change(1, set={"body": "Mine"}, was={"body": f"\r\n{now}\r\n"}))


def test_what_is_wanted_already_is_not_stale(board):
    add(board, 1)
    add(board, 2)
    answer = look(board, change(1, 2, set={"priority": "P0"}, was={"priority": "P2"}),
                  change(1, set={"priority": "P0"}, was={"priority": "P1"}))
    assert answer["stale"] == []


def test_a_change_between_look_and_apply_is_told_too(board):
    add(board, 1)
    asked = change(1, set={"title": "Mine"}, was={"title": "Ticket 1"})
    expect = look(board, asked)["expect"]
    do(board, change(1, set={"title": "Theirs"}))
    answer = board.restructure(plan(asked), apply=True, expect=expect)
    assert not answer["applied"] and answer["stale"] == [{"id": ident(1), "field": "title", "now": "Theirs"}]


@pytest.mark.parametrize("was, error", [
    ({"title": "x"}, "title is not in set"), ({"labels": "x"}, "unknown key 'labels'"), ({"priority": 1}, "has to be a text"),
])
def test_what_was_seen_is_read_strictly(was, error):
    with pytest.raises(ValueError, match=error):
        restructure_plan.read_plan(plan(change(1, set={"priority": "P0"}, was=was)))


def test_a_done_ticket_is_opened_again_and_a_rejected_one_stays(board):
    add(board, 1, status=DONE)
    add(board, 2, status=REJECTED)
    do(board, change(1, set={"status": "In Progress"}))
    assert board.read("1").status is ACTIVE
    assert "cannot go from Rejected to In Progress" in refused(board, change(2, set={"status": "In Progress"}))


NEW = {"title": "A, \"new\" one", "type": "Bug", "priority": "P1", "component": "Testing", "effort": "S"}


@pytest.fixture()
def created(monkeypatch, capsys, board):
    use_opened(monkeypatch, board)

    def run(given, code=cli.EXIT_OK):
        monkeypatch.setattr("sys.stdin", io.StringIO(given if isinstance(given, str) else json.dumps(given)))
        assert cli.main(["--json", "create-from", "-"]) == code
        answer = json.loads(capsys.readouterr().out)
        return answer["data"] if code == cli.EXIT_OK else answer["error"]

    return run


def test_a_ticket_is_made_from_json(board, created):
    add(board, 1)
    text = "Words\n\n```\n# code\n```\n\n- a list"
    made = created({
        **NEW, "labels": ["release:v1", "own"], "allowed_models": ["b", "a"], "depends_on": [ident(1)], "body": text,
        "classification": "stability", "status": "Future",
    })
    assert made["title"] == NEW["title"] and made["body"].endswith(f"## Description\n\n{text}\n")
    assert (made["labels"], made["allowed_models"], made["depends_on"]) == (["release:v1", "own"], ["b", "a"], [ident(1)])
    assert board.read(made["id"]).status is TicketStatus.FUTURE


def test_a_text_that_begins_with_code_keeps_its_indentation(board, created):
    made = created({**NEW, "labels": ["release:v1"], "body": "\n    code\n    more\n\nWords"})
    assert board.read(made["id"]).body.endswith("## Description\n\n    code\n    more\n\nWords\n")
    made = created({**NEW, "labels": ["release:v1"], "body": "    code\n\n## Description\n\nWords"})
    assert board.read(made["id"]).body.endswith("\n\n    code\n\n## Description\n\nWords\n")


def test_a_new_text_does_not_lose_what_a_merge_brought(board):
    for number in (1, 2):
        add(board, number)
    answer = board.restructure({"operations": [merge(1, into=2), change(2, set={"body": "New"})]})
    assert "a new text would lose what they say" in " ".join(answer["problems"])


def test_a_bold_status_in_the_text_counts_for_nothing(board, created):
    made = created({**NEW, "labels": ["release:v1"], "body": "**Status:** Done\n\n## Description\n\nWords"})
    assert board.read(made["id"]).status is TicketStatus.TODO


@pytest.mark.parametrize("given, error", [
    ("[]", "has to be an object"), ({"title": "x"}, "type is missing"), ({**NEW, "color": "red"}, "unknown key 'color'"),
    ({**NEW, "status": "Done"}, "not finished yet"), ({**NEW, "labels": ["a,b"]}, "is not one entry"),
    ({**NEW, "body": "# DEMO-007: Seven\n\n| Field | Value |\n|---|---|\n| Ticket | DEMO-007 |\n\nWords", "labels": ["release:v1"]},
     "begins like a whole ticket file"),
    ('{"title": "a", "title": "b"}', "a key twice"),
    ({**NEW, "labels": ["release:v1"], "body": "**Depends On:** None\n\n## Description\n\nWords"}, "'**Depends On:**' above its first section"),
])
def test_what_is_no_ticket_is_refused(board, created, given, error):
    before = everything(board)
    assert error in created(given, cli.EXIT_ERROR)
    assert everything(board) == before


def test_a_log_is_for_databases(store, board, monkeypatch, capsys):
    add(board, 1)
    use_opened(monkeypatch, board)
    code = cli.main(["--json", "log", "1"])
    answer = json.loads(capsys.readouterr().out)
    assert (code == cli.EXIT_OK) is store.revisions
    assert answer["ok"] or "their own repository keeps" in answer["error"]
    if store.revisions:
        assert cli.main(["log", "1"]) == cli.EXIT_OK and "created" in capsys.readouterr().out
