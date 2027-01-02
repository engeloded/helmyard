"""All Git commands of the engine.

A command that fails is an error, never an answer: a write that cannot be checked is not
made. Variables that send Git to another repository are dropped, as a hook hands them to
every program that it starts.
"""

from __future__ import annotations

import contextlib
import hashlib
import os
import signal
import subprocess
import tempfile
from collections.abc import Callable, Iterable, Iterator, Mapping
from contextvars import ContextVar
from dataclasses import dataclass
from pathlib import Path

from sessionbay_tasks.errors import CommitError, GitStateError, UnexpectedChangesError

#: ``git rev-parse --local-env-vars`` and GIT_NAMESPACE.
_REPOSITORY_ENV = frozenset({
    "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR", "GIT_CONFIG", "GIT_CONFIG_COUNT",
    "GIT_CONFIG_PARAMETERS", "GIT_DIR", "GIT_GRAFT_FILE", "GIT_IMPLICIT_WORK_TREE",
    "GIT_INDEX_FILE", "GIT_INTERNAL_SUPER_PREFIX", "GIT_NAMESPACE", "GIT_NO_REPLACE_OBJECTS",
    "GIT_OBJECT_DIRECTORY", "GIT_PREFIX", "GIT_REPLACE_REF_BASE", "GIT_SHALLOW_FILE",
    "GIT_WORK_TREE",
})
#: What is in the Git folder of a checkout while a step is not finished, and the step's name. A rebase
#: comes first, as it picks commits itself. ``sequencer`` stays between the commits of a pick or revert of several.
_IN_PROGRESS = (
    ("MERGE_HEAD", "merge"), ("REBASE_HEAD", "rebase"), ("rebase-merge", "rebase"), ("rebase-apply", "rebase"),
    ("CHERRY_PICK_HEAD", "cherry-pick"), ("REVERT_HEAD", "revert"), ("sequencer", "cherry-pick or revert"),
    ("BISECT_LOG", "bisect"),
)


def environment(env: Mapping[str, str] = os.environ) -> dict[str, str]:
    return {
        name: value
        for name, value in env.items()
        if name not in _REPOSITORY_ENV and not name.startswith(("GIT_CONFIG_KEY_", "GIT_CONFIG_VALUE_"))
    }


def quiet_environment() -> dict[str, str]:
    """The user's, without what makes Git ask, or write what it does into a file."""
    kept = {
        name: value for name, value in environment().items()
        if not name.startswith("GIT_TRACE") and name not in ("GIT_CURL_VERBOSE", "GIT_PROTOCOL")
    }
    return kept | {
        "LC_ALL": "C", "LANGUAGE": "C", "GIT_TERMINAL_PROMPT": "0", "GIT_ASKPASS": "", "SSH_ASKPASS_REQUIRE": "never",
        "GIT_TRACE2": "0", "GIT_TRACE2_PERF": "0", "GIT_TRACE2_EVENT": "0",
    }


class TooSlow(GitStateError):
    """It was ended."""


def _alarm(seconds: float) -> Callable[[], object]:
    """The system's own end of a command, should this process be killed before its."""
    return lambda: signal.alarm(int(seconds) + 5)


_LOOKUP_SECONDS = 60
_ALONE: ContextVar[bool] = ContextVar("alone", default=False)


@contextlib.contextmanager
def alone() -> Iterator[None]:
    """While a board is published: nobody watches, so each command has an end, and what Git says
    is not repeated, as it can hold a login."""
    before = _ALONE.set(True)
    try:
        yield
    finally:
        _ALONE.reset(before)


def _run(path: Path, *args: str, stdin: str | None = None, errors: str = "strict") -> subprocess.CompletedProcess[str]:
    quiet = _ALONE.get()
    try:
        return subprocess.run(
            ["git", "-C", str(path), *args],
            capture_output=True, text=True, errors=errors, env=quiet_environment() if quiet else environment(),
            timeout=_LOOKUP_SECONDS if quiet else None, preexec_fn=_alarm(_LOOKUP_SECONDS) if quiet else None,
            **({"input": stdin} if stdin is not None else {"stdin": subprocess.DEVNULL}),
        )
    except subprocess.TimeoutExpired:
        raise TooSlow(f"git {args[0]} took too long in {path}") from None
    except (OSError, UnicodeError) as exc:
        raise GitStateError(f"cannot run git {args[0]}: {exc}") from exc


def run_apart(
    args: Iterable[str], *, folder: Path, env: Mapping[str, str], seconds: float, stdin: bytes | None = None
) -> subprocess.CompletedProcess[bytes]:
    """Git with exactly this environment, in *folder*, which is ours, for so long at most. What
    it says is for the caller to judge, as it can hold a login. Raises OSError without a Git, and
    subprocess.TimeoutExpired: then the process is gone, and its helpers may not be. An alarm
    of the system ends it too, should this process be killed."""
    return subprocess.run(
        ["git", *args], capture_output=True, env=dict(env), cwd=folder, timeout=seconds,
        preexec_fn=_alarm(seconds),
        **({"input": stdin} if stdin is not None else {"stdin": subprocess.DEVNULL}),
    )


def _detail(done: subprocess.CompletedProcess[str], what: str) -> str:
    if _ALONE.get():
        return f"{what} failed"
    return (done.stderr or "").strip() or (done.stdout or "").strip() or f"{what} failed"


def _ask(path: Path, *args: str) -> str:
    done = _run(path, *args)
    if done.returncode != 0:
        raise GitStateError(f"cannot tell the state of {path}: {_detail(done, f'git {args[0]}')}")
    return done.stdout


def git_dir(path: Path) -> Path:
    """The Git folder of the checkout, which exists."""
    found = Path(_ask(path, "rev-parse", "--absolute-git-dir").rstrip("\n"))
    if not found.is_dir():
        raise GitStateError(f"the Git folder of {path} does not exist: {found}")
    return found


#: The folders in a Git folder that tell of a write of several files that is not finished. See
#: :mod:`sessionbay_tasks.staged_write`.
READY, BACK = "taskctl-ready", "taskctl-back"


def unfinished_write(path: Path) -> bool:
    """Whether such a folder is in the Git folder of the checkout. Every read asks, so Git is
    not started: the folder is ``.git`` of the checkout, or where a file ``.git`` points to."""
    here = path.resolve()
    for at in (here, *here.parents):
        marked = at / ".git"
        if marked.is_file():
            marked = at / marked.read_text(encoding="utf-8").partition("gitdir:")[2].strip()
        if marked.is_dir():
            return any((marked / name).is_dir() for name in (READY, BACK))
    return False


def worktree_root(path: Path) -> Path:
    return Path(_ask(path, "rev-parse", "--show-toplevel").rstrip("\n"))


# ---------------------------------------------------------------------- which repository


@dataclass(frozen=True)
class Repository:
    """Where a folder is, with links resolved."""

    #: The Git folder that all worktrees share. It tells one repository from another.
    common: Path
    #: The worktree that holds the folder, None for a folder inside a Git folder.
    top: Path | None
    #: Whether that worktree was added to a repository, and is not its main checkout.
    linked: bool


def repository(folder: Path) -> Repository | None:
    """The repository of a folder, which need not exist: its nearest parent counts then. None
    outside of any, and Git is not started to find that out."""
    here = folder.resolve()
    while not here.is_dir():
        here = here.parent
    if not any((at / ".git").exists() or _is_git_folder(at) for at in (here, *here.parents)):
        return None
    inside, own, common = _ask(
        here, "rev-parse", "--is-inside-git-dir", "--absolute-git-dir", "--git-common-dir"
    ).splitlines()
    shared = (here / common).resolve()
    if inside == "true":
        return Repository(shared, None, False)
    return Repository(shared, worktree_root(here).resolve(), Path(own).resolve() != shared)


def _is_git_folder(path: Path) -> bool:
    """A bare repository has no ``.git`` anywhere above it."""
    return (path / "HEAD").is_file() and (path / "objects").is_dir() and (path / "refs").is_dir()


def main_checkout(found: Repository) -> Path | None:
    """The checkout beside which a linked worktree was added. None for a bare repository."""
    lines = _ask(found.common, "worktree", "list", "--porcelain").splitlines()
    if lines[1] == "bare":
        return None
    main = Path(lines[0].removeprefix("worktree ")).resolve()
    # Git names another folder if the Git folder is kept apart, and a line break cuts the path.
    if main.is_dir() and repository(main) == Repository(found.common, main, False):
        return main
    raise GitStateError(
        f"cannot tell where the main checkout of {found.top} is. The project's root has to be in that one"
    )


def branch(path: Path) -> str | None:
    """The checked-out branch, also one without a commit. None with a detached HEAD."""
    done = _run(path, "symbolic-ref", "--quiet", "--short", "HEAD")
    if done.returncode == 1:
        return None
    if done.returncode != 0:
        raise GitStateError(f"cannot tell the branch of {path}: {_detail(done, 'git symbolic-ref')}")
    return done.stdout.strip()


def changes(path: Path, within: Path | None = None) -> str:
    """``git status --porcelain``, of all or of one folder. "" when clean. The user's Git may
    be set to hide untracked files; a write must see them."""
    scope = ["--", str(within)] if within is not None else []
    return _ask(path, "status", "--porcelain", "--untracked-files=normal", *scope).strip()


def changes_outside(path: Path, folder: Path) -> str:
    """The same for all but one folder."""
    inner = folder.resolve().relative_to(worktree_root(path).resolve())
    return _ask(
        path, "status", "--porcelain", "--untracked-files=all", "--", ":/", f":(top,exclude,literal){inner}"
    ).strip()


def changed_files(path: Path, within: Path) -> set[Path]:
    """What :func:`changes` tells of one folder, as full paths. A folder that is another
    repository is there by its own name."""
    root = worktree_root(path).resolve()
    listed = _ask(
        path, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--", str(within)
    )
    return {root / entry[3:].rstrip("/") for entry in listed.split("\0") if entry}


def head(path: Path) -> str | None:
    """The commit that is checked out, None in a repository without one."""
    done = _run(path, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
    return done.stdout.strip() if done.returncode == 0 else None


def committed(path: Path, folder: Path) -> dict[str, str]:
    """The files that the checked-out commit has in *folder*, with the ids of their contents.
    The names are relative to it. A sparse checkout does not show all of them on the disk."""
    if head(path) is None:
        return {}
    root = worktree_root(path).resolve()
    inner = folder.resolve().relative_to(root).as_posix()
    listed = _ask(root, "ls-tree", "-r", "-z", "--full-tree", "HEAD", "--", f"{inner}/")
    found = (entry.split("\t", 1) for entry in listed.split("\0") if entry)
    return {name.removeprefix(f"{inner}/"): about.split(" ")[2] for about, name in found}


@dataclass(frozen=True)
class Inventory:
    """Where files and the checked-out commit do not agree, as names in their folder."""

    #: In the commit, and not on the disk.
    missing: tuple[str, ...]
    #: On the disk, and not in the commit.
    added: tuple[str, ...]
    #: With another content. Other line ends are none.
    changed: tuple[str, ...]


def inventory(path: Path, folder: Path, names: Iterable[str], known: Mapping[str, str]) -> Inventory:
    """Compare the files *names* of *folder* with *known*, what :func:`committed` tells of
    them. ``git status`` is no answer: it hides what is ignored, left out of a sparse checkout,
    or marked as unchanged."""
    here = set(names)
    return Inventory(
        tuple(sorted(set(known) - here)),
        tuple(sorted(here - set(known))),
        tuple(sorted(
            name for name in here & set(known) if not _holds(path, folder / name, known[name])
        )),
    )


def _holds(path: Path, file: Path, content: str) -> bool:
    """Whether the file has the content of that id."""
    data = file.read_bytes()
    digest = hashlib.sha1 if len(content) == 40 else hashlib.sha256
    if digest(b"blob %d\0" % len(data) + data).hexdigest() == content:
        return True
    try:
        done = subprocess.run(
            ["git", "-C", str(path), "cat-file", "blob", content],
            capture_output=True, env=environment(), stdin=subprocess.DEVNULL,
        )
    except OSError as exc:
        raise GitStateError(f"cannot run git cat-file: {exc}") from exc
    if done.returncode != 0:
        raise GitStateError(f"cannot read what {path} has committed: {done.stderr.decode(errors='replace').strip()}")
    return _with_plain_line_ends(done.stdout) == _with_plain_line_ends(data)


def _with_plain_line_ends(data: bytes) -> bytes:
    return data.replace(b"\r\n", b"\n").replace(b"\r", b"\n")


def unfinished_step(path: Path) -> str | None:
    """The merge, rebase or other step that the checkout is in the middle of, None without one. A commit would
    go into it, or Git refuses it."""
    folder = git_dir(path)
    return next((step for name, step in _IN_PROGRESS if (folder / name).exists()), None)


def ignored(path: Path, files: Iterable[Path]) -> list[str]:
    """Those of *files* that Git would leave out of a commit. A tracked file never is one."""
    names = [str(file) for file in files]
    if not names:
        return []
    done = _run(path, "check-ignore", "-z", "--stdin", stdin="".join(f"{name}\0" for name in names))
    if done.returncode not in (0, 1):
        raise GitStateError(f"cannot tell what {path} ignores: {_detail(done, 'git check-ignore')}")
    return [name for name in done.stdout.split("\0") if name]


def staged(path: Path, scope: Iterable[str]) -> list[str]:
    """The staged files of *scope*, relative to the worktree."""
    done = _run(path, "diff", "--cached", "--no-renames", "--name-only", "-z", "--", *scope)
    if done.returncode != 0:
        raise CommitError(_detail(done, "git diff --cached"))
    return [name for name in done.stdout.split("\0") if name]


def commit(path: Path, folder: Path, message: str, expected: Iterable[Path]) -> None:
    """Stage and commit the files that a write changed, *expected*, by their names: another
    one that changes meanwhile stays out. When others of *folder* are staged, or one of these
    is not, nothing is committed.
    """
    root = worktree_root(path).resolve()
    wanted = {str(file.parent.resolve().relative_to(root) / file.name) for file in expected}
    if not wanted:
        return
    names = "".join(f":(top,literal){name}\0" for name in sorted(wanted))
    from_input = ("--pathspec-from-file=-", "--pathspec-file-nul")
    added = _run(path, "add", "-A", *from_input, stdin=names)
    if added.returncode != 0:
        raise CommitError(_detail(added, "git add"))
    found = set(staged(path, [str(folder)]))
    if found != wanted:
        others = ", ".join(sorted(found ^ wanted))
        raise UnexpectedChangesError(f"the commit would not hold exactly this write: {others}")
    # The hooks of the repository run, as for any commit. They can say anything, and only the
    # exit code tells whether the commit is made.
    # The message has the ticket's title, and other users of the machine can read arguments.
    with tempfile.NamedTemporaryFile("w", encoding="utf-8", prefix="taskctl-message-") as file:
        file.write(message)
        file.flush()
        done = _run(path, "commit", "-F", file.name, *from_input, stdin=names, errors="replace")
    if done.returncode != 0:
        raise CommitError(_detail(done, "git commit"))


def unstage(path: Path, files: Iterable[Path]) -> None:
    """Take *files* out of the index again. Those outside the worktree are left out."""
    try:
        root = worktree_root(path).resolve()
    except GitStateError as exc:
        raise CommitError(f"cannot restore staged update paths: {exc}") from exc
    names = []
    for file in files:
        resolved = file.parent.resolve() / file.name
        if resolved.is_relative_to(root):
            names.append(str(resolved.relative_to(root)))
    found = staged(root, names) if names else []
    if not found:
        return
    # reset and not restore, which needs a first commit.
    done = _run(root, "reset", "--quiet", "--", *found)
    if done.returncode != 0:
        raise CommitError(_detail(done, "git reset"))


def remote_addresses(path: Path) -> list[str]:
    """Those of all remotes of a repository, as they are written and as Git takes them."""
    written = _run(path, "config", "--get-regexp", r"^remote\..*\.(push)?url$").stdout.splitlines()
    taken = _ask(path, "remote", "-v").splitlines()
    return sorted({
        *(line.partition(" ")[2] for line in written),
        *(line.partition("\t")[2].rpartition(" (")[0] for line in taken),
    } - {""})
