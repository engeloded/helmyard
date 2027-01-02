"""What a review of the engine found."""

from __future__ import annotations

import pytest

from sessionbay_tasks.ticket_file import author_text, render
from tests.support import IDS, PROJECT, make_ticket


def new(title: str = "Mine", body: str = "", *, number: int = 0, **more):
    return make_ticket(number, title=title, body=body, **more)


# ---------------------------------------------------------------------- the first line of a text


@pytest.mark.parametrize("line", ["# DEMO-007: Another ticket", "# DEMO-001: Another title", "# DEMO-001 is why"])
def test_a_first_line_that_is_not_the_own_heading_stays(board, line):
    made = board.create_next(new(body=f"{line}\n\nmore"))
    assert made.id == "DEMO-001"
    assert line in board.read(made.id).body
    board.update(made.id, body=f"{line}\n\nother")
    text = author_text(IDS, board.read(made.id))[0]
    assert line in text
    board.update(made.id, body=text)
    assert author_text(IDS, board.read(made.id))[0] == text


def test_the_own_heading_is_not_written_twice(board):
    made = board.create_next(new())
    board.update(made.id, body="# DEMO-001: Mine\n\nthe text")
    assert board.read(made.id).body.count("# DEMO-001: Mine") == 1


def test_a_file_without_a_table_keeps_one_heading():
    ticket = new(body="# DEMO-001 — An older title\n\ntext", number=1)
    assert render(PROJECT.ids, ticket).count("# DEMO-001") == 1
