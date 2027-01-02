"""What ``measure.py`` works out from its raw figures. No process and no clock in here."""

from __future__ import annotations

import re
import statistics
from collections.abc import Iterable, Mapping, Sequence
from dataclasses import dataclass
from pathlib import PurePath

#: Fixed before anything was measured.
IDLE_CPU_LIMIT = 0.5  # more CPU seconds in a minute than with the board off
PUBLISH_LIMIT = 0.050  # more seconds for a write
QUIET_LOAD = 8.0
ROUNDS = 20
KEPT, MISSED, OPEN = "kept", "missed", "not verified"

_CALL = re.compile(r"^(?P<pid>\d+)\s+(?P<call>\w+)\((?P<rest>.*)$")
_RESUMED = re.compile(r"^(?P<pid>\d+)\s+<\.\.\. (?P<call>\w+) resumed>(?P<rest>.*)$")
_REPLACED = re.compile(r"^(?P<pid>\d+)\s+\+\+\+ superseded by execve in pid (?P<thread>\d+) \+\+\+")
_CUT = re.compile(r"\s*<(?:unfinished|pid changed to \d+) \.\.\.>$")
_RESULT = re.compile(r"\)\s*=\s*(-?\d+)[^)]*$")
_NEW_PROCESS = {"fork", "vfork", "clone", "clone3"}


def p95(values: Sequence[float]) -> float:
    """The smallest value that at least 95 of 100 do not exceed."""
    ordered = sorted(values)
    return ordered[-(-95 * len(ordered) // 100) - 1]


def order(sides: Sequence[str], turn: int) -> list[str]:
    """All sides, each first in one round of as many."""
    turn %= len(sides)
    return [*sides[turn:], *sides[:turn]]


def summary(samples: Iterable[Mapping[str, float]]) -> dict[str, float]:
    samples = list(samples)
    return {
        "count": len(samples),
        "median": statistics.median(s["seconds"] for s in samples),
        "p95": p95([s["seconds"] for s in samples]),
        "cpu": statistics.median(s["cpu"] for s in samples),
        "memory_kib": max(s["memory_kib"] for s in samples),
    }


# ---------------------------------------------------------------------- strace


@dataclass(frozen=True)
class Started:
    engines: int
    processes: int


def started(lines: Iterable[str]) -> Started:
    """Starts of the engine and new processes, from ``strace -f`` of execve and the calls that
    make processes. A program that replaces another one in its process is no new process."""
    engines = processes = 0
    cut: dict[tuple[str, str], str] = {}
    for line in lines:
        if replaced := _REPLACED.match(line):
            # A thread started a program, which goes on under the number of the process.
            for call in ("execve", "execveat"):
                if (replaced["thread"], call) in cut:
                    cut[replaced["pid"], call] = cut.pop((replaced["thread"], call))
            continue
        if resumed := _RESUMED.match(line):
            key = resumed["pid"], resumed["call"]
            call, rest = resumed["call"], cut.pop(key, "") + resumed["rest"]
        elif begun := _CALL.match(line):
            call, rest = begun["call"], begun["rest"]
            if end := _CUT.search(rest.rstrip()):
                cut[begun["pid"], call] = rest[:end.start()]
                continue
        else:
            continue
        result = _RESULT.search(rest)
        if result is None or int(result[1]) < 0:
            continue
        if call.startswith("execve"):
            engines += _is_engine(rest)
        elif call in _NEW_PROCESS:
            processes += "CLONE_THREAD" not in rest
    return Started(engines, processes)


def _is_engine(rest: str) -> bool:
    """The old engine is a script "taskctl", the new one Python with a script "taskctl.py".
    ``sessionbay taskctl`` is not the engine yet."""
    words = [PurePath(word).name for word in re.findall(r'"((?:[^"\\]|\\.)*)"', rest)]
    if not words or words[0] in ("env", "sessionbay", "strace"):
        return False
    return words[0] == "taskctl" or "taskctl.py" in words[1:]


def cpu_ticks(stat: str) -> int:
    """User and system time of a process and of its children that have ended, from
    ``/proc/PID/stat``. The name in it can hold anything."""
    fields = stat.rpartition(")")[2].split()
    return sum(int(field) for field in fields[11:15])


# ---------------------------------------------------------------------- verdicts


def not_more(value: float, limit: float) -> str:
    return KEPT if value <= limit else MISSED


def commands_verdict(old: Mapping[str, float], new: Mapping[str, float]) -> dict[str, str]:
    return {name: not_more(new[name], old[name]) for name in ("median", "cpu")}


def publishing_verdict(off: Sequence[Mapping[str, float]], on: Sequence[Mapping[str, float]]) -> str:
    """Only rounds of a quiet computer count, and only all of them."""
    if min(len(off), len(on)) < ROUNDS or max(s["load"] for s in [*off, *on]) >= QUIET_LOAD:
        return OPEN
    more = summary(on)["median"] - summary(off)["median"]
    return not_more(round(more, 9), PUBLISH_LIMIT)  # to the nanosecond, as the clock


def idle_verdict(engines: int, seen_when_due: int, on: float, off: float) -> str:
    """*on* and *off* are CPU seconds in a minute. A trace that cannot show a start says nothing."""
    if not seen_when_due:
        return OPEN
    return KEPT if engines == 0 and on - off <= IDLE_CPU_LIMIT else MISSED
