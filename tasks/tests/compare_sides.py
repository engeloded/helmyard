"""Two scratch clones of one board, an engine for each, and what a command did to them."""

from __future__ import annotations

import dataclasses
import json
import os
import subprocess
from collections.abc import Iterable, Mapping
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

RUNNER = Path(__file__).with_name("compare_runner.py")
TIMEOUT = 120


class Difference(AssertionError):
    pass


def git(folder: Path, *args: str, **run) -> str:
    env = {
        "PATH": os.environ["PATH"], "HOME": "/nonexistent", "GIT_CONFIG_GLOBAL": "/dev/null",
        "GIT_CONFIG_NOSYSTEM": "1", "GIT_OPTIONAL_LOCKS": "0",
        "GIT_AUTHOR_NAME": "Compare", "GIT_AUTHOR_EMAIL": "compare@example.com",
        "GIT_COMMITTER_NAME": "Compare", "GIT_COMMITTER_EMAIL": "compare@example.com",
    }
    done = subprocess.run(
        ["git", "-C", str(folder), *args], env=env, capture_output=True, text=True, timeout=TIMEOUT, **run
    )
    if done.returncode != 0:
        raise RuntimeError(f"git {args}: {done.stderr}")
    return done.stdout


@dataclasses.dataclass(frozen=True)
class Answer:
    code: int
    out: str
    err: str


class Side:
    """One engine with its own clone, home and environment, which holds nothing of the caller's."""

    def __init__(self, folder: Path, *, old: bool, engine: Path, python: str, settings: Mapping) -> None:
        self.old, self.clone, self.home, self._python = old, folder / "clone", folder / "home", python
        config = self.home / "config" / "tasks"
        config.mkdir(parents=True)
        (config / "compared.json").write_text(json.dumps({**settings, "root": str(self.clone)}))
        self._plan = folder / "plan.json"
        self._plan.write_text(json.dumps(
            {"old": old, "engine": str(engine), "clone": str(self.clone), "home": str(self.home)}
        ))
        self.env = {
            "PATH": os.environ["PATH"], "HOME": str(self.home), "LANG": "C.UTF-8",
            "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_AUTHOR_NAME": "Compare", "GIT_AUTHOR_EMAIL": "compare@example.com",
            "GIT_COMMITTER_NAME": "Compare", "GIT_COMMITTER_EMAIL": "compare@example.com",
        }
        tasks = str(self.clone / settings["files"]["folder"])
        self.env |= (
            {"TASK_CORE_DEVELOP_CHECKOUT": str(self.clone), "TASK_CORE_TASKS_DIR": tasks} if old else
            {"SESSIONBAY_TASKS_SETTINGS": str(config), "SESSIONBAY_TASKS_OWN_FOLDERS": str(self.home),
             "SESSIONBAY_TASKS_BOARDS": str(self.home / "boards"), "SESSIONBAY_TASKS_SERVER": "1"}
        )
        self.base = ""

    def command(self, mode: str, *args: str) -> list[str]:
        return [self._python, "-I", "-B", str(RUNNER), str(self._plan), mode, *args]

    def run(self, args: Iterable[str], *, mode: str = "cli", stdin: str = "", env: Mapping = {}) -> Answer:
        done = subprocess.run(
            self.command(mode, *args), cwd=self.clone, env={**self.env, **env}, input=stdin,
            capture_output=True, text=True, timeout=TIMEOUT,
        )
        return Answer(done.returncode, self.neutral(done.stdout), self.neutral(done.stderr))

    def neutral(self, text: str) -> str:
        """The text with the clone's own path replaced. Another path of the comparison in it
        means that the engine worked in a wrong place."""
        text = text.replace(str(self.clone), "<clone>")
        if str(self.clone.parent.parent) in text:
            raise Difference(f"a path outside the clone: {text[:2000]}")
        return text

    # ------------------------------------------------------------------ the clone

    def make_clone(self, board: Path, commit: str, branch: str) -> None:
        git(self.clone.parent, "clone", "--quiet", "--shared", "--no-checkout", str(board), str(self.clone))
        git(self.clone, "remote", "remove", "origin")
        git(self.clone, "checkout", "--quiet", "-B", branch, commit)
        self.base, self.branch = commit, branch

    def commit(self, files: Mapping[str, str | None]) -> None:
        """Make a state to start from: files with their content, None to remove one."""
        for name, content in files.items():
            path = self.clone / name
            if content is None:
                path.unlink()
            else:
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(content, encoding="utf-8")
        git(self.clone, "add", "-A")
        git(self.clone, "commit", "--quiet", "--allow-empty", "-m", "prepared")

    def reset(self) -> None:
        for name in ("MERGE_HEAD",):
            (self.clone / ".git" / name).unlink(missing_ok=True)
        git(self.clone, "checkout", "--quiet", "--force", "-B", self.branch, self.base)
        git(self.clone, "clean", "-fdq")

    def state(self) -> dict:
        """All that a command can change: files, what is staged, commits. A commit's number and
        time are left out, as they differ by nature."""
        changed = git(self.clone, "status", "--porcelain", "--untracked-files=all", "--no-renames")
        clean, still = not changed, git(self.clone, "rev-parse", "HEAD").strip() == self.base
        untracked = [line[3:].strip('"') for line in changed.splitlines() if line.startswith("??")]
        return {
            "files": git(self.clone, "rev-parse", "HEAD^{tree}"),
            "changed": changed,
            "unstaged": "" if clean else git(self.clone, "diff"),
            "staged": "" if clean else git(self.clone, "diff", "--cached"),
            "untracked": {name: (self.clone / name).read_text(encoding="utf-8") for name in untracked},
            "commits": [] if still else git(
                self.clone, "log", "--no-renames", "--name-status", "--format=%x00%an%x00%P%x00%B", f"{self.base}.."
            ).split("\0")[3::3],
            "branch": git(self.clone, "symbolic-ref", "HEAD"),
        }


@dataclasses.dataclass
class Pair:
    old: Side
    new: Side

    def both(self, do):
        """The same for both sides, side by side."""
        with ThreadPoolExecutor(2) as pool:
            return tuple(pool.map(do, (self.old, self.new)))

    def prepare(self, files: Mapping[str, str | None]) -> None:
        self.both(lambda side: side.commit(files))

    def reset(self) -> None:
        self.both(Side.reset)

    def same_state(self) -> dict:
        old, new = self.both(Side.state)
        for part, value in old.items():
            if value != new[part]:
                raise Difference(f"{part}:\n--- old\n{str(value)[:3000]}\n--- new\n{str(new[part])[:3000]}")
        return old


class Server:
    """An MCP server of one side, spoken to as a client does."""

    def __init__(self, side: Side) -> None:
        self._side, self._last = side, 0
        self._process = subprocess.Popen(
            side.command("mcp"), cwd=side.clone, env=side.env, text=True,
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        self.ask("initialize", {
            "protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "compare", "version": "1"},
        })
        self._send({"method": "notifications/initialized"})

    def _send(self, message: dict) -> None:
        self._process.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
        self._process.stdin.flush()

    def ask(self, method: str, params: dict) -> dict:
        self._last += 1
        self._send({"id": self._last, "method": method, "params": params})
        for line in self._process.stdout:
            answer = json.loads(line)
            if answer.get("id") == self._last:
                return answer.get("result") or answer
        raise Difference(f"the server ended: {self._process.stderr.read()[-2000:]}")

    def call(self, tool: str, args: dict) -> str:
        result = self.ask("tools/call", {"name": tool, "arguments": args})
        return self._side.neutral(json.dumps(result, sort_keys=True))

    def close(self) -> None:
        self._process.stdin.close()
        self._process.wait(TIMEOUT)
