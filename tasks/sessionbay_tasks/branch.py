"""The answer to "may tickets be written here?", for hooks that guard a branch.

It looks at the checkout of a given path, which can be another one than the project's: a
hook asks about the folder that a tool is about to change.
"""

from __future__ import annotations

from pathlib import Path

from sessionbay_tasks import git
from sessionbay_tasks.errors import GitStateError

EXIT_ON_BRANCH = 0
EXIT_OFF_BRANCH = 3


def current_branch(path: Path) -> str | None:
    """The branch of the checkout that holds *path*, None if there is none. The path need
    not exist."""
    try:
        return git.branch(path if path.is_dir() else path.parent)
    except GitStateError:
        return None


def off_branch_message(branch: str | None, wanted: str) -> str:
    where = branch or "an unknown branch / detached HEAD"
    return (
        f"ticket bookkeeping is only allowed on {wanted} — you are on {where}.\n"
        "Tickets that are filed on two branches get the same numbers.\n"
        f"Switch to the {wanted} checkout, file or move the ticket there, "
        "then return to your worktree."
    )


def check_branch(path: Path, wanted: str) -> dict:
    """*wanted* is the project's branch, "" for any."""
    branch = current_branch(path)
    if not wanted or branch == wanted:
        return {"exit_code": EXIT_ON_BRANCH, "branch": branch, "on_branch": True}
    return {
        "exit_code": EXIT_OFF_BRANCH,
        "branch": branch,
        "on_branch": False,
        "message": off_branch_message(branch, wanted),
    }
