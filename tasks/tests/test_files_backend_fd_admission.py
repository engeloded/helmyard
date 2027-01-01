"""Canonical final-leaf admission uses the opened object for reads and locks."""

from __future__ import annotations

import errno
import fcntl
import os
import signal
import stat
from contextlib import contextmanager

import pytest

from sessionbay_tasks import files_backend
from sessionbay_tasks.errors import TicketNotFound
from tests.support import make_ticket, write_ticket_file


@contextmanager
def bounded_fifo_operation():
    """A broken blocking open fails the test instead of wedging the suite."""
    def timed_out(*_):
        raise RuntimeError("final-leaf admission blocked on a FIFO")

    previous = signal.signal(signal.SIGALRM, timed_out)
    signal.alarm(2)
    try:
        yield
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)


def ticket_alias(tasks_dir, tmp_path, kind):
    ticket = make_ticket(number=1, title="Foreign sentinel")
    original = write_ticket_file(tasks_dir, ticket)
    foreign = tmp_path / "foreign.md"
    original.rename(foreign)  # no export in any status lookup directory
    if kind == "symlink":
        original.symlink_to(foreign)
    else:
        os.link(foreign, original)
    return original, foreign


@pytest.mark.parametrize("kind", ["symlink", "hardlink"])
def test_get_refuses_alias_before_content_read(backend, tasks_dir, tmp_path, monkeypatch, kind):
    _, foreign = ticket_alias(tasks_dir, tmp_path, kind)
    sentinel = foreign.read_bytes()
    reads = []
    original_fdopen = os.fdopen

    def track_read(*args, **kwargs):
        reads.append(args[0])
        return original_fdopen(*args, **kwargs)

    monkeypatch.setattr(files_backend.os, "fdopen", track_read)
    with pytest.raises(TicketNotFound):
        backend.read("DEMO-001")
    assert reads == []
    assert foreign.read_bytes() == sentinel


@pytest.mark.parametrize("kind", ["symlink", "hardlink"])
def test_lock_refuses_alias_without_truncate_or_flock(backend, tmp_path, monkeypatch, kind):
    foreign = tmp_path / "foreign-lock"
    foreign.write_bytes(b"must survive unchanged")
    lock = backend._lock_path
    lock.parent.mkdir(parents=True, exist_ok=True)
    if kind == "symlink":
        lock.symlink_to(foreign)
    else:
        os.link(foreign, lock)
    calls = []
    monkeypatch.setattr(files_backend.fcntl, "flock", lambda *args: calls.append(args))
    with pytest.raises(OSError):
        with backend._write_lock():
            pytest.fail("invalid lock admitted mutation")
    assert calls == []
    assert foreign.read_bytes() == b"must survive unchanged"
    assert lock.is_symlink() if kind == "symlink" else lock.stat().st_nlink == 2


def test_owned_ticket_and_existing_lock_preserve_content(backend, tasks_dir):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    assert backend.read("DEMO-001").id == "DEMO-001"
    backend._lock_path.write_bytes(b"existing lock sentinel")
    with backend._write_lock():
        assert backend._lock_path.read_bytes() == b"existing lock sentinel"
    assert backend._lock_path.read_bytes() == b"existing lock sentinel"


def test_new_lock_is_private_regular_single_link(backend):
    with backend._write_lock():
        info = backend._lock_path.stat()
        assert stat.S_ISREG(info.st_mode)
        assert stat.S_IMODE(info.st_mode) == 0o600
        assert info.st_uid == os.geteuid()
        assert info.st_nlink == 1


@pytest.mark.parametrize("leaf", ["fifo", "directory"])
@pytest.mark.parametrize("operation", ["read", "lock"])
def test_nonregular_leaf_refused_without_hang(backend, tasks_dir, leaf, operation):
    path = (tasks_dir / "todo" / "DEMO-001-P2-test.md"
            if operation == "read" else backend._lock_path)
    path.parent.mkdir(parents=True, exist_ok=True)
    os.mkfifo(path) if leaf == "fifo" else path.mkdir()
    with bounded_fifo_operation():
        if operation == "read":
            with pytest.raises(TicketNotFound):
                backend.read("DEMO-001")
        else:
            with pytest.raises(OSError):
                with backend._write_lock():
                    pytest.fail("nonregular lock admitted")


@pytest.mark.parametrize("operation", ["read", "lock"])
@pytest.mark.parametrize("refusal", ["uid", "links", "fstat"])
def test_opened_descriptor_closed_on_admission_refusal(
    backend, tasks_dir, monkeypatch, operation, refusal,
):
    path = write_ticket_file(tasks_dir, make_ticket(number=1))
    if operation == "lock":
        path = backend._lock_path  # asks Git, which is not refused here
        path.touch()
        monkeypatch.setattr(type(backend), "_lock_path", path)
    opened = []
    original_open, original_fstat = os.open, os.fstat

    def track_open(name, flags, mode=0o777):
        fd = original_open(name, flags, mode)
        opened.append((fd, flags))
        return fd

    def refuse(fd):
        if refusal == "fstat":
            raise OSError(errno.EIO, "injected fstat refusal")
        values = list(original_fstat(fd))
        values[4 if refusal == "uid" else 3] += 1
        return os.stat_result(values)

    # os is shared with pytest's FD capture; restore fstat before capture reads.
    with monkeypatch.context() as admission_patch:
        admission_patch.setattr(files_backend.os, "open", track_open)
        admission_patch.setattr(files_backend.os, "fstat", refuse)
        if operation == "read":
            with pytest.raises(TicketNotFound):
                backend.read("DEMO-001")
        else:
            with pytest.raises(OSError):
                with backend._write_lock():
                    pytest.fail("refused descriptor admitted")
    assert len(opened) == 1
    fd, flags = opened[0]
    assert flags & os.O_NOFOLLOW and flags & os.O_CLOEXEC and flags & os.O_NONBLOCK
    assert not flags & os.O_TRUNC
    with pytest.raises(OSError) as closed:
        original_fstat(fd)
    assert closed.value.errno == errno.EBADF


def test_read_uses_admitted_fd_after_path_replacement(backend, tasks_dir, tmp_path, monkeypatch):
    path = write_ticket_file(tasks_dir, make_ticket(number=1, title="Admitted"))
    replacement = tmp_path / "replacement"
    replacement.write_text("foreign replacement must not be read")
    original_fstat = os.fstat

    def replace_after_open(fd):
        info = original_fstat(fd)
        path.rename(tmp_path / "admitted-original")
        path.symlink_to(replacement)
        return info

    monkeypatch.setattr(files_backend.os, "fstat", replace_after_open)
    assert backend.read("DEMO-001").title == "Admitted"


def test_lock_uses_admitted_fd_after_path_replacement(backend, tmp_path, monkeypatch):
    path = backend._lock_path
    path.write_bytes(b"admitted lock")
    admitted_inode = path.stat().st_ino
    replacement = tmp_path / "replacement"
    replacement.write_bytes(b"foreign replacement")
    original_fstat, original_flock = os.fstat, fcntl.flock
    locked = []

    def replace_after_open(fd):
        info = original_fstat(fd)
        path.rename(tmp_path / "admitted-lock")
        path.symlink_to(replacement)
        return info

    def track_flock(fd, operation):
        number = fd if isinstance(fd, int) else fd.fileno()
        locked.append((original_fstat(number).st_ino, operation))
        original_flock(fd, operation)

    monkeypatch.setattr(files_backend.os, "fstat", replace_after_open)
    monkeypatch.setattr(files_backend.fcntl, "flock", track_flock)
    with backend._write_lock():
        pass
    assert locked == [(admitted_inode, fcntl.LOCK_EX), (admitted_inode, fcntl.LOCK_UN)]
    assert replacement.read_bytes() == b"foreign replacement"


def test_failed_flock_closes_without_unlock_and_preserves_error(backend, monkeypatch):
    calls = []
    original_fstat = os.fstat

    def fail(fd, operation):
        calls.append((fd if isinstance(fd, int) else fd.fileno(), operation))
        raise OSError(errno.EIO, "original acquisition error")

    monkeypatch.setattr(files_backend.fcntl, "flock", fail)
    with pytest.raises(OSError, match="original acquisition error"):
        with backend._write_lock():
            pytest.fail("failed lock acquired")
    assert len(calls) == 1
    assert calls[0][1] == fcntl.LOCK_EX
    with pytest.raises(OSError) as closed:
        original_fstat(calls[0][0])
    assert closed.value.errno == errno.EBADF


@pytest.mark.parametrize("failure", ["fdopen", "read", "none"])
def test_read_descriptor_closes_after_stream_setup_read_or_success(
    backend, tasks_dir, monkeypatch, failure,
):
    write_ticket_file(tasks_dir, make_ticket(number=1))
    opened = []
    original_fdopen, original_fstat = os.fdopen, os.fstat

    class BrokenRead:
        def __init__(self, stream):
            self.stream = stream

        def __enter__(self):
            return self

        def __exit__(self, *_):
            self.stream.close()

        def read(self):
            raise OSError(errno.EIO, "read failed")

    def make_stream(fd, **kwargs):
        opened.append(fd)
        if failure == "fdopen":
            raise OSError(errno.EIO, "stream setup failed")
        stream = original_fdopen(fd, **kwargs)
        return BrokenRead(stream) if failure == "read" else stream

    monkeypatch.setattr(files_backend.os, "fdopen", make_stream)
    if failure == "none":
        assert backend.read("DEMO-001").id == "DEMO-001"
    else:
        with pytest.raises(TicketNotFound):
            backend.read("DEMO-001")
    assert len(opened) == 1
    with pytest.raises(OSError) as closed:
        original_fstat(opened[0])
    assert closed.value.errno == errno.EBADF
