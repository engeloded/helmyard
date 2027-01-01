#!/usr/bin/env python3
"""Run CI on the branch release, with its own definition of CI, and end as that run ends.

usage: nightly_release.py start          starts the run and writes "run=NUMBER" to GITHUB_OUTPUT
       nightly_release.py wait NUMBER    waits until it ends
"""

import os
import re
import sys
import time
from collections.abc import Callable
from pathlib import Path

from gh_api import ApiError, gh_api

BRANCH = "release"
PAUSE = 60
# GitHub ends a job after six hours. Below the limit of the job in nightly-release.yml, so that a
# run which takes too long ends this one with a message.
LIMIT = 345 * 60
# Questions in a row that may go without an answer before waiting is given up.
PATIENCE = 10


def start(api: Callable, repo: str, output: Path) -> None:
    answer = api(
        "POST",
        f"repos/{repo}/actions/workflows/ci.yml/dispatches",
        {"ref": BRANCH, "return_run_details": True},
    )
    run = (answer or {}).get("workflow_run_id")
    if not isinstance(run, int):
        raise ValueError("CI was started, but GitHub did not say as which run")
    with output.open("a") as out:
        out.write(f"run={run}\n")
    print(f"Started {answer.get('html_url')}")


def wait(
    api: Callable,
    repo: str,
    run: str,
    sleep: Callable = time.sleep,
    clock: Callable = time.monotonic,
    limit: float = LIMIT,
) -> bool:
    """Whether the run succeeded."""
    if not re.fullmatch(r"[0-9]+", run):
        raise ValueError(f"Not the number of a run: {run!r}")
    deadline = clock() + limit
    unanswered = 0
    while clock() < deadline:
        try:
            answer = api("GET", f"repos/{repo}/actions/runs/{run}")
            unanswered = 0
        except ApiError as error:
            unanswered += 1
            if unanswered >= PATIENCE:
                raise
            print(error)
        else:
            if answer.get("status") == "completed":
                print(f"{answer.get('html_url')}: {answer.get('conclusion')}")
                return answer.get("conclusion") == "success"
        sleep(PAUSE)
    print(f"Run {run} did not end in time")
    return False


if __name__ == "__main__":
    try:
        repository = os.environ["GITHUB_REPOSITORY"]
        if sys.argv[1:] == ["start"]:
            start(gh_api, repository, Path(os.environ["GITHUB_OUTPUT"]))
        elif len(sys.argv) == 3 and sys.argv[1] == "wait":
            sys.exit(0 if wait(gh_api, repository, sys.argv[2]) else 1)
        else:
            sys.exit(__doc__)
    except (ApiError, OSError, ValueError) as error:
        sys.exit(str(error))
