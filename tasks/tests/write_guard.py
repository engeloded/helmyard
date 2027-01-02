"""Stops a process from writing outside the folders it was given, before it happens.

The engine writes files and commits. A test, or a comparison of two engines, that forgets to
send it to a scratch folder would change a real board. The guard refuses:

* opening for write, renaming, making or removing anything outside,
* a Git command other than a read in a checkout outside, or with variables that point there,
* a child process that is told of settings outside.
"""

from __future__ import annotations

import os
import sys
from collections.abc import Iterable
from urllib.parse import unquote

#: Folders that may be written to, and what was refused.
ALLOWED: list[str] = []
VIOLATIONS: list[str] = []

_GIT_PATH_ENV = (
    "GIT_COMMON_DIR", "GIT_CONFIG", "GIT_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
    "GIT_SHALLOW_FILE", "GIT_WORK_TREE",
)
#: Variables that tell another engine where to write. A caller may add its own.
CHILD_PATH_ENV = ["SESSIONBAY_TASKS_SETTINGS"]
_GIT_READS = frozenset({
    "cat-file", "check-ignore", "diff", "for-each-ref", "log", "ls-files", "ls-tree", "merge-base",
    "rev-list", "rev-parse", "show", "status", "symbolic-ref", "version", "--version",
})
#: Of each event the places of its paths, each with the place of the open folder that a
#: relative path starts from, None when it has none.
_PATH_EVENTS = {
    "os.mkdir": ((0, 2),), "os.remove": ((0, 1),), "os.rmdir": ((0, 1),), "os.truncate": ((0, None),),
    "os.rename": ((0, 2), (1, 3)), "os.link": ((0, 2), (1, 3)), "os.symlink": ((0, None), (1, 2)),
    "shutil.rmtree": ((0, 1),), "sqlite3.connect": ((0, None),),
}
_WRITE_FLAGS = os.O_WRONLY | os.O_RDWR | os.O_CREAT | os.O_TRUNC | os.O_APPEND


class OutsideWrite(RuntimeError):
    pass


def _outside(path: object, base: str | None = None) -> bool:
    if not isinstance(path, (str, bytes, os.PathLike)):
        return False  # a file that is open already
    text = os.fsdecode(path)
    if text.startswith("file:"):  # how a database is named that must not be made
        text = unquote(text.removeprefix("file:").partition("?")[0])
    if text == ":memory:" or text.startswith("/dev/"):
        return False
    real = os.path.realpath(os.path.join(base, text) if base else text)
    return not any(real == root or real.startswith(root + os.sep) for root in ALLOWED)


def _folder_of(args: tuple, place: int | None) -> str | None:
    """The path of the open folder that an event names, None for the current one."""
    number = args[place] if place is not None and place < len(args) else None
    return os.readlink(f"/proc/self/fd/{number}") if isinstance(number, int) and number >= 0 else None


def _git_target_and_command(words: list[str], cwd: str) -> tuple[list[str], str]:
    targets, rest = [cwd], iter(words[1:])
    for word in rest:
        if word == "-C":
            targets[0] = os.path.join(targets[0], next(rest, ""))
        elif word in ("--git-dir", "--work-tree"):
            targets.append(os.path.join(targets[0], next(rest, "")))
        elif word.startswith(("--git-dir=", "--work-tree=")):
            targets.append(os.path.join(targets[0], word.split("=", 1)[1]))
        elif word == "-c":
            next(rest, "")
        elif not word.startswith("-"):
            if word in ("init", "clone"):  # these write the folder they name
                named = [other for other in rest if not other.startswith("-")]
                if named:
                    return [os.path.join(targets[0], named[-1])], word
            return targets, word
    return targets, ""


def _child_problem(argv, cwd, env) -> str | None:
    words = argv.split() if isinstance(argv, str) else [os.fsdecode(word) for word in argv]
    env = os.environ if env is None else env
    cwd = os.fsdecode(cwd or os.getcwd())
    if os.path.basename(words[0]) == "git":
        targets, command = _git_target_and_command(words, cwd)
        if command in _GIT_READS:
            return None
        if any(_outside(target) for target in targets):
            return f"git {command} outside: {words}"
        names, base = _GIT_PATH_ENV, targets[0]
    else:
        names, base = (*_GIT_PATH_ENV, *CHILD_PATH_ENV), cwd
    for name in names:
        if (value := env.get(name)) and _outside(value, base):
            return f"child process with {name} outside: {words}"
    return None


def _audit(event: str, args: tuple) -> None:
    if not ALLOWED:
        return
    problem = None
    if event == "open":
        path, mode, flags = args
        writes = any(c in mode for c in "wax+") if mode else bool((flags or 0) & _WRITE_FLAGS)
        if writes and _outside(path):
            problem = f"write to {path!r}"
    elif event in _PATH_EVENTS:
        if any(_outside(args[path], _folder_of(args, folder)) for path, folder in _PATH_EVENTS[event]):
            problem = f"{event} {args}"
    elif event == "subprocess.Popen":
        problem = _child_problem(args[1], args[2], args[3])
    if problem:
        VIOLATIONS.append(problem)
        raise OutsideWrite(problem)


def install(folders: Iterable[str | os.PathLike[str]]) -> None:
    """Allow *folders* only, from now on. A hook cannot be removed again."""
    sys.dont_write_bytecode = True
    ALLOWED[:] = [os.path.realpath(folder) for folder in folders]
    sys.addaudithook(_audit)
