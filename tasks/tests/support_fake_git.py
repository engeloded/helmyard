"""A Git that says and does what a test wants, in place of the real one for some commands."""

from __future__ import annotations

import os
import shutil
from pathlib import Path


def fake_git(folder: Path, monkeypatch, **commands: str) -> Path:
    """Put it first on the path. Each of *commands* is a shell script, "_" in a name for "-".
    In it "real" is the real Git with the same arguments. The file of all calls."""
    real, calls = shutil.which("git"), folder / "calls"
    folder.mkdir(exist_ok=True)
    cases = "\n".join(f"{name.replace('_', '-')}) {script} ;;" for name, script in commands.items())
    program = folder / "git"
    program.write_text(f"""#!/bin/sh
all="$*"
real() {{ {real} "$@"; }}
command=
skip=
for word in "$@"; do
  if [ -n "$skip" ]; then skip=; continue; fi
  case "$word" in -c|-C) skip=1 ;; -*) ;; *) command=$word; break ;; esac
done
echo "$command" >> {calls}
case "$command" in
{cases}
esac
exec {real} "$@"
""")
    program.chmod(0o755)
    monkeypatch.setenv("PATH", f"{folder}{os.pathsep}{os.environ['PATH']}")
    return calls


def guarded_git(folder: Path, allowed: Path, monkeypatch) -> Path:
    """The real Git, for the engine and all processes that it starts, with a guard before each
    push. See guarded_git.sh. The file of what it refused."""
    refused, program = folder / "refused", folder / "git"
    folder.mkdir(exist_ok=True)
    text = Path(__file__).with_name("guarded_git.sh").read_text(encoding="utf-8")
    for name, value in (("REAL", shutil.which("git")), ("ALLOWED", allowed.resolve()), ("REFUSED", refused)):
        text = text.replace(f"@{name}@", str(value))
    program.write_text(text, encoding="utf-8")
    program.chmod(0o755)
    monkeypatch.setenv("PATH", f"{folder}{os.pathsep}{os.environ['PATH']}")
    return refused
