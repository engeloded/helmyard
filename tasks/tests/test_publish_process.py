"""The processes that publish: at most two, each with an end, and nothing of them left."""

from __future__ import annotations

import os
import signal
import subprocess
import sys
import threading
import time
from pathlib import Path

import pytest

from sessionbay_tasks import cli, publish_process, publishing
from sessionbay_tasks.errors import BoardError
from tests.support_fake_git import fake_git, guarded_git
from tests.support_projects import START
from tests.support_publish import home, make_remote, published, run_git, shop  # noqa: F401  (fixtures)

LONG = 20.0


def until(true, what: str) -> None:
    end = time.monotonic() + LONG
    while not true():
        assert time.monotonic() < end, what
        time.sleep(0.02)


def alive(pid: int) -> bool:
    try:
        return Path(f"/proc/{pid}/stat").read_text().rpartition(")")[2].split()[0] != "Z"
    except (FileNotFoundError, ProcessLookupError):  # it can go while it is read
        return False


#: A pass that starts a helper which never ends and tells the numbers of both.
_WORK = """
import os, pathlib, signal, subprocess, sys, time
sys.path.insert(0, {source!r})
from sessionbay_tasks import publish_process
folder = pathlib.Path({folder!r})
def work():
    helper = subprocess.Popen(["sleep", "600"])
    (folder / "new").write_text(f"{{os.getpid()}} {{helper.pid}}")
    (folder / "new").rename(folder / "pids")
    {work}
    return 3
{setup}
sys.exit(publish_process.supervised(work, seconds={seconds}))
"""
_WAIT = "while not (folder / 'go').exists(): time.sleep(0.02)"


class Kept:
    """A keeper in a process of its own."""

    def __init__(self, folder: Path, work: str = "pass", seconds: float = 60, setup: str = "") -> None:
        source = str(START.parent)
        code = _WORK.format(source=source, folder=str(folder), work=work, seconds=seconds, setup=setup)
        self.folder = folder
        self.process = subprocess.Popen([sys.executable, "-B", "-c", code], stdout=subprocess.PIPE, text=True)
        until((folder / "pids").exists, "the pass did not start")
        self.pids = [int(pid) for pid in (folder / "pids").read_text().split()]

    def go(self) -> None:
        (self.folder / "go").touch()

    def code(self) -> int:
        return self.process.wait(LONG)

    def assert_nothing_left(self) -> None:
        until(lambda: not any(map(alive, self.pids)), "a process is left")


def test_the_result_and_the_output_are_handed_on(tmp_path):
    kept = Kept(tmp_path, "print('said')")
    assert (kept.code(), kept.process.stdout.read()) == (3, "said\n")
    kept.assert_nothing_left()


@pytest.mark.parametrize("work, code", [
    ("os.kill(os.getpid(), signal.SIGKILL)", 1), ("raise RuntimeError('a login')", 1), ("os._exit(0)", 1),
])
def test_a_pass_that_dies(tmp_path, work, code):
    kept = Kept(tmp_path, work)
    assert kept.code() == code
    kept.assert_nothing_left()


def test_a_pass_that_takes_too_long(tmp_path):
    kept = Kept(tmp_path, "time.sleep(600)", seconds=0.3)
    assert kept.code() == 1
    kept.assert_nothing_left()


@pytest.mark.parametrize("number", [signal.SIGTERM, signal.SIGINT, signal.SIGHUP])
def test_an_ordinary_end_of_the_keeper(tmp_path, number):
    kept = Kept(tmp_path, "time.sleep(600)")
    kept.process.send_signal(number)
    assert kept.code() == 128 + number
    kept.assert_nothing_left()


def test_the_keeper_is_killed_while_the_pass_works(tmp_path):
    kept = Kept(tmp_path, _WAIT)
    kept.process.kill()
    kept.code()
    assert all(map(alive, kept.pids))  # it goes on, and ends its group as its last act
    kept.go()
    kept.assert_nothing_left()


def test_the_keeper_is_killed_when_it_has_the_result(tmp_path):
    kept = Kept(tmp_path, setup="publish_process._end = lambda _child: os.kill(os.getpid(), signal.SIGKILL)")
    assert kept.code() == -signal.SIGKILL
    kept.assert_nothing_left()


def test_without_a_keeper_the_alarm_ends_the_group(tmp_path):
    kept = Kept(tmp_path, "time.sleep(600)", seconds=1, setup="publish_process._LATER_SECONDS = 0")
    kept.process.kill()
    kept.code()
    kept.assert_nothing_left()


# ---------------------------------------------------------------------- one at a time


def taken(folder: Path, name: str) -> bool:
    """Whether somebody holds this lock. Trying it would make a pass believe that another waits."""
    number = (folder / f"{name}.lock").stat().st_ino
    locks = [line.split() for line in Path("/proc/locks").read_text().splitlines()]
    return any(words[1] == "FLOCK" and words[5].endswith(f":{number}") for words in locks)


def test_two_at_most_and_the_second_reads_after_the_first(tmp_path):
    folder, seen, release = tmp_path / "shop.publish", [], threading.Event()

    def one(name: str, wait: bool) -> None:
        with publish_process.turn(folder, wait=wait) as mine:
            seen.append((name, mine))
            if name == "first":
                release.wait(LONG)

    first = threading.Thread(target=one, args=("first", False))
    first.start()
    until(lambda: seen, "the first has no turn")
    second = threading.Thread(target=one, args=("second", False))
    second.start()
    until(lambda: taken(folder, "next"), "the second does not wait")
    one("third", False)
    assert seen == [("first", True), ("third", False)]

    release.set()
    first.join()
    second.join()
    assert seen[-1] == ("second", True)
    assert not taken(folder, "next") and not taken(folder, "pass")


def test_a_folder_that_is_not_private_is_refused(tmp_path):
    (tmp_path / "real").mkdir(mode=0o700)
    (tmp_path / "link").symlink_to(tmp_path / "real")
    (tmp_path / "open").mkdir()
    (tmp_path / "open").chmod(0o755)
    for name, words in (("link", "real folder"), ("open", "chmod 700")):
        with pytest.raises(BoardError, match=words):
            publish_process.private_folder(tmp_path / name)


# ---------------------------------------------------------------------- the whole program


@pytest.fixture()
def alone(published, tmp_path, monkeypatch):  # noqa: F811
    """Turned on, and from now on with real processes."""
    published.ticket("One")
    published.on()
    monkeypatch.undo()
    for name, value in (
        ("SESSIONBAY_TASKS_SETTINGS", published.home.places.settings),
        ("SESSIONBAY_TASKS_OWN_FOLDERS", os.pathsep.join(map(str, published.home.places.own))),
        ("SESSIONBAY_TASKS_BOARDS", published.home.places.boards),
    ):
        monkeypatch.setenv(name, str(value))
    refused = guarded_git(tmp_path / "guard", tmp_path, monkeypatch)
    yield published
    assert not refused.exists(), refused.read_text()


def passed_of(refused: Path) -> Path:
    return refused.with_name("refused.passed")


def test_the_guard_of_the_processes_refuses(tmp_path, monkeypatch):
    inside, outside = tmp_path / "in", tmp_path / "out.git"
    inside.mkdir()
    cache = inside / "a.git"
    for path in (cache, inside / "b.git", outside):
        make_remote(path)
    (inside / "link.git").symlink_to(outside)
    ids = run_git(cache, "fast-import", "--quiet", cwd=tmp_path, input="".join(
        f"commit refs/heads/{name}\nmark :{mark}\ncommitter a <a> 1700000000 +0000\ndata 1\n{mark}\n{start}\n"
        for name, mark, start in (("x", 1, ""), ("y", 2, "from :1\n"), ("z", 3, ""))
    ) + "get-mark :1\nget-mark :2\nget-mark :3\n").stdout.split()
    with (cache / "config").open("a") as config:
        for name, address in (("1", inside / "b.git"), ("2", outside), ("3", inside / "link.git")):
            config.write(f'[remote "pass-{name}"]\n url = {address}\n')
    refused = guarded_git(tmp_path / "guard", inside, monkeypatch)

    def push(*words: object) -> int:
        command = ["git", "-c", "gc.auto=0", f"--git-dir={cache}", "push", "--porcelain", *map(str, words)]
        return subprocess.run(command, cwd=tmp_path, capture_output=True).returncode

    ref, lease = "refs/heads/main", "--force-with-lease=refs/heads/main:"
    wrong = [
        (lease, outside, f"{ids[0]}:{ref}"), (lease, inside / "b.git", f"{ids[0]}:{ref}"),
        (lease, "pass-2", f"{ids[0]}:{ref}"), (lease, "pass-3", f"{ids[0]}:{ref}"), (lease, "pass-4", f"{ids[0]}:{ref}"),
        ("pass-1", f"{ids[0]}:{ref}"), (lease, lease, "pass-1", f"{ids[0]}:{ref}"),
        (lease, "--force", "pass-1", f"{ids[0]}:{ref}"), (lease, "pass-1", f"+{ids[0]}:{ref}"), (lease, "pass-1"),
        (lease, "pass-1", f"{ids[0]}:refs/heads/other"), (lease, "pass-1", f"{ids[0]}:{ref}", f"{ids[1]}:refs/heads/b"),
        (f"{lease}{ids[0]}", "pass-1", f"{ids[2]}:{ref}"), (f"{lease}refs/heads/x", "pass-1", f"{ids[1]}:{ref}"),
    ]
    assert [words for words in wrong if push(*words) != 97] == []
    assert len(refused.read_text().splitlines()) == len(wrong)
    apart = ["git", "--git-dir", str(cache), "push", "--force", "pass-1", f"{ids[0]}:{ref}"]
    assert subprocess.run(apart, cwd=tmp_path, capture_output=True).returncode == 97
    apart = ["git", "--namespace=x", f"--git-dir={cache}", "push", "--force", "pass-1", f"{ids[0]}:{ref}"]
    assert subprocess.run(apart, cwd=tmp_path, capture_output=True).returncode == 97
    assert not passed_of(refused).exists()
    assert push(lease, "pass-1", f"{ids[0]}:{ref}") == 0
    assert push(f"{lease}{ids[0]}", "pass-1", f"{ids[1]}:{ref}") == 0
    assert len(passed_of(refused).read_text().splitlines()) == 2


def taskctl(board, *args: str) -> subprocess.CompletedProcess:
    return board.home.process("--project", "shop", *args, at=board.home.folder)


def create(board, title: str) -> None:
    done = taskctl(board, "create", "--title", title, "--type", "Task", "--priority", "P2", "--component", "Till",
                   "--effort", "S")
    assert done.returncode == 0, done.stderr


def passes(board) -> list[str]:
    """The numbers of the processes that publish this test's board."""
    found = subprocess.run(["ps", "-ww", "-eo", "pid,args"], capture_output=True, text=True).stdout.splitlines()
    mine = str(board.home.places.settings).encode()
    pids = [line.split()[0] for line in found if "publish --background" in line]

    def is_mine(pid: str) -> bool:
        try:
            return mine in Path(f"/proc/{pid}/environ").read_bytes()
        except OSError:
            return False

    return [pid for pid in pids if is_mine(pid)]


def test_a_write_sends_by_itself(alone, tmp_path):
    passed = passed_of(tmp_path / "guard/refused")
    assert not passed.exists()
    create(alone, "Two")
    until(lambda: alone.log()[-1].endswith("created: Two"), "it did not arrive")
    assert len(passed.read_text().splitlines()) == 1  # the guard is in front of the real processes
    until(lambda: alone.status()["state"] == "current" and not passes(alone), "it did not end")


def test_three_writers_during_one_pass(alone, tmp_path):
    go = tmp_path / "go"
    alone.refuses(f"touch {tmp_path}/held; while [ -d {tmp_path} ] && [ ! -e {go} ]; do sleep 0.05; done")
    create(alone, "T1")
    until((tmp_path / "held").exists, "the push was not held")
    for number in (2, 3, 4):
        create(alone, f"T{number}")
    until(lambda: 3 <= len(passes(alone)) <= 4, "not two passes and their keepers")
    go.touch()
    until(lambda: alone.status()["state"] == "current" and not passes(alone), "it did not end")
    assert [line.rpartition(" ")[2] for line in alone.log()[1:]] == ["T1", "T2", "T3", "T4"]


def test_a_pass_is_killed_while_it_pushes(alone, tmp_path):
    go = tmp_path / "go"
    # The hook outlives the killed pass. Without the folder check it would wait for ever once the test's folder is gone.
    alone.refuses(
        f"[ -e {tmp_path}/held ] && exit 0; touch {tmp_path}/held; "
        f"while [ -d {tmp_path} ] && [ ! -e {go} ]; do sleep 0.05; done")
    create(alone, "Two")
    until((tmp_path / "held").exists, "the push was not held")
    found = passes(alone)
    assert len(found) == 2
    for pid in found:
        os.kill(int(pid), signal.SIGKILL)
    until(lambda: not passes(alone), "it lives")

    done = taskctl(alone, "publish")
    go.touch()  # the held push lands on a branch that has moved
    assert done.returncode == 0, done.stdout + done.stderr
    assert len(alone.log()) == 2
    assert alone.status()["state"] == "current"


def test_a_pass_is_killed_while_it_imports(alone, tmp_path, monkeypatch):
    """The real import lives on, and ends while and after others work with the repository."""
    held, go, done, marks, stream = (tmp_path / name for name in ("held", "go", "done", "marks", "stream"))
    slowly = "sleep 0.05; n=$((n+1)); done"
    with monkeypatch.context() as patch:
        # It has made its commits when it tells their marks. The end of its input comes later.
        fake_git(tmp_path / "bin", patch, fast_import=(
            f"{{ tee {stream}; n=0; while [ ! -s {marks} ] && [ $n -lt 600 ]; do {slowly}; touch {held};"
            f" n=0; while [ ! -e {go} ] && [ $n -lt 600 ]; do {slowly}; }} | real \"$@\" > {marks};"
            f" echo $? > {done}; exit 0"))
        create(alone, "Two")
        until(held.exists, "the import was not held")
    assert len(marks.read_text().split()) == 1
    ref = stream.read_text().partition("commit ")[2].partition("\n")[0]
    assert ref.startswith("refs/pass/")
    found = passes(alone)
    assert len(found) == 2
    for pid in found:
        os.kill(int(pid), signal.SIGKILL)
    until(lambda: not passes(alone), "it lives")

    assert taskctl(alone, "publish", "--verify").returncode == 0
    assert not done.exists() and ref not in run_git(alone.cache, "for-each-ref").stdout
    go.touch()
    until(lambda: done.exists() and done.read_text().strip(), "the import did not end")
    assert done.read_text().strip() == "0"
    assert run_git(alone.cache, "rev-parse", ref).stdout.split() == marks.read_text().split()
    assert taskctl(alone, "publish", "--verify").returncode == 0
    create(alone, "Three")
    assert taskctl(alone, "publish", "--verify").returncode == 0
    assert [line.rpartition(" ")[2] for line in alone.log()[1:]] == ["Two", "Three"]


def test_an_older_engine_that_waits_during_an_upgrade_ends(alone, tmp_path):
    folder, there = alone.cache.parent, alone.tip()
    with publish_process.turn(folder, wait=True):
        create(alone, "Two")
        until(lambda: taken(folder, "next"), "it does not wait")
        db = publishing.projects.database.sqlite3.connect(alone.path)
        db.execute(f"PRAGMA user_version = {publishing.projects.database.schema.version() + 1}")
        db.close()
    until(lambda: not passes(alone), "it did not end")
    assert alone.tip() == there


def test_how_the_background_ends(alone):
    assert taskctl(alone, "publish", "--background").returncode == 0
    away = alone.outage()
    create(alone, "Two")
    until(lambda: alone.status()["state"] == "failing" and not passes(alone), "it did not end")
    assert taskctl(alone, "publish", "--background").returncode == 1
    assert away.exists()


def test_a_look_at_the_projects_that_hangs_has_a_keeper(alone, tmp_path, monkeypatch):
    """The choice of the project asks Git before anything else, and must end too."""
    pids = tmp_path / "pids"
    fake_git(tmp_path / "bin", monkeypatch, rev_parse=f"echo $$ >> {pids}; exec sleep 600")
    command = subprocess.Popen(
        [sys.executable, "-I", "-B", str(START), "--project", "shop", "publish", "--background"], cwd="/")
    until(pids.exists, "Git was not asked")
    command.terminate()
    assert command.wait(LONG) == 128 + signal.SIGTERM
    until(lambda: not any(alive(int(pid)) for pid in pids.read_text().split()), "Git is left")


@pytest.mark.parametrize("words", [
    ["--project", "shop", "publish"], ["--project", "shop", "--j", "publish"], ["--js", "--project=shop", "publish"],
    ["--project", "shop", "--", "publish"], ["project", "publish", "shop"], ["--jso", "project", "publish", "shop"],
])
def test_every_way_to_write_the_command_has_a_keeper(published, monkeypatch, words):  # noqa: F811
    kept = []
    monkeypatch.setattr(publish_process, "supervised", lambda _work: kept.append(words) or 7)
    assert cli.main(words) == 7 and kept == [words]


def test_the_mark_before_the_command_changes_nothing(published, monkeypatch):  # noqa: F811
    """What Python's parser makes of it differs by version, but it never becomes another command."""
    monkeypatch.chdir(published.home.folder)
    try:
        assert cli.main(["--", "project", "publish", "shop", "--off"]) == 0
    except SystemExit as end:
        assert end.code == 2


def test_a_short_form_of_the_project_is_refused_before_git_is_asked(published, monkeypatch):  # noqa: F811
    monkeypatch.setattr(cli, "_choose", lambda *_args: pytest.fail("it looked for a project"))
    for words in (["--proj", "shop", "publish"], ["--p=shop", "publish"]):
        assert cli.main(words) == 1


def test_the_words_of_the_parser(alone):
    done = taskctl(alone, "publish", "--nonsense")
    assert done.returncode == 2 and "--nonsense" in done.stderr
    assert taskctl(alone, "publish", "--help").returncode == 0


def test_a_start_that_fails_is_no_failure_of_the_write(monkeypatch):
    monkeypatch.setattr(publish_process.sys, "executable", "/nowhere/python")
    publish_process.start("shop")


def test_an_older_engine_that_waited_ends(published):  # noqa: F811
    published.ticket()
    published.on()
    published.ticket("Two")
    there, later = published.tip(), publishing.projects.database.schema.version() + 1
    db = publishing.projects.database.sqlite3.connect(published.path)
    db.execute(f"PRAGMA user_version = {later}")
    db.close()
    published.git.calls.clear()

    assert cli.main(["--project", "shop", "publish", "--background"]) == 1
    assert published.git.calls == [] and published.tip() == there


# ---------------------------------------------------------------------- a Git that hangs


def test_a_git_that_hangs_with_a_helper(published, tmp_path, monkeypatch):  # noqa: F811
    published.ticket()
    published.on()
    published.ticket("Two")
    pids = tmp_path / "pids"
    fake_git(tmp_path / "bin", monkeypatch, ls_remote=f"sleep 600 & echo $$ $! >> {pids}; wait")
    monkeypatch.setattr("sessionbay_tasks.publication_git.TRANSFER_SECONDS", 0.4)
    assert published.run_pass() == "failing"
    assert "took too long" in published.status()["reason"]
    git, helper = map(int, pids.read_text().split())
    assert not alive(git)
    os.kill(helper, signal.SIGKILL)  # which the keeper would do, and there is none here


def test_the_keeper_ends_a_helper_of_git(alone, tmp_path, monkeypatch):
    pids = tmp_path / "pids"
    fake_git(tmp_path / "bin", monkeypatch, ls_remote=f"sleep 600 >/dev/null 2>&1 & echo $! >> {pids}; exit 1")
    done = taskctl(alone, "update", next(iter(alone.open().list())).id, "--priority", "P1")
    assert done.returncode == 0, done.stderr
    until(lambda: alone.status()["state"] == "failing" and not passes(alone), "it did not end")
    until(lambda: not any(alive(int(pid)) for pid in pids.read_text().split()), "a helper is left")
