"""A pass against a real repository: what arrives, in which order, and after which cut."""

from __future__ import annotations

import json
import re
import shutil
import subprocess

import pytest

from sessionbay_tasks import cli, export, publishing
from sessionbay_tasks import publication_state as state
from sessionbay_tasks.errors import BoardError, ProjectChoiceError, TaskCoreError
from sessionbay_tasks.model import TicketStatus
from tests.support_publish import Cut, home, make_remote, published, run_git, shop  # noqa: F401  (fixtures)


@pytest.fixture()
def board(published):  # noqa: F811
    """Published, with one ticket there."""
    published.first = published.ticket("One")
    published.on()
    return published


def tree(board, commit="main") -> dict[str, str]:
    names = run_git(board.remote, "ls-tree", "-r", "--name-only", commit).stdout.splitlines()
    return {name: board.there(name, commit) for name in names}


# ---------------------------------------------------------------------- what arrives


def test_every_change_is_a_commit_with_its_own_text(board, tmp_path):
    two = board.ticket("Two")
    board.open().update(two.id, body="First.")
    board.open().update(two.id, body="Second.")
    assert board.status()["state"] == "pending"
    before = board.tip()

    assert board.run_pass() == "current"

    assert board.log()[1:] == [f"{two.id} created: Two", *[f"{two.id} updated: Two"] * 2]
    assert "First." in board.there(f"tickets/{two.id}.md", "main~1")
    assert "Second." in board.there(f"tickets/{two.id}.md")
    assert run_git(board.remote, "rev-parse", "main~3").stdout.strip() == before
    assert run_git(board.remote, "fsck", "--strict").returncode == 0
    assert board.numbers() == sorted(set(board.numbers()))
    assert board.differences(tmp_path / "check") == []


def test_the_times_are_those_of_the_changes(board):
    board.ticket("Two")
    (entry,) = board.queue()
    board.run_pass()
    at = run_git(board.remote, "log", "-1", "--format=%cd %ad", "--date=format:%Y-%m-%dT%H:%M:%SZ", "main").stdout
    assert at.split() == [entry.at, entry.at]


def test_the_tree_after_many_changes_is_an_export(board, tmp_path):
    backend = board.open()
    for title in ("a | b", "ünï \\ | \"q\"", "汉字"):
        backend.create_next(board.first.__class__(**{**vars(board.first), "title": title}))
    backend.update(board.first.id, status=TicketStatus.IN_PROGRESS)
    backend.create_chunk([board.first.id], "All", component=board.first.component)
    board.run_pass()
    board.home.data_of("--project", "shop", "export", tmp_path / "out")

    exported = {
        path.relative_to(tmp_path / "out").as_posix(): path.read_text()
        for path in (tmp_path / "out").rglob("*") if path.is_file()
    }
    assert tree(board) == exported
    assert board.differences(tmp_path / "check") == []


def test_nothing_pending_needs_no_git(board):
    board.run_pass()
    board.git.calls.clear()
    assert board.run_pass() == "current"
    assert board.git.calls == []


def test_settings_alone_and_before_a_ticket(board):
    board.settings(components={"aliases": {"shelf": "Shelf"}})
    assert board.status()["state"] == "pending"
    board.run_pass()
    assert board.log()[1:] == ["Settings"]
    assert json.loads(board.there("board.json"))["settings"]["components"] == {"aliases": {"shelf": "Shelf"}}

    board.settings(components={"aliases": {"door": "Door"}})
    two = board.ticket("Two")
    board.settings(components={"aliases": {"shelf": "Shelf"}})
    board.run_pass()
    assert board.log()[2:] == ["Settings", f"{two.id} created: Two", "Settings"]


def test_a_time_without_publishing_is_one_whole_board(board, tmp_path):
    publish = json.loads(board.file.read_text())["publish"]
    board.settings(publish=None)
    assert board.status() == {"state": "off", "reason": None}
    board.settings(components={"aliases": {"door": "Door"}})
    board.ticket("Unseen")
    board.settings(components=None)
    board.settings(publish=publish)
    three = board.ticket("Three")
    assert board.status()["whole_board_waits"]

    assert board.run_pass() == "current"

    assert board.log()[1:] == [f"{three.id} created: Three", f"Whole board at change {board.state().changes}"]
    assert board.differences(tmp_path / "check") == []


def test_publish_taken_out_and_put_back_at_each_step_of_a_pass(board, tmp_path):
    publish = json.loads(board.file.read_text())["publish"]

    def between():
        board.settings(publish=None)
        board.ticket("Between")
        board.settings(publish=publish)

    for command in ("ls-remote", "fast-import", "push"):
        for side in (board.git.before, board.git.after):
            board.ticket("Two")
            side[command] = between
            board.run_pass()
            fits = json.loads(board.there("board.json"))
            assert fits["tickets"] == sum(name.startswith("json/") for name in tree(board))
            assert board.run_pass() == "current"
            assert board.differences(tmp_path / f"{command}{len(board.log())}") == []


# ---------------------------------------------------------------------- the first publication


def test_the_branch_has_to_be_named_as_it_is(published):
    make_remote(published.remote)
    published.ticket()
    args = ("--remote", published.remote, "--private")

    assert "--onto" in published.publish(*args)[1]["error"]
    assert "no such branch" in published.publish(*args, onto="0" * 40)[1]["error"]
    foreign = published.foreign()
    assert foreign in published.publish(*args, onto="none")[1]["error"]
    assert published.status()["state"] == "off"
    assert published.tip() == foreign

    assert published.publish(*args, onto=foreign)[0] == 0
    assert published.there("README.md") == "mine"
    assert len(published.log()) == 2


def test_the_rehearsal_changes_nothing_and_gives_the_command(published):
    make_remote(published.remote)
    published.ticket()
    published.foreign("INDEX.md", "theirs")
    before = published.file.read_bytes()

    code, answer = published.publish("--remote", published.remote, "--private", apply=False)

    data = answer["data"]
    assert (code, data["ok"], data["applied"]) == (0, True, False)
    assert data["there"]["replaced"] == ["INDEX.md"]
    assert f"--onto {published.tip()} --apply" in data["command"]
    assert published.file.read_bytes() == before
    assert not list(published.cache.parent.glob("look-*"))
    code, answer = published.home.run(*data["command"].split()[2:])
    assert (code, answer["data"]["publication"]["state"]) == (0, "current")


def test_no_repository_and_one_with_longer_ids(published, tmp_path):
    published.ticket()
    code, answer = published.publish("--remote", tmp_path / "none.git", "--private", onto="none")
    assert code == 1 and "no such repository" in answer["error"]

    long = tmp_path / "long.git"
    subprocess.run(["git", "init", "-q", "--bare", "-b", "main", "--object-format=sha256", str(long)], check=True)
    code, answer = published.publish("--remote", long, "--private", onto="none")
    told = answer.get("error") or answer["data"]["publication"]["reason"]
    assert code == 1 and "sha256" in told


@pytest.mark.parametrize("move", ["foreign", "gone"])
def test_the_branch_moves_after_the_look(published, move):
    make_remote(published.remote)
    published.ticket()
    onto = published.foreign()
    published.git.before["push"] = published.foreign if move == "foreign" else lambda: published.rewind(None)

    code, answer = published.publish("--remote", published.remote, "--private", onto=onto)

    assert (code, answer["data"]["publication"]["state"]) == (1, "failing")
    assert published.log() == ["foreign", "foreign"] if move == "foreign" else not published.tip()
    assert published.run_pass() == "stopped"


# ---------------------------------------------------------------------- outages and cuts


def test_after_an_outage_all_arrive_in_order(board):
    board.outage()
    names = [board.ticket(f"T{number}").id for number in range(3)]
    assert board.run_pass() == "failing"
    since = board.status()["failing_since"]
    board.run_pass()
    assert board.status()["failing_since"] == since
    assert board.status()["waiting"] == 3
    board.back()

    assert board.run_pass() == "current"
    assert board.log()[1:] == [f"{name} created: T{number}" for number, name in enumerate(names)]


@pytest.mark.parametrize("meanwhile", ["nothing", "write", "no cache", "broken cache"])
def test_a_cut_at_each_command(board, meanwhile, tmp_path):
    expected = 1
    for at in range(100):
        board.ticket("Two")
        expected += 1
        cut = board.cut_pass(at)
        if meanwhile == "write":
            board.ticket("Between")
            expected += 1
        elif meanwhile == "no cache":
            shutil.rmtree(board.cache, ignore_errors=True)
        elif meanwhile == "broken cache" and board.cache.exists():
            shutil.rmtree(board.cache / "objects")
        assert board.run_pass() == "current", (at, board.status())
        assert len(board.log()) == expected, at
        assert board.numbers() == sorted(set(board.numbers()))
        if not cut:
            break
    else:
        pytest.fail("never whole")
    assert at > 8
    assert board.differences(tmp_path / "check") == []


def test_a_lost_answer_is_confirmed_without_a_second_push(board, monkeypatch):
    board.ticket("Two")
    lose_answer(board, monkeypatch)
    assert board.status()["answer_unknown"]
    three = board.ticket("Three")
    board.git.calls.clear()

    assert board.run_pass() == "current"
    assert board.log()[-1] == f"{three.id} created: Three"
    assert board.git.commands().count("push") == 1
    assert not board.status()["answer_unknown"]
    assert board.status()["earlier_pushes_without_answer"] == 1


def lose_answer(board, monkeypatch) -> None:
    """A pass that is ended right after its push has arrived."""
    with monkeypatch.context() as patch:
        def cut(*_args, **_more):
            raise Cut
        patch.setattr(publishing, "_settle", cut)
        with pytest.raises(Cut):
            board.run_pass()


def test_a_lost_answer_of_a_whole_board_that_a_gap_replaced(board, monkeypatch, tmp_path):
    publish = json.loads(board.file.read_text())["publish"]
    board.settings(publish=None)
    board.ticket("Unseen")
    board.settings(publish=publish)
    lose_answer(board, monkeypatch)
    board.settings(publish=None)
    board.ticket("Again")
    board.settings(publish=publish)

    assert board.run_pass() == "current"
    assert [line.split(" at ")[0] for line in board.log()] == ["Whole board"] * 3
    assert board.differences(tmp_path / "check") == []


def test_exactly_the_first_part_of_a_push(board, monkeypatch):
    names = [board.ticket(f"T{number}").id for number in range(3)]
    lose_answer(board, monkeypatch)
    board.rewind(run_git(board.remote, "rev-parse", "main~2").stdout.strip())

    assert board.run_pass() == "current"
    assert board.log()[1:] == [f"{name} created: T{number}" for number, name in enumerate(names)]


# ---------------------------------------------------------------------- what is not ours


def _foreign_file(board):
    return board.foreign()


def _foreign_change(board):
    return board.foreign("board.json", "{}")


def _rewound(board):
    board.rewind(run_git(board.remote, "rev-parse", "main~1").stdout.strip())


def _removed(board):
    board.rewind(None)


def _replaced(board):
    board.foreign(on="")


def _amended(board):
    tree_id = run_git(board.remote, "rev-parse", "main^{tree}").stdout.strip()
    parent = run_git(board.remote, "rev-parse", "main~1").stdout.strip()
    message = run_git(board.remote, "log", "-1", "--format=%B", "main").stdout
    board.rewind(commit_tree(board, tree_id, parent, message=message))


def _merge(board):
    tree_id = run_git(board.remote, "rev-parse", "main^{tree}").stdout.strip()
    ours, other = board.tip(), board.foreign(on="")
    board.rewind(commit_tree(board, tree_id, ours, other))


def commit_tree(board, tree_id: str, *parents: str, message: str = "x") -> str:
    given = [word for parent in parents for word in ("-p", parent)]
    who = ["-c", "user.name=SessionBay Tasks", "-c", "user.email=sessionbay-tasks"]
    return subprocess.run(
        ["git", *who, f"--git-dir={board.remote}", "commit-tree", tree_id, *given, "-m", message],
        check=True, capture_output=True, text=True,
    ).stdout.strip()


@pytest.mark.parametrize("cache", [True, False])
@pytest.mark.parametrize("change", [
    _foreign_file, _foreign_change, _rewound, _removed, _replaced, _amended, _merge,
])
def test_anything_else_stops_until_it_is_named(board, change, cache, tmp_path):
    board.ticket("Two")
    board.run_pass()
    change(board)
    there = board.tip()
    three = board.ticket("Three")
    if not cache:
        shutil.rmtree(board.cache)

    for _again in range(2):
        assert board.run_pass() == "stopped"
    assert board.tip() == there
    assert [ticket for _n, _a, ticket in board.waits()] == [three.id]
    assert board.open_pushes() == []

    code, answer = board.publish(onto=there or "none")
    assert (code, answer["data"]["publication"]["state"]) == (0, "current"), answer
    assert board.log()[-2:] == [f"{three.id} created: Three", f"Whole board at change {board.state().changes}"]
    assert board.differences(tmp_path / "check") == []
    if there:
        run_git(board.remote, "merge-base", "--is-ancestor", there, "main")


def test_a_foreign_commit_on_an_unknown_answer(board, monkeypatch):
    two = board.ticket("Two")
    lose_answer(board, monkeypatch)
    there = board.foreign()
    assert board.run_pass() == "stopped"
    assert len(board.waits()) == 1

    assert board.publish(onto=there)[0] == 0
    assert board.log().count(f"{two.id} created: Two") == 1


@pytest.mark.parametrize("step", ["publication_write", "replace_settings", "run_pass"])
def test_a_cut_around_an_acceptance(board, step, monkeypatch, tmp_path):
    """Of another branch, so that the settings change too."""
    there, cuts = board.foreign(), []
    run_git(board.remote, "branch", "other", "main")
    board.ticket("Two")
    board.run_pass()
    with monkeypatch.context() as patch:
        def cut(*_args, **_more):
            cuts.append(step)
            raise Cut
        owner = {"publication_write": publishing.SqliteBackend, "replace_settings": publishing.projects,
                 "run_pass": publishing}[step]
        patch.setattr(owner, step, cut)
        with pytest.raises(Cut):
            board.publish("--branch", "other", "--private", onto=there)
    assert cuts == [step]
    if board.run_pass() != "current":
        assert board.tip() == board.tip("other") == there
        assert board.publish("--branch", "other", "--private", onto=there)[0] == 0
    board.rewind(board.tip("other"))
    assert board.numbers() == sorted(set(board.numbers()))
    assert board.differences(tmp_path / "check") == []


# ---------------------------------------------------------------------- between look and push


@pytest.mark.parametrize("move", [_foreign_file, _rewound, _removed])
def test_what_moves_between_look_and_push_is_not_overwritten(board, move):
    board.ticket("Two")
    board.run_pass()
    board.ticket("Three")
    seen = []
    board.git.before["push"] = lambda: (move(board), seen.append(board.tip()))

    assert board.run_pass() == "failing"
    assert [board.tip()] == seen
    assert board.open_pushes() == []
    assert board.run_pass() == "stopped"
    assert [board.tip()] == seen


def test_only_this_branch_is_touched(board, monkeypatch, tmp_path):
    config = tmp_path / "gitconfig"
    config.write_text("[push]\n followTags = true\n default = matching\n[protocol]\n version = 0\n")
    monkeypatch.setenv("GIT_CONFIG_GLOBAL", str(config))
    run_git(board.remote, "update-ref", "refs/heads/other", "main")
    run_git(board.remote, "update-ref", "refs/tags/v", "main")
    who = ("-c", "user.name=a", "-c", "user.email=a")
    run_git(board.cache, *who, "tag", "-a", "-m", "x", "mine", board.tip())  # which followTags would send
    before = run_git(board.remote, "show-ref").stdout.replace(board.tip() + " refs/heads/main", "")
    board.ticket("Two")
    assert board.run_pass() == "current"
    assert run_git(board.remote, "show-ref").stdout.replace(board.tip() + " refs/heads/main", "") == before


@pytest.mark.parametrize("target", ["there", "not there"])
def test_a_branch_that_only_points_to_another(published, target):
    make_remote(published.remote)
    published.ticket()
    if target == "there":
        published.foreign()
        run_git(published.remote, "branch", "-m", "main", "real")
    run_git(published.remote, "symbolic-ref", "refs/heads/main", "refs/heads/real")
    refs = run_git(published.remote, "for-each-ref").stdout

    onto = run_git(published.remote, "rev-parse", "real", check=False).stdout.strip() if target == "there" else "none"
    code, answer = published.publish("--remote", published.remote, "--private", onto=onto)
    assert code == 1 and "only points to refs/heads/real" in answer["error"]
    assert run_git(published.remote, "for-each-ref").stdout == refs


# ---------------------------------------------------------------------- an older copy


def test_an_older_copy_of_the_database_stops(board, tmp_path):
    copy = tmp_path / "copy.db"
    shutil.copy(board.path, copy)
    board.ticket("Two")
    board.run_pass()
    there = board.tip()
    shutil.copy(copy, board.path)
    for path in board.path.parent.glob("shop.db-*"):
        path.unlink()
    board.ticket("Another two")

    assert board.run_pass() == "stopped"
    assert board.tip() == there
    code, answer = board.publish(apply=False)
    assert code == 0 and "Another copy of this board" in " ".join(answer["data"]["warnings"])


# ---------------------------------------------------------------------- another address


def move_to(board, path, onto="none"):
    make_remote(path)
    code, answer = board.publish("--remote", path, "--private", onto=onto)
    board.remote = path
    return code, answer["data"]


@pytest.mark.parametrize("cache", [True, False])
def test_from_one_address_to_another_and_back(board, cache, tmp_path):
    first, second = board.remote, tmp_path / "second.git"
    board.outage()
    two = board.ticket("Two")
    board.run_pass()
    code, answer = move_to(board, second)
    assert code == 0 and "stay there" in " ".join(answer["warnings"])
    assert board.log()[0] == f"{two.id} created: Two"
    assert board.differences(tmp_path / "one") == []

    first.with_name("away.git").rename(first)
    three = board.ticket("Three")
    board.run_pass()
    if not cache:
        shutil.rmtree(board.cache)
    onto = run_git(first, "rev-parse", "main").stdout.strip()
    code, answer = board.publish("--remote", first, "--private", apply=False)
    assert code == 0 and answer["data"]["warnings"] == []
    board.ticket("Four")
    code, _answer = move_to(board, first, onto)
    assert code == 0
    assert f"{three.id} created: Three" not in board.log()  # the whole board tells it
    assert board.differences(tmp_path / "two") == []


def test_an_answer_unknown_at_the_old_address_is_found_on_the_way_back(board, monkeypatch, tmp_path):
    first, second = board.remote, tmp_path / "second.git"
    two = board.ticket("Two")
    lose_answer(board, monkeypatch)
    assert move_to(board, second)[0] == 0
    assert f"{two.id} created: Two" in board.log()

    assert move_to(board, first, run_git(first, "rev-parse", "main").stdout.strip())[0] == 0
    assert board.log().count(f"{two.id} created: Two") == 1


def test_another_branch(board, tmp_path):
    code, _answer = board.publish("--branch", "tickets", "--private", onto="none")
    assert code == 0
    assert board.tip("tickets") and board.status()["branch"] == "tickets"


@pytest.mark.parametrize("waits", [True, False])
def test_a_cut_between_database_and_settings(board, waits, monkeypatch, tmp_path):
    second = tmp_path / "second.git"
    make_remote(second)
    if waits:
        board.ticket("Two")
    before = board.tip()
    with monkeypatch.context() as patch:
        def cut(*_args):
            raise Cut
        patch.setattr(publishing.projects, "replace_settings", cut)
        with pytest.raises(Cut):
            board.publish("--remote", second, "--private", onto="none")

    assert board.run_pass() == "stopped"
    assert "not accepted" in board.status()["reason"]
    assert board.tip() == before
    assert move_to(board, second)[0] == 0
    assert board.differences(tmp_path / "check") == []


def test_an_address_written_by_hand_is_not_used(board, tmp_path):
    make_remote(tmp_path / "second.git")
    board.publishes(tmp_path / "second.git")
    board.ticket("Two")
    board.git.calls.clear()
    assert board.run_pass() == "stopped"
    assert board.git.calls == []


def test_off_and_what_stays(board):
    there = board.tip()
    code, answer = board.publish("--off", apply=False)
    assert (code, answer["data"]["published"]) == (0, True)
    code, answer = board.publish("--off")
    assert (code, answer["data"]["applied"]) == (0, True)
    assert board.status()["state"] == "off"
    assert board.tip() == there


# ---------------------------------------------------------------------- refusals and dropping


def test_what_the_server_always_refuses(board, tmp_path):
    board.refuses("exit 1")
    secret, _good = board.ticket("password"), board.ticket("Good")

    for _again in range(3):
        assert board.run_pass() == "failing"
    assert "refused the commits" in board.status()["reason"]
    assert board.open_pushes() == []
    with board.open().publication_read() as tx:
        assert tx.execute("SELECT COUNT(*) FROM sent_commits").fetchone()[0] == 1

    number = board.waits()[0][0]
    code, answer = board.publish("--drop", number, apply=False)
    assert [entry["dropped"] for entry in answer["data"]["waiting"]] == [True, False]
    late = board.ticket("Late")
    board.refuses(None)
    code, answer = board.publish("--drop", number, onto=board.tip())
    assert code == 0
    assert [entry["ticket_id"] for entry in answer["data"]["dropped"]] == [secret.id]
    assert f"{secret.id} created: password" not in board.log()
    assert f"{late.id} created: Late" in board.log()
    assert board.differences(tmp_path / "check") == []


def test_a_failure_on_the_way_is_an_unknown_answer(board, monkeypatch):
    board.ticket("Two")
    done = subprocess.CompletedProcess([], 1, f"!\t{'0' * 40}:refs/heads/main\t[remote failure] (x)\nDone\n".encode(), b"")
    real = board.git._run

    def answer(args, **more):
        return done if board.git.command([str(word) for word in args]) == "push" else real(args, **more)

    monkeypatch.setattr(board.git, "_run", answer)
    assert board.run_pass() == "failing"
    board.run_pass()
    ((push),) = board.open_pushes()
    assert push.count == 2
    assert board.status()["answer_unknown"]


def held_push(board, monkeypatch):
    """A push that the server holds: it is not there yet, and nobody knows. A function that
    lets it land, if its base is there again."""
    base = board.tip()
    lose_answer(board, monkeypatch)
    remote, tip = board.remote, board.tip()
    board.rewind(base or None)
    return lambda: run_git(remote, "update-ref", "refs/heads/main", tip, base or "0" * 40)


def test_a_dropped_change_that_arrives_late(board, monkeypatch):
    board.ticket("password")
    land = held_push(board, monkeypatch)
    number = board.waits()[0][0]
    code, answer = board.publish("--drop", number, apply=False)
    assert "cannot be called back" in " ".join(answer["data"]["warnings"])
    with monkeypatch.context() as patch:
        patch.setattr(publishing, "run_pass", lambda _backend: None)
        _code, answer = board.publish("--drop", number, onto=board.tip())
    assert f"change(s) {number} there" in " ".join(answer["data"]["warnings"])
    land()

    assert board.run_pass() == "stopped"
    assert f"change {number}" in board.status()["reason"]
    assert "brought back" in board.status()["reason"]


def test_dropped_at_a_new_address_while_the_old_one_holds_a_push(board, monkeypatch, tmp_path):
    board.ticket("password")
    first = board.remote
    held_push(board, monkeypatch)
    number, second = board.waits()[0][0], tmp_path / "second.git"
    make_remote(second)
    args = ("--remote", second, "--private", "--drop", number)
    for more in ({"apply": False}, {"onto": "none"}):
        _code, answer = board.publish(*args, **more)
        told = " ".join(answer["data"]["warnings"])
        assert str(first) in told and f"change(s) {number} there" in told


def test_a_push_held_at_no_branch_that_fits_again(published, monkeypatch):
    make_remote(published.remote)
    published.ticket("password")
    with monkeypatch.context() as patch:
        patch.setattr(publishing, "run_pass", lambda _backend: None)
        published.publish("--remote", published.remote, "--private", onto="none")
    land = held_push(published, monkeypatch)
    foreign = published.foreign()
    assert published.publish(onto=foreign)[0] == 0
    published.rewind(None)

    code, answer = published.publish(apply=False)
    assert "has no answer" in " ".join(answer["data"]["warnings"])
    with monkeypatch.context() as patch:
        patch.setattr(publishing, "run_pass", lambda _backend: None)
        _code, answer = published.publish(onto="none")
    assert "has no answer" in " ".join(answer["data"]["warnings"])
    land()
    assert published.run_pass() == "stopped"
    assert "whole board" in published.status()["reason"]


def test_two_pushes_of_one_commit_and_only_one_answer(board, monkeypatch):
    board.ticket("Two")
    held_push(board, monkeypatch)
    assert board.run_pass() == "current"
    ((push),) = board.open_pushes()
    assert push.count == 1
    assert board.status()["earlier_pushes_without_answer"] == 1
    assert not board.status()["answer_unknown"]


def test_dropped_while_publish_was_taken_out(board, monkeypatch):
    remote = board.remote
    board.refuses("exit 1")
    secret = board.ticket("password")
    number = board.waits()[0][0]
    board.settings(publish=None)
    board.refuses(None)
    code, _answer = board.publish("--remote", remote, "--drop", number, onto=board.tip())
    assert code == 0
    assert f"{secret.id} created: password" not in board.log()


def test_no_private_word_leaves_this_computer(board):
    text = json.dumps(tree(board)) + run_git(board.remote, "log", "--format=%B%an%ae%cn%ce", "main").stdout
    for word in (board.root, board.path, board.remote, board.home.folder):
        assert str(word) not in text
    assert export.BOARD in tree(board)


def test_the_look_never_ends_silently(board, monkeypatch):
    board.ticket("Two")
    monkeypatch.setattr(publishing, "_take_lost_answer", lambda *_args: None)
    monkeypatch.setattr(publishing.Repository, "look", lambda _self: publishing.Look("0" * 40))
    assert board.run_pass() == "failing"
    assert state.WHOLE not in [action for _n, action, _t in board.waits()]


# ---------------------------------------------------------------------- found by a review


def says(board, monkeypatch, stderr: str, *, arrives: bool) -> None:
    """The next push arrives or not, and Git ends with these words and no report."""
    real = board.git._run

    def answer(args, **more):
        if board.git.command([str(word) for word in args]) != "push":
            return real(args, **more)
        if arrives:
            real(args, **more)
        return subprocess.CompletedProcess([], 128, b"", stderr.encode())

    monkeypatch.setattr(board.git, "_run", answer)


@pytest.mark.parametrize("stderr, clear", [
    ("remote: cache entry not found\nfatal: the remote end hung up unexpectedly", False),
    ("fatal: Authentication failed for 'https://other/x'\nfatal: protocol error: bad line length character: x", False),
    ("", False), ("Permission denied", False),
    ("ERROR: Repository not found.\nfatal: Could not read from remote repository.", True),
])
def test_which_words_prove_that_nothing_was_sent(board, monkeypatch, stderr, clear):
    board.ticket("Two")
    with monkeypatch.context() as patch:
        says(board, patch, stderr, arrives=not clear)
        assert board.run_pass() == "failing"
    assert (board.open_pushes() == []) is clear
    assert board.run_pass() == "current"
    assert len(board.log()) == 2


def test_a_login_that_may_only_read_leaves_nothing_open(board, monkeypatch):
    said = ("ERROR: Write access denied.\nConnection closed by host.invalid port 22\n"
            "fatal: Could not read from remote repository.\n\nPlease make sure you have the correct access rights\n")
    for title in ("Two", "Three"):
        board.ticket(title)
        with monkeypatch.context() as patch:
            says(board, patch, said, arrives=False)
            assert board.run_pass() == "failing"
        assert board.open_pushes() == []
    with board.open().publication_read() as tx:
        assert tx.execute("SELECT COUNT(*) FROM sent_commits").fetchone()[0] == 1


def test_off_waits_for_the_pass_that_runs(board, monkeypatch):
    seen = []
    turn = publishing.projects.publish_process.turn

    def recorded(folder, *, wait):
        seen.append((folder, wait))
        return turn(folder, wait=wait)

    monkeypatch.setattr(publishing.projects.publish_process, "turn", recorded)
    monkeypatch.setattr(publishing, "switch_off", lambda *_args: seen.append("off") or True)
    code, answer = board.publish("--off")
    assert (code, answer["data"]["restart"]) == (0, True)
    assert seen == [(board.cache.parent, True), "off"]


def test_a_place_that_is_refused_changes_nothing(board):
    board.ticket("Two")
    inside = board.home.data / "x.git"
    make_remote(inside)
    before, waits = board.file.read_bytes(), board.waits()
    code, _answer = board.publish("--remote", inside, "--private", "--drop", waits[0][0], onto="none")
    assert code == 1
    assert board.file.read_bytes() == before and board.waits() == waits


def test_nothing_is_dropped_before_it_is_there(board):
    board.ticket("Two")
    last = board.state().changes
    for more in ({"apply": False}, {"onto": board.tip()}):
        code, answer = board.publish("--drop", last + 1, **more)
        assert code == 1 and "there is no change" in answer["error"]
    assert len(board.waits()) == 1


def without_a_pass(board, monkeypatch, *args, **more):
    with monkeypatch.context() as patch:
        patch.setattr(publishing, "run_pass", lambda _backend: None)
        return board.publish(*args, **more)[1]["data"]


def test_the_settings_of_a_ticket_before_the_first_board(published, monkeypatch):  # noqa: F811
    make_remote(published.remote)
    published.settings(components={"aliases": {"shelf": "Shelf"}})
    without_a_pass(published, monkeypatch, "--remote", published.remote, "--private", onto="none")
    one = published.ticket("One")
    published.settings(components=None)
    assert published.run_pass() == "current"
    assert published.log()[:3] == ["Settings", f"{one.id} created: One", "Settings"]
    assert "shelf" in published.there("board.json", "main~3")


def test_the_first_board_that_is_replaced_is_named(published, monkeypatch):  # noqa: F811
    make_remote(published.remote)
    published.ticket()
    without_a_pass(published, monkeypatch, "--remote", published.remote, "--private", onto="none")
    held_push(published, monkeypatch)
    for more in ({"apply": False}, {"onto": "none"}):
        told = " ".join(without_a_pass(published, monkeypatch, **more)["warnings"])
        assert "has no answer" in told and "branch main" in told


def test_the_confirmed_change_never_goes_back(board, monkeypatch):
    without_a_pass(board, monkeypatch, onto=board.tip())
    board.ticket("Two")
    lose_answer(board, monkeypatch)
    board.rewind(run_git(board.remote, "rev-parse", "main~1").stdout.strip())
    assert board.run_pass() == "current"
    assert board.status()["confirmed"]["change"] == json.loads(board.there("board.json"))["change"] == board.state().changes


def test_an_answer_counts_though_the_settings_have_changed(board):
    board.ticket("Two")
    board.refuses("exit 1")
    board.git.after["push"] = lambda: board.settings(files={"index_title": "Other"})
    with pytest.raises(ProjectChoiceError, match="have changed"):
        board.run_pass()
    assert board.open_pushes() == []
    board.refuses(None)
    assert board.run_pass() == "current"
    assert board.status()["earlier_pushes_without_answer"] == 0


def test_what_arrived_is_known_though_the_settings_have_changed(board):
    """Also when the branch is set back and the same commits are refused then."""
    before = board.tip()
    board.ticket("Two")
    title = json.loads(board.file.read_text()).get("files")
    board.git.after["push"] = lambda: board.settings(files={"index_title": "Other"})
    with pytest.raises(ProjectChoiceError, match="have changed"):
        board.run_pass()
    there = board.tip()
    assert board.state().expected == board.state().confirmed_commit == there != before
    assert board.queue() == [] and board.open_pushes() == []

    board.settings(files=title)
    board.rewind(before)
    board.refuses("exit 1")
    assert board.run_pass() in ("stopped", "current")
    board.refuses(None)
    board.rewind(there)
    assert board.run_pass() == "current"
    assert len(board.log()) == 2


@pytest.mark.parametrize("refused", [True, False])
def test_an_answer_counts_though_the_project_has_another_name(board, refused):
    board.ticket("Two")
    other = board.file.with_name("store.json")

    def rename(old, new):
        old.rename(new)
        board.home.data_of("project", "init", new.stem, "--adopt")

    if refused:
        board.refuses("exit 1")
    board.git.after["push"] = lambda: rename(board.file, other)
    with pytest.raises(TaskCoreError):
        board.run_pass()
    rename(other, board.file)
    assert board.open_pushes() == []
    if refused:
        board.refuses(None)
    assert board.run_pass() == "current"
    assert board.status()["earlier_pushes_without_answer"] == 0
    assert sum(line.endswith("created: Two") for line in board.log()) == 1


def test_an_answer_is_not_noted_in_another_board(board):
    with pytest.raises(BoardError, match="another board"):
        with board.open().publication_settle("some-other-id"):
            pass


def test_the_first_settings_go_before_the_first_ticket_after_a_failed_pass(published, monkeypatch):  # noqa: F811
    make_remote(published.remote)
    published.settings(files={"index_title": "Alpha"})
    without_a_pass(published, monkeypatch, "--remote", published.remote, "--private", onto="none")
    published.refuses("exit 1")
    assert published.run_pass() == "failing"
    published.ticket("One")
    published.ticket("Two")
    published.settings(files={"index_title": "Beta"})
    published.refuses(None)
    assert published.run_pass() == "current"
    assert [line.split(" at ")[0].rpartition(" ")[2] for line in published.log()] == [
        "Settings", "One", "Two", "Settings", "board"]
    assert "Alpha" in published.there("board.json", "main~3") and "Beta" in published.there("board.json", "main~1")


def test_the_settings_are_there_from_the_first_commit_after_the_branch_was_removed(board, monkeypatch):
    board.rewind(None)
    without_a_pass(board, monkeypatch, onto="none")
    board.ticket("Two")
    board.settings(files={"index_title": "Beta"})
    assert board.run_pass() == "current"
    assert [line.split(" at ")[0].rpartition(" ")[2] for line in board.log()] == ["Two", "Settings", "board"]
    assert "Beta" in board.there("board.json", "main~2")  # the next that are sent


@pytest.mark.parametrize("later", [False, True])
def test_the_settings_go_with_a_ticket_that_waited_for_a_new_branch(board, monkeypatch, later):
    board.refuses("exit 1")
    board.ticket("Two")
    assert board.run_pass() == "failing"
    board.refuses(None)
    board.rewind(None)
    without_a_pass(board, monkeypatch, onto="none")
    without_a_pass(board, monkeypatch, onto="none")  # once more changes nothing
    if later:
        board.ticket("Three")
    board.settings(files={"index_title": "Beta"})
    assert board.run_pass() == "current"
    names = ["Two", *(["Three"] if later else []), "Settings", "board"]
    assert [line.split(" at ")[0].rpartition(" ")[2] for line in board.log()] == names
    first = f"main~{len(names) - 1}"
    assert "Beta" in board.there("board.json", first)
    assert board.differences(board.home.folder / "check") == []


def test_the_first_ticket_of_a_new_branch_takes_the_next_settings(board, monkeypatch):
    """Older ones are not kept: they could be what the owner dropped."""
    board.settings(files={"index_title": "Alpha"})
    assert board.run_pass() == "current"
    board.refuses("exit 1")
    board.ticket("Two")
    board.settings(files={"index_title": "Beta"})
    board.ticket("Three")
    board.settings(files={"index_title": "Gamma"})
    assert board.run_pass() == "failing"
    board.refuses(None)
    board.rewind(None)
    without_a_pass(board, monkeypatch, onto="none")
    assert board.run_pass() == "current"
    assert [line.split(" at ")[0].rpartition(" ")[2] for line in board.log()] == [
        "Two", "Settings", "Three", "Settings", "board"]
    told = [json.loads(board.there("board.json", f"main~{back}")) for back in (4, 3, 2, 1, 0)]
    assert [one["settings"]["files"]["index_title"] for one in told] == ["Beta", "Beta", "Beta", "Gamma", "Gamma"]
    number = int(re.search(r"Change: (\d+)", run_git(board.remote, "log", "-1", "--format=%b", "main~4").stdout)[1])
    assert told[0]["change"] == number
    assert [one["tickets"] for one in told] == [2, 2, 2, 3, 3]


@pytest.mark.parametrize("noticed", [True, False])
def test_dropped_settings_are_told_nowhere(board, noticed):
    board.refuses("exit 1")
    board.settings(files={"index_title": "Withdrawn"})
    board.ticket("Two")
    (number,) = [entry.change for entry in board.queue() if entry.action == "settings"]
    board.settings(files={"index_title": "Corrected"})
    if noticed:
        board.ticket("Three")
    board.publish("--drop", number, onto=board.tip())
    board.refuses(None)
    board.publish(onto=board.tip())  # also not when it is accepted once more
    assert board.status()["state"] == "current"
    assert "Corrected" in board.there("board.json", "main")
    history = run_git(board.remote, "log", "-p", "--format=%s", "main").stdout
    assert "created: Two" in history and "Withdrawn" not in history


@pytest.mark.parametrize("noticed", [False, True])
@pytest.mark.parametrize("onto", ["there", "none"])
def test_dropped_settings_stay_away_when_more_is_dropped(board, noticed, onto):
    board.refuses("exit 1")
    board.settings(files={"index_title": "Withdrawn"})
    numbers = []
    for title in ("Two", "Spare", "Three"):
        board.ticket(title)
        numbers.append(max(entry.change for entry in board.queue() if entry.ticket_id))
    there = board.tip()
    board.publish("--drop", numbers[0], onto=there)  # they are in force still
    board.settings(files={"index_title": "Corrected"})
    if noticed:
        assert board.run_pass() == "failing"
    if onto == "none":
        board.rewind(None)
    board.publish("--drop", numbers[1], onto=there if onto == "there" else "none")
    board.refuses(None)
    assert board.run_pass() == "current"
    history = run_git(board.remote, "log", "-p", "--format=%s", "main").stdout
    assert "created: Three" in history and "Corrected" in history and "Withdrawn" not in history
    first = run_git(board.remote, "log", "--format=%H", "--grep=created: Three", "main").stdout.strip()
    # On the same branch those that are there still hold for it.
    assert ("Corrected" in board.there("board.json", first)) == (onto == "none")
    assert board.differences(board.home.folder / "check") == []


def test_a_ticket_after_dropped_settings_does_not_tell_them(board):
    """Not while they are in force, and not after a write that was not queued."""
    board.refuses("exit 1")
    board.settings(files={"index_title": "Withdrawn"})
    numbers = []
    for title in ("Two", "Spare", "Three"):
        board.ticket(title)
        numbers.append(max(entry.change for entry in board.queue() if entry.ticket_id))
    board.publish("--drop", numbers[0], onto=board.tip())
    board.ticket("Four")
    address = json.loads(board.home.places.file("shop").read_text())["publish"]
    board.settings(publish=None)
    board.ticket("Off")
    board.settings(publish=address, files={"index_title": "Corrected"})
    board.run_pass()
    board.publish("--drop", numbers[1], onto=board.tip())
    board.settings(files={"index_title": "Later"})
    board.refuses(None)
    assert board.run_pass() == "current"
    history = run_git(board.remote, "log", "-p", "--format=%s", "main").stdout
    assert "Withdrawn" not in history and history.index("Later") < history.index("Corrected")  # the newest first
    first = run_git(board.remote, "log", "--format=%H", "--grep=created: Three", "main").stdout.strip()
    assert "Later" not in board.there("board.json", first)


def test_a_correction_of_dropped_settings_is_not_lost(board):
    board.refuses("exit 1")
    for title in ("Withdrawn", "Corrected"):
        board.settings(files={"index_title": title})
        if title == "Withdrawn":
            board.run_pass()
            (number,) = {entry.change for entry in board.queue()}
    board.publish("--drop", number, onto=board.tip())
    board.settings(files={"index_title": "Later"})
    board.refuses(None)
    assert board.run_pass() == "current"
    history = run_git(board.remote, "log", "-p", "--format=%s", "main").stdout
    assert "Corrected" in history and "Later" in history and "Withdrawn" not in history


def test_a_dropped_ticket_takes_no_settings_from_the_others(board):
    board.settings(files={"index_title": "Alpha"})
    board.run_pass()
    board.refuses("exit 1")
    board.ticket("Two")
    (number,) = {entry.change for entry in board.queue()}
    board.ticket("Three")
    board.settings(files={"index_title": "Beta"})
    board.ticket("Four")
    board.publish(onto=board.tip())
    board.refuses(None)
    assert board.publish("--drop", number, onto=board.tip())[0] == 0
    names = [line.split(" at ")[0].rpartition(" ")[2] for line in board.log()]
    assert names[-4:] == ["Three", "Settings", "Four", "board"]
    assert "Alpha" in board.there("board.json", "main~3") and "Beta" in board.there("board.json", "main~2")


def test_a_ticket_made_while_publishing_was_off_is_not_counted_before(board):
    board.refuses("exit 1")
    board.ticket("Two")
    settings = json.loads(board.home.places.file("shop").read_text())["publish"]
    board.settings(publish=None)
    board.ticket("Three")
    board.settings(publish=settings)
    board.refuses(None)
    board.rewind(None)
    board.publish(onto="none")
    first = run_git(board.remote, "rev-list", "--max-parents=0", "main").stdout.strip()
    assert board.log()[0].endswith("created: Two") and json.loads(board.there("board.json", first))["tickets"] == 2


@pytest.mark.parametrize("words", [["publish", "--hel"], ["publish", "--nonsense"]])
def test_a_command_that_took_too_long_answers_once(board, monkeypatch, capsys, words):
    def slow(*_args, **_more):
        raise publishing.projects.git.TooSlow("git rev-parse took too long")

    monkeypatch.setattr(publishing.projects.git, "repository", slow)
    capsys.readouterr()
    assert cli.main(["--json", "--project", "shop", *words]) == 1
    said = capsys.readouterr()
    assert json.loads(said.out)["ok"] is False and said.err == ""


def test_a_failed_first_pass_without_a_ticket_still_makes_one_commit(published, monkeypatch):  # noqa: F811
    make_remote(published.remote)
    without_a_pass(published, monkeypatch, "--remote", published.remote, "--private", onto="none")
    published.refuses("exit 1")
    published.run_pass()
    published.refuses(None)
    assert published.run_pass() == "current"
    assert len(published.log()) == 1


def test_a_write_that_changes_nothing_queues_no_first_settings(published, monkeypatch):  # noqa: F811
    make_remote(published.remote)
    without_a_pass(published, monkeypatch, "--remote", published.remote, "--private", onto="none")
    before = published.state().changes
    published.open()._relabel(lambda _tickets: [], dry_run=False, commit=True)
    assert published.state().changes == before
    assert published.run_pass() == "current"
    assert len(published.log()) == 1


@pytest.mark.parametrize("command", [
    ["publish", "--background"], ["publish"], ["publish", "--verify"], ["publish", "--verify", "x", "--verify"],
])
def test_a_look_for_the_project_that_takes_too_long_is_noted(board, monkeypatch, command):
    board.ticket("Two")

    def slow(*_args, **_more):
        raise publishing.projects.git.TooSlow("git rev-parse took too long")

    with monkeypatch.context() as patch:
        patch.setattr(publishing.projects.git, "repository", slow)
        assert board.home.run("--project", "shop", *command)[0] == 1
    assert board.state().failure == "too slow" and board.status()["state"] == "failing"
    assert board.run_pass() == "current"


@pytest.mark.parametrize("words", [["--verify", "x"], ["--verify=x"], ["--verify", "-"]])
def test_a_check_of_an_export_that_takes_too_long_says_nothing_of_publishing(board, monkeypatch, words):
    def slow(*_args, **_more):
        raise publishing.projects.git.TooSlow("git rev-parse took too long")

    with monkeypatch.context() as patch:
        patch.setattr(publishing.projects.git, "repository", slow)
        assert board.home.run("--project", "shop", "publish", *words)[0] == 1
    assert board.state().failure == ""


def test_a_lookup_in_the_projects_checkout_that_takes_too_long(board, monkeypatch):
    subprocess.run(["git", "init", "-q", str(board.root)], check=True)
    board.ticket("Two")

    def slow(_folder):
        raise publishing.projects.git.TooSlow("git remote took too long")

    with monkeypatch.context() as patch:
        patch.setattr(publishing.projects.git, "remote_addresses", slow)
        assert board.run_pass() == "failing"
    assert board.state().failure == "too slow"
    assert board.run_pass() == "current"


def test_each_push_without_an_answer_is_counted(board, monkeypatch):
    board.ticket("Two")
    with monkeypatch.context() as patch:
        says(board, patch, "", arrives=False)
        board.run_pass()
        board.run_pass()
    assert board.run_pass() == "current"
    assert board.status()["earlier_pushes_without_answer"] == 2
