"""Fixtures, and the guard that keeps every test in its temporary folder."""

from __future__ import annotations

import os
import tempfile
from pathlib import Path

import pytest

from sessionbay_tasks import git
from sessionbay_tasks.labels import LabelRules
from tests import write_guard
from tests.stores import STORES, Store
from tests.support import AXES, files_backend, make_checkout, make_index


@pytest.fixture(scope="session", autouse=True)
def _guard(tmp_path_factory):
    # A Git hook that runs the tests hands down variables that point to its repository.
    clean = git.environment()
    for name in set(os.environ) - set(clean):
        del os.environ[name]
    # Git's upkeep goes on in the background after a commit, and would change what a test compares.
    config = tmp_path_factory.mktemp("git") / "config"
    config.write_text("[maintenance]\n\tauto = false\n[gc]\n\tauto = 0\n")
    os.environ.update(GIT_CONFIG_GLOBAL=str(config), GIT_CONFIG_NOSYSTEM="1")
    # A rehearsal of an import takes a folder of its own.
    tempfile.tempdir = str(tmp_path_factory.mktemp("private"))
    write_guard.install([tmp_path_factory.getbasetemp()])
    yield
    write_guard.ALLOWED.clear()


@pytest.fixture(autouse=True)
def _no_writes_outside(_guard):
    """Fail even a test that swallowed the guard's exception."""
    start = len(write_guard.VIOLATIONS)
    yield
    assert write_guard.VIOLATIONS[start:] == [], "the test wrote outside its temporary folder"


@pytest.fixture()
def checkout(tmp_path: Path) -> Path:
    return make_checkout(tmp_path / "checkout")


@pytest.fixture()
def tasks_dir(tmp_path: Path) -> Path:
    """A board beside the checkout, so that its writes are not committed."""
    folder = tmp_path / "tasks"
    for name in ("todo", "in-progress", "future", "archived"):
        (folder / name).mkdir(parents=True)
    make_index(folder)
    return folder


@pytest.fixture()
def backend(tasks_dir: Path, checkout: Path):
    return files_backend(tasks_dir, checkout=checkout, today="2026-06-27")


@pytest.fixture(params=STORES.values(), ids=STORES)
def store(request) -> Store:
    """Each of the stores, for a test that holds for all of them."""
    return request.param


@pytest.fixture()
def board(store: Store, tmp_path: Path):
    """An empty board in each store."""
    return store.make(tmp_path / "board", labels=LabelRules(AXES, None), release=None)


@pytest.fixture()
def opened(store: Store, tmp_path: Path):
    """Opens ticket files that a test wrote, in each store."""
    def open_files(tasks_dir: Path, *, checkout: Path, **more):
        return store.holding(files_backend(tasks_dir, checkout=checkout, **more), tmp_path)

    return open_files
