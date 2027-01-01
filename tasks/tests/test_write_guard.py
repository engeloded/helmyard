"""The guard has to stop a real write, or it proves nothing about the tests."""

from __future__ import annotations

import os
import subprocess
import sys

import pytest

from tests import write_guard
from tests.support import make_checkout

HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def _attempt(code: str, allowed, **env) -> subprocess.CompletedProcess:
    """In a process of its own, as a guard cannot be taken back."""
    start = f"import sys; sys.path.insert(0, {HERE!r})\nfrom tests import write_guard\n"
    return subprocess.run(
        [sys.executable, "-B", "-c", f"{start}write_guard.install([{str(allowed)!r}])\n{code}"],
        capture_output=True, text=True, env={"PATH": os.environ["PATH"], **env},
    )


@pytest.fixture()
def places(tmp_path):
    inside, outside = tmp_path / "in", make_checkout(tmp_path / "out")
    inside.mkdir()
    (outside / "ticket.md").write_text("x")
    return inside, outside


@pytest.mark.parametrize("code", [
    "open('{out}/new', 'w')",
    "open('{out}/README.md', 'a')",
    "import os; os.open('{out}/new', os.O_CREAT | os.O_WRONLY)",
    "import os; os.replace('{out}/ticket.md', '{out}/moved.md')",
    "import os; os.unlink('{out}/ticket.md')",
    "import os; os.mkdir('{out}/folder')",
    "import shutil; shutil.rmtree('{out}')",
    "import os; os.remove('ticket.md', dir_fd=os.open('{out}', os.O_RDONLY))",
    "import os; os.rename('new', 'ticket.md', dst_dir_fd=os.open('{out}', os.O_RDONLY))",
    "import sqlite3; sqlite3.connect('{out}/tasks.db')",
    "import os; os.symlink('{out}', '{in}/link'); open('{in}/link/new', 'w')",
    "import subprocess; subprocess.run(['git', '-C', '{out}', 'add', '-A'])",
    "import subprocess; subprocess.run(['git', '-C', '{out}', 'commit', '--allow-empty', '-m', 'x'])",
    "import subprocess; subprocess.run(['git', 'commit'], cwd='{out}')",
    "import subprocess; subprocess.run(['git', 'init', '{out}/repo'])",
    "import subprocess; subprocess.run(['git', '-C', '{in}', 'add', '-A'], env={{'GIT_DIR': '{out}/.git'}})",
    "import subprocess; subprocess.run(['true'], env={{'SESSIONBAY_TASKS_SETTINGS': '{out}'}})",
])
def test_a_write_outside_is_stopped_before_it_happens(places, code):
    inside, outside = places
    before = sorted((p.name, p.stat().st_mtime_ns) for p in outside.iterdir())

    done = _attempt(code.format(**{"in": inside, "out": outside}), inside)

    assert "OutsideWrite" in done.stderr
    assert sorted((p.name, p.stat().st_mtime_ns) for p in outside.iterdir()) == before


def test_reads_outside_and_writes_inside_are_free(places):
    inside, outside = places
    code = f"""
import subprocess
open('{outside}/README.md').read()
open('{inside}/new', 'w').write('x')
subprocess.run(['git', '-C', '{outside}', 'status'], check=True, capture_output=True)
subprocess.run(['git', 'init', '{inside}/repo'], check=True, capture_output=True)
import shutil
shutil.rmtree('{inside}/repo')
"""
    done = _attempt(code, inside)

    assert (done.returncode, done.stderr) == (0, "")


def test_the_guard_is_on_in_this_run(tmp_path):
    assert write_guard.ALLOWED
    assert not write_guard._outside(tmp_path)
    assert write_guard._outside(HERE)
