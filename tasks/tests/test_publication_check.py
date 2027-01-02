"""The check has to find what is planted, or it proves nothing."""

from __future__ import annotations

import ast
import json
import re
from pathlib import Path

import pytest

from sessionbay_tasks import publication_check
from tests.support_publish import home, published, run_git, shop  # noqa: F401  (fixtures)


@pytest.fixture()
def exported(published, tmp_path):  # noqa: F811
    """A board with an Epic, odd titles and an export of it."""
    one = published.ticket("a | b \\ c", labels=("x",))
    two = published.ticket("Two", depends_on=(one.id,))
    published.open().create_chunk([one.id, two.id], "All", component=one.component)
    with published.open().publication_write() as tx:
        tx.execute("INSERT INTO ticket_details (ticket_id, text) VALUES (?, ?)", (one.id, "Long."))
    published.folder = tmp_path / "out"
    published.home.data_of("--project", "shop", "export", published.folder)
    published.one = one
    return published


def check(board) -> tuple[int, list[str]]:
    code, answer = board.home.run("--project", "shop", "publish", "--verify", board.folder)
    return code, answer["data"]["differences"]


def test_an_export_is_the_board(exported):
    assert check(exported) == (0, [])


def _json(name: str, **changes):
    def plant(board) -> str:
        path = board.folder / name.format(id=board.one.id)
        path.write_text(json.dumps({**json.loads(path.read_text()), **changes}))
        return next(iter(changes))
    return plant


def _text(name: str, old: str, new: str, told: str):
    def plant(board) -> str:
        number = str(int(board.one.id.rpartition("-")[2])).zfill(len(board.one.id.rpartition("-")[2]))
        path = board.folder / name.format(id=board.one.id, number=number)
        text = path.read_text()
        assert old in text
        path.write_text(text.replace(old, new, 1))
        return told
    return plant


def _gone(board) -> str:
    (board.folder / f"json/{board.one.id}.json").unlink()
    return "is missing"


def _stray(board) -> str:
    (board.folder / "tickets/SHOP-999.md").write_text("x")
    return "belongs to no ticket"


def _no_row(board) -> str:
    path = board.folder / "INDEX.md"
    path.write_text("".join(line for line in path.read_text().splitlines(True) if f"| [{board.one.id}]" not in line))
    return "has 0 rows"


def _row(line: str, told: str):
    def plant(board) -> str:
        path = board.folder / "INDEX.md"
        path.write_text(path.read_text() + line.replace("{id}", board.one.id) + "\n")
        return told
    return plant


def _below(line: str, told: str):
    """Right below the ticket's own row, where it is part of the table."""
    def plant(board) -> str:
        path = board.folder / "INDEX.md"
        row = next(one for one in path.read_text().split("\n") if f"[{board.one.id}]" in one)
        more = line.replace("{row}", row).replace("{bare}", row.strip("| ")).replace("{id}", board.one.id)
        path.write_text(path.read_text().replace(row, f"{row}\n{more}"))
        return told
    return plant


def _all_lines(before: str, told: str | None):
    """Before each line of the tables."""
    def plant(board) -> str | None:
        path = board.folder / "INDEX.md"
        path.write_text(re.sub(r"^\|", f"{before}|", path.read_text(), flags=re.MULTILINE))
        return told
    return plant


def _head(line: str, told: str):
    """In place of the line below the head of the first table."""
    def plant(board) -> str:
        path = board.folder / "INDEX.md"
        old = next(one for one in path.read_text().split("\n") if one.startswith("|---"))
        path.write_text(path.read_text().replace(old, line.replace("{line}", old), 1))
        return told
    return plant


@pytest.mark.parametrize("plant", [
    _json("json/{id}.json", priority="P0"), _json("json/{id}.json", labels=[]), _json("json/{id}.json", revision=9),
    _json("json/{id}.json", document_sha256="0"), _json("json/{id}.json", detail_sha256=None),
    _json("json/{id}.json", more=1), _json("board.json", change=0), _json("board.json", settings={}),
    _text("tickets/{id}.md", "\n", "\n\n", "has another text"),
    _text("_history/{number}.md", "Long.", "Short.", "has another text"),
    _text("INDEX.md", "| P2 |", "| P1 |", "priority is"),
    _text("INDEX.md", "](tickets/", "](ticket/", "link is"),
    _text("INDEX.md", "a \\| b", "a b", "title is"),
    _gone, _stray, _no_row, _row("|[{id}](tickets/{id}.md)|Task|P2|x|y|S|None|", "outside of the tables"),
    _row("| [oops", "outside of the tables"), _below("| SHOP-001 | Task |", "names no ticket"),
    _below("| [oops", "names no ticket"), _below("|", "names no ticket"),
    _below("{row}", "has 2 rows"), _below("{bare}", "has 2 rows"), _below("{row}\n|---|---|", "has 2 rows"),
    _below("{row} more", "has 2 rows"), _below("| [{id}](x)", "has 2 rows"), _below("words", "names no ticket"),
    _text("INDEX.md", "| None |", "| None | more", "has 8 cells"),
    _text("INDEX.md", "| Ticket | Type |", "| Type | Ticket |", "another head"),
    _text("INDEX.md", "## Active", "## Actives", "'Active' is missing"),
    _all_lines("    ", "another head"), _all_lines("\t", "another head"), _all_lines("   ", None),
    _text("INDEX.md", "## Active", "```\n## Active", "outside of the tables"), _below("    {row}", "outside of the tables"),
    _text("INDEX.md", "## Active", "<!--\n## Active", "outside of the tables"),
    _head("|---|---|", "another head"), _head("{line}\n", "has 0 rows"), _head("{line}\n## Active", "has 0 rows"),
])
def test_what_is_planted_is_named(exported, plant):
    told = plant(exported)
    code, found = check(exported)
    if told is None:
        assert (code, found) == (0, [])
        return
    assert code == 1 and any(told in line for line in found), found


def test_the_repository_is_compared(exported):
    exported.on()
    code, answer = exported.home.run("--project", "shop", "publish", "--verify")
    assert (code, answer["data"]["ok"]) == (0, True), answer
    assert not list(exported.cache.parent.glob("look-*"))
    exported.foreign()
    found = exported.differences(exported.home.folder / "check")
    assert len(found) == 1 and "was confirmed last" in found[0]


@pytest.mark.parametrize("command", ["ls-remote", "cat-file"])
def test_a_write_meanwhile_is_told_as_a_difference(exported, command):
    exported.on()
    exported.git.before[command] = lambda: exported.ticket("Late")
    found = exported.differences(exported.home.folder / "check")
    assert found == ["the board has changed meanwhile: run it again"]


def test_a_write_while_an_export_is_compared(exported, monkeypatch):
    real = publication_check._differences
    monkeypatch.setattr(publication_check, "_differences", lambda *args: [*real(*args), *([exported.ticket("Late")] and [])])
    assert check(exported) == (1, ["the board has changed meanwhile: run it again"])


def test_the_check_looks_at_the_right_branch(exported, tmp_path, monkeypatch):
    exported.on()
    there = exported.tip()
    run_git(exported.remote, "branch", "real", "main")
    run_git(exported.remote, "symbolic-ref", "refs/heads/main", "refs/heads/real")
    assert "only points to" in exported.differences(tmp_path / "one")[0]
    run_git(exported.remote, "symbolic-ref", "HEAD", "refs/heads/real")

    other = tmp_path / "other.git"
    run_git(exported.remote, "clone", "-q", "--bare", str(exported.remote), str(other))
    run_git(other, "update-ref", "--no-deref", "refs/heads/main", there)
    (tmp_path / "gitconfig").write_text(f'[url "{other}"]\n insteadOf = {exported.remote}\n')
    monkeypatch.setenv("GIT_CONFIG_GLOBAL", str(tmp_path / "gitconfig"))
    code, answer = exported.home.run("--project", "shop", "publish", "--verify")
    assert code == 1 and "changes this address" in answer["error"]


def test_a_repository_inside_the_repository(exported, tmp_path):
    exported.on()

    def link(path: str) -> str:
        run_git(exported.remote, "fast-import", "--quiet", "--force", input=(
            "commit refs/heads/main\ncommitter a <a> 1700000000 +0000\ndata 1\nx\n"
            f"from {exported.tip()}\nM 160000 {exported.tip()} {path}\n"
        ))
        return exported.tip()

    assert exported.publish(onto=link("beside"))[0] == 0
    assert exported.differences(tmp_path / "one") == []
    link("tickets/SHOP-999.md")
    assert "tickets/SHOP-999.md is no ordinary file" in exported.differences(tmp_path / "two")


#: What makes the files, and reads tickets.
JUDGED = {"export", "index_file", "ticket_file", "sqlite_backend", "publishing", "publication_state", "model", "corpus"}


def uses_what_it_judges(source: str) -> set[str]:
    names = set(re.findall(r"\w+", " ".join(
        ast.unparse(node) for node in ast.walk(ast.parse(source)) if isinstance(node, (ast.Import, ast.ImportFrom))
    )))
    return names & JUDGED


def test_the_check_uses_nothing_that_it_judges():
    source = Path(publication_check.__file__).read_text(encoding="utf-8")
    assert uses_what_it_judges(source) == set()
    assert uses_what_it_judges(f"{source}\nfrom sessionbay_tasks import export\n") == {"export"}
