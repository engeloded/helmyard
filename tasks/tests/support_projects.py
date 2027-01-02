"""Projects with real settings files, for tests of the whole command line."""

from __future__ import annotations

import json
import os
import subprocess
import sys
from pathlib import Path

import pytest

from sessionbay_tasks import cli, projects
from sessionbay_tasks.projects import Places
from tests.support import git, make_checkout

START = Path(cli.__file__).resolve().parent.parent / "taskctl.py"


class Home:
    """The folders that SessionBay would hand over, and the command line started from anywhere."""

    def __init__(self, folder: Path, monkeypatch, capsys) -> None:
        self.folder, self._monkeypatch, self._capsys = folder, monkeypatch, capsys
        self.config, self.data = folder / "config", folder / "data"
        self.data.mkdir(parents=True)
        self.places = Places(
            self.config / "tasks", (self.config, self.data), self.data / "tasks" / "boards"
        )
        monkeypatch.setenv(projects.SETTINGS_ENV, str(self.places.settings))
        monkeypatch.setenv(projects.OWN_FOLDERS_ENV, os.pathsep.join(map(str, self.places.own)))
        monkeypatch.setenv(projects.BOARDS_ENV, str(self.places.boards))
        monkeypatch.delenv(projects.PROJECT_ENV, raising=False)

    def settings(self, name: str, root: Path, **more) -> Path:
        self.places.settings.mkdir(parents=True, exist_ok=True)
        file = self.places.file(name)
        file.write_text(json.dumps({"root": str(root), **more}))
        return file

    def run(self, *args: str, at: Path | None = None) -> tuple[int, dict]:
        """With ``--json``: the exit code and the answer."""
        self._monkeypatch.chdir(at or self.folder)
        self._capsys.readouterr()
        code = cli.main(["--json", *map(str, args)])
        return code, json.loads(self._capsys.readouterr().out)

    def data_of(self, *args: str, at: Path | None = None):
        code, answer = self.run(*args, at=at)
        assert (code, answer.get("ok")) == (0, True), answer
        return answer["data"]

    def refusal(self, *args: str, at: Path | None = None) -> str:
        code, answer = self.run(*args, at=at)
        assert (code, answer["ok"]) == (1, False), answer
        return answer["error"]

    def process(self, *args: str, at: Path, python=(sys.executable, "-I", "-B"), **run):
        return subprocess.run(
            [*python, str(START), *args], cwd=at, capture_output=True, text=True, **run
        )


@pytest.fixture()
def home(tmp_path, monkeypatch, capsys) -> Home:
    return Home(tmp_path / "home", monkeypatch, capsys)


@pytest.fixture()
def shop(tmp_path) -> Path:
    """An ordinary repository."""
    return make_checkout(tmp_path / "shop", branch="main")


NEW = ("--type", "Task", "--priority", "P2", "--component", "Till", "--effort", "S")


def commits(repo: Path) -> list[str]:
    return git(repo, "log", "--pretty=%s").splitlines()


def status(repo: Path) -> list[str]:
    return git(repo, "status", "--porcelain").splitlines()
