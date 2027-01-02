"""A restructuring of a board of files: the files that it writes, and that no crash leaves a half."""

from __future__ import annotations

import json
import shutil
import threading
from pathlib import Path

import pytest

from sessionbay_tasks.model import Priority
from sessionbay_tasks import git as engine_git, staged_write
from sessionbay_tasks.errors import BoardError, CommitError, DirtyTreeError, MergeInProgressError, TaskCoreError, WrongBranchError
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.settings import FilesSettings
from tests.stores import STORES, TODAY
from tests.support import demo_project, git, make_checkout
from tests.support_publish import Cut
from tests.support_restructure import (
    ACTIVE, add, change, do, everything, holds, ident, look, merge, move, names, plan, refused, split, waits,
)

OPERATIONS = (merge(7, into=5), split(8, "close", "A", "B"), move(7 - 6, to=None), change(2, set={"priority": "P0"}))


def fill(board) -> None:
    add(board, 1)
    add(board, 2)
    add(board, 5)
    add(board, 7, 2)
    add(board, 8, 7)
    add(board, 20, members=(1,))


@pytest.fixture()
def files(tmp_path):
    board = STORES["files"].make(tmp_path / "board")
    fill(board)
    return board


def tree(board) -> dict[str, str]:
    """All files of the board, and nothing that a write may have left."""
    folder = board.project.tasks_dir
    return {path.relative_to(folder).as_posix(): path.read_text() for path in sorted(folder.rglob("*")) if path.is_file()}


def left_over(board) -> list[str]:
    return [path.name for path in engine_git.git_dir(board.project.root).glob("taskctl-*")]


def status(board) -> str:
    return git(board.project.root, "status", "--porcelain")


def again(board) -> FilesBackend:
    return STORES["files"].again(board)


# ---------------------------------------------------------------------- the files


def test_what_is_written_and_committed(files):
    add(files, 9, 7, title="A name of many words that is long")
    before = tree(files)
    head = git(files.project.root, "rev-parse", "HEAD").strip()
    answer = do(files, *OPERATIONS)
    after = tree(files)
    assert answer["commit_before"] == head
    assert set(before) - set(after) == {
        "chunks/DEMO-020.json", "todo/DEMO-002-P2-ticket-2.md", "todo/DEMO-007-P2-ticket-7.md",
        "todo/DEMO-008-P2-ticket-8.md",
    }
    assert set(after) - set(before) == {
        "archived/DEMO-007-P2-ticket-7.md", "archived/DEMO-008-P2-ticket-8.md", "todo/DEMO-002-P0-ticket-2.md",
        "todo/DEMO-021-P2-a.md", "todo/DEMO-022-P2-b.md",
    }
    assert status(files) == "" and left_over(files) == []
    assert git(files.project.root, "log", "-1", "--pretty=%s").strip() == (
        "docs(tasks): restructure DEMO-001, DEMO-002, DEMO-005, DEMO-007, DEMO-008 and 4 more"
    )
    changed = {line.partition("docs/tasks/")[2] for line in git(
        files.project.root, "show", "--pretty=", "--name-only", "--no-renames", "HEAD").splitlines()}
    assert changed == {name for name in {*before, *after} if before.get(name) != after.get(name)}


def test_only_rows_of_the_index_change(files):
    index = files.project.tasks_dir / "INDEX.md"
    text = index.read_text() + "\nSee [DEMO-007](todo/DEMO-007-P2-ticket-7.md) for more.\n"
    index.write_text(text)
    git(files.project.root, "commit", "-qam", "words")
    do(files, merge(7, into=5))
    after = index.read_text()
    assert after.endswith("\nSee [DEMO-007](todo/DEMO-007-P2-ticket-7.md) for more.\n")
    assert "| [DEMO-007](archived/DEMO-007-P2-ticket-7.md) |" in after
    assert after.count("| [DEMO-007]") == after.count("| [DEMO-008]") == 1


def test_a_list_of_members_keeps_its_further_keys_and_is_not_lost_with_them(files):
    path = files.project.tasks_dir / "chunks/DEMO-020.json"
    path.write_text(json.dumps({**json.loads(path.read_text()), "note": "mine", "created_at": "2020-01-01"}))
    git(files.project.root, "commit", "-qam", "a key")
    do(files, move(2, to=20))
    assert json.loads(path.read_text()) == {
        "epic_id": ident(20), "members": list(names(1, 2)), "created_at": "2020-01-01", "note": "mine"
    }
    assert "its list has further keys, which would be lost: note" in refused(files, move(1, 2, to=None))


def test_an_index_that_would_be_wrong_refuses(files, monkeypatch):
    monkeypatch.setattr("sessionbay_tasks.index_file.with_row", lambda _ids, text, _ticket, _before, **_more: text)
    assert "INDEX.md lists archived ticket DEMO-007" in refused(files, merge(7, into=5))


@pytest.mark.parametrize("what, error", [
    ("dirty", DirtyTreeError), ("branch", WrongBranchError), ("merge", MergeInProgressError),
])
def test_what_refuses_every_write_refuses_this_one(files, what, error):
    root = files.project.root
    if what == "branch":
        git(root, "checkout", "-q", "-b", "other")
    seen = look(files, *OPERATIONS)["expect"]
    if what == "dirty":
        (root / "README.md").write_text("changed\n")
    if what == "merge":
        (root / ".git/MERGE_HEAD").write_text(git(root, "rev-parse", "HEAD"))
    with pytest.raises(error):
        files.restructure(plan(*OPERATIONS), apply=True, expect=seen)


def test_another_folder_or_branch_has_another_code(tmp_path, files):
    first = look(files, *OPERATIONS)["expect"]
    git(files.project.root, "checkout", "-q", "-b", "other")
    assert look(files, *OPERATIONS)["expect"] != first
    git(files.project.root, "checkout", "-q", "trunk")
    shutil.move(files.project.root, tmp_path / "moved")
    moved = demo_project(tmp_path / "moved")
    assert look(FilesBackend(moved.tasks_dir, moved, today=TODAY), *OPERATIONS)["expect"] != first


@pytest.mark.parametrize("what, error", [
    ("unreadable", "todo/DEMO-001-P2-ticket-1.md: cannot be read"),
    ("list", "chunks/DEMO-020.json: is no valid JSON"),
    ("twice", "DEMO-001 is the id of several files"),
    ("name", "todo/notes.md: noncanonical or unparseable task file"),
    ("elsewhere", "todo/more/DEMO-050-P2-x.md"),
    ("sparse", "todo/DEMO-001-P2-ticket-1.md: is in the commit and not in the folder"),
])
def test_a_board_that_is_not_whole_is_refused(files, what, error):
    folder, root = files.project.tasks_dir, files.project.root
    one = folder / "todo/DEMO-001-P2-ticket-1.md"
    if what == "unreadable":
        one.write_bytes(b"\xff\xfe")
    elif what == "list":
        (folder / "chunks/DEMO-020.json").write_text("{")
    elif what == "twice":
        (folder / "todo/DEMO-001-P2-second.md").write_text(one.read_text())
    elif what == "name":
        (folder / "todo/notes.md").write_text("words")
    elif what == "elsewhere":
        (folder / "todo/more").mkdir()
        (folder / "todo/more/DEMO-050-P2-x.md").write_text(one.read_text())
    else:
        git(root, "update-index", "--skip-worktree", "docs/tasks/todo/DEMO-001-P2-ticket-1.md")
        one.unlink()
    answer = files.restructure(plan(change(5, set={"priority": "P0"})))
    assert any(error in problem for problem in answer["problems"]), answer["problems"]
    assert answer["expect"] is None


# ---------------------------------------------------------------------- cut off


class Steps:
    """Counts what is done to the disk, and stops at one step: as a crash, or as an error."""

    def __init__(self, monkeypatch, at: int | None, kind: type[BaseException]) -> None:
        self.at, self.kind, self.count = at, kind, 0
        for module, name in (
            (staged_write, "_write"), (staged_write, "_sync"), (staged_write.os, "replace"), (staged_write.os, "rename"),
            (staged_write.shutil, "rmtree"), (engine_git, "commit"),
        ):
            monkeypatch.setattr(module, name, self._counted(name, getattr(module, name)))

    def _counted(self, name, do_it):
        def counted(*args, **more):
            self.count += 1
            if self.count == self.at:
                if name == "_write":  # half of it
                    args[0].write_bytes(args[1][:len(args[1]) // 2])
                raise self.kind("cut")
            return do_it(*args, **more)

        return counted


#: The last one is the whole run.
POINTS = range(1, 50)


@pytest.fixture(scope="module")
def prepared(tmp_path_factory):
    """One board, copied for every cut, and how it is before and after."""
    folder = tmp_path_factory.mktemp("prepared")
    board = STORES["files"].make(folder / "board")
    fill(board)
    old = tree(board)
    shutil.copytree(folder / "board", folder / "copy")
    do(board, *OPERATIONS)
    return folder / "copy", old, tree(board)


def copied(prepared, tmp_path) -> FilesBackend:
    shutil.copytree(prepared[0], tmp_path / "board")
    project = demo_project(tmp_path / "board/checkout")
    return FilesBackend(project.tasks_dir, project, today=TODAY)


def restructure(board) -> dict:
    return board.restructure(plan(*OPERATIONS), apply=True, expect=look(board, *OPERATIONS)["expect"])


def test_the_points_cover_every_step(files, monkeypatch):
    steps = Steps(monkeypatch, None, Cut)
    restructure(files)
    assert steps.count + 1 == POINTS.stop - 1


@pytest.mark.parametrize("at", POINTS)
def test_a_crash_at_any_step_leaves_a_whole_board(prepared, tmp_path, at):
    _copy, old, new = prepared
    board = copied(prepared, tmp_path)
    with pytest.MonkeyPatch.context() as patch:
        Steps(patch, at, Cut)
        try:
            restructure(board)
        except Cut:
            pass
    was_ready = staged_write.READY in left_over(board)
    board = again(board)
    board.list()  # finishes it, without an error
    now = tree(board)
    assert now == new if was_ready else now in (old, new)
    assert not {engine_git.READY, engine_git.BACK} & set(left_over(board))
    if now == old:
        assert status(board) == ""
        assert restructure(board)["applied"]
    elif status(board):
        with pytest.raises(DirtyTreeError):
            board.update("5", body="x")
        git(board.project.root, "add", "-A")
        git(board.project.root, "commit", "-qm", "by hand")
    assert (tree(board), status(board)) == (new, "")
    do(board, change(1, set={"priority": "P1"}))
    assert left_over(board) == []


@pytest.mark.parametrize("at", POINTS)
def test_an_error_at_any_step_leaves_the_old_board_or_the_finished_one(prepared, tmp_path, at):
    _copy, old, new = prepared
    board = copied(prepared, tmp_path)
    with pytest.MonkeyPatch.context() as patch:
        Steps(patch, at, OSError)
        try:
            applied = restructure(board)["applied"]
        except OSError:
            applied = False
    assert (tree(board), status(board)) == (new if applied else old, "")
    assert not {engine_git.READY, engine_git.BACK} & set(left_over(board))
    assert applied or restructure(board)["applied"]


@pytest.mark.parametrize("at", range(1, 30))
def test_a_crash_on_the_way_back_after_an_error_leaves_the_old_board(prepared, tmp_path, at):
    """The commit fails, and the process ends while the files go back."""
    _copy, old, _new = prepared
    board = copied(prepared, tmp_path)
    with pytest.MonkeyPatch.context() as patch:
        undo = staged_write.undo

        def cut_undo(*args):
            Steps(patch, at, Cut)
            undo(*args)

        patch.setattr(staged_write, "undo", cut_undo)

        def no_commit(*_args):
            raise CommitError("no")

        patch.setattr(engine_git, "commit", no_commit)
        with pytest.raises((Cut, CommitError)):
            restructure(board)
    staging_only = staged_write.STAGING in left_over(board) and len(left_over(board)) == 1
    board = again(board)
    board.list()
    if tree(board) != old:  # cut before the folder was whole: as after a crash in the commit
        assert staging_only and status(board)
        return
    assert status(board) == ""


def test_a_crash_while_finishing_is_finished_by_the_next(prepared, tmp_path):
    board = copied(prepared, tmp_path)
    with pytest.MonkeyPatch.context() as patch:
        Steps(patch, 30, Cut)
        with pytest.raises(Cut):
            restructure(board)
    assert left_over(board) == [engine_git.READY]
    for at in range(1, 40, 3):
        with pytest.MonkeyPatch.context() as patch:
            Steps(patch, at, Cut)
            try:
                again(board).list()
            except Cut:
                continue
            break
    again(board).list()
    assert tree(board) == prepared[2]


@pytest.fixture()
def cut(files):
    """The board after a crash in the middle of the move."""
    def after(at: int = 30) -> FilesBackend:
        with pytest.MonkeyPatch.context() as patch:
            Steps(patch, at, Cut)
            with pytest.raises(Cut):
                restructure(files)
        assert left_over(files) == [engine_git.READY]
        return again(files)

    return after


@pytest.mark.parametrize("use", [
    lambda board: board.read("1"), lambda board: board.list(), lambda board: board.chunk_members("20"),
    lambda board: board.next_number(), lambda board: board.board_snapshot(), lambda board: board.validate(),
])
def test_every_read_finishes_first(cut, use):
    board = cut()
    use(board)
    assert left_over(board) == []
    assert board.read("7").replaced_by == names(5)


def test_a_file_that_somebody_changed_since_is_left_alone(cut):
    board = cut()
    path = next(board.project.tasks_dir.glob("*/DEMO-005-*"))
    mine = path.read_text() + "mine\n"
    old = subprocess_show(board, path)
    path.write_text(mine)
    for use in (lambda: board.list(), lambda: board.update("1", body="x")):
        with pytest.raises(BoardError, match="somebody has changed these files since") as found:
            use()
        assert str(path) in str(found.value)
    assert path.read_text() == mine
    path.write_text(old)
    assert board.read("7").replaced_by == names(5)


def bytes_of(folder: Path) -> dict[str, bytes]:
    return {str(path.relative_to(folder)): path.read_bytes() for path in sorted(folder.rglob("*")) if path.is_file()}


@pytest.mark.parametrize("what", ["changed", "gone", "list"])
def test_staged_contents_that_are_not_as_written_replace_nothing(cut, what):
    """The damaged one is the last, so the others would be there already."""
    board = cut(23)
    folder = board.project.root / ".git" / engine_git.READY
    files = json.loads((folder / "list.json").read_text())["files"]
    last = max(number for number, one in enumerate(files) if one["new"] is not None)
    damaged = folder / ("list.json" if what == "list" else f"new-{last}")
    damaged.unlink() if what == "gone" else damaged.write_bytes(damaged.read_bytes()[:-9])
    before, staged = tree(board), bytes_of(folder)
    with pytest.raises(BoardError, match="is not as it was written. Nothing was changed") as found:
        board.list()
    assert str(damaged) in str(found.value)
    assert (tree(board), bytes_of(folder)) == (before, staged)


@pytest.mark.parametrize("what", ["folder", "file"])
def test_a_link_since_the_crash_is_not_written_through(cut, tmp_path, what):
    board = cut(23)
    place = board.project.tasks_dir / "todo"
    if what == "file":
        place = next(place.glob("DEMO-005-*"))
    elsewhere = tmp_path / "elsewhere"
    place.rename(elsewhere)
    place.symlink_to(elsewhere)
    ready = board.project.root / ".git" / engine_git.READY
    look_at = lambda: (elsewhere.read_bytes() if what == "file" else bytes_of(elsewhere), tree(board), bytes_of(ready))
    before = look_at()
    with pytest.raises(BoardError, match="no real files or folders of the board") as found:
        staged_write.finish(board._place(), left_over=True)
    assert str(place) in str(found.value) and look_at() == before
    place.unlink()
    elsewhere.rename(place)
    assert board.read("7").replaced_by == names(5)


def test_another_board_of_the_checkout_does_not_finish_it(cut, files):
    project = demo_project(files.project.root, files=FilesSettings(
        folder="docs/other", branch="trunk", clean="folder", commit_prefix="docs(other)", index_title="Other",
    ))
    other = FilesBackend(project.tasks_dir, project, today=TODAY)
    other.make_board()
    with pytest.MonkeyPatch.context() as patch:  # the same commit as at the crash
        patch.setattr(FilesBackend, "_pre_write_checks", lambda _self: None)
        board = cut(23)
    before = tree(board)
    with pytest.raises(BoardError, match="other tickets in this checkout") as found:
        other.list()
    assert str(board.project.tasks_dir) in str(found.value)
    assert tree(board) == before and left_over(board) == [engine_git.READY]
    assert board.read("7").replaced_by == names(5)
    assert other.list() == []


def subprocess_show(board, path: Path) -> str:
    return git(board.project.root, "show", f"HEAD:{path.relative_to(board.project.root).as_posix()}")


@pytest.mark.parametrize("what", ["branch", "pull"])
def test_another_branch_or_commit_is_left_alone(cut, what):
    board = cut()
    root, before = board.project.root, tree(board)
    if what == "branch":
        git(root, "checkout", "-q", "-b", "other")
    else:
        git(root, "commit", "-q", "--allow-empty", "-m", "pulled")
    with pytest.raises(BoardError, match="the checkout is not where it was then"):
        board.list()
    assert tree(board) == before
    if what == "branch":
        git(root, "checkout", "-q", "trunk")
        assert board.read("7").replaced_by == names(5)
        return
    # The way out that the error names.
    shutil.rmtree(root / ".git" / engine_git.READY)
    git(root, "restore", "docs/tasks")
    git(root, "clean", "-fdq", "docs/tasks")
    assert status(board) == ""
    assert restructure(board)["applied"]


def test_everything_is_on_the_disk_before_the_folder_loses_its_name(files, monkeypatch):
    calls: list[tuple[str, object]] = []
    sync, rename = staged_write._sync, staged_write.os.rename
    monkeypatch.setattr(staged_write, "_sync", lambda path: (calls.append(("sync", Path(path))), sync(path)))
    monkeypatch.setattr(staged_write.os, "rename", lambda one, other: (
        calls.append(("rename", Path(other).name)), rename(one, other)
    ))
    restructure(files)
    folder, git_dir = files.project.tasks_dir, engine_git.git_dir(files.project.root)
    ready, done = calls.index(("rename", engine_git.READY)), calls.index(("rename", staged_write.STAGING))
    assert ("sync", git_dir / staged_write.STAGING) in calls[:ready]
    assert calls[ready + 1] == calls[done + 1] == ("sync", git_dir)
    written = {path for kind, path in calls[ready:done] if kind == "sync"}
    assert {folder, folder / "todo", folder / "archived", folder / "chunks"} <= written
    assert {folder / name for name in ("archived/DEMO-007-P2-ticket-7.md", "INDEX.md", "todo/DEMO-021-P2-a.md")} <= written


@pytest.mark.parametrize("where", ["worktree", "subfolder"])
def test_other_forms_of_a_checkout(tmp_path, where):
    root = make_checkout(tmp_path / "checkout")
    branch = "trunk"
    if where == "worktree":
        git(root, "worktree", "add", "-q", "-b", "side", str(tmp_path / "side"))
        root, branch = tmp_path / "side", "side"
        assert (root / ".git").is_file()
    else:
        root = root / "inner"
        root.mkdir()
    project = demo_project(root, files=FilesSettings(
        folder="docs/tasks", branch=branch, clean="repository", commit_prefix="docs(tasks)", index_title="Demo Task Index",
    ))
    board = FilesBackend(project.tasks_dir, project, today=TODAY)
    board.make_board()
    fill(board)
    with pytest.MonkeyPatch.context() as patch:
        Steps(patch, 30, Cut)
        with pytest.raises(Cut):
            restructure(board)
    assert left_over(board) == [engine_git.READY]
    assert FilesBackend(project.tasks_dir, project).read("7").replaced_by == names(5)
    assert left_over(board) == []


def test_a_failed_commit_hook_leaves_everything_as_it_was(files):
    hook = files.project.root / ".git/hooks/pre-commit"
    hook.parent.mkdir(exist_ok=True)
    hook.write_text("#!/bin/sh\necho no such commit >&2\nexit 1\n")
    hook.chmod(0o755)
    before = tree(files)
    with pytest.raises(CommitError, match="no such commit"):
        restructure(files)
    assert (tree(files), status(files), left_over(files)) == (before, "", [])


def test_a_hook_that_reads_the_board_is_not_blocked(files, monkeypatch):
    commit, seen = engine_git.commit, []

    def reading(*args):
        """What a hook does: another client, while the lock is held."""
        reader = threading.Thread(target=lambda: seen.append((again(files).read("7").replaced_by, len(again(files).list()))))
        reader.start()
        reader.join(20)
        commit(*args)

    monkeypatch.setattr(engine_git, "commit", reading)
    restructure(files)
    assert seen == [(names(5), 6)]


def test_a_read_waits_while_the_files_move(files, monkeypatch):
    """It looks for the folder, and does not answer from half a board."""
    replace, seen, readers = staged_write._replace, [], []

    def slow(path, content):
        if not readers:
            readers.append(threading.Thread(target=lambda: seen.append(again(files).read("7").replaced_by)))
            readers[0].start()
            readers[0].join(0.3)
            assert seen == []
        replace(path, content)

    monkeypatch.setattr(staged_write, "_replace", slow)
    restructure(files)
    readers[0].join(20)
    assert seen == [names(5)]


def test_ordinary_reads_start_no_git(files, monkeypatch):
    monkeypatch.setattr(engine_git, "_run", lambda *_args, **_more: pytest.fail("Git was started"))
    assert len(files.list()) == 6 and files.read("7").id == ident(7)


def test_further_plans_on_files(files):
    files.update("7", status=ACTIVE)
    do(files, split(7, "epic", "One", "Two"), active=(7,))
    assert holds(files, 7) == names(21, 22) and waits(files, 8) == names(7)
    assert set(everything(files)) >= set(names(21, 22))


def test_an_example_and_another_table_in_the_index_stay(files):
    index = files.project.tasks_dir / "INDEX.md"
    link = "[DEMO-001](todo/DEMO-001-P2-ticket-1.md)"
    own = f"\n## Notes\n\n| Ticket | Note |\n|---|---|\n| {link} | ask first |\n\n```\n| {link} | Task | P2 |\n```\n"
    index.write_text(index.read_text() + own)
    git(files.project.root, "commit", "-qam", "words")
    do(files, change(1, set={"priority": "P0"}))
    after = index.read_text()
    assert after.endswith(own) and "| [DEMO-001](todo/DEMO-001-P0-ticket-1.md) | Task | P0 |" in after


@pytest.mark.parametrize("words, end", [("", " |"), (" (ours)", " |"), (" (ours)", "")])
def test_two_rows_for_the_file_of_the_ticket_become_one(files, words, end):
    """As a union merge can leave them, also if somebody added words to one of them."""
    index = files.project.tasks_dir / "INDEX.md"
    text = index.read_text()
    (row,) = (line for line in text.splitlines() if line.startswith("| [DEMO-001]"))
    own = row.replace("| Ticket 1 |", f"| Ticket 1{words} |").removesuffix(" |") + end
    index.write_text(text.replace(row, f"{own}\n{row}"))
    git(files.project.root, "commit", "-qam", "a copy")
    assert files.validate()["errors"] == []
    do(files, change(1, set={"priority": "P0"}))
    assert index.read_text().count("[DEMO-001](") == 1


def test_a_row_of_the_ticket_beside_one_in_another_table(files):
    """Somebody added words to the ticket's row, and another table has a row for it too, which stays."""
    index, link = files.project.tasks_dir / "INDEX.md", "[DEMO-001](todo/DEMO-001-P2-ticket-1.md)"
    text = index.read_text().replace("| Ticket 1 |", "| Ticket 1 (ours) |")
    assert "(ours)" in text
    others = [f"| {link} | ask first |", f"| {link} | one | two | three | four | five | six |"]
    index.write_text(text + "\n## Notes\n\n| Ticket | Note |\n|---|---|\n" + "\n".join(others) + "\n")
    git(files.project.root, "commit", "-qam", "words")
    do(files, change(1, set={"priority": "P0"}))
    after = index.read_text()
    assert all(f"{other}\n" in after for other in others) and "(ours)" not in after


def test_an_index_with_a_row_that_leads_elsewhere_is_refused(files):
    """Nothing says whose it is, and "validate" tells it before a write does."""
    index = files.project.tasks_dir / "INDEX.md"
    text = index.read_text()
    (row,) = (line for line in text.splitlines() if line.startswith("| [DEMO-001]"))
    other = row.replace("DEMO-001-P2-ticket-1.md", "DEMO-001-P1-another.md")
    index.write_text(text.replace(row, f"{row}\n{other}"))
    git(files.project.root, "commit", "-qam", "another file")
    said = "INDEX.md has 2 rows with a link to DEMO-001"
    (told,) = files.validate()["errors"]
    assert said in told and "migrate --apply" in told
    assert said in refused(files, change(1, set={"priority": "P0"}))
    with pytest.raises(ValueError, match=said):
        files.update("1", priority=Priority.P0)
    files.migrate_corpus(dry_run=False)
    assert files.validate()["errors"] == []
    files.update("1", priority=Priority.P0)


def test_a_file_with_another_name_than_its_title_gives(files):
    """An archived ticket keeps the name of its file."""
    folder = files.project.tasks_dir
    index, path = folder / "INDEX.md", folder / "todo/DEMO-001-P2-ticket-1.md"
    path.rename(path.with_name("DEMO-001-P2-by-hand.md"))
    (row,) = (line for line in index.read_text().splitlines() if line.startswith("| [DEMO-001]"))
    own = row.replace("ticket-1.md", "by-hand.md")
    index.write_text(index.read_text().replace(row, f"{own}\n{row}"))
    git(files.project.root, "add", "-A")
    git(files.project.root, "commit", "-qm", "renamed")
    files.update("1", priority=Priority.P0)
    assert index.read_text().count("[DEMO-001](") == 1


@pytest.mark.parametrize("hook, code", [("post-commit", 0), ("pre-commit", 1)])
def test_a_hook_that_says_no_text(files, hook, code):
    path = files.project.root / ".git/hooks" / hook
    path.parent.mkdir(exist_ok=True)
    path.write_text(f"#!/bin/sh\nprintf '\\377\\n' >&2\nexit {code}\n")
    path.chmod(0o755)
    before = tree(files)
    if code:
        with pytest.raises(CommitError):
            do(files, change(1, set={"priority": "P0"}))
        assert tree(files) == before
    else:
        do(files, change(1, set={"priority": "P0"}))
        assert again(files).read("1").priority.value == "P0"
    assert status(files) == "" and left_over(files) == []


def test_an_error_after_the_commit_does_not_take_the_files_back(files, monkeypatch):
    commit = engine_git.commit

    def then_fail(*args):
        commit(*args)
        raise BoardError("broken")

    monkeypatch.setattr(engine_git, "commit", then_fail)
    with pytest.raises(BoardError, match="there is a new commit, and then this went wrong: broken"):
        do(files, change(1, set={"priority": "P0"}))
    assert status(files) == "" and again(files).read("1").priority.value == "P0"


@pytest.mark.parametrize("link", [False, True])
def test_a_file_in_the_way_is_not_written_over(files, link):
    (files.project.root / ".git/info/exclude").write_text("*.taskctl-tmp\n")
    own = files.project.tasks_dir / "todo/.DEMO-001-P2-ticket-1.md.taskctl-tmp"
    own.symlink_to(own.with_name("nowhere")) if link else own.write_text("mine")
    before = tree(files)
    with pytest.raises(TaskCoreError, match="in the way"):
        do(files, change(1, set={"priority": "P0"}))
    assert (own.is_symlink() if link else own.read_text() == "mine") and tree(files) == before and left_over(files) == []


def test_git_is_asked_for_the_checkout_before_the_files_move(files, monkeypatch):
    from sessionbay_tasks import staged_write

    write = staged_write.write

    def then_git_fails(*args):
        write(*args)
        monkeypatch.setattr(engine_git, "worktree_root", lambda _path: pytest.fail("asked after the write"))

    commit_as_it_is = files._git_commit
    monkeypatch.setattr(staged_write, "write", then_git_fails)
    monkeypatch.setattr(files, "_git_commit", lambda *args: (monkeypatch.undo(), commit_as_it_is(*args)))
    do(files, change(1, set={"priority": "P0"}))


@pytest.mark.parametrize("name", ["second-task.md", "sub/DEMO-090-P2-second.md"])
def test_a_hidden_file_with_another_name_is_found(files, name):
    """A ticket of old that waits for one that would go, and that a sparse checkout hides."""
    other = files.project.tasks_dir / f"todo/{name}"
    other.parent.mkdir(exist_ok=True)
    other.write_text("# DEMO-090: Second\n\n**Depends On:** DEMO-001\n")
    git(files.project.root, "add", "-A")
    git(files.project.root, "commit", "-qm", "another")
    git(files.project.root, "update-index", "--skip-worktree", f"docs/tasks/todo/{name}")
    other.unlink()
    assert f"todo/{name}: is in the commit and not in the folder" in refused(files, change(1, set={"priority": "P0"}))
