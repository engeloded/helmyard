"""The comparison by hand finds what it is there for."""

from __future__ import annotations

import dataclasses
import json

import pytest

from tests import compare_stores
from tests.compare_sides import Answer
from tests.stores import STORES, new
from tests.support import make_ticket, render_ticket


@pytest.fixture()
def compared(tmp_path, monkeypatch):
    """A comparison of two boards with one ticket, where the database gives the answer *said*."""
    files = STORES["files"].make(tmp_path)
    new(files)
    both = compare_stores.Comparison(files, STORES["sqlite"].holding(files, tmp_path))
    really = compare_stores.run
    # What it puts in place of the command line's parts goes away with the test.
    monkeypatch.setattr(compare_stores.cli, "_choose", None)
    monkeypatch.setattr(compare_stores.projects, "open_backend", None)
    monkeypatch.setattr(compare_stores.projects.Places, "from_environment", None)

    def failures(*args: str, said=None, body: str | None = None, **options) -> list[str]:
        if body is not None:  # by hand, in both
            (path,) = files._tasks_dir.rglob("DEMO-001-*.md")
            path.write_text(body)
            ticket = dataclasses.replace(files.read("1"), revision=None)
            with both.database._database.write() as tx:
                both.database._write_row(tx, ticket, 1, new=False)

        def run(board, given):
            answer = really(board, given)
            return said(answer) if said and board is both.database and given == args else answer

        monkeypatch.setattr(compare_stores, "run", run)
        both.failures.clear()
        both.command(*args, **options)
        return both.failures

    return failures


def altered(code: int | None = None, **data):
    def say(answer: Answer) -> Answer:
        said = json.loads(answer.out)
        said["data"] |= data
        return Answer(answer.code if code is None else code, json.dumps(said), answer.err)

    return say


def test_a_verdict_against_its_own_errors(compared):
    assert compared("--json", "validate") == []
    assert compared("--json", "validate", said=altered(1, ok=False))
    assert compared("--json", "validate", said=altered(1))
    assert compared("--json", "validate", said=altered(0, errors=["DEMO-001: x"]))


@pytest.mark.parametrize("bold, cell, explained", [
    ("**Effort:** S", ("| M ", "| L "), True),
    ("**Priority:** P2", ("| M ", "| XL "), False),
])
def test_a_bold_field_explains_only_its_own_cell(compared, bold, cell, explained):
    body = render_ticket(make_ticket(1, body=f"{bold}\n\n## Description\n\nx")).replace(*cell, 1)
    found = [one for one in compared("--json", "validate", body=body) if "no bold field explains" in one]
    assert bool(found) is not explained


def test_a_failing_verdict_with_another_code(compared):
    body = render_ticket(make_ticket(1, depends_on=("DEMO-999",)))
    assert compared("--json", "validate", body=body) == []
    assert compared("--json", "validate", said=altered(2))


def test_a_write_that_is_not_answered_as_it_is_stored(compared):
    update = ("--json", "update", "DEMO-001", "--priority")
    assert compared(*update, "P0", writes=True) == []
    assert compared(*update, "P1", writes=True, said=altered(priority="P3"))


def test_a_write_that_did_not_happen(compared, monkeypatch):
    assert compared("--json", "update", "DEMO-001", "--body", "one", writes=True) == []
    from sessionbay_tasks.sqlite_backend import SqliteBackend

    monkeypatch.setattr(SqliteBackend, "update", lambda self, ticket_id, **_changes: self.read(ticket_id))
    (failure,) = compared("--json", "update", "DEMO-001", "--body", "two", writes=True)
    assert "DEMO-001" in failure
