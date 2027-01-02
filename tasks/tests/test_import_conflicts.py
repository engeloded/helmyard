"""What is in doubt in ticket files stops their import, all of it in one answer."""

from __future__ import annotations

import os

import pytest

from tests.support import git
from tests.support_import import board, document, file_of, full  # noqa: F401  (fixtures)
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)

BOLD = "**{}:** {}\n\n"


def _epic(board, number: int = 2, **more):
    return board.ticket(number, Type="Epic", **more)


def _two_tables(first: str, other: str) -> dict:
    return {"text": "## Description\n\n" + _table(other) + "\nText.\n", "Depends_On": first}


def _table(depends_on: str, number: int = 1) -> str:
    return "\n".join(document(number, Depends_On=depends_on).split("\n")[2:]).partition("\n\n")[0] + "\n"


CONFLICTS = {
    "type": (lambda b: b.ticket(1, Type="Chore"), "TASK-001: Type says 'Chore'"),
    "effort": (lambda b: b.ticket(1, Effort="XL"), "TASK-001: Effort says 'XL'"),
    "classification": (lambda b: b.ticket(1, Classification="new"), "TASK-001: Classification says 'new'"),
    "empty classification": (lambda b: b.ticket(1, Classification=""), "TASK-001: Classification is empty"),
    "empty type": (lambda b: b.ticket(1, Type=""), "missing required field 'Type'"),
    "no row": (lambda b: b.ticket(1, drop=("Related",)), "missing required field 'Related'"),
    "short id": (lambda b: b.ticket(1, Depends_On="task-7"), "TASK-001: depends on 'task-7', which is no id"),
    "bare number": (lambda b: b.ticket(1, Depends_On="2"), "depends on '2', which only some commands take for TASK-002"),
    "small letters": (lambda b: b.ticket(1, Depends_On="task-002"), "only some commands take for TASK-002"),
    "gone": (lambda b: b.ticket(1, Depends_On="TASK-099"), "depends on TASK-099 which doesn't exist"),
    "row twice": (lambda b: b.ticket(1, extra="| Related | TASK-002 |\n"),
                  "the row Related is there twice, with 'None' and 'TASK-002'"),
    "none among entries": (lambda b: b.ticket(1, Labels="a, None"), "Labels names both None and entries"),
    "bold field": (lambda b: b.ticket(1, above=BOLD.format("Effort", "M")), "inline legacy Effort 'M' conflicts"),
    "bold twice": (lambda b: b.ticket(1, above=BOLD.format("Effort", "M") + BOLD.format("Effort", "S")),
                   "the bold field Effort is there twice, with 'M' and 'S'"),
    "bold twice the other way": (
        lambda b: b.ticket(1, above=BOLD.format("Effort", "S") + BOLD.format("Effort", "M")),
        "the bold field Effort is there twice, with 'S' and 'M'",
    ),
    "bold below an old heading": (
        lambda b: b.ticket(1, text="## Description\n\n# TASK-001: Old\n\n**Effort:** M\n**Effort:** S\n\n## More\n"),
        "the bold field Effort is there twice",
    ),
    "status and folder": (lambda b: b.write(file_of(1), document(1, Status="Done")), "doesn't match directory 'todo'"),
    "another id": (lambda b: b.write(file_of(1), document(2)), "Ticket field 'TASK-002' doesn't match filename ID"),
    "other digits": (lambda b: b.write("todo/TASK-0001-P2-x.md", document(1)), "ids.width"),
    "no utf-8": (lambda b: b.write(file_of(1), document(1).encode() + b"\xff"), f"{file_of(1)}: cannot be read"),
    "no ticket's name": (lambda b: b.write("todo/TASK-001-notes.md", "x"), "todo/TASK-001-notes.md: noncanonical"),
    "readme that is no utf-8": (lambda b: b.write("README.md", b"\xff"), "README.md: cannot be read"),
    "members key twice": (
        lambda b: (_epic(b), b.write("chunks/TASK-002.json",
                                     '{"epic_id": "TASK-002", "members": ["TASK-002"], "members": ["TASK-002"]}')),
        "chunks/TASK-002.json: the key 'members' is there twice",
    ),
    "members no json": (lambda b: (_epic(b), b.write("chunks/TASK-002.json", "{")), "TASK-002.json: is no valid JSON"),
    "members no list": (lambda b: (_epic(b), b.write("chunks/TASK-002.json", "[]")), "TASK-002.json: has no list of members"),
    "members of another": (lambda b: (_epic(b), b.members(2, "TASK-002", epic_id="TASK-001")),
                           "TASK-002.json: is the list of members of 'TASK-001'"),
    "members of no ticket": (lambda b: b.members(9, "TASK-002"), "TASK-009.json: there is no ticket TASK-009"),
    "members of no epic": (lambda b: (b.ticket(2), b.members(2, "TASK-002")), "TASK-002.json: TASK-002 is no Epic"),
    "no members": (lambda b: (_epic(b), b.members(2)), "TASK-002.json: the list of members is empty"),
    "member gone": (lambda b: (_epic(b), b.members(2, "TASK-098")), "the member TASK-098 is no ticket"),
    "member no text": (lambda b: (_epic(b), b.members(2, 2)), "the member 2 is no text"),
    "other file in chunks": (lambda b: b.write("chunks/notes.txt", "x"), "chunks/notes.txt: is no list of members"),
    "folder in history": (lambda b: b.write("_history/old/1.md", "x"), "_history/old: is no file of the board"),
    "other file in history": (lambda b: b.write("_history/1.md", "x"), "_history/1.md: is no detail text"),
    "detail of no ticket": (lambda b: b.detail(9), "_history/009.md: there is no ticket TASK-009"),
    "detail of another": (
        lambda b: (b.ticket(2), b.write("_history/002.md", b.detail(3)[0]), b.ticket(3)),
        "_history/002.md: historical detail sidecar H1 does not match",
    ),
    "detail names another": (
        lambda b: (b.ticket(2), b.write("_history/002.md", "# TASK-002: x\n\n| Ticket | TASK-003 |\n")),
        "_history/002.md: historical detail sidecar Ticket field does not match",
    ),
    "detail gone": (
        lambda b: (b.ticket(2, text=b.detail(2)[1] + "\n"), (b.folder / "_history/002.md").unlink()),
        "TASK-002: historical detail sidecar is missing",
    ),
    "detail changed": (
        lambda b: (b.ticket(2, text=b.detail(2)[1] + "\n"), b.detail(2, "Else.\n")),
        "TASK-002: historical detail sidecar digest does not match",
    ),
    "detail of two": (
        lambda b: (b.ticket(2), b.write("_history/002.md", "# TASK-002: x\n\n| Ticket | TASK-002 |\n| Ticket | TASK-001 |\n")),
        "_history/002.md: the row Ticket is there twice, with TASK-002 and TASK-001",
    ),
    "two links": (
        lambda b: b.ticket(2, text=f"{b.detail(2, 'Old.')[1]}\n\n{b.detail(2)[1]}\n"),
        "TASK-002: links to more than one detail text",
    ),
    "two links, the right one first": (
        lambda b: b.ticket(2, text="{1}\n\n{0}\n".format(b.detail(2, "Old.")[1], b.detail(2)[1])),
        "TASK-002: links to more than one detail text",
    ),
    "not in the index": (lambda b: (b.ticket(2), b.commit(), b.write("INDEX.md", "# Index\n")), "not listed in INDEX.md"),
}


@pytest.mark.parametrize("conflict", CONFLICTS)
def test_each_conflict_alone(board, conflict):
    make, message = CONFLICTS[conflict]
    board.ticket(2)
    make(board)
    board.commit(index=conflict != "not in the index")
    before = board.state()

    assert message in board.problems()
    assert not board.move("--apply")["applied"]
    assert board.state() == before


def test_all_conflicts_in_one_answer_and_the_import_after_their_correction(board):
    board.ticket(1, Type="Chore")
    board.ticket(2, Labels="a, None")
    board.write(file_of(3), b"\xff")
    board.write("todo/TASK-0004-P2-x.md", document(4))
    board.members(1, "TASK-044")
    board.commit()

    found = board.problems()
    for part in ("'Chore'", "Labels names both", f"{file_of(3)}: cannot be read", "TASK-044", "TASK-001 is no Epic", "ids.width"):
        assert part in found

    board.ticket(1, Type="Epic")
    board.ticket(2, Labels="a")
    board.ticket(3)
    (board.folder / "todo/TASK-0004-P2-x.md").unlink()
    board.members(1, "TASK-003")
    board.commit()
    assert board.moved()["tickets"] == 3
    assert board.run("chunk-members", "1") == {"members": ["TASK-003"]}


def test_an_id_in_another_spelling(board):
    """The reads follow it. It is refused all the same, as a restructuring and "validate" want the id itself."""
    for name in ("7", "task-007"):
        board.ticket(1, Depends_On=name)
        board.ticket(7)
        board.commit()
        assert board.run("graph", "--root", "1")["edges"] == [{"from": "TASK-001", "to": "TASK-007"}]
        assert [one["id"] for one in board.run("deps", "1")["depends_on"]] == ["TASK-007"]
        assert "take for TASK-007" in board.problems()


def test_two_files_with_one_id(board):
    board.ticket(1, slug="one")
    board.ticket(1, slug="other")
    board.ticket(2, Depends_On="TASK-001")
    board.ticket(3, Related="see TASK-001")
    board.ticket(4, Type="Epic")
    board.members(4, "TASK-001")
    board.detail(1)
    board.commit()

    found = board.problems()

    for part in (
        "todo/TASK-001-P2-one.md, todo/TASK-001-P2-other.md", "Depends On of TASK-002", "Related of TASK-003",
        "the members of TASK-004", "its detail text", "taskctl migrate would choose",
    ):
        assert part in found
    assert "duplicate ticket id" not in found
    (board.folder / file_of(1, slug="other")).unlink()
    board.ticket(5, slug="other")
    board.ticket(2, Depends_On="TASK-005")
    board.commit()
    assert board.moved()["tickets"] == 5
    assert board.run("read", "2")["depends_on"] == ["TASK-005"]


def test_an_epic_twice_names_its_own_list(board):
    board.ticket(1, slug="one", Type="Epic")
    board.ticket(1, slug="other", Type="Epic")
    board.members(1, "TASK-001")
    board.commit()

    assert "the list of its members, chunks/TASK-001.json" in board.problems()


# ---------------------------------------------------------------------- no conflict


@pytest.mark.parametrize("more", [
    {"extra": "| Related | None |\n"},
    {"above": BOLD.format("Effort", "S") * 2},
    {"above": BOLD.format("Status", "Done") + BOLD.format("Status", "Todo")},
    {"text": "## Description\n\n| Related | x |\n|---|---|\n| Related | y |\n| Related | z |\n\n**Effort:** L\n**Effort:** M\n"},
    {"Type": "Task/Bug"}, {"Status": "in-progress"}, {"Component": "till"}, {"Created": "some day"},
    {"drop": ("Classification", "Labels", "Allowed Models")}, {"Labels": "", "Allowed_Models": ""},
    {"Depends_On": "the printer, TASK-002"}, {"extra": "| Team | north |\n"},
])
def test_what_is_only_unusual_goes_along(board, more):
    board.ticket(2)
    if "Status" in more:
        board.write("in-progress/TASK-001-P2-x.md", document(1, **more))
    else:
        board.ticket(1, **more)
    board.commit()
    before = board.run("read", "1")

    board.moved()

    after = board.run("read", "1")
    assert after.pop("revision")
    assert after == before


@pytest.mark.parametrize("more,name", [
    ({"Type": "Task/Bug"}, "the first word of a type like Task/Bug"),
    ({"Component": "till"}, "an older name of a component"),
    ({"drop": ("Classification",)}, "a default for an optional row that is missing or empty"),
    ({"Labels": ""}, "a default for an optional row that is missing or empty"),
])
def test_what_differs_has_a_name_and_a_count(board, more, name):
    board.ticket(1, **more)
    board.ticket(2)
    board.commit()

    assert board.move()["differences"] == {name: 1}


def test_line_ends_and_another_spelling_of_a_status(board):
    board.write("in-progress/TASK-001-P2-x.md", document(1, Status="in-progress").replace("\n", "\r\n"))
    board.ticket(2)
    board.commit()

    assert board.moved()["differences"] == {
        "line ends that became \\n": 1, "another spelling of a status": 1,
    }
    assert "\r" not in board.run("read", "1")["body"]


def test_the_same_link_twice(board):
    _content, link = board.detail(1)
    board.ticket(1, text=f"{link}\n\n{link}\n")
    board.commit()

    assert board.moved()["detail_texts"] == 1


@pytest.mark.parametrize("where", ["above", "below", "further"])
@pytest.mark.parametrize("first,other", [("TASK-002", "None"), ("None", "TASK-002")])
def test_another_copy_of_the_table_is_told_and_does_not_stop_it(board, where, first, other):
    copy = _table(other)
    text = {
        "above": f"{copy}\n## Description\n\nText.\n",
        "below": f"## Description\n\n{copy}\nText.\n",
        "further": f"## Description\n\nText.\n\n## Old\n\n{copy}",
    }[where]
    board.ticket(1, Depends_On=first, text=text)
    board.ticket(2)
    board.commit()
    told = [{"ticket_id": "TASK-001", "field": "Depends On", "counts": first, "other": other}]

    assert board.move()["copies"] == told
    assert board.moved()["copies"] == told
    assert board.run("read", "1")["depends_on"] == ([] if first == "None" else [first])
    assert copy in board.run("read", "1")["body"]


@pytest.mark.parametrize("rows", [("TASK-002", "None"), ("None", "TASK-002")])
def test_a_copy_that_says_two_things_is_told_too(board, rows):
    table = "| Field | Value |\n|---|---|\n| Ticket | TASK-001 |\n" + "".join(f"| Related | {row} |\n" for row in rows)
    board.ticket(1, text=f"## Description\n\n{table}\nText.\n")
    board.ticket(2)
    board.commit()

    assert [(c["field"], c["counts"], c["other"]) for c in board.moved()["copies"]] == [("Related", "None", "TASK-002")]


@pytest.mark.parametrize("rows,told", [
    ("| Related | TASK-002 |  \n| Related | None |\n", [("Related", "TASK-002")]),
    ("  | Related | TASK-002 |\n| Related | None |\n", [("Related", "TASK-002")]),
    ("| Related | TASK-002 |\n| Ticket | |\n", [("Related", "TASK-002"), ("Ticket", "")]),
    ("| Related | TASK-002 |\n| Ticket | TASK-002 |\n", [("Related", "TASK-002"), ("Ticket", "TASK-002")]),
    ("| Labels | |\n", [("Labels", "")]),
])
@pytest.mark.parametrize("where", ["## Description\n\n{}\nText.\n", "{}\n## Description\n\nText.\n"])
def test_a_further_table_however_it_is_written(board, rows, told, where):
    board.ticket(1, text=where.format("| Field | Value |\n|---|---|\n| Ticket | TASK-001 |\n" + rows))
    board.ticket(2)
    board.commit()

    assert [(c["field"], c["other"]) for c in board.moved()["copies"]] == told


def test_a_later_table_of_a_detail_text_may_name_other_tickets(board):
    board.ticket(1)
    board.detail(1, "| Ticket | What |\n|---|---|\n| TASK-001-A | x |\n")
    board.commit()

    assert board.moved()["detail_texts"] == 1


def test_a_further_key_in_a_list_of_members_is_named(board):
    _epic(board)
    board.members(2, "TASK-002", note="after the summer")
    board.commit()

    answer = board.moved()
    assert answer["left_out"] == ["chunks/TASK-002.json: the key 'note'"]
    assert answer["differences"] == {"a further key in a list of members, which is left out": 1}


def test_a_heading_with_another_title_and_the_order_of_what_is_told(board):
    board.ticket(1, heading="Else", text=_table("TASK-002") + "\n## Description\n\nText.\n")
    board.ticket(2, Title="a \\| b", heading="a \\| b")
    board.commit()

    assert [(c["field"], c["counts"], c["other"]) for c in board.move()["copies"]] == [
        ("Depends On", "None", "TASK-002"), ("heading", "Ticket 1", "Else"),
    ]


# ---------------------------------------------------------------------- the commit


@pytest.mark.parametrize("name", ["chunks/TASK-002.json", "_history/002.md", "todo/TASK-003-P2-a-ticket.md"])
def test_a_file_that_git_ignores(board, name):
    _epic(board)
    board.ticket(3)
    board.members(2, "TASK-003")
    board.detail(2)
    board.commit()
    git(board.root, "rm", "--quiet", "--cached", f"tasks/{name}")
    (board.root / ".gitignore").write_text(f"/tasks/{name}\n")
    git(board.root, "add", ".gitignore")
    git(board.root, "commit", "--quiet", "-m", "ignored")

    assert git(board.root, "status", "--porcelain") == ""
    assert f"{name}: is not in the commit, as Git ignores it" in board.problems()


def test_a_ticket_that_a_sparse_checkout_hides(full):
    git(full.root, "sparse-checkout", "set", "--no-cone", "/*", "!/tasks/future/")

    assert git(full.root, "status", "--porcelain") == ""
    found = full.problems()
    assert "future/TASK-003-P3-a-ticket.md: is in the commit and not in the folder" in found
    git(full.root, "sparse-checkout", "disable")
    assert full.moved()["tickets"] == 7


@pytest.mark.parametrize("mark", ["--assume-unchanged", "--skip-worktree"])
def test_a_change_that_git_was_told_not_to_see(full, mark):
    name = "future/TASK-003-P3-a-ticket.md"
    git(full.root, "update-index", mark, f"tasks/{name}")
    full.write(name, (full.folder / name).read_text().replace("Text.", "Other."))

    assert git(full.root, "status", "--porcelain") == ""
    assert f"{name}: has another content than in the commit" in full.problems()


def test_a_hidden_change_of_the_index(full):
    git(full.root, "update-index", "--assume-unchanged", "tasks/INDEX.md")
    full.write("INDEX.md", (full.folder / "INDEX.md").read_text() + "\nMine.\n")

    assert "INDEX.md: has another content than in the commit" in full.problems()
    assert "INDEX.md: has another content" in full.home.refusal("project", "init", "shop")


def test_line_ends_that_git_changes_are_no_difference(full):
    git(full.root, "config", "core.autocrlf", "true")
    (full.folder / "future/TASK-003-P3-a-ticket.md").unlink()
    git(full.root, "checkout", "--", "tasks")
    assert b"\r\n" in (full.folder / "future/TASK-003-P3-a-ticket.md").read_bytes()

    answer = full.moved()
    assert answer["commit"] == git(full.root, "rev-parse", "HEAD").strip()


# ---------------------------------------------------------------------- names that begin with an id


def test_a_file_beside_a_ticket_does_not_hide_it(board):
    """In a folder that is searched before the ticket's and in one after it."""
    board.ticket(1, Status="In Progress")
    for folder in ("todo", "future"):
        board.write(f"{folder}/TASK-001-notes.txt", "x")
        board.write(f"{folder}/TASK-001-drafts/x.txt", "x")
        board.write(f"{folder}/TASK-002-notes.txt", "x")
    board.commit()

    assert board.run("read", "1")["title"] == "Ticket 1"
    assert board.run("update", "1", "--priority", "P0")["priority"] == "P0"
    assert board.run("create", "--title", "Second", *NEW)["id"] == "TASK-002"
    assert board.run("read", "2")["title"] == "Second"
    answer = board.moved()
    assert {"todo/TASK-001-drafts/", "todo/TASK-001-notes.txt", "future/TASK-002-notes.txt"} < set(answer["left_out"])
    assert board.run("read", "1")["title"] == "Ticket 1"


@pytest.mark.parametrize("spelled", ["TASK-0001", "TASK-1", "TASK-001-P2"])
def test_only_the_id_itself_is_found_in_both_stores(board, spelled):
    board.ticket(1)
    board.commit()

    for _store in ("files", "database"):
        code, answer = board.home.run("read", spelled, at=board.root)
        assert code == 2 and "not found" in answer["error"]
        if _store == "files":
            board.moved()


def test_a_reader_by_id_that_finds_another_ticket_is_noticed(full, monkeypatch):
    from sessionbay_tasks.files_backend import FilesBackend

    read = FilesBackend.read
    monkeypatch.setattr(FilesBackend, "read", lambda self, name: read(self, "TASK-001" if name == "TASK-003" else name))

    assert "TASK-003: read by its id it is another ticket than future/" in full.problems()


def test_nothing_is_read_through_a_link(board, tmp_path):
    board.ticket(1)
    (tmp_path / "outside.md").write_text(document(2))
    os.symlink(tmp_path / "outside.md", board.folder / file_of(2))
    board.commit()

    assert f"{file_of(2)}: cannot be read" in board.problems()
