#!/usr/bin/env python3
"""Says which jobs of ci.yml this run leaves out, and whether its jobs ended well enough.

usage: ci_plan.py plan    writes the plan to GITHUB_OUTPUT
       ci_plan.py gate    fails unless the jobs in NEEDS ended well

A pull request or a push to develop that changes only files that are listed here leaves out what runs
on Intel Macs and the comparison with a release built on a Mac. A pull request of the web app, the
docs and the site alone also leaves out Go and the install tests on macOS. Everything else runs
everything: a file that is not listed, changed files that cannot be told, nightlies, runs by hand and
releases.
"""

import functools
import json
import os
import re
import subprocess
import sys
from collections.abc import Callable
from pathlib import Path

# What is listed is known not to need the rest. Not listed, and so run everywhere: tmux and the
# terminal, how agents are started, stopped and reconciled (supervisor, daemon, harness, procfs,
# envelope, recovery), Browser, the editor, install, update, services, packaging, signing, the command
# line, .github/, the Makefile, the modules of Go and the packages of the web app.

# The web app, without its packages and what builds it, the docs and the site.
PAGES = ("web/src/", "web/public/", "web/e2e/", "web/e2e-vm/", "web/demo/", "web/index.html", "docs/", "site/")
# The packages in internal/ whose work is the same on each system.
ORDINARY_PACKAGES = (
    "access",
    "agentconf",
    "api",
    "chat",
    "config",
    "conversations",
    "gateway",
    "github",
    "gitview",
    "guard",
    "jira",
    "letter",
    "mail",
    "marker",
    "notifier",
    "overview",
    "peer",
    "photos",
    "pullurl",
    "remote",
    "store",
    "transcript",
    "watcher",
    "webui",
)
# And the files in them that are not: by the start of their name.
SENSITIVE_FILES = {
    "api": ("browser", "editor", "restart", "server_enrollment", "terminal", "update"),
    # The migrations, and what opens, keeps and takes back the ledger, and starts and stops sessions.
    "store": ("backup", "boot", "goback", "kill", "schema", "start", "store"),
}
# The ticket engine in Python, whatever the program is called, and the test of the newest agents.
ORDINARY = re.compile(r"tasks/(tests|[a-z]+_tasks)/|test/newestagents/")
# A name that Go, or somebody, gave to code of one system or processor.
PLATFORM_NAME = re.compile(r"_(linux|darwin|macos|windows|unix|freebsd|ios|amd64|arm64|arm|386)(_test)?\.go$")
# Code that depends on the system, whatever its name.
PLATFORM_CODE = re.compile(r"^//go:build |^// \+build |runtime\.GO(OS|ARCH)", re.M)
LINUX = {"name": "Linux", "system": "linux", "runner": "ubuntu-24.04"}
APPLE = {"name": "macOS Apple", "system": "macos", "runner": "macos-15"}
INTEL = {"name": "macOS Intel", "system": "macos", "runner": "macos-15-intel"}
DEVELOP = "refs/heads/develop"


def changed_paths(repository: Path, before: str | None = None) -> list[str] | None:
    """What a pull request or a push changes, or None when that cannot be told.

    Without before, the checkout is the merge commit of a pull request. A push gives the commit that
    the branch was at: its changes are told only when that is the first parent of the new one.
    """
    git = ["git", "-C", str(repository)]

    def ask(*args: str) -> str:
        return subprocess.run([*git, *args], check=True, capture_output=True, encoding="utf-8").stdout

    try:
        if before is None:
            ask("rev-parse", "--verify", "--quiet", "HEAD^2")
        elif ask("rev-parse", "--verify", "--quiet", "HEAD^1").strip() != before:
            return None
        # Without renames, so that a file that moves counts where it was too.
        names = ask("diff", "--no-renames", "--name-only", "-z", "HEAD^1", "HEAD")
    except (OSError, subprocess.CalledProcessError, UnicodeError):
        return None
    return [name for name in names.split("\0") if name]


def platform_code(repository: Path, path: str, head: str = "HEAD") -> bool:
    """Whether a file of Go depends on the system, before or after the change. Unread, it counts."""
    read = False
    for revision in (head, f"{head}^1"):
        show = ["git", "-C", str(repository), "show", f"{revision}:{path}"]
        done = subprocess.run(show, capture_output=True, encoding="utf-8", errors="replace", check=False)
        if done.returncode == 0:
            read = True
            if PLATFORM_CODE.search(done.stdout):
                return True
    return not read


def kind(path: str) -> str:
    """One of "pages", "ordinary" and "sensitive". What is not listed is sensitive."""
    if path.startswith(PAGES) or ("/" not in path and path.endswith(".md")):
        return "pages"
    if PLATFORM_NAME.search(path):
        return "sensitive"
    if ORDINARY.match(path):
        return "ordinary"
    parts = path.split("/")
    if len(parts) < 3 or parts[0] != "internal" or parts[1] not in ORDINARY_PACKAGES:
        return "sensitive"
    return "sensitive" if parts[-1].startswith(SENSITIVE_FILES.get(parts[1], ())) else "ordinary"


def needs_everything(paths: list[str] | None, platform: Callable[[str], bool]) -> str | None:
    """Why all jobs have to run for these changes, or None."""
    if not paths:
        return "the changed files cannot be told"
    for path in paths:
        found = kind(path)
        if found == "sensitive" or (found == "ordinary" and path.endswith(".go") and platform(path)):
            return path
    return None


def plan(
    event: str, ref: str, paths: list[str] | None, platform: Callable[[str], bool] = lambda path: False
) -> dict:
    """The outputs of the job "plan". paths counts for a pull request and a push to develop."""
    pull_request = event == "pull_request"
    reducible = pull_request or (event == "push" and ref == DEVELOP)
    full = not reducible or needs_everything(paths, platform) is not None
    macos = full or not pull_request or not all(kind(path) == "pages" for path in paths)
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
        event, ref = os.environ["GITHUB_EVENT_NAME"], os.environ["GITHUB_REF"]
        paths = None
        platform = functools.partial(platform_code, Path.cwd())
        if event == "pull_request" or (event == "push" and ref == DEVELOP):
            before = None
            if event == "push":
                before = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text()).get("before") or ""
            paths = changed_paths(Path.cwd(), before)
            why = needs_everything(paths, platform)
            print(f"{len(paths or [])} files changed. {f'Everything runs for: {why}' if why else 'None needs everything.'}")
        decided = plan(event, ref, paths, platform)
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
