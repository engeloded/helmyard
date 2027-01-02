"""A board in a database that is published to a bare repository in the test's own folder."""

from __future__ import annotations

import json
import re
import subprocess
from collections.abc import Callable
from pathlib import Path

import pytest

from sessionbay_tasks import git, projects, publication_check, publication_status, publish_process, publishing
from sessionbay_tasks import publication_state as state
from sessionbay_tasks.projects import Registry
from sessionbay_tasks.sqlite_backend import SqliteBackend
from tests import write_guard
from tests.support import make_ticket
from tests.support_projects import Home, home, shop  # noqa: F401  (fixtures)


def run_git(folder: Path, *args: str, check: bool = True, **more) -> subprocess.CompletedProcess:
    return subprocess.run(
        ["git", f"--git-dir={folder}", *args], check=check, capture_output=True, text=True, **more
    )


def make_remote(path: Path) -> None:
    if not path.exists():
        subprocess.run(["git", "init", "-q", "--bare", "-b", "main", str(path)], check=True)


class Cut(BaseException):
    """The process is ended here."""


class Recorder:
    """Every Git command of the engine, as it was given, and what must never be in one."""

    def __init__(self, monkeypatch) -> None:
        self.calls: list[list[str]] = []
        self.before: dict[str, Callable[[], object]] = {}
        self.after: dict[str, Callable[[], object]] = {}
        self.cut_at: int | None = None
        #: Addresses beside the test's folder that a push may go to, such as a server of the test.
        self.allows: set[str] = set()
        self.pushes: list[str] = []
        self._run = git.run_apart
        monkeypatch.setattr(git, "run_apart", self)

    def __call__(self, args, **more):
        words = [str(word) for word in args]
        command = self.command(words)
        self.calls.append(words)
        if self.cut_at is not None and len(self.calls) > self.cut_at:
            raise Cut
        self._judge(words, command, more["env"])
        self.before.pop(command, lambda: None)()
        done = self._run(args, **more)
        self.after.pop(command, lambda: None)()
        return done

    @staticmethod
    def command(words: list[str]) -> str:
        rest = iter(words)
        for word in rest:
            if word == "-c":
                next(rest)
            elif not word.startswith("-"):
                return word
        raise AssertionError(words)

    def commands(self) -> list[str]:
        return [self.command(words) for words in self.calls]

    def _judge(self, words: list[str], command: str, env: dict[str, str]) -> None:
        if command != "push":
            return
        assert not {"--force", "-f", "--all", "--mirror", "--tags"} & set(words)
        leases = [word for word in words if word.startswith("--force-with-lease")]
        assert len(leases) == 1 and re.fullmatch(r"--force-with-lease=refs/heads/[^:]+:([0-9a-f]{40})?", leases[0])
        pairs = [word for word in words if re.match(r"\+?[0-9a-f]{40}:", word)]
        assert len(pairs) == 1 and not pairs[0].startswith("+")
        assert leases[0].partition("=")[2].rpartition(":")[0] == pairs[0].partition(":")[2], "a lease on another branch"
        folder = next(word for word in words if word.startswith("--git-dir=")).partition("=")[2]
        remote = next(word for word in words if word.startswith("pass-"))
        urls = run_git(Path(folder), "remote", "get-url", "--push", "--all", remote, env=env).stdout.split()
        assert urls
        self.pushes += urls
        for url in set(urls) - self.allows:
            assert url.startswith(("/", "file:///")) and not write_guard._outside(url), "a push that leaves the test's folder"
        base = leases[0].rpartition(":")[2]
        if base:
            run_git(Path(folder), "merge-base", "--is-ancestor", base, pairs[0].partition(":")[0], env=env)


class Clock:
    """Each question is one second later."""

    def __init__(self) -> None:
        self.seconds = 0

    def __call__(self) -> str:
        self.seconds += 1
        return f"2026-03-04T05:{self.seconds // 60:02d}:{self.seconds % 60:02d}Z"


class Board:
    """The project "shop" with a database, and what a test does to it."""

    def __init__(self, home: Home, root: Path, monkeypatch) -> None:
        self.home, self.root, self.monkeypatch = home, root, monkeypatch
        self.path = home.places.boards / "shop.db"
        self.file = home.places.file("shop")
        self.remote = home.folder / "remote.git"
        home.data_of("project", "add", "shop", "--root", root, "--prefix", "SHOP", "--database")
        self.started = 0
        self.git = Recorder(monkeypatch)

    # ------------------------------------------------------------------ settings and tickets

    def settings(self, **changes) -> None:
        """Edited by hand; None takes a key out."""
        raw = {**json.loads(self.file.read_text()), **changes}
        self.file.write_text(json.dumps({key: value for key, value in raw.items() if value is not None}))

    def publishes(self, remote: Path | str | None = None, branch: str = "main") -> None:
        self.settings(publish={"remote": str(remote or self.remote), "branch": branch})

    def open(self) -> SqliteBackend:
        backend = projects.open_backend(Registry.read(self.home.places).projects["shop"], self.home.places)
        backend.after_write = self._count
        return backend

    def _count(self) -> None:
        self.started += 1

    def ticket(self, title: str = "One", **fields):
        return self.open().create_next(make_ticket(title=title, **fields))

    def on(self, *more: str, onto: str | None = "none") -> dict:
        """Turned on with the commands, as the owner does it."""
        make_remote(self.remote)
        code, answer = self.publish("--remote", self.remote, "--private", *more, onto=onto)
        assert code == 0, answer
        return answer["data"]

    def publish(self, *more: str, onto: str | None = None, apply: bool = True) -> tuple[int, dict]:
        given = [*(["--onto", onto] if onto is not None else []), *(["--apply"] if apply else [])]
        return self.home.run("project", "publish", "shop", *more, *given)

    def run_pass(self) -> str:
        """One pass, as the daemon starts it. The state after it."""
        with publish_process.turn(publishing.folder_of(self.open().project), wait=True):
            publishing.run_pass(self.open())
        return self.status()["state"]

    def status(self) -> dict:
        return publication_status.full(self.open())

    # ------------------------------------------------------------------ what is there

    def tip(self, branch: str = "main") -> str:
        done = run_git(self.remote, "rev-parse", "--verify", "--quiet", f"refs/heads/{branch}", check=False)
        return done.stdout.strip()

    def log(self) -> list[str]:
        """The subjects of the branch, the oldest first."""
        return run_git(self.remote, "log", "--reverse", "--format=%s", "main").stdout.splitlines()

    def there(self, path: str, commit: str = "main") -> str:
        return run_git(self.remote, "show", f"{commit}:{path}").stdout

    def differences(self, folder: Path) -> list[str]:
        folder.mkdir(exist_ok=True)
        return publication_check.check_remote(self.open(), folder)["differences"]

    def foreign(self, path: str = "README.md", text: str = "mine", *, on: str | None = None) -> str:
        """Somebody else's commit on the branch, or on another commit, which becomes the branch."""
        base = self.tip() if on is None else on
        stream = "commit refs/heads/main\ncommitter Somebody <somebody@example.org> 1700000000 +0000\ndata 7\nforeign\n"
        stream += f"from {base}\n" if base else ""
        stream += f"M 100644 inline {path}\ndata {len(text)}\n{text}\n"
        run_git(self.remote, "fast-import", "--quiet", "--force", input=stream)
        return self.tip()

    def rewind(self, commit: str | None) -> None:
        if commit is None:
            run_git(self.remote, "update-ref", "-d", "refs/heads/main")
        else:
            run_git(self.remote, "update-ref", "refs/heads/main", commit)

    def outage(self) -> Path:
        """The repository is away. Where it is meanwhile."""
        return self.remote.rename(self.remote.with_name("away.git"))

    def back(self) -> None:
        self.remote.with_name("away.git").rename(self.remote)

    @property
    def cache(self) -> Path:
        return self.path.with_suffix(".publish") / "repository.git"

    def cut_pass(self, at: int) -> bool:
        """A pass that is ended at its command number *at*. False if it has fewer."""
        self.git.calls, self.git.cut_at = [], at
        try:
            self.run_pass()
            return False
        except Cut:
            return True
        finally:
            self.git.cut_at = None

    def open_pushes(self) -> list[state.OpenPush]:
        with self.open().publication_read() as tx:
            return state.open_pushes(tx)

    def numbers(self) -> list[int]:
        """Of the changes that are there, the oldest first."""
        text = run_git(self.remote, "log", "--reverse", "--format=%B", "main").stdout
        return [int(number) for number in re.findall(r"^Change: (\d+)$", text, flags=re.MULTILINE)]

    def refuses(self, script: str | None) -> None:
        """What the server's hook before a push does, None for no hook."""
        hook = self.remote / "hooks" / "pre-receive"
        hook.parent.mkdir(exist_ok=True)
        if script is None:
            hook.unlink()
            return
        hook.write_text(f"#!/bin/sh\n{script}\n")
        hook.chmod(0o755)

    def state(self) -> state.State:
        with self.open().publication_read() as tx:
            return state.read(tx)

    def queue(self) -> list[state.Entry]:
        with self.open().publication_read() as tx:
            return state.queue(tx)

    def waits(self) -> list[tuple[int, str, str]]:
        return [(entry.change, entry.action, entry.ticket_id) for entry in self.queue()]


@pytest.fixture()
def published(home, shop, monkeypatch) -> Board:
    """Not published yet: a test says so itself."""
    monkeypatch.setattr(state, "now", Clock())
    # The commands run in this process, where a test can see and cut them, and no write starts another.
    monkeypatch.setattr(publish_process, "supervised", lambda work, **_more: work())
    monkeypatch.setattr(publish_process, "start", lambda _name: None)
    return Board(home, shop, monkeypatch)
