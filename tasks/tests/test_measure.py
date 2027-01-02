"""What the measuring by hand works out from its figures."""

from __future__ import annotations

import pytest

from tests import measure_results as results
from tests.measure_results import KEPT, MISSED, OPEN, Started, started


def test_p95_and_median():
    samples = [{"seconds": float(n), "cpu": 1.0, "memory_kib": n} for n in range(1, 21)]
    assert results.summary(samples) == {"count": 20, "median": 10.5, "p95": 19.0, "cpu": 1.0, "memory_kib": 20}
    assert results.p95([3.0]) == 3.0


def test_each_side_is_first_once():
    sides = ["a", "b", "c"]
    assert [results.order(sides, turn)[0] for turn in range(4)] == ["a", "b", "c", "a"]
    assert all(sorted(results.order(sides, turn)) == sides for turn in range(4))


ENGINE = 'execve("/usr/bin/python3", ["/usr/bin/python3", "-I", "/x/taskctl.py", "list"], 0x7f /* 9 vars */) = 0'


@pytest.mark.parametrize(("lines", "wanted"), [
    (['7 execve("/b/sessionbay", ["sessionbay", "taskctl", "list"], 0x1 /* 3 vars */) = 0', f"7 {ENGINE}"], Started(1, 0)),
    (['7 execve("/x/bin/taskctl", ["/x/bin/taskctl", "list"], 0x1 /* 3 vars */) = 0'], Started(1, 0)),
    ([f"9 {ENGINE.partition(' = 0')[0].removesuffix(')')} <pid changed to 7 ...>", "7     +++ superseded by execve in pid 9 +++", "7     <... execve resumed>) = 0"],
     Started(1, 0)),
    (["7 fork() = 8", "7 vfork( <unfinished ...>", "9 execve(\"/usr/bin/git\", [\"git\"], 0x1) = 0", "7 <... vfork resumed>) = 9"],
     Started(0, 2)),
    (["7 clone(child_stack=NULL, flags=CLONE_CHILD_SETTID|SIGCHLD, child_tidptr=0x7) = 8"], Started(0, 1)),
    (["7 clone3({flags=CLONE_VM|CLONE_THREAD, exit_signal=0}, 88) = 8"], Started(0, 0)),
    (["7 clone3({flags=CLONE_VM|CLONE_THREAD, exit_signal=0} <unfinished ...>", "7 <... clone3 resumed>, 88) = 8"], Started(0, 0)),
    (["7 clone3({flags=CLONE_VM|CLONE_VFORK, exit_signal=SIGCHLD}, 88) = 8"], Started(0, 1)),
    (["7 fork() = -1 EAGAIN (Resource temporarily unavailable)", f"7 {ENGINE[:-1]}-1 ENOENT (No such file or directory)"],
     Started(0, 0)),
    (["7 +++ exited with 0 +++", "7 --- SIGCHLD {si_signo=SIGCHLD} ---"], Started(0, 0)),
])
def test_what_strace_saw(lines, wanted):
    assert started(lines) == wanted


def test_cpu_of_a_process_with_a_strange_name():
    assert results.cpu_ticks("7 (a) b (c)) S " + " ".join(["1"] * 10) + " 10 20 3 4 99 99") == 37


def writes(seconds: float, *, load: float = 1.0, count: int = results.ROUNDS):
    return [{"seconds": seconds, "cpu": 0.1, "memory_kib": 1, "load": load}] * count


@pytest.mark.parametrize(("off", "on", "wanted"), [
    (writes(0.25), writes(0.30), KEPT),
    (writes(0.150), writes(0.200), KEPT),
    (writes(0.150), writes(0.200000001), MISSED),
    (writes(0.25), writes(0.25, load=results.QUIET_LOAD), OPEN),
    (writes(0.25), writes(0.25, count=results.ROUNDS - 1), OPEN),
])
def test_the_limit_for_publishing_needs_a_quiet_computer(off, on, wanted):
    assert results.publishing_verdict(off, on) == wanted


def test_commands_are_compared_by_time_and_cpu():
    old, new = {"median": 0.2, "cpu": 0.1}, {"median": 0.2, "cpu": 0.11}
    assert results.commands_verdict(old, new) == {"median": KEPT, "cpu": MISSED}


@pytest.mark.parametrize(("engines", "seen", "on", "off", "wanted"), [
    (0, 1, 0.75, 0.25, KEPT), (0, 1, 0.76, 0.25, MISSED), (1, 1, 0.1, 0.1, MISSED), (0, 0, 0.1, 0.1, OPEN),
])
def test_idle(engines, seen, on, off, wanted):
    assert results.idle_verdict(engines, seen, on, off) == wanted
