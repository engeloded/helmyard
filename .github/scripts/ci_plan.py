#!/usr/bin/env python3
"""Says which jobs of ci.yml this run leaves out, and whether its jobs ended well enough.

usage: ci_plan.py plan    writes the plan to GITHUB_OUTPUT
       ci_plan.py gate    fails unless the jobs in NEEDS ended well

Pull requests and pushes to develop leave out what runs on Intel Macs and the comparison with a
release built on a Mac. A pull request of the web app, the docs and the site alone also leaves out Go
and the install tests on macOS. Nightlies, runs by hand and releases run everything, and so does
anything unclear.
"""

import json
import os
import subprocess
import sys
from pathlib import Path

PAGES = ("web/", "docs/", "site/")
LINUX = {"name": "Linux", "system": "linux", "runner": "ubuntu-24.04"}
APPLE = {"name": "macOS Apple", "system": "macos", "runner": "macos-15"}
INTEL = {"name": "macOS Intel", "system": "macos", "runner": "macos-15-intel"}


def changed_paths(repository: Path) -> list[str] | None:
    """What the merge commit of a pull request changes, or None when that cannot be told."""
    git = ["git", "-C", str(repository)]
    try:
        subprocess.run([*git, "rev-parse", "--verify", "--quiet", "HEAD^2"], check=True, capture_output=True)
        # Without renames, so that a file that moves counts where it was too.
        diff = [*git, "diff", "--no-renames", "--name-only", "-z", "HEAD^1", "HEAD"]
        names = subprocess.run(diff, check=True, capture_output=True, encoding="utf-8").stdout
    except (OSError, subprocess.CalledProcessError, UnicodeError):
        return None
    return [name for name in names.split("\0") if name]


def is_page(path: str) -> bool:
    return path.startswith(PAGES) or ("/" not in path and path.endswith(".md"))


def plan(event: str, ref: str, paths: list[str] | None) -> dict:
    """The outputs of the job "plan". paths counts only for a pull request."""
    pull_request = event == "pull_request"
    full = not (pull_request or (event == "push" and ref == "refs/heads/develop"))
    macos = not (pull_request and paths and all(map(is_page, paths)))
    skippable = [] if full else ["build-again"]
    if not macos:
        skippable.append("test-go-macos")
    return {
        "full": full,
        "macos": macos,
        "install": [LINUX, *([APPLE] if macos else []), *([INTEL] if full else [])],
        "browsers": ["ubuntu-22.04", "ubuntu-22.04-arm", "macos-15", *(["macos-15-intel"] if full else [])],
        "release": ["ubuntu-24.04", *(["macos-15"] if full else [])],
        "skippable": skippable,
    }


def gate(needs: dict) -> list[str]:
    """What is wrong with the jobs. A job that was skipped proved nothing, unless the plan skipped it."""
    decided = needs.get("plan") or {}
    if decided.get("result") != "success":
        may = []
    else:
        may = json.loads((decided.get("outputs") or {}).get("skippable") or "[]")
    problems = [] if "plan" in needs else ["plan: missing"]
    for job, one in needs.items():
        result = one.get("result")
        if result != "success" and not (result == "skipped" and job in may):
            problems.append(f"{job}: {result}")
    return problems


def main(command: str) -> int:
    if command == "plan":
        event = os.environ["GITHUB_EVENT_NAME"]
        paths = changed_paths(Path.cwd()) if event == "pull_request" else None
        if event == "pull_request":
            print("The changed files cannot be told" if paths is None else f"{len(paths)} files changed")
        decided = plan(event, os.environ["GITHUB_REF"], paths)
        lines = [f"{name}={json.dumps(value)}" for name, value in decided.items()]
        print("\n".join(lines))
        with open(os.environ["GITHUB_OUTPUT"], "a") as output:
            output.write("\n".join(lines) + "\n")
        return 0
    if command == "gate":
        needs = json.loads(os.environ["NEEDS"])
        for job, one in needs.items():
            print(f"{one.get('result')}\t{job}")
        problems = gate(needs)
        for problem in problems:
            print(f"::error::{problem}")
        return 1 if problems else 0
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(" ".join(sys.argv[1:])))
