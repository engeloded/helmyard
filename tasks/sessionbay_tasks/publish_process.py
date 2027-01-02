"""The processes that publish a board: starting one, one at a time, and an end for each.

A write starts one and does not wait. The process that is started is a keeper. It starts the
pass in a session of its own, where Git and all of its helpers stay, and ends that whole group
when the pass has handed over its result, died, or taken too long. The pass does not exit by
itself, so its group never lacks an owner: if the keeper is gone, the pass ends the group.
"""

from __future__ import annotations

import fcntl
import os
import select
import signal
import stat
import subprocess
import sys
import time
from collections.abc import Callable, Iterator
from contextlib import contextmanager
from pathlib import Path

from sessionbay_tasks.errors import BoardError

LIMIT_SECONDS = 30 * 60
#: How much later the pass ends itself, if its keeper did not.
_LATER_SECONDS = 60
#: How often a wait with an end looks again.
_LOOK_SECONDS = 0.05
_ENDINGS = (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)
_START = Path(__file__).resolve().parent.parent / "taskctl.py"


def start(name: str) -> None:
    """Publish the project's board in a process of its own. That it does not start is no
    failure of the write: SessionBay's daemon looks on a cycle."""
    try:
        subprocess.Popen(
            [sys.executable, "-I", str(_START), "--project", name, "publish", "--background"],
            cwd="/", start_new_session=True, close_fds=True,
            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        )
    except OSError:
        pass


# ---------------------------------------------------------------------- one at a time


def private_folder(folder: Path) -> Path:
    """The folder beside the database, made if it is not there. A link, or one that others can
    use, is refused."""
    try:
        folder.mkdir(mode=0o700)
    except FileExistsError:
        pass
    found = folder.lstat()
    if not stat.S_ISDIR(found.st_mode):
        raise BoardError(f"{folder} must be a real folder")
    if found.st_uid != os.geteuid() or found.st_mode & 0o077:
        raise BoardError(f"others can use {folder}. If it is yours: chmod 700 '{folder}'")
    return folder


def _lock(folder: Path, name: str) -> int:
    return os.open(folder / f"{name}.lock", os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)


def _take(number: int, end: float | None) -> None:
    """Wait for a lock, until the time *end* if there is one."""
    while end is not None:
        try:
            fcntl.flock(number, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return
        except BlockingIOError:
            if time.monotonic() >= end:
                raise BoardError(
                    "the board is being published right now, and that takes longer than this command waits. Nothing "
                    "was changed: run it again in a moment"
                ) from None
            time.sleep(_LOOK_SECONDS)
    fcntl.flock(number, fcntl.LOCK_EX)


@contextmanager
def turn(folder: Path, *, wait: bool, seconds: float | None = None) -> Iterator[bool]:
    """The only pass on this board. Without *wait* it is False if another process waits for its
    turn already: that one has not read the queue yet, so it sends this change too. With
    *seconds* a wait that takes longer is refused."""
    end = time.monotonic() + seconds if seconds is not None else None
    following = _lock(private_folder(folder), "next")
    try:
        try:
            if wait:
                _take(following, end)
            else:
                fcntl.flock(following, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            yield False
            return
        current = _lock(folder, "pass")
        try:
            _take(current, end)
            os.close(following)
            following = -1
            yield True
        finally:
            os.close(current)
    finally:
        if following != -1:
            os.close(following)


@contextmanager
def turn_now(folder: Path) -> Iterator[bool]:
    """As :func:`turn`, and False at once if a pass runs or waits."""
    private_folder(folder)
    held: list[int] = []
    try:
        for name in ("next", "pass"):
            held.append(_lock(folder, name))
            try:
                fcntl.flock(held[-1], fcntl.LOCK_EX | fcntl.LOCK_NB)
            except BlockingIOError:
                yield False
                return
        yield True
    finally:
        for number in held:
            os.close(number)


# ---------------------------------------------------------------------- an end for each


class _Asked(BaseException):
    """The keeper was told to end."""

    def __init__(self, number: int) -> None:
        super().__init__(number)
        self.number = number


def supervised(work: Callable[[], int], *, seconds: float = LIMIT_SECONDS) -> int:
    """The exit code of *work*, which runs in another process with this one's output. When this
    returns, nothing that it started is left."""
    result, tell = os.pipe()  # only the pass holds the end that tells
    alive, hold = os.pipe()  # only this process holds the end that holds
    sys.stdout.flush()
    sys.stderr.flush()

    def asked(number, _frame):
        raise _Asked(number)

    before = {number: signal.signal(number, asked) for number in _ENDINGS}
    child = 0
    code = 1
    try:
        # A signal waits until both know who they are: the pass must not take it for its keeper.
        signal.pthread_sigmask(signal.SIG_BLOCK, _ENDINGS)
        child = os.fork()
        if child == 0:
            _be_the_pass(work, seconds, tell, alive, (result, hold))
        signal.pthread_sigmask(signal.SIG_UNBLOCK, _ENDINGS)
        os.close(tell)
        tell = -1
        code = _result(result, seconds)
    except _Asked as end:
        code = 128 + end.number
    finally:
        for number in before:
            signal.signal(number, signal.SIG_IGN)
        if child:
            _end(child)
        for number, handler in before.items():
            signal.signal(number, handler)
        for end in (result, tell, alive, hold):
            if end != -1:
                os.close(end)
    return code


def _result(result: int, seconds: float) -> int:
    ready, _w, _x = select.select([result], [], [], seconds)
    said = os.read(result, 1) if ready else b""
    return said[0] if said else 1  # it took too long, or died


def _end(child: int) -> None:
    """End the group and only then collect its first process, so that the number is still its."""
    for end in (lambda: os.killpg(child, signal.SIGKILL), lambda: os.kill(child, signal.SIGKILL)):
        try:
            end()
        except (ProcessLookupError, PermissionError):  # macOS says the second of a group that has ended
            pass
    os.waitpid(child, 0)


def _be_the_pass(work, seconds: float, tell: int, alive: int, others: tuple[int, ...]) -> None:
    """Never returns."""
    os.setsid()  # cannot fail in a process that was just made
    try:
        for number in _ENDINGS:
            signal.signal(number, signal.SIG_DFL)
        signal.pthread_sigmask(signal.SIG_UNBLOCK, _ENDINGS)
        signal.signal(signal.SIGALRM, lambda *_: os.killpg(0, signal.SIGKILL))
        signal.alarm(int(seconds) + _LATER_SECONDS)
        for end in others:
            os.close(end)
        code = 1
        try:
            code = work()
        except SystemExit as end:  # the parser has told what is wrong, or helped
            code = end.code if isinstance(end.code, int) else int(end.code is not None)
        except BaseException as exc:  # noqa: BLE001  (there is nobody above)
            print(f"error: {type(exc).__name__}", file=sys.stderr)
        for stream in (sys.stdout, sys.stderr):
            try:
                stream.flush()
            except OSError:
                pass
        os.write(tell, bytes([code & 0xFF]))
        os.read(alive, 1)  # until the keeper ends this process, or is gone
    except BaseException:  # noqa: BLE001
        pass
    finally:
        os.killpg(0, signal.SIGKILL)
        while True:  # the signal is on its way
            time.sleep(1)
