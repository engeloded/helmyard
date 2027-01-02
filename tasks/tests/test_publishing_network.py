"""Publishing as users have it: over real https with a login, and over ssh."""

from __future__ import annotations

import pytest

from sessionbay_tasks import publication_git, publishing
from tests.support_https import OWNER, READER, HttpsGit
from tests.support_publish import home, make_remote, published, shop  # noqa: F401  (fixtures)


def sent_rows(board) -> int:
    with board.open().publication_read() as tx:
        return tx.execute("SELECT COUNT(*) FROM sent_commits").fetchone()[0]


# ---------------------------------------------------------------------- https


@pytest.fixture()
def server(published, tmp_path, monkeypatch):  # noqa: F811
    published.ticket("One")
    make_remote(published.remote)
    folder = tmp_path / "server"
    folder.mkdir()
    server = HttpsGit(published.remote.parent, folder)
    monkeypatch.setenv("GIT_SSL_CAINFO", str(server.certificate))
    monkeypatch.setenv("GIT_CONFIG_GLOBAL", str(tmp_path / "gitconfig"))
    published.git.allows = {server.address(published.remote.name)}
    server.board, server.logins = published, tmp_path / "logins"
    yield server
    server.stop()


def login(server, name: str, password: str) -> None:
    """The user's own Git knows it, as after a first pull by hand."""
    server.logins.write_text(f"https://{name}:{password}@localhost:{server.port}\n")
    config = server.logins.with_name("gitconfig")
    config.write_text(f'[credential]\n helper = "store --file={server.logins}"\n')


def turn_on(server, *more: str) -> tuple[int, dict]:
    return server.board.publish("--remote", server.address(server.board.remote.name), *more, onto="none")


def test_https_with_a_login(server, tmp_path):
    """That it is private needs nobody's word: a stranger is asked for a login."""
    board = server.board
    login(server, *OWNER)
    code, answer = turn_on(server)
    assert code == 0, answer
    for title in ("Two", "Three"):
        board.ticket(title)
    assert board.run_pass() == "current"
    assert [line.rpartition(" ")[2] for line in board.log()[1:]] == ["Two", "Three"]
    assert board.differences(tmp_path / "check") == []
    assert set(board.git.pushes) == board.git.allows
    assert ("owner", "POST", "git-receive-pack", 200) in server.asked
    # The login is nowhere in what the engine keeps.
    kept = [path for path in board.path.parent.rglob("*") if path.is_file()]
    assert kept and not [path for path in kept if OWNER[1].encode() in path.read_bytes()]


def test_https_that_anybody_can_read(server):
    login(server, *OWNER)
    server.public = True
    for more in ((), ("--private",)):
        code, answer = turn_on(server, *more)
        assert code == 1 and "Anybody can read" in answer["error"]
    assert server.board.tip() == ""


def test_https_becomes_public_later(server):
    login(server, *OWNER)
    turn_on(server)
    there = server.board.tip()
    server.public = True
    server.board.ticket("Two")
    assert server.board.run_pass() == "stopped"
    assert server.board.tip() == there


@pytest.mark.parametrize("name, password", [READER, (OWNER[0], "wrong")])
def test_https_with_a_login_that_is_refused(server, name, password):
    board = server.board
    login(server, *OWNER)
    turn_on(server)
    before = sent_rows(board)
    login(server, name, password)
    for title in ("Two", "Three"):
        board.ticket(title)
        assert board.run_pass() == "failing"
        assert "refused the login" in board.status()["reason"]
        assert board.open_pushes() == [] and sent_rows(board) == before
    if name == READER[0]:  # it came as far as the push, and that was refused
        assert ("reader", "GET", "git-upload-pack", 200) in server.asked
        assert ("reader", "GET", "git-receive-pack", 403) in server.asked
    login(server, *OWNER)
    assert board.run_pass() == "current"
    assert len(board.log()) == 3


def test_https_whose_answer_is_lost(server, tmp_path):
    """The push arrives and the connection breaks: found again, and not sent twice."""
    board = server.board
    login(server, *OWNER)
    turn_on(server)
    board.ticket("Two")
    server.loses = 1
    assert board.run_pass() == "failing"
    assert len(board.log()) == 2 and len(board.open_pushes()) == 1
    board.ticket("Three")
    assert board.run_pass() == "current"
    assert [line.rpartition(" ")[2] for line in board.log()[1:]] == ["Two", "Three"]
    assert board.differences(tmp_path / "check") == []


def test_https_that_is_away_for_a_while(server):
    board = server.board
    login(server, *OWNER)
    turn_on(server)
    server.stop()
    try:
        board.ticket("Two")
        assert board.run_pass() == "failing"
        assert "does not answer" in board.status()["reason"] and board.open_pushes() == []
    finally:
        server.start()
    assert board.run_pass() == "current"
    assert len(board.log()) == 2


@pytest.fixture()
def leads_on(server):
    """An address that only leads on to the repository. The user's Git may follow it."""
    login(server, *OWNER)
    config = server.logins.with_name("gitconfig")
    config.write_text(config.read_text() + f"""[http]
 followRedirects = true
[http "https://localhost:{server.port}/"]
 followRedirects = true
""")
    address = server.address("old.git")
    server.board.git.allows.add(address)
    server.leads_on["/old.git"] = f"/{server.board.remote.name}"
    return address


def test_an_address_that_leads_on_is_not_followed(server, leads_on):
    """Nobody checked the repository that it leads to."""
    board = server.board
    for more in ((), ("--private",)):
        code, answer = board.publish("--remote", leads_on, *more, onto="none")
        assert code == 1 and "Give the final address" in answer["error"], answer
    assert board.tip() == "" and board.status()["state"] == "off"
    assert {path for _user, _method, _service, path in server.asked} == {301}
    assert turn_on(server)[0] == 0
    said = board.home.refusal("project", "restore", "shop", "--published", "--remote", leads_on)
    assert "Give the final address" in said


def test_an_address_that_leads_on_by_the_programs_own_repository(server, leads_on):
    """The configuration of that one wins over the command line, if it is for one address."""
    board = server.board
    server.leads_on.clear()
    board.remote.rename(board.remote.with_name("old.git"))
    assert board.publish("--remote", leads_on, onto="none")[0] == 0
    make_remote(board.remote)
    server.leads_on["/old.git"] = f"/{board.remote.name}"
    with (publishing.repository_path(board.open().project) / "config").open("a") as config:
        config.write(f'[http "https://localhost:{server.port}/"]\n followRedirects = true\n')
    board.ticket("Two")
    assert board.run_pass() == "failing"
    assert "Give the final address" in board.status()["reason"] and board.tip() == ""


def test_an_address_that_leads_on_later(server, leads_on):
    board = server.board
    server.leads_on.clear()
    board.remote.rename(board.remote.with_name("old.git"))
    assert board.publish("--remote", leads_on, onto="none")[0] == 0
    make_remote(board.remote)
    server.leads_on["/old.git"] = f"/{board.remote.name}"
    before = sent_rows(board)
    board.ticket("Two")
    assert board.run_pass() == "failing"
    assert "Give the final address" in board.status()["reason"]
    assert board.tip() == "" and board.open_pushes() == [] and sent_rows(board) == before


def test_a_push_alone_that_is_led_on(server, leads_on, monkeypatch):
    """The look and the push are two questions, and a server can answer them differently."""
    board = server.board
    turn_on(server)
    there, before = board.tip(), sent_rows(board)
    board.ticket("Two")
    board.git.before["push"] = lambda: server.leads_on.update({f"/{board.remote.name}": "/new.git"})
    make_remote(board.remote.with_name("new.git"))
    assert board.run_pass() == "failing"
    assert "Give the final address" in board.status()["reason"]
    assert board.tip() == there and board.open_pushes() == [] and sent_rows(board) == before


# ---------------------------------------------------------------------- ssh


@pytest.fixture()
def ssh(published, tmp_path, monkeypatch):  # noqa: F811
    """In place of the program: it runs the other side's command here. "mode" says how it ends."""
    published.ticket("One")
    make_remote(published.remote)
    mode, program = tmp_path / "mode", tmp_path / "ssh"
    mode.write_text("works")
    program.write_text(f"""#!/bin/sh
[ "$1" = -G ] && exit 0
for word in "$@"; do command=$word; done
case "$(cat {mode}) $command" in
  refused*) echo "git@host.example: Permission denied (publickey)." >&2; exit 255 ;;
  read-only*receive-pack*) echo "ERROR: The key you are authenticating with has been marked as read only." >&2; exit 1 ;;
esac
exec sh -c "$command"
""")
    program.chmod(0o755)
    monkeypatch.setenv("GIT_SSH_COMMAND", str(program))
    monkeypatch.setattr(publication_git.Repository, "is_public", lambda _self: None)  # it would ask the network
    address = f"git@host.example:{published.remote}"
    published.git.allows = {address}
    code, answer = published.publish("--remote", address, "--private", onto="none")
    assert code == 0, answer
    published.mode = mode.write_text
    return published


def test_ssh(ssh, tmp_path):
    ssh.ticket("Two")
    assert ssh.run_pass() == "current"
    assert len(ssh.log()) == 2 and ssh.differences(tmp_path / "check") == []


@pytest.mark.parametrize("mode", ["refused", "read-only"])
def test_ssh_with_a_key_that_is_refused(ssh, mode):
    before = sent_rows(ssh)
    ssh.mode(mode)
    pushes = len(ssh.git.pushes)
    for title in ("Two", "Three"):
        ssh.ticket(title)
        assert ssh.run_pass() == "failing"
        assert ssh.open_pushes() == [] and sent_rows(ssh) == before
    assert len(ssh.git.pushes) - pushes == (2 if mode == "read-only" else 0)
    ssh.mode("works")
    assert ssh.run_pass() == "current"
    assert len(ssh.log()) == 3
