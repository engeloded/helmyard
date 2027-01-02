"""What the user's Git has and says: nobody is asked, nothing is told, and what was checked is used."""

from __future__ import annotations

import hashlib
import http.server
import itertools
import json
import os
import re
import subprocess
import threading

import pytest

from sessionbay_tasks import cli, publication_address, publication_git, publication_words, publishing
from sessionbay_tasks.settings import Publish
from tests.support_fake_git import fake_git
from tests.support_publish import home, make_remote, published, run_git, shop  # noqa: F401  (fixtures)

SECRET = "hunter2"


@pytest.fixture()
def board(published):  # noqa: F811
    published.ticket("One")
    published.on()
    published.ticket("Two")
    return published


@pytest.fixture()
def config(tmp_path, monkeypatch):
    """Writes the user's Git configuration."""
    file = tmp_path / "gitconfig"
    monkeypatch.setenv("GIT_CONFIG_GLOBAL", str(file))
    return file.write_text


@pytest.mark.parametrize("said, words", [
    (f"fatal: Authentication failed for 'https://me:{SECRET}@host/x'", "refused the login"),
    (f"fatal: could not read Password for 'https://{SECRET}@host': terminal prompts disabled", "refused the login"),
    (f"remote: {SECRET} Repository not found.", "no such repository"),
    (f"fatal: unable to access 'https://{SECRET}/': Could not resolve host: x", "does not answer"),
    (f"error: {SECRET} No space left on device", "disk is full"),
    (f"fatal: detected dubious ownership in repository at '/{SECRET}'", "safe.directory"),
    (f"what {SECRET} is this", "Git failed"),
])
def test_what_git_says_is_never_told(board, tmp_path, monkeypatch, said, words, capsys):
    fake_git(tmp_path / "bin", monkeypatch, ls_remote=f'echo "{said}" >&2; exit 128')
    capsys.readouterr()
    assert cli.main(["--json", "--project", "shop", "publish"]) == 1
    told = capsys.readouterr()
    answer = json.loads(told.out)["data"]
    assert answer["state"] == "failing" and words in answer["reason"]
    assert SECRET not in told.out + told.err
    for path in board.home.data.rglob("*"):
        assert not path.is_file() or SECRET.encode() not in path.read_bytes(), path


@pytest.mark.parametrize("version, works", [("2.31.9", False), ("2.32.0", True), ("3.0.1", True)])
def test_the_least_git(board, tmp_path, monkeypatch, version, works):
    fake_git(tmp_path / "bin", monkeypatch, version=f"echo git version {version}; exit 0")
    assert (board.run_pass() == "current") is works
    assert works or "older than 2.32" in board.status()["reason"]


def test_no_git(board, tmp_path, monkeypatch):
    (tmp_path / "empty").mkdir()
    monkeypatch.setattr(publication_git.git, "quiet_environment", lambda: {"PATH": str(tmp_path / "empty")})
    assert board.run_pass() == "failing"
    assert "Git is missing" in board.status()["reason"]


def test_what_the_user_set_does_not_win(board, config, tmp_path, monkeypatch):
    trace, hooked, hooks = tmp_path / "trace", tmp_path / "hooked", tmp_path / "hooks"
    hooks.mkdir()
    for name in ("pre-push", "reference-transaction", "pre-auto-gc"):
        (hooks / name).write_text(f"#!/bin/sh\necho $0 $(ps -o args= -p $PPID) >> {hooked}\n")
        (hooks / name).chmod(0o755)
    config(f"""
[core]
 hooksPath = {hooks}
[commit]
 gpgSign = true
[push]
 gpgSign = true
[gc]
 auto = 1
[safe]
 bareRepository = explicit
[init]
 defaultObjectFormat = sha256
[trace2]
 eventTarget = {trace}
 normalTarget = {trace}
""")
    for name in ("GIT_TRACE", "GIT_TRACE_CURL", "GIT_TRACE2_EVENT"):
        monkeypatch.setenv(name, str(trace))
    monkeypatch.setenv("GIT_CURL_VERBOSE", "1")

    assert board.home.run("--project", "shop", "publish")[1]["data"]["state"] == "current"
    assert not hooked.exists() and not trace.exists()


# ---------------------------------------------------------------------- the address


@pytest.mark.parametrize("rewrite", ["insteadOf", "pushInsteadOf"])
def test_an_address_that_git_changes(board, config, tmp_path, rewrite):
    make_remote(tmp_path / "other.git")
    config(f'[url "{tmp_path}/other.git"]\n {rewrite} = {board.remote}\n')
    for _again in range(2):
        assert board.run_pass() == "stopped"
    assert "changes this address" in board.status()["reason"]
    assert run_git(tmp_path / "other.git", "for-each-ref").stdout == ""
    config("")
    assert board.run_pass() == "current"


def test_a_rewrite_after_the_check_has_no_effect(board, config, tmp_path):
    make_remote(tmp_path / "other.git")
    config("")
    rewrite = f'[url "{tmp_path}/other.git"]\n insteadOf = {board.remote}\n'
    board.git.before["push"] = lambda: config(rewrite)
    assert board.run_pass() == "current"
    assert run_git(tmp_path / "other.git", "for-each-ref").stdout == ""
    assert len(board.log()) == 2


@pytest.mark.parametrize("file", ["config", "config.worktree"])
@pytest.mark.parametrize("words", [
    '[http "https://git.example/"]\n followRedirects = true\n extraHeader = X: y\n proxy = http://localhost:1\n',
    '[url "{other}"]\n insteadOf = {mine}\n',
    '[url "{other}"]\n pushInsteadOf = {mine}\n',
    '[credential "https://git.example"]\n helper = !touch {ran}\n',
    '[core]\n sshCommand = touch {ran}\n',
    '[include]\n path = {more}\n',
    '[remote "pass-0011223344556677"]\n url = {mine}\n pushurl = {other}\n proxy = http://localhost:1\n',
])
def test_nothing_but_the_program_sets_up_its_own_repository(board, tmp_path, file, words):
    """What stands in there would win over the user's configuration, and partly over the program's."""
    other, more = tmp_path / "other.git", tmp_path / "more"
    make_remote(other)
    more.write_text(f'[url "{other}"]\n insteadOf = {board.remote}\n')
    cache = publishing.repository_path(board.open().project)

    def keys() -> set[str]:
        names = run_git(cache, "config", "--includes", "--show-scope", "--name-only", "--list").stdout.splitlines()
        return {re.sub("pass-[0-9a-f]+", "pass", name) for name in names if name.startswith(("local", "worktree"))}

    clean, folder = keys(), cache.stat().st_ino
    with (cache / "config").open("a") as config:
        config.write("[extensions]\n worktreeConfig = true\n" if file != "config" else "")
    with (cache / file).open("a") as config:
        config.write(words.format(mine=board.remote, other=other, ran=tmp_path / "ran", more=more))
    assert keys() != clean
    board.ticket("Three")
    assert board.run_pass() == "current"
    assert run_git(other, "for-each-ref").stdout == "" and not (tmp_path / "ran").exists()
    assert keys() == clean and cache.stat().st_ino == folder


@pytest.mark.parametrize("name", ["config", "commondir"])
def test_a_configuration_that_lies_elsewhere_is_left_alone(board, tmp_path, name):
    """The program makes its repository anew, and does not write into the file of somebody else."""
    cache, mine = publishing.repository_path(board.open().project), tmp_path / "mine"
    if name == "config":
        mine.write_text((cache / name).read_text() + "[user]\n name = Somebody\n")
        (cache / name).unlink()
        (cache / name).symlink_to(mine)
    else:
        make_remote(mine)
        (cache / name).write_text(f"{mine}\n")
    before = mine.read_text() if mine.is_file() else (mine / "config").read_text()
    board.ticket("Two")
    assert board.run_pass() == "current"
    assert before == (mine.read_text() if mine.is_file() else (mine / "config").read_text())
    assert not (cache / name).is_symlink() and not (cache / "commondir").exists()


def test_the_users_configuration_counts(board, config, tmp_path, monkeypatch):
    """A login, an included file, a value without "=", and an include for this remote alone."""
    (tmp_path / "included").write_text("[included]\n one = 1\n")
    (tmp_path / "for-remote").write_text("[credential]\n username = chosen\n")
    config(f"""
[credential]
 helper = mine
[a]
 flag
[include]
 path = {tmp_path}/included
[includeIf "hasconfig:remote.*.url:{board.remote}"]
 path = {tmp_path}/for-remote
""")
    seen = tmp_path / "seen"
    fake_git(tmp_path / "bin", monkeypatch, push=f"""for key in credential.helper included.one a.flag credential.username; do
      real "$2" --version >/dev/null 2>&1; real config --get-all $key >> {seen}; done""")
    assert board.run_pass() == "current"
    assert seen.read_text().split() == ["mine", "1", "true", "chosen"]


def test_the_projects_own_repository(published, monkeypatch):  # noqa: F811
    published.ticket()
    origin = published.home.folder / "origin.git"
    make_remote(origin)
    subprocess.run(["git", "-C", str(published.root), "remote", "add", "origin", str(origin)], check=True)
    for remote in (origin, f"file://{origin}"):
        code, answer = published.publish("--remote", remote, "--private", onto="none")
        assert code == 1 and "project's own repository" in answer["error"]
    assert run_git(origin, "for-each-ref").stdout == ""


def test_the_projects_own_repository_by_another_path(published, tmp_path):  # noqa: F811
    published.ticket()
    origin, inside = published.root.parent / "origin.git", published.root / "inside.git"
    make_remote(origin)
    make_remote(inside)
    subprocess.run(["git", "-C", str(published.root), "remote", "add", "origin", "../origin.git"], check=True)
    (tmp_path / "link.git").symlink_to(inside)
    for remote, words in ((origin, "own repository"), (tmp_path / "link.git", "own folder")):
        code, answer = published.publish("--remote", remote, "--private", onto="none")
        assert code == 1 and words in answer["error"]


def test_a_remote_of_the_project_that_holds_a_login(published, tmp_path, monkeypatch):  # noqa: F811
    published.ticket()
    published.on()
    published.ticket("Two")
    subprocess.run(["git", "-C", str(published.root), "remote", "add", "origin", f"https://me:{SECRET}@host/x"], check=True)
    fake_git(tmp_path / "bin", monkeypatch, remote=f'case "$*" in *get-url*) ;; *) echo "fatal: {SECRET}" >&2; exit 128 ;; esac')
    code, answer = published.home.run("--project", "shop", "publish")
    assert code == 1 and SECRET not in str(answer)


def test_only_a_wish_for_a_login_says_that_it_is_not_public(tmp_path, monkeypatch):
    repository = publication_git.Repository(tmp_path / "a.git", publication_git.Publish("https://host.example/x", "main"))
    for said, answer in (
        ("fatal: could not read Username for 'https://host.example': terminal prompts disabled", False),
        ("remote: Sign in\nfatal: Authentication failed for 'https://host.example/x/'", False),
        ("fatal: could not read Username for 'https://other.example': terminal prompts disabled", None),
        ("remote: backend returned error: 401\n"
         "fatal: unable to access 'https://host.example/x/': The requested URL returned error: 503", None),
        ("error: something\nfatal: could not read Username for 'https://host.example': no", None),
        ("fatal: unable to access 'https://host.example/x/': error setting certificate file: Permission denied", None),
        ("fatal: unable to access 'https://host.example/x/': The requested URL returned error: 403", None),
        ("remote: Repository not found.", None),
    ):
        with monkeypatch.context() as patch:
            patch.setattr(publication_git, "_run", lambda *_a, said=said, **_m: subprocess.CompletedProcess([], 128, b"", said.encode()))
            assert repository.is_public() is answer, said


class WantsLogin(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(int(self.path.split("/")[1]))
        self.send_header("WWW-Authenticate", 'Basic realm="x"')
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *_args):
        pass


def test_what_the_real_git_says_of_a_server_that_wants_a_login(tmp_path, monkeypatch):
    """Its words differ by version, and with whether it may ask."""
    server = http.server.HTTPServer(("127.0.0.1", 0), WantsLogin)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        for code, private in ((401, False), (403, None), (404, None), (503, None)):
            address = f"http://127.0.0.1:{server.server_port}/{code}/x.git"
            repository = publication_git.Repository(tmp_path / f"{code}.git", publication_git.Publish(address, "main"))
            monkeypatch.setattr(publication_git, "public_address", lambda remote: remote)
            # Only https counts, which would need a certificate here.
            monkeypatch.setattr(publication_git, "ANONYMOUS", "http:")
            assert repository.is_public() is private, code
            done = repository._git("ls-remote", repository._name)
            said = done.stderr.decode()
            assert publication_words.never_sent(said, address) is (code != 503), said
            assert (publication_git.judged(done.stderr) == publication_git.LOGIN) is (code in (401, 403)), said
    finally:
        server.shutdown()
        server.server_close()


@pytest.mark.parametrize("said, never", [
    ("fatal: unable to access 'https://host/me/x.git/': Could not resolve host: host", True),
    ("remote: Write access not granted.\nfatal: unable to access 'https://host/me/x/': The requested URL returned error: 403",
     True),
    ("fatal: could not read Password for 'https://me@host': terminal prompts disabled", True),
    ("fatal: repository 'https://host/me/x/' not found", True),
    ("fatal: '/a' does not appear to be a git repository\nfatal: Could not read from remote repository.", True),
    ("fatal: the remote end hung up upon initial contact", True),
    ("fatal: the receiving end does not support this repository's hash algorithm", True),
    ("fatal: Authentication failed for 'https://host/me/other/'", False),
    ("fatal: could not read Username for 'https://other': terminal prompts disabled", False),
    ("fatal: Authentication failed for 'https://host/me/x/'\nfatal: protocol error: bad line length", False),
    ("fatal: Could not read from remote repository.\nerror: failed to push some refs to 'https://host/me/x'", False),
    ("error: RPC failed; HTTP 403\nfatal: Could not read from remote repository.", False),
    ("send-pack: unexpected disconnect while reading sideband packet\nfatal: Could not read from remote repository.", False),
    ("remote: fatal: Could not read from remote repository.", False), ("Connection closed by host port 22", False),
    ("fatal: protocol error: bad line length character: nope\nfatal: Could not read from remote repository.", False),
    ("fatal: Authentication failed for 'https://host/me/x/'\nfatal: Could not read from remote repository.", False),
    ("fatal: detected dubious ownership in repository at '/a'\nTo add an exception\n"
     "fatal: Could not read from remote repository.", True),
    ("ERROR: Permission to me/send-pack.git denied\nfatal: Could not read from remote repository.", True),
])
def test_what_proves_that_nothing_was_sent(said, never):
    assert publication_words.never_sent(said, "https://host/me/x.git") is never


def test_a_repository_with_the_name_of_a_failure():
    said = "fatal: unable to access 'https://host/me/send-pack.git/': The requested URL returned error: 403"
    assert publication_words.never_sent(said, "https://host/me/send-pack.git")


def test_the_projects_own_repository_is_found_as_git_finds_it(published, tmp_path):  # noqa: F811
    """A folder of that name which is no repository is passed over, and a file:// address is decoded."""
    published.ticket()
    origin, decoy = tmp_path / "repo.git", tmp_path / "repo"
    make_remote(origin)
    decoy.mkdir()
    git = ["git", "-C", str(published.root)]
    subprocess.run([*git, "remote", "add", "origin", str(decoy)], check=True)
    for address in (
        decoy, f"{decoy}/", f"file://{tmp_path}/%72epo", f"file://{origin}", f"file://localhost{origin}",
        f"file://localhost{decoy}//",
    ):
        subprocess.run([*git, "remote", "set-url", "origin", str(address)], check=True)
        subprocess.run([*git, "ls-remote", "origin"], check=True)  # Git finds it
        code, answer = published.publish("--remote", origin, "--private", onto="none")
        assert code == 1 and "own repository" in answer["error"], address


@pytest.mark.skipif(os.geteuid() == 0, reason="root reads everything")
def test_the_unreadable_folder_of_another_board_stops_no_write(published, tmp_path):  # noqa: F811
    make_remote(published.remote)
    published.publishes()
    other, kept = tmp_path / "other", tmp_path / "kept.git"
    subprocess.run(["git", "init", "-q", f"--separate-git-dir={kept}", str(other)], check=True)
    home, root = published.home, tmp_path / "second"
    root.mkdir()
    home.data_of("project", "add", "second", "--root", root, "--prefix", "TWO", "--database")
    file = home.places.file("second")
    file.write_text(json.dumps({**json.loads(file.read_text()), "publish": {"remote": str(other)}}))
    (other / ".git").chmod(0)
    try:
        code, answer = home.run("--project", "shop", "create", "--title", "x", "--type", "Task", "--priority", "P2",
                                "--component", "Till", "--effort", "S")
        assert code == 0, answer
        # To send tickets somewhere, it has to be known that nobody else does.
        assert published.publish("--remote", published.remote, "--private", onto="none")[0] == 1
    finally:
        (other / ".git").chmod(0o600)
    assert published.publish("--remote", published.remote, "--private", onto="none")[0] == 0


def test_a_repository_that_is_away_is_not_taken_for_its_neighbour(published, tmp_path):  # noqa: F811
    """Git would find box.git at an empty folder box. That stops no write to another board."""
    box = tmp_path / "box"
    for folder in (box, tmp_path / "box.git"):
        make_remote(folder)
    published.publish("--remote", box, "--private", onto="none")
    home, root = published.home, tmp_path / "second"
    root.mkdir()
    home.data_of("project", "add", "second", "--root", root, "--prefix", "TWO", "--database")
    code, answer = home.run("project", "publish", "second", "--remote", tmp_path / "box.git", "--private",
                            "--onto", "none", "--apply")
    assert code == 0, answer
    box.rename(tmp_path / "away")
    box.mkdir()
    for name in ("second", "shop"):
        code, answer = home.run("--project", name, "create", "--title", "x", "--type", "Task", "--priority", "P2",
                                "--component", "Till", "--effort", "S")
        assert code == 0, answer
    code, answer = published.publish("--remote", box, "--private", onto="none")
    assert code == 1 and "same branch of one repository" in answer["error"]


def test_a_folder_that_leads_to_another_board_since_is_not_sent_to(published, tmp_path, monkeypatch):  # noqa: F811
    box, theirs = tmp_path / "box", tmp_path / "box.git"
    for folder in (box, theirs):
        make_remote(folder)
    home, root = published.home, tmp_path / "second"
    root.mkdir()
    home.data_of("project", "add", "second", "--root", root, "--prefix", "TWO", "--database")
    with monkeypatch.context() as patch:
        patch.setattr(publishing, "run_pass", lambda _backend: None)
        published.publish("--remote", box, "--private", onto="none")
        answer = home.run("project", "publish", "second", "--remote", theirs, "--private", "--onto", "none", "--apply")[1]
        assert answer["data"]["applied"], answer
    published.ticket("One")
    box.rename(tmp_path / "away")
    tree = run_git(theirs, "mktree", input="").stdout.strip()
    who = ["-c", "user.name=a", "-c", "user.email=a"]
    commit = run_git(theirs, *who, "commit-tree", "-m", "x", tree).stdout.strip()
    run_git(theirs, "update-ref", "refs/heads/trunk", commit)
    run_git(theirs, "worktree", "add", "-q", str(box), "trunk")
    before = len(published.git.pushes)
    assert published.run_pass() == "stopped"
    assert "same branch of one repository" in published.status()["reason"]
    assert len(published.git.pushes) == before


def test_an_added_checkout_is_the_same_repository(published, tmp_path):  # noqa: F811
    published.ticket()
    who = ["-c", "user.name=a", "-c", "user.email=a"]
    root, added = published.root, tmp_path / "added"
    if not (root / ".git").exists():
        subprocess.run(["git", "init", "-q", str(root)], check=True)
    subprocess.run(["git", "-C", str(root), *who, "commit", "-q", "--allow-empty", "-m", "x"], check=True)
    subprocess.run(["git", "-C", str(root), "worktree", "add", "-q", "--detach", str(added)], check=True)
    code, answer = published.publish("--remote", added, "--branch", "board", "--private", onto="none")
    assert code == 1 and "own repository" in answer["error"]
    branches = subprocess.run(["git", "-C", str(root), "branch", "--list", "board"], capture_output=True, text=True)
    assert branches.stdout == ""


def test_a_quiet_lookup_has_an_alarm_of_its_own(tmp_path, monkeypatch):
    """For the case that nobody is left who could end it."""
    given = []
    monkeypatch.setattr(publication_git.git.subprocess, "run", lambda *_a, **more: given.append(more) or subprocess.CompletedProcess([], 0, "", ""))
    monkeypatch.setattr(publication_git.git.signal, "alarm", lambda seconds: given.append(seconds))
    publication_git.git._run(tmp_path, "status")
    assert given.pop()["preexec_fn"] is None
    with publication_git.git.alone():
        publication_git.git._run(tmp_path, "status")
    given[0]["preexec_fn"]()
    assert given[0]["timeout"] == 60 and given[1] == 65


def test_the_same_address_in_other_words():
    same = publication_address.same_repository
    for other in ("https://host/me/x", "ssh://git@host/me/x.git", "git@host:me/x.git", "https://HOST/me/x.git/",
                  "https://me@host/me/x.git", "https://host:443/me/x", "ssh://git@host:22/me/x"):
        assert same("https://host/me/x.git", other), other
    assert not same("https://host/me/x", "https://host/me/y")
    assert not same("/srv/Me", "/srv/me")


# ---------------------------------------------------------------------- who can read it


class Server:
    """An address on the network that is a repository of the test's in truth."""

    def __init__(self, board, tmp_path, monkeypatch) -> None:
        self.answer, self.board = "login", board
        self.answers_the_owner = False
        real = board.git._run

        def run(args, **more):
            words = [str(word) for word in args]
            if board.git.command(words) == "ls-remote" and "credential.helper=" in words:
                assert more["env"]["GIT_CONFIG_COUNT"] == "0" and more["env"]["HOME"] != str(tmp_path)
                self.asked, self.follows = words[-2], "http.followRedirects=true" in words
                code, said = {
                    "public": (0, b""), "login": (128, b"fatal: could not read Username for 'https://host.example': terminal prompts disabled"),
                    "unknown": (128, b"fatal: Could not resolve host"),
                }[self.answer]
                return subprocess.CompletedProcess(words, code, b"", said)
            if self.answers_the_owner and board.git.command(words) == "ls-remote":
                return subprocess.CompletedProcess(words, 0, b"", b"")
            raise AssertionError(f"the network: {words}") if "push" in words else publication_git.Failure("no answer")

        self.real, self.fake = real, run
        monkeypatch.setattr(board.git, "_run", lambda args, **more: self._choose(args, more))

    def _choose(self, args, more):
        words = [str(word) for word in args]
        network = self.board.git.command(words) in ("ls-remote", "fetch", "push")
        return self.fake(args, **more) if network else self.real(args, **more)


@pytest.fixture()
def server(published, tmp_path, monkeypatch):  # noqa: F811
    published.ticket()
    return Server(published, tmp_path, monkeypatch)


def look(server, remote: str, *more: str) -> str:
    """What the rehearsal says against the address."""
    _code, answer = server.board.publish("--remote", remote, *more, apply=False)
    return answer["data"]["problem"]


@pytest.mark.parametrize("remote, asked", [
    ("https://host.example/me/x.git", "https://host.example/me/x.git"),
    ("ssh://git@host.example:22/me/x.git", "https://host.example/me/x.git"),
    ("git@host.example:me/x.git", "https://host.example/me/x.git"),
])
def test_a_public_repository_is_always_refused(server, remote, asked):
    server.answer = "public"
    for more in ((), ("--private",)):
        assert "Anybody can read" in look(server, remote, *more)
    assert server.asked == asked
    # The probe for ssh is not the address itself: what it is led to can only show that more is public.
    assert server.follows is (remote != asked)


@pytest.mark.parametrize("remote, answer, needs_a_word", [
    ("https://host.example/x", "login", False), ("https://host.example/x", "unknown", True),
    ("git@host.example:x", "login", True), ("alias:x", "unknown", True),
])
def test_who_has_to_say_that_it_is_private(server, remote, answer, needs_a_word):
    server.answer = answer
    assert "does not answer" in look(server, remote, "--private")  # the next step, which needs the network
    assert "does not answer" in look(server, remote)  # and no advice that would not help
    server.answers_the_owner = True
    assert ("Nobody can tell" in look(server, remote)) is needs_a_word


def test_a_folder_needs_the_owners_word(published):  # noqa: F811
    make_remote(published.remote)
    published.ticket()
    code, answer = published.publish("--remote", published.remote, onto="none")
    assert code == 1 and "--private" in answer["error"]
    assert published.publish("--remote", f"file://{published.remote}", "--private", onto="none")[0] == 0


def test_it_is_asked_anew_by_each_pass(board, monkeypatch):
    there = board.tip()
    monkeypatch.setattr(publication_git.Repository, "is_public", lambda _self: True)
    assert board.run_pass() == "stopped"
    assert "Anybody can read" in board.status()["reason"]
    monkeypatch.setattr(publication_git.Repository, "is_public", lambda _self: None)
    with board.open().publication_write() as tx:
        tx.execute("UPDATE publication SET vouched = ''")
    assert board.run_pass() == "failing"
    assert "Nobody can tell" in board.status()["reason"]
    assert board.tip() == there


def test_only_this_module_and_git_know_the_options():
    """A push without a lease, or with force, cannot be written anywhere else."""
    source = (publication_git.Path(publication_git.__file__)).read_text(encoding="utf-8")
    assert source.count('"push",') == 1 and '"--force"' in source.split("def push")[0]  # fast-import's own
    assert "--force-with-lease=" in source.split("def push")[1]


def test_tidy_packs_what_gathered(tmp_path):
    """The frozen environment says gc.auto=0, which also turns off ``gc --auto``."""
    repository = publication_git.Repository(tmp_path / "cache.git", Publish(str(tmp_path / "remote.git")))

    def local(*args: str, text: str = "") -> str:
        command = ["git", "-C", str(repository.path), "-c", "user.name=t", "-c", "user.email=t@example.invalid", *args]
        return subprocess.run(command, input=text, check=True, capture_output=True, text=True).stdout.strip()

    # Git guesses how many loose objects there are from those whose id begins with 17.
    texts = (str(number) for number in itertools.count())
    chosen = itertools.islice(
        (one for one in texts if hashlib.sha1(b"blob %d\0%s" % (len(one), one.encode())).hexdigest().startswith("17")), 40
    )
    entries = [f"100644 blob {local('hash-object', '-w', '--stdin', text=one)}\t{one}" for one in chosen]
    tree = local("mktree", text="\n".join(entries) + "\n")
    local("update-ref", "refs/published", local("commit-tree", tree, "-m", "many"))
    assert list(repository.path.glob("objects/pack/*.pack")) == []
    repository.tidy()
    assert len(list(repository.path.glob("objects/pack/*.pack"))) == 1
