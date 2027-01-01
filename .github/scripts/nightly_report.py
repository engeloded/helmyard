#!/usr/bin/env python3
"""Keep one GitHub issue for each nightly that fails, and close it when the nightly passes again.

usage: nightly_report.py RUN    the number of the run that just ended

The repository is public, so an issue has the name of the nightly, the link of the run, the commit,
the date and the names of the failed jobs and steps. Never a log, a message or anything of a person.
"""

import hashlib
import os
import re
import sys
from collections.abc import Callable
from dataclasses import dataclass

from gh_api import ApiError, gh_api


@dataclass(frozen=True)
class Target:
    key: str  # marks its issue
    title: str
    subject: str


CI = ".github/workflows/ci.yml"
RELEASE = ".github/workflows/nightly-release.yml"
# The nightlies, by the file of their workflow. nightly-report.yml lists their names.
TARGETS = {
    CI: Target("develop", "The nightly of develop is failing", "The nightly of `develop`"),
    RELEASE: Target("release", "The nightly of release is failing", "The nightly of `release`"),
    ".github/workflows/newest-agents.yml": Target(
        "newest-agents",
        "The newest Claude Code and Codex nightly is failing",
        "The nightly with the newest Claude Code and Codex",
    ),
}
# The job of nightly-release.yml whose name says which run of CI it waited for.
CHILD = re.compile(r"CI on release, run ([0-9]+)")
# Anybody can open an issue in a public repository, with any marker. Only workflows are this author.
AUTHOR = "github-actions[bot]"
OVERDUE = "exceeded the maximum execution time"
NO_FAILURE = ("skipped", "neutral", "stale", "action_required")


def is_nightly(run: dict, repo: str) -> bool:
    """Whether this run is a nightly of this repository, and no pull request, push or fork."""
    if run.get("path") not in TARGETS or run.get("head_branch") != "develop":
        return False
    if (run.get("head_repository") or {}).get("full_name") != repo:
        return False
    # The nightly of release may be run by hand, for example to close its issue after a repair.
    events = ("schedule", "workflow_dispatch") if run["path"] == RELEASE else ("schedule",)
    return run.get("event") in events


def jobs_of(api: Callable, repo: str, run: dict) -> list[dict]:
    pages = api("GET", f"repos/{repo}/actions/runs/{run['id']}/jobs?per_page=100", paginate=True)
    return [job for page in pages for job in page["jobs"]]


def overdue(api: Callable, repo: str, job: dict) -> bool:
    """A job that is over its time limit ends as cancelled. Only its annotation tells the two apart."""
    if job["conclusion"] == "timed_out":
        return True
    if job["conclusion"] != "cancelled":
        return False
    notes = api("GET", f"repos/{repo}/check-runs/{job['id']}/annotations")
    return any(OVERDUE in (note.get("message") or "") for note in notes or [])


def failures(api: Callable, repo: str, run: dict, jobs: list[dict]) -> list[tuple[str, list[str]]] | None:
    """The failed jobs with their failed steps. None when the run says nothing: it was cancelled."""
    if run["conclusion"] in NO_FAILURE:
        return None
    late = [job for job in jobs if overdue(api, repo, job)] if run["conclusion"] == "cancelled" else []
    if run["conclusion"] == "cancelled" and not late:
        # Somebody cancelled it. Its jobs that run in any case then fail, which means nothing.
        return None
    failed = []
    for job in jobs:
        timed = job in late or job["conclusion"] == "timed_out"
        # In a run that was cancelled, the other cancelled jobs did not fail by themselves.
        counts = ("failure", "timed_out") if run["conclusion"] == "cancelled" else ("failure", "timed_out", "cancelled")
        if not timed and job["conclusion"] not in counts:
            continue
        steps = [s["name"] for s in job.get("steps") or [] if s["conclusion"] in ("failure", "timed_out", "cancelled")]
        failed.append((code(job["name"]) + (" (over its time limit)" if timed else ""), [code(s) for s in steps]))
    return sorted(failed)


def code(name: str) -> str:
    """A name as code, in which nothing mentions anybody or is taken for markup."""
    plain = " ".join(name.replace("`", "'").split())
    return f"`{plain[:117] + '...' if len(plain) > 120 else plain}`"


def result_of(api: Callable, repo: str, run: dict) -> tuple[dict, list[tuple[str, list[str]]] | None]:
    """The run that tells how the nightly went, and its failures: [] when it passed."""
    jobs = None
    if run["path"] == RELEASE:
        jobs = jobs_of(api, repo, run)
        # A nightly that somebody cancelled says nothing, whatever the run of CI did.
        if run["conclusion"] == "cancelled" and failures(api, repo, run, jobs) is None:
            return run, None
        numbers = [m[1] for job in jobs if (m := CHILD.fullmatch(job["name"]))]
        if numbers:
            child = api("GET", f"repos/{repo}/actions/runs/{numbers[0]}")
            if (child.get("path"), child.get("head_branch"), child.get("event")) != (CI, "release", "workflow_dispatch"):
                raise ValueError(f"Run {numbers[0]} is not a run of CI on release")
            if child.get("status") == "completed":
                run, jobs = child, None
        elif run["conclusion"] == "success":
            raise ValueError("The nightly of release passed without saying which run of CI it waited for")
    if run["conclusion"] == "success":
        return run, []
    return run, failures(api, repo, run, jobs_of(api, repo, run) if jobs is None else jobs)


def open_issues(api: Callable, repo: str, marker: str) -> list[dict]:
    path = f"repos/{repo}/issues?state=open&creator={AUTHOR.replace('[', '%5B').replace(']', '%5D')}&per_page=100"
    found = [
        issue
        for page in api("GET", path, paginate=True)
        for issue in page
        if "pull_request" not in issue
        and issue["user"]["login"] == AUTHOR
        and issue["user"]["type"] == "Bot"
        and (issue.get("body") or "").startswith(marker)
    ]
    return sorted(found, key=lambda issue: issue["number"])


def facts(run: dict) -> str:
    return f"- Run: {run['html_url']}\n- Commit: {run['head_sha']}\n- Date: {run['run_started_at'][:10]} (UTC)\n"


def listing(failed: list[tuple[str, list[str]]]) -> str:
    if not failed:
        return "No job failed by name: look at the run.\n"
    lines = []
    for job, steps in failed[:60]:
        lines.append(f"- {job}")
        lines += [f"  - {step}" for step in steps]
    if len(failed) > 60:
        lines.append(f"- and {len(failed) - 60} more")
    return "\n".join(lines) + "\n"


def report(api: Callable, repo: str, number: int) -> str:
    """Brings the issue of the nightly up to date, and says what it did."""
    nightly = api("GET", f"repos/{repo}/actions/runs/{number}")
    if not is_nightly(nightly, repo):
        return "Not a nightly: nothing to do"
    target = TARGETS[nightly["path"]]
    run, failed = result_of(api, repo, nightly)
    if failed is None:
        return "Cancelled or skipped: nothing changes"

    marker = f"<!-- nightly-report:{target.key} -->\n"
    issues = open_issues(api, repo, marker)
    if failed == [] and run["conclusion"] == "success":
        for issue in issues:
            path = f"repos/{repo}/issues/{issue['number']}"
            api("POST", f"{path}/comments", {"body": f"{target.subject} passes again.\n\n{facts(run)}"})
            api("PATCH", path, {"state": "closed", "state_reason": "completed"})
        return f"Passed: closed {len(issues)} issue(s)"

    names = "\n".join(job for job, _ in failed)
    jobs_marker = f"<!-- nightly-report-jobs:{hashlib.sha256(names.encode()).hexdigest()} -->\n"
    body = (
        f"{marker}{jobs_marker}{target.subject} is failing.\n\n{facts(run)}\n"
        f"Failed jobs and steps:\n\n{listing(failed)}\n"
        "This issue is kept up to date after each night, and closed when the nightly passes again."
    )
    if not issues:
        issue = api("POST", f"repos/{repo}/issues", {"title": target.title, "body": body})
        return f"Failed: opened issue {issue['number']}"
    path = f"repos/{repo}/issues/{issues[0]['number']}"
    changed = jobs_marker not in issues[0]["body"]
    api("PATCH", path, {"body": body})
    if changed:
        comment = f"Other jobs fail now.\n\n{facts(run)}\n{listing(failed)}"
        api("POST", f"{path}/comments", {"body": comment})
    return f"Failed: updated issue {issues[0]['number']}"


if __name__ == "__main__":
    try:
        print(report(gh_api, os.environ["GITHUB_REPOSITORY"], int(sys.argv[1])))
    except (ApiError, IndexError, KeyError, OSError, ValueError) as error:
        sys.exit(f"{type(error).__name__}: {error}")
