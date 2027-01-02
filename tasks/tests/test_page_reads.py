"""What the Tasks page reads: the board without texts, and a ticket's text without its table."""
from __future__ import annotations

import dataclasses
import json

import pytest

import sessionbay_tasks.cli as cli

from sessionbay_tasks import ticket_file
from sessionbay_tasks.model import Priority
from tests.support import IDS, PROJECT, make_ticket, sqlite_backend, use_opened


def _document(text: str, **changes):
    """A ticket as a store gives it back when it was made with this text."""
    ticket = dataclasses.replace(make_ticket(number=1), body=text, **changes)
    return ticket_file.as_stored(PROJECT, ticket, body_is_document=False)


@pytest.mark.parametrize("text", [
    "## Description\n\nOne.\n\n## Test Plan\n\n| Field | Value |\n|---|---|\n| Priority | high |",
    "## Description\n\nTwo with `code`\n\n```\n# not a heading\n```",
    "## Motivation\n\nWhy\n\n## Description\n\nWhat",
])
def test_an_authors_text_comes_back_as_it_was(text: str) -> None:
    assert ticket_file.author_text(IDS, _document(text)) == (text, True)


def test_text_without_a_section_gets_one_and_can_be_edited() -> None:
    assert ticket_file.author_text(IDS, _document("Just words")) == ("## Description\n\nJust words", True)


def test_another_field_does_not_change_the_text() -> None:
    ticket = _document("## Description\n\nWords")
    urgent = ticket_file.as_stored(PROJECT, dataclasses.replace(ticket, priority=Priority.P0))

    assert urgent.body != ticket.body
    assert ticket_file.author_text(IDS, urgent) == ticket_file.author_text(IDS, ticket)


def test_text_above_the_fields_is_shown_and_not_editable() -> None:
    ticket = _document("## Description\n\nWords")
    row = dataclasses.replace(ticket, body=ticket.body.replace("\n\n## Desc", "\n| Reviewer | Ann |\n\n## Desc"))
    above = dataclasses.replace(ticket, body=ticket.body.replace("\n\n| Field", "\n\nA note\n\n| Field"))

    assert ticket_file.author_text(IDS, row) == ("## Description\n\nWords", True)  # a change of the text keeps the row
    assert ticket_file.author_text(IDS, above) == ("A note\n\n## Description\n\nWords", False)


def test_a_document_without_a_table_is_all_text() -> None:
    ticket = dataclasses.replace(make_ticket(number=1), body="# DEMO-001: Old\n\nWords\n")

    assert ticket_file.author_text(IDS, ticket) == ("Words", False)
    assert ticket_file.author_text(IDS, dataclasses.replace(ticket, body="")) == ("", False)


def test_read_in_parts_and_the_board_without_texts(monkeypatch, capsys) -> None:
    backend = sqlite_backend(today="2026-12-26")
    monkeypatch.setattr(backend, "close", lambda: None, raising=False)
    first = backend.create_next(dataclasses.replace(make_ticket(number=1), body="## Description\n\nWords"))
    second = backend.create_next(dataclasses.replace(
        make_ticket(number=2), depends_on=(f"{first.id} (the model)", "DEMO-777", "a decision")))
    use_opened(monkeypatch, backend)

    def data(*args: str):
        assert cli.main(["--json", *args]) == cli.EXIT_OK
        return json.loads(capsys.readouterr().out)["data"]

    whole, parts = data("read", first.id), data("read", first.id, "--parts")
    assert parts == {**{k: v for k, v in whole.items() if k != "body"}, "text": "## Description\n\nWords", "text_editable": True}

    full, short = data("board-snapshot"), data("board-snapshot", "--no-text")
    assert short["tickets"] == [{k: v for k, v in t.items() if k != "body"} for t in full["tickets"]]
    assert short["edges"] == [
        {"from": second.id, "to": first.id, "entry": f"{first.id} (the model)"},
        {"from": second.id, "to": "DEMO-777", "entry": "DEMO-777"},
    ]
    assert {k: v for k, v in short.items() if k not in ("tickets", "edges")} == {
        k: v for k, v in full.items() if k != "tickets"}
