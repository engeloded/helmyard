"""GitHub's REST API through gh, which reads the token from GH_TOKEN."""

import json
import subprocess
from typing import Any


class ApiError(RuntimeError):
    """GitHub refused, or did not answer."""


def gh_api(method: str, path: str, body: dict | None = None, paginate: bool = False) -> Any:
    """Asks once. With paginate the answer is a list with one entry for each page."""
    command = ["gh", "api", "--method", method, path]
    if paginate:
        command += ["--paginate", "--slurp"]
    if body is not None:
        command += ["--input", "-"]
    try:
        done = subprocess.run(
            command,
            input=None if body is None else json.dumps(body),
            capture_output=True,
            text=True,
            check=False,
            timeout=120,
        )
    except subprocess.TimeoutExpired as error:
        raise ApiError(f"{method} {path}: no answer") from error
    if done.returncode:
        raise ApiError(f"{method} {path}: {done.stderr.strip()}")
    return json.loads(done.stdout) if done.stdout.strip() else None
