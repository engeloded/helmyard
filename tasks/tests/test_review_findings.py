"""What a review of the engine found."""

from __future__ import annotations

import io
import json
import subprocess
from pathlib import Path

import pytest

from sessionbay_tasks import cli
from sessionbay_tasks.errors import BoardError, MergeInProgressError, TaskCoreError
from sessionbay_tasks.index_file import build_row
from sessionbay_tasks.model import Priority
from sessionbay_tasks.settings import FilesSettings
from sessionbay_tasks.ticket_file import author_text, render
from tests.support import IDS, PROJECT, files_backend, git, make_ticket, use_opened, write_ticket_file
from tests.support_projects import NEW, home, shop  # noqa: F401  (fixtures)


def new(title: str = "Mine", body: str = "", *, number: int = 0, **more):
    return make_ticket(number, title=title, body=body, **more)


def refusal(capsys, *args: str) -> str:
    assert cli.main(["--json", *args]) == cli.EXIT_ERROR
    return json.loads(capsys.readouterr().out)["error"]


def tool(board, name: str, args: dict) -> dict:
    pytest.importorskip("mcp")
    from sessionbay_tasks.mcp_server import TaskTools

    return json.loads(TaskTools(board.project, lambda: board).call(name, args)[0].text)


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


# ---------------------------------------------------------------------- dependencies


def add(board, **more) -> str:
    return board.create_next(new(**more)).id


def test_a_bad_dependency_elsewhere_stops_no_change_and_can_be_repaired(opened, tmp_path, checkout):
    folder = tmp_path / "files"
    write_ticket_file(folder, make_ticket(1, depends_on=("DEMO-099", "soon")))
    write_ticket_file(folder, make_ticket(2, depends_on=("DEMO-098",)))
    write_ticket_file(folder, make_ticket(3))
    board = opened(folder, checkout=checkout)
    board.update("DEMO-003", priority=Priority.P0, depends_on=("DEMO-001",))
    board.update("DEMO-001", priority=Priority.P1)
    assert board.read("DEMO-001").depends_on == ("DEMO-099", "soon")
    assert any("DEMO-098" in error for error in board.validate()["errors"])
    board.update("DEMO-001", depends_on=("DEMO-099", "DEMO-002"))  # what it had may stay
    board.update("DEMO-001", depends_on=("DEMO-002",))
    board.update("DEMO-002", depends_on=())
    assert not any("DEMO-09" in error for error in board.validate()["errors"])


def test_an_old_cycle_stops_only_what_would_add_to_it(opened, tmp_path, checkout):
    folder = tmp_path / "files"
    write_ticket_file(folder, make_ticket(1, depends_on=("DEMO-002",)))
    write_ticket_file(folder, make_ticket(2, depends_on=("DEMO-001",)))
    write_ticket_file(folder, make_ticket(3))
    board = opened(folder, checkout=checkout)
    board.update("DEMO-001", priority=Priority.P0)
    board.update("DEMO-003", depends_on=("DEMO-001",))
    with pytest.raises(ValueError, match="cycle"):
        board.update("DEMO-002", depends_on=("DEMO-001", "DEMO-003"))
    board.update("DEMO-002", depends_on=())


def test_a_long_chain_is_checked(opened, tmp_path, checkout):
    folder = tmp_path / "files"
    for number in range(1, 1201):
        write_ticket_file(folder, make_ticket(number, depends_on=(IDS.format(number - 1),) if number > 1 else ()))
    write_ticket_file(folder, make_ticket(1201))
    board = opened(folder, checkout=checkout)
    board.update("DEMO-1201", depends_on=("DEMO-1200",))
    with pytest.raises(ValueError, match="cycle"):
        board.update("DEMO-001", depends_on=("DEMO-1201",))


def test_the_front_doors_refuse_a_bad_dependency(board, monkeypatch, capsys):
    use_opened(monkeypatch, board)
    add(board)
    wanted = ("--type", "Task", "--priority", "P2", "--component", "Testing", "--effort", "S", "--labels", "release:v1")
    for given, said in (
        ("DEMO-099", "unknown dependency"), ("soon", "invalid dependency id"), ("7", "invalid dependency id"),
        ("DEMO-002", "unknown dependency"),  # the number that it would get itself
    ):
        assert said in refusal(capsys, "create", "--title", "x", *wanted, "--depends-on", given)
        given_to_tool = {"title": "x", "type": "Task", "priority": "P2", "component": "Testing", "effort": "S",
                         "labels": ["release:v1"], "depends_on": [given]}
        assert said in tool(board, "task_create", given_to_tool)["error"]
    assert len(board.list()) == 1
    assert cli.main(["--json", "create", "--title", "x", *wanted, "--depends-on", "demo-1"]) == cli.EXIT_ERROR
    capsys.readouterr()
    assert cli.main(["--json", "create", "--title", "x", *wanted, "--depends-on", "demo-001"]) == cli.EXIT_OK
    assert board.read("2").depends_on == ("DEMO-001",)


def test_a_dependency_keeps_its_note(board, monkeypatch, capsys):
    use_opened(monkeypatch, board)
    add(board)
    wanted = ("--type", "Task", "--priority", "P2", "--component", "Testing", "--effort", "S", "--labels", "release:v1")
    assert cli.main(["--json", "create", "--title", "x", *wanted, "--depends-on", "demo-001 (the page)"]) == cli.EXIT_OK
    capsys.readouterr()
    assert board.read("2").depends_on == ("DEMO-001 (the page)",)
    board.update("2", depends_on=("DEMO-001 (the whole page)",))
    assert board.read("2").depends_on == ("DEMO-001 (the whole page)",)
    for given, said in (
        (("DEMO-001", "DEMO-001 (again)"), "duplicate"), (("DEMO-001 (open",), "invalid"), (("DEMO-099 (gone)",), "unknown"),
    ):
        with pytest.raises(ValueError, match=said):
            board.update("2", depends_on=given)
    with pytest.raises(ValueError, match="cycle"):
        board.update("1", depends_on=("DEMO-002 (round)",))


# ---------------------------------------------------------------------- the text alone


def test_what_task_read_gives_can_be_written_back(board):
    made = add(board, body="Words")
    read = tool(board, "task_read", {"ticket_id": made})["data"]
    assert read["text"] == "## Description\n\nWords" and "body" not in read and "text_editable" not in read
    for _again in range(2):
        assert tool(board, "task_update", {"ticket_id": made, "body": read["text"] + " more"})["ok"]
    assert author_text(IDS, board.read(made))[0] == "## Description\n\nWords more"


def test_a_whole_document_is_no_text(board, monkeypatch, capsys):
    use_opened(monkeypatch, board)
    made = add(board, body="Words")
    document = board.read(made).body
    said = "begins like a whole ticket file"
    assert said in refusal(capsys, "update", made, "--body", document)
    assert said in refusal(capsys, "update", made, "--body", document.partition("\n")[2])
    assert said in tool(board, "task_update", {"ticket_id": made, "body": document})["error"]
    new_one = ("--type", "Task", "--priority", "P2", "--component", "Testing", "--effort", "S", "--labels", "release:v1")
    assert said in refusal(capsys, "create", "--title", "x", *new_one, "--body", document)
    assert board.read(made).body == document and len(board.list()) == 1


@pytest.mark.parametrize("line, stays", [("# DEMO-099: Another", True), ("# DEMO-002: x", False)])
def test_every_way_in_has_one_rule_for_the_first_line(board, monkeypatch, capsys, line, stays):
    """Of this ticket's own heading, which a new one gets anyway, and of every other one."""
    use_opened(monkeypatch, board)
    add(board, body="Words")
    text = f"{line}\n\nMore"
    fields = {"title": "x", "type": "Task", "priority": "P2", "component": "Testing", "effort": "S", "labels": ["release:v1"]}

    def by_json(given: dict) -> None:
        monkeypatch.setattr("sys.stdin", io.StringIO(json.dumps(given)))
        assert cli.main(["--json", "create-from", "-"]) == cli.EXIT_OK, capsys.readouterr().out

    def by_plan(operation: dict) -> None:
        plan = {"operations": [operation]}
        seen = board.restructure(plan)
        assert seen["ok"], seen
        board.restructure(plan, apply=True, expect=seen["expect"])

    by_json({**fields, "body": text})
    for change in (
        lambda: None,
        lambda: board.update("2", body=text),
        lambda: by_plan({"op": "change", "tickets": ["2"], "set": {"body": text}}),
    ):
        change()
        found = author_text(IDS, board.read("2"))[0]
        assert found == f"## Description\n\n{text if stays else 'More'}"
        board.update("2", body="Between")
    by_plan({"op": "split", "ticket": "1", "original": "keep", "parts": [{"title": "x", "body": text.replace("002", "003")}]})
    assert author_text(IDS, board.read("3"))[0] == f"## Description\n\n{text if stays else 'More'}"
    assert board.validate()["errors"] == []


def test_bold_fields_at_the_start_of_a_text_are_refused(board, monkeypatch, capsys):
    use_opened(monkeypatch, board)
    made = add(board)
    before = board.read(made)
    text = "**Priority:** P0\n\n## Notes\n\nx\n\n## Description\n\ny"
    said = "'**Priority:**' above its first section"
    assert said in refusal(capsys, "update", made, "--body", text)
    assert said in tool(board, "task_update", {"ticket_id": made, "body": text})["error"]
    new_one = ("--type", "Task", "--priority", "P2", "--component", "Testing", "--effort", "S", "--labels", "release:v1")
    assert said in refusal(capsys, "create", "--title", "x", *new_one, "--body", text)
    assert board.read(made) == before and len(board.list()) == 1
    assert cli.main(["--json", "update", made, "--body", "## Description\n\n**Priority:** P0"]) == cli.EXIT_OK


# ---------------------------------------------------------------------- the index


def test_only_the_own_row_of_the_index_goes(tmp_path, checkout):
    folder = tmp_path / "files"
    for number in (1, 2):
        write_ticket_file(folder, make_ticket(number))
    backend = files_backend(folder, checkout=checkout)
    others = [
        "Read [DEMO-001] first, and see [DEMO-001](todo/x.md).",
        "| [DEMO-002](todo/b.md) | Task | P2 | Testing | Waits for [DEMO-001] | M | [DEMO-001](todo/a.md) |",
        "| Release | [DEMO-001](todo/a.md) |",
    ]
    example = ["```", "| [DEMO-001](todo/a.md) | Task | P2 | Testing | Test ticket | M | None |", "```"]
    index = folder / "INDEX.md"
    index.write_text("\n".join([
        "## In Progress", "", "| Ticket | Type | Pri | Component | Title | Effort | Depends On |",
        "|---|---|---|---|---|---|---|", build_row(backend.read("1")), "", *others, "", *example, "",
    ]))
    backend.update("1", priority=Priority.P0)
    lines = index.read_text().splitlines()
    assert all(line in lines for line in [*others, *example])
    assert sum(line.startswith("| [DEMO-001](todo/DEMO-001-P0") for line in lines) == 1


# ---------------------------------------------------------------------- links


@pytest.mark.parametrize("linked", ["INDEX.md", "todo/notes.md", "chunks/DEMO-001.json", "_history/001.md"])
def test_no_write_goes_through_a_link(tmp_path, checkout, linked):
    folder = tmp_path / "files"
    write_ticket_file(folder, make_ticket(1))
    outside = tmp_path / "outside"
    outside.write_text("## In Progress\n\n| a |\n|---|\n")
    link = folder / linked
    link.parent.mkdir(exist_ok=True)
    link.symlink_to(outside)
    backend = files_backend(folder, checkout=checkout)
    writes = (
        lambda: backend.create_next(new()), lambda: backend.update("1", priority=Priority.P0),
        lambda: backend.archive("1"), backend.make_board,
    )
    for write in writes:
        with pytest.raises(BoardError, match="is a link"):
            write()
    assert outside.read_text().startswith("## In Progress\n\n| a |") and link.is_symlink()


def test_every_link_that_blocks_a_write_is_reported(home, shop, tmp_path):
    home.data_of("project", "add", "shop", "--root", shop)
    home.data_of("create", "--title", "x", *NEW, at=shop)
    folder, outside = shop / "tasks", tmp_path / "outside"
    outside.write_text((folder / "INDEX.md").read_text())
    links = [folder / "INDEX.md", folder / "_history/001.md", folder / "chunks/notes/deep"]
    links[0].unlink()
    for link in links:
        link.parent.mkdir(parents=True, exist_ok=True)
        link.symlink_to(outside)
    git(shop, "add", "-A")
    git(shop, "commit", "--quiet", "-m", "links")
    told = home.run("validate", at=shop)[1]["data"]["errors"]
    code, checked = home.run("project", "check", "shop")
    assert code == cli.EXIT_ERROR
    for link in links:
        assert sum(f"{link} is a link" in error for error in told) == 1
        assert sum(f"{link} is a link" in error for error in checked["data"]["shop"]) == 1


def test_a_linked_detail_text_is_not_shown(tmp_path, checkout):
    folder = tmp_path / "files"
    write_ticket_file(folder, make_ticket(1))
    (tmp_path / "outside").write_text("# DEMO-001: x\n\n| Ticket | DEMO-001 |\n")
    (folder / "_history").mkdir()
    (folder / "_history/001.md").symlink_to(tmp_path / "outside")
    with pytest.raises(TaskCoreError, match="unreadable"):
        files_backend(folder, checkout=checkout).history("1")


# ---------------------------------------------------------------------- unfinished work in Git


def history_of(repo: Path) -> None:
    """Two branches that change one file in different ways, checked out is ``trunk``."""
    for words in ("one", "two"):
        (repo / "code.txt").write_text(words)
        git(repo, "add", "code.txt")
        git(repo, "commit", "--quiet", "-m", words)
    git(repo, "checkout", "--quiet", "-b", "side", "HEAD~1")
    (repo / "code.txt").write_text("three")
    git(repo, "commit", "--quiet", "-am", "three")
    git(repo, "checkout", "--quiet", "trunk")


def resolved(repo: Path, *command: str) -> None:
    """Stops with a conflict, which is then resolved and staged, so that only the step itself is open."""
    subprocess.run(["git", "-C", str(repo), *command], check=False, capture_output=True)
    (repo / "code.txt").write_text("resolved")
    git(repo, "add", "code.txt")


STATES = {
    "merge": lambda repo: resolved(repo, "merge", "side"),
    "cherry-pick": lambda repo: resolved(repo, "cherry-pick", "side"),
    "revert": lambda repo: resolved(repo, "revert", "--no-edit", "HEAD~1"),
    "rebase": lambda repo: resolved(repo, "rebase", "side"),
    "bisect": lambda repo: git(repo, "bisect", "start", "HEAD", "HEAD~1"),
}


@pytest.mark.parametrize("state", STATES)
def test_no_ticket_goes_into_unfinished_work(checkout, state):
    # Any branch, as a rebase and a bisect are on none.
    backend = files_backend(checkout / "docs/tasks", checkout=checkout, files=FilesSettings(folder="docs/tasks"))
    backend.make_board()
    backend.create_next(new())
    history_of(checkout)
    STATES[state](checkout)
    before = (git(checkout, "rev-parse", "HEAD"), git(checkout, "status", "--porcelain"))
    for write in (lambda: backend.create_next(new()), lambda: backend.update("1", priority=Priority.P0)):
        with pytest.raises(MergeInProgressError, match=f"git {state}"):
            write()
    assert (git(checkout, "rev-parse", "HEAD"), git(checkout, "status", "--porcelain")) == before
