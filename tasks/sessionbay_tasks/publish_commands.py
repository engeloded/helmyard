"""The commands of a published board: ``publish``, ``publication``, ``export`` and ``project publish``."""

from __future__ import annotations

import argparse
import tempfile
from collections.abc import Callable, Iterator
from contextlib import contextmanager
from pathlib import Path
from typing import Any

from sessionbay_tasks import export, git, projects, publication_check, publication_status, publish_process, publishing
from sessionbay_tasks.errors import BoardError, TaskCoreError
from sessionbay_tasks.projects import Places, Registry
from sessionbay_tasks.publishing import Wish
from sessionbay_tasks.settings import SQLITE, Project
from sessionbay_tasks.sqlite_backend import SqliteBackend

Answer = tuple[int, Any]
NAMES = ("publish", "publication", "export")


def _open(places: Places, name: str) -> SqliteBackend:
    """As the settings are now, which can be others than when the command began."""
    project = Registry.read(places).choose(name, Path.cwd())
    backend = projects.open_backend(project, places)
    if not isinstance(backend, SqliteBackend):
        raise BoardError(
            f"the board of {name} is in files, which go wherever its repository goes. Only a database can be "
            f"published: sessionbay taskctl project import {name}"
        )
    return backend


def _folder(places: Places, name: str) -> Path:
    return publishing.folder_of(_open(places, name).project)


@contextmanager
def _turn(folder: Callable[[], Path], *, wait: bool) -> Iterator[bool]:
    """A turn to publish the board that the settings name once the lock is held. While this waits,
    a restore can give the project another database, whose lock is another one. It holds the
    lock of the old one until then, so what is found here stays true."""
    while True:
        taken = folder()
        with publish_process.turn(taken, wait=wait) as mine:
            if not mine or folder() == taken:
                yield mine
                return


def publish(places: Places, name: str, args: argparse.Namespace) -> Answer:
    """Make a pass now, after the one that runs. Under a keeper."""
    if args.background:
        return _in_background(places, name), None
    if args.verify:  # an export needs no repository
        return _verified(publication_check.check_folder(_open(places, name), Path(args.verify)))
    with _turn(lambda: _folder(places, name), wait=True):
        backend = _open(places, name)
        if backend.project.publish is None:
            raise BoardError(
                f"the board of {name} is not published. To turn it on: "
                f"sessionbay taskctl project publish {name} --remote ADDRESS"
            )
        publishing.run_pass(backend)
        found = publication_status.full(backend)
        if args.verify is None or found["state"] != publication_status.CURRENT:
            return (0 if found["state"] == publication_status.CURRENT else 1), found
        with _scratch(places, name) as folder:
            return _verified(publication_check.check_remote(backend, Path(folder)))


def _verified(answer: dict[str, Any]) -> Answer:
    return (0 if answer["ok"] else 1), answer


def _in_background(places: Places, name: str) -> int:
    """1 if this process tried and it did not work, which the daemon then logs."""
    with _turn(lambda: _folder(places, name), wait=False) as mine:
        if not mine:
            return 0
        backend = _open(places, name)
        publishing.run_pass(backend)
        found = publication_status.full(backend)["state"]
        return int(found in (publication_status.FAILING, publication_status.STOPPED))


@contextmanager
def _scratch(places: Places, name: str) -> Iterator[str]:
    """Beside the database, where a copy of the tickets is as private as they are."""
    beside = publish_process.private_folder(_folder(places, name))
    with tempfile.TemporaryDirectory(prefix=publishing.SCRATCH, dir=beside) as folder:
        publishing.mark_scratch(Path(folder))
        yield folder


def publication(backend: object) -> Answer:
    if not isinstance(backend, SqliteBackend):
        return 0, publication_status.off()
    return 0, publication_status.full(backend)


def write_export(backend: object, folder: Path) -> Answer:
    if not isinstance(backend, SqliteBackend):
        raise BoardError("this board is in files already, which can be copied")
    with backend.publication_read() as tx:
        change = publishing.state.read(tx).changes
        files = export.whole_board(backend.project, tx.board, backend.stored(tx), change)
    export.write_folder(folder, files)
    return 0, {"folder": str(folder.absolute()), "files": len(files)}


def project_publish(places: Places, args: argparse.Namespace) -> Answer:
    """Turn it on or off, or accept what is there. Under a keeper."""
    if args.off:
        if any((args.remote, args.branch, args.private, args.onto, args.drop is not None)):
            raise TaskCoreError("--off goes with --apply alone")
        return 0, _off(places, args.name, apply=args.apply)
    wish = Wish(args.remote, args.branch, args.private, args.onto, args.drop)
    if not args.apply:
        with _scratch(places, args.name) as folder:
            answer = publishing.rehearse(places, args.name, wish, Path(folder))
        return (0 if answer["ok"] else 1), {**answer, "applied": False}
    with _turn(lambda: _folder(places, args.name), wait=True):
        answer = publishing.accept(places, args.name, wish)
        backend = _open(places, args.name)
        publishing.run_pass(backend)
        found = publication_status.full(backend)
    return (0 if found["state"] == publication_status.CURRENT else 1), {
        **answer, "applied": True, "publication": found,
    }


def _in_database(places: Places, name: str) -> Project:
    project = Registry.read(places).choose(name, Path.cwd())
    if project.backend != SQLITE:
        raise BoardError(f"the board of {name} is in files, which are not published")
    return project


def _off(places: Places, name: str, *, apply: bool) -> dict[str, Any]:
    """After the pass that runs, so that none begins to send once this has answered."""
    project = _in_database(places, name)
    done = False
    if apply and project.publish is not None:
        with _turn(lambda: publishing.folder_of(_in_database(places, name)), wait=True):
            done = publishing.switch_off(places, name)
    return {
        "name": name, "published": project.publish is not None and not done, "applied": done, "off": True,
        "restart": done,
    }


def note_slow(places: Places, name: str) -> None:
    """Git took too long to tell where the project is, so nothing was tried: say so where the
    status looks. It asks Git for nothing again, and the database checks whose it is."""
    try:
        project = Registry.read(places).projects.get(name)
        if project is None or project.backend != SQLITE or project.publish is None:
            return
        backend = SqliteBackend(project.sqlite_path, project)
        backend.check_settings = lambda: projects.require_same_settings(project, places)
        publishing.note_slow(backend)
    except TaskCoreError:
        pass  # the reason of the command itself is told


def alone(work: Callable[[], int]) -> int:
    """Run a whole command that publishes under a keeper, its look at the projects included."""
    def quietly() -> int:
        with git.alone():
            return work()

    return publish_process.supervised(quietly)
