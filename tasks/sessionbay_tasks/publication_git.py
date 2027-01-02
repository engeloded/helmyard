"""The Git repository that a board is published to, and the local one that commits are made in.

Nobody is there to answer a question, so Git asks none. What it says is never kept or shown, as
it can hold a login: it is judged here, and told as one of :data:`FAILURES`.

What was checked is what is used. The user's Git configuration is read once, and exactly that
is given to every command of a pass: an address that is rewritten meanwhile has no effect.
"""

from __future__ import annotations

import dataclasses
import os
import re
import secrets
import shutil
import subprocess
import tempfile
from collections.abc import Mapping, Sequence
from datetime import datetime, timezone
from pathlib import Path

from sessionbay_tasks import git, publication_words
from sessionbay_tasks.errors import GitStateError
from sessionbay_tasks.publication_address import absolute, public_address
from sessionbay_tasks.settings import Publish

TRANSFER_SECONDS, OTHER_SECONDS = 600, 60
#: Where it proves something that nobody gets in without a login.
ANONYMOUS = "https:"
IDENTITY = "SessionBay Tasks <sessionbay-tasks>"

NO_ANSWER, LOGIN, NOT_FOUND, REJECTED, MOVED = "no answer", "login refused", "not found", "rejected", "moved"
SLOW, DISK, NO_GIT, LONG_IDS = "too slow", "disk", "no git", "sha256"
FOREIGN_FOLDER, NOT_PRIVATE, OTHER = "foreign folder", "maybe not private", "other"
REDIRECTED = "redirected"

#: Everything that a pass can fail with, and what to do about it. {check} is a command to try.
FAILURES = {
    NO_ANSWER: "The repository does not answer. Try: {check}",
    LOGIN: "The repository refused the login. Try: {check}. If that works, SessionBay's daemon may lack what your "
           "terminal has, such as an SSH agent",
    NOT_FOUND: "There is no such repository, or this login may not see it. Try: {check}",
    REJECTED: "The repository refused the commits, such as for a rule of its own. Look at what waits: "
              "sessionbay taskctl project publish {name}. --drop N leaves out changes that it will never take",
    MOVED: "The branch changed during the attempt. The next one looks again",
    SLOW: "Git took too long and was ended. Try: {check}",
    DISK: "Git could not write on this computer: the disk is full, or a folder cannot be used",
    NO_GIT: "Git is missing, or older than 2.32",
    LONG_IDS: "The repository uses the longer ids of the sha256 format, which are not supported. Make one with the usual ids",
    FOREIGN_FOLDER: "The repository's folder belongs to another user, and Git refuses it. safe.directory does not "
                    "help here: Git does not hand it on to the other side",
    REDIRECTED: "This address only leads on to another one, and that is not followed, as it could be a repository that "
                "others read. Give the final address with --remote, as in: "
                "sessionbay taskctl project publish {name} --remote ADDRESS",
    NOT_PRIVATE: "Nobody can tell whether the repository is private. If only you can read it, say so once: "
                 "sessionbay taskctl project publish {name} --private",
    OTHER: "Git failed. Try: {check}",
}

#: The first that fits what Git says, which is always English here.
_SIGNS = (
    (LONG_IDS, r"hash algorithm|object format|unknown value .*sha256|mismatched algorithms"),
    (FOREIGN_FOLDER, r"dubious ownership"),
    (DISK, r"no space left|disk quota|read-only file system|unable to (?:write|create|open) (?:file|temporary|loose)"),
    (REDIRECTED, r"returned error: 30\d"),
    (LOGIN, r"authentication failed|could not read (?:username|password)|unable to get password|terminal prompts disabled"
            r"|permission denied|host key verification failed|returned error: 40[13]|access denied"
            r"|permission to .* denied|write access .* not granted"),
    (NOT_FOUND, r"not found|does not appear to be a git repository|does not exist|no such file or directory"
                r"|not a git repository"),
    (NO_ANSWER, r"could not resolve|connection (?:refused|timed out|closed|reset)|network is unreachable"
                r"|no route to host|unable to access|hung up|early eof|could not connect|failed to connect"),
)

class Failure(Exception):
    """An attempt that failed and is made again. *kind* is a key of :data:`FAILURES`."""

    def __init__(self, kind: str) -> None:
        super().__init__(kind)
        self.kind = kind


class LocalFailure(Failure):
    """The local repository does not work, which is only a cache."""


def judged(said: bytes) -> str:
    text = said.decode("utf-8", "replace")
    return next((kind for kind, sign in _SIGNS if re.search(sign, text, re.IGNORECASE)), OTHER)


# ---------------------------------------------------------------------- how Git is started

#: Ours come after the user's, so they win.
_SWITCHES = tuple(
    part for setting in (
        "core.hooksPath=/dev/null", "core.fsmonitor=false", "commit.gpgSign=false", "push.gpgSign=false",
        "submodule.recurse=false", "push.recurseSubmodules=no", "fetch.recurseSubmodules=false",
        "protocol.ext.allow=never", "protocol.version=2", "push.followTags=false", "push.pushOption=",
        "push.useForceIfIncludes=false", "fetch.writeCommitGraph=false", "maintenance.auto=false",
        "credential.interactive=false", "http.followRedirects=false",
    ) for part in ("-c", setting)
)
#: A setting for one address wins over ours for all, so the user's of this kind are left out.
_REDIRECTS = re.compile(r"http\.(?:.*\.)?followredirects", re.IGNORECASE | re.DOTALL)
#: What Git writes into a new repository, and :class:`Repository` for a pass.
_OWN_SETTINGS = re.compile(
    r"core\.(?:repositoryformatversion|filemode|bare|ignorecase|precomposeunicode|symlinks)"
    r"|extensions\.(?:objectformat|refstorage)|remote\.pass-[0-9a-f]+\.url"
)
_NO_GC = ("-c", "gc.auto=0")
#: The environment of a pass says gc.auto=0, with which ``gc --auto`` does nothing: this is Git's own default.
_GC = ("-c", "gc.autoDetach=false", "-c", "gc.auto=6700")


def _run(
    folder: Path, args: Sequence[str], env: Mapping[str, str], *, seconds: float = OTHER_SECONDS, stdin: bytes | None = None,
    gc: Sequence[str] = _NO_GC,
) -> subprocess.CompletedProcess[bytes]:
    try:
        return git.run_apart([*_SWITCHES, *gc, *args], folder=folder, env=env, seconds=seconds, stdin=stdin)
    except subprocess.TimeoutExpired:
        raise Failure(SLOW) from None  # its text holds the command, and so the address
    except OSError:
        raise Failure(NO_GIT) from None


def _require_version(folder: Path, env: Mapping[str, str]) -> None:
    """GIT_CONFIG_GLOBAL came with 2.32. An older Git would ignore it, and read the files."""
    said = _run(folder, ["version"], env).stdout.decode("ascii", "replace")
    found = re.search(r"(\d+)\.(\d+)", said)
    if found is None or (int(found[1]), int(found[2])) < (2, 32):
        raise Failure(NO_GIT)


# ---------------------------------------------------------------------- the two repositories


@dataclasses.dataclass(frozen=True)
class Commit:
    """What a commit is made of. *replaces* takes away all of these paths first."""

    message: str
    at: str
    files: Mapping[str, str]
    replaces: tuple[str, ...] = ()


@dataclasses.dataclass(frozen=True)
class Look:
    """What the branch is: "" without a commit."""

    tip: str
    #: The branch that it only points to, "" for a real one.
    leads_to: str = ""


@dataclasses.dataclass(frozen=True)
class Answer:
    """What became of a push. Only a *clear* one says that nothing arrived, or that all did."""

    arrived: bool
    clear: bool
    failure: str = ""


class Repository:
    """The bare repository at *path*, made if it is not there, for one pass with one target."""

    def __init__(self, path: Path, publish: Publish) -> None:
        self.path, self.publish = path, publish
        self.ref = f"refs/heads/{publish.branch}"
        self._name = f"pass-{secrets.token_hex(8)}"
        self._env = git.quiet_environment()
        path.mkdir(mode=0o700, parents=True, exist_ok=True)
        _require_version(path, self._env)
        if not (path / "HEAD").exists():
            self._make()
        self._keep_own_settings()
        self._forget_others()
        self._local("config", f"remote.{self._name}.url", publish.remote)
        self._env = self._frozen()

    def _make(self) -> None:
        done = _run(self.path, ["init", "--quiet", "--bare", "--object-format=sha1", "--template=", str(self.path)],
                    self._env)
        if done.returncode != 0:
            raise LocalFailure(judged(done.stderr))

    def _keep_own_settings(self) -> None:
        """Take out of the configuration of this repository what the program does not write itself. It wins over the
        user's, and some of it, like ``http.<url>.followRedirects`` or ``url.<base>.insteadOf``, over ours: nobody
        but the program decides here where the tickets go."""
        file = self.path / "config"
        if file.is_symlink() or os.path.lexists(self.path / "commondir"):  # the file of somebody else
            raise LocalFailure(OTHER)
        (self.path / "config.worktree").unlink(missing_ok=True)
        said = self._local("config", f"--file={file}", "--no-includes", "--name-only", "--list", "-z")
        for key in {*said.decode("utf-8", "surrogateescape").split("\0")[:-1]}:
            if not _OWN_SETTINGS.fullmatch(key):
                self._local("config", f"--file={file}", "--unset-all", key)

    def _git(self, *args: str, **more) -> subprocess.CompletedProcess[bytes]:
        return _run(self.path, [f"--git-dir={self.path}", *args], self._env, **more)

    def _local(self, *args: str, **more) -> bytes:
        """A command that needs nothing but the local repository."""
        done = self._git(*args, **more)
        if done.returncode != 0:
            kind = judged(done.stderr)
            raise LocalFailure(kind if kind == DISK else OTHER)
        return done.stdout

    def _forget_others(self) -> None:
        """The remotes and refs of passes that are gone. One that still sends keeps its own."""
        done = self._git("config", "--name-only", "--get-regexp", r"^remote\.pass-.*\.url$")
        for name in done.stdout.decode().split():
            self._git("config", "--remove-section", name.removesuffix(".url"))
        for ref in self._local("for-each-ref", "--format=%(refname)", "refs/pass").decode().split():
            self._local("update-ref", "-d", ref)

    def _frozen(self) -> dict[str, str]:
        """The environment in which every command sees the user's configuration as it is now."""
        entries = self._local("config", "--list", "--includes", "--show-scope", "-z").decode(
            "utf-8", "surrogateescape").split("\0")[:-1]
        env = self._env | {"GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_SYSTEM": os.devnull, "GIT_CONFIG_NOSYSTEM": "1"}
        given: list[tuple[str, str]] = []
        for scope, entry in zip(entries[::2], entries[1::2]):
            key, separator, value = entry.partition("\n")
            # The files that an include names are read already, and those of this repository count anyway.
            if scope in ("local", "worktree") or key.startswith(("include.", "includeif.")) or _REDIRECTS.fullmatch(key):
                continue
            given.append((key, value if separator else "true"))
        has_ssh = "GIT_SSH_COMMAND" in env or "GIT_SSH" in env or any(key == "core.sshcommand" for key, _v in given)
        if not has_ssh:
            env["GIT_SSH_COMMAND"] = "ssh -o BatchMode=yes"
        for number, (key, value) in enumerate(given):
            env[f"GIT_CONFIG_KEY_{number}"], env[f"GIT_CONFIG_VALUE_{number}"] = key, value
        return env | {"GIT_CONFIG_COUNT": str(len(given))}

    # ------------------------------------------------------------------ the address

    def addresses(self) -> set[str]:
        """Where Git would fetch from and push to: a rewrite in the user's configuration counts."""
        found: set[str] = set()
        for more in ((), ("--push",)):
            found |= set(self._local("remote", "get-url", "--all", *more, self._name).decode().splitlines())
        return found

    def is_public(self) -> bool | None:
        """Whether anybody can read it, None if that cannot be told."""
        address = public_address(self.publish.remote)
        if address is None:
            return None
        with tempfile.TemporaryDirectory() as home:
            env = {name: value for name, value in self._env.items() if not name.startswith("GIT_CONFIG_")}
            env |= {
                "HOME": home, "XDG_CONFIG_HOME": home, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_SYSTEM": os.devnull,
                "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_COUNT": "0",
            }
            env.pop("NETRC", None)
            # For ssh this only asks the web of the same host. To follow it there can only find more
            # that is public, and nothing else is concluded from it.
            follows = not self.publish.remote.startswith(ANONYMOUS)
            # Interactive, though nobody can be asked: only then does Git name who wants the login.
            done = _run(Path(home), ["-c", "credential.helper=", "-c", "credential.interactive=true",
                                     *(("-c", "http.followRedirects=true") if follows else ()),
                                     "ls-remote", address, "HEAD"], env)
        if done.returncode == 0:
            return True
        wants_login = publication_words.wants_login(done.stderr.decode("utf-8", "replace"), address)
        return False if self.publish.remote.startswith(ANONYMOUS) and wants_login else None

    # ------------------------------------------------------------------ the branch

    def look(self) -> Look:
        done = self._git("ls-remote", "--symref", self._name, self.ref, seconds=TRANSFER_SECONDS)
        if done.returncode != 0:
            raise Failure(judged(done.stderr))
        tip = leads_to = ""
        for line in done.stdout.decode("utf-8", "replace").splitlines():
            value, _tab, name = line.partition("\t")
            if name != self.ref:  # others may end in the same name
                continue
            if value.startswith("ref: "):
                leads_to = value.removeprefix("ref: ")
            else:
                tip = value
        if len(tip) == 64:
            raise Failure(LONG_IDS)
        return Look(tip, leads_to or self._leads_to_here())

    def _leads_to_here(self) -> str:
        """The same from a repository on this computer, as one tells nothing of a branch that
        points to a branch without a commit."""
        folder = self.publish.local_path
        if folder is None:
            return ""
        folder = folder / ".git" if (folder / ".git").exists() else folder
        done = _run(self.path, [f"--git-dir={folder}", "symbolic-ref", "--quiet", self.ref], self._env)
        if done.returncode not in (0, 1):
            raise Failure(judged(done.stderr))
        return done.stdout.decode("utf-8", "replace").strip()

    def has(self, commit: str) -> bool:
        """With its files and every commit before it: a repository can lack a part."""
        return all(
            self._git("rev-list", "--quiet", *how, commit, "--").returncode == 0
            for how in (("--no-walk", "--objects"), ())
        )

    def keep(self, commit: str) -> None:
        """So that it is still here for the next pass, however long that takes."""
        self._local("update-ref", "refs/published", commit)

    def fetch(self, tip: str) -> None:
        """The commit that :meth:`look` found, with its history."""
        if self.has(tip):
            return
        mine = f"refs/pass/{self._name}/there"
        done = self._git(
            "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--refmap=", self._name, f"+{self.ref}:{mine}",
            seconds=TRANSFER_SECONDS,
        )
        if done.returncode != 0:
            kind = judged(done.stderr)
            raise LocalFailure(kind) if kind in (OTHER, DISK) else Failure(kind)
        got = self._git("rev-parse", "--verify", "--quiet", mine).stdout.decode().strip()
        if got and got != tip:
            raise Failure(MOVED)
        if not got or not self.has(tip):
            raise Failure(OTHER)  # it is not complete there either, as in a shallow repository

    def build(self, base: str, commits: Sequence[Commit]) -> list[str]:
        """Make the commits on *base*, "" for none. Their ids, in order. The same commits on
        the same base always have the same ids."""
        ref, stream = f"refs/pass/{self._name}/new", bytearray()
        for number, commit in enumerate(commits, 1):
            message = commit.message.encode("utf-8")
            stream += f"commit {ref}\nmark :{number}\ncommitter {IDENTITY} {_seconds(commit.at)} +0000\n".encode()
            stream += b"data %d\n%s\n" % (len(message), message)
            if number == 1 and base:
                stream += f"from {base}\n".encode()
            for path in commit.replaces:
                stream += f"D {path}\n".encode()
            for path, text in commit.files.items():
                data = text.encode("utf-8")
                stream += f"M 100644 inline {path}\ndata {len(data)}\n".encode() + data + b"\n"
            stream += b"\n"
        for number in range(1, len(commits) + 1):
            stream += f"get-mark :{number}\n".encode()
        said = self._local("fast-import", "--quiet", "--force", stdin=bytes(stream))
        ids = said.decode("ascii").split()
        if len(ids) != len(commits):
            raise LocalFailure(OTHER)
        return ids

    def push(self, tip: str, base: str) -> Answer:
        """One branch, and only if it is still at *base*, "" for a branch that is not there."""
        try:
            done = self._git(
                "push", "--porcelain", "--no-verify", "--no-follow-tags", f"--force-with-lease={self.ref}:{base}",
                self._name, f"{tip}:{self.ref}", seconds=TRANSFER_SECONDS,
            )
        except Failure as failure:
            return Answer(False, failure.kind == NO_GIT, failure.kind)
        said = done.stdout.decode("utf-8", "replace")
        for line in said.splitlines():
            flag, _tab, rest = line.partition("\t")
            pair, _tab, summary = rest.partition("\t")
            if not pair.endswith(f":{self.ref}"):
                continue
            if flag in (" ", "*", "=") and done.returncode == 0:
                return Answer(True, True)
            if summary.startswith(("[rejected]", "[remote rejected]")):
                moved = "stale info" in summary or "fetch first" in summary or "non-fast-forward" in summary
                return Answer(False, True, MOVED if moved else REJECTED)
            return Answer(False, False, NO_ANSWER)
        said = done.stderr.decode("utf-8", "replace")
        return Answer(False, publication_words.never_sent(said, self.publish.remote), judged(done.stderr))

    def tidy(self) -> None:
        """Pack what gathered, in the foreground. Nothing follows if that fails."""
        try:
            self._git("gc", "--auto", "--quiet", seconds=TRANSFER_SECONDS, gc=_GC)
        except Failure:
            pass

    # ------------------------------------------------------------------ what a commit holds

    def history(self, tip: str) -> list[str]:
        """All commits down from *tip*, the newest first. A part that is missing is a failure."""
        return self._local("rev-list", tip, "--").decode("ascii").split()

    def about(self, commit: str) -> tuple[str, str]:
        """Its time and subject."""
        at, _newline, subject = self._local("log", "-1", "--format=%cI%n%s", commit, "--").decode(
            "utf-8", "replace").partition("\n")
        return at, subject.strip()

    def newest_with(self, text: str, tip: str) -> str:
        """The newest commit from *tip* down with that line, "" if there is none."""
        return self._local(
            "log", "-1", "--format=%H", "--fixed-strings", f"--grep={text}", tip, "--"
        ).decode("ascii").strip()

    def newest_complete(self, line: str, tip: str) -> str:
        """The newest commit from *tip* down that has exactly this *line* in its text, or ""."""
        return self._local(
            "log", "-1", "--format=%H", "--extended-regexp", f"--grep=^{line}$", tip, "--"
        ).decode("ascii").strip()

    def full_id(self, commit: str) -> str:
        """The whole id for the start of one, "" if there is no such commit."""
        if not re.fullmatch(r"[0-9a-f]{4,40}", commit):
            return ""
        return self._git("rev-parse", "--verify", "--quiet", f"{commit}^{{commit}}").stdout.decode("ascii").strip()

    def paths(self, commit: str) -> list[str]:
        """The names at the top."""
        return [
            name.decode("utf-8", "replace")
            for name in self._local("ls-tree", "--name-only", "-z", commit).split(b"\0") if name
        ]

    def files(self, commit: str, paths: Sequence[str]) -> dict[str, bytes | None]:
        """What a commit holds at and below *paths*. None for what is no ordinary file, such as a
        link or another repository."""
        entries = [
            entry.partition(b"\t") for entry in
            self._local("ls-tree", "-r", "-z", commit, "--", *paths).split(b"\0") if entry
        ]
        ids = {
            name: about.split(b" ")[2] for about, _tab, name in entries if about.startswith(b"100644 blob ")
        }
        out = self._local("cat-file", "--batch", stdin=b"".join(b"%s\n" % one for one in ids.values()))
        found: dict[str, bytes | None] = {name.decode("utf-8", "replace"): None for _about, _tab, name in entries}
        at = 0
        for name, blob in ids.items():
            end = out.index(b"\n", at)
            head = out[at:end].split(b" ")
            if head[:2] != [blob, b"blob"]:
                raise LocalFailure(OTHER)
            found[name.decode("utf-8", "replace")] = out[end + 1:end + 1 + int(head[2])]
            at = end + 1 + int(head[2]) + 1
        return found

    def file(self, commit: str, path: str) -> bytes | None:
        done = self._git("cat-file", "blob", f"{commit}:{path}")
        return done.stdout if done.returncode == 0 else None


def _seconds(at: str) -> int:
    return int(datetime.strptime(at, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc).timestamp())


def remotes_of(folder: Path) -> list[str]:
    """Every address that the repository around *folder* fetches from or pushes to, and itself."""
    try:
        here = git.repository(folder)
        if here is None:
            return []
        base = here.top or here.common
        return [str(here.common), *(absolute(remote, base) for remote in git.remote_addresses(here.common))]
    except GitStateError as error:
        raise Failure(SLOW if isinstance(error, git.TooSlow) else OTHER) from None


def throw_away(path: Path) -> None:
    """A repository that is only a cache, and does not work any more."""
    aside = path.with_name(f"{path.name}.broken-{secrets.token_hex(4)}")
    try:
        os.rename(path, aside)
    except FileNotFoundError:
        return
    shutil.rmtree(aside, ignore_errors=True)
