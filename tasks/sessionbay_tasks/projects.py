"""Which projects there are, which one is meant, and opening its board.

SessionBay starts the engine and says where its folders are. In ``tasks`` of its configuration
folder there is one settings file for each project.
"""

from __future__ import annotations

import dataclasses
import fcntl
import json
import os
import re
import stat
import tempfile
from collections.abc import Iterable, Iterator, Mapping
from contextlib import contextmanager
from pathlib import Path

from sessionbay_tasks import backups, database, git, index_file, publish_process
from sessionbay_tasks.backend import TaskBackend
from sessionbay_tasks.contract import load_contract, load_mapping
from sessionbay_tasks.errors import BoardError, GitStateError, ProjectChoiceError, SettingsError, TaskCoreError
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.git import Repository
from sessionbay_tasks.publication_address import same_repository
from sessionbay_tasks.settings import (
    CLEAN_REPOSITORY, FILES, SQLITE, VERSION, Project, load_project, parse_project, valid_name,
)
from sessionbay_tasks.sqlite_backend import SqliteBackend

#: The folder of the settings files, and the folders that belong to SessionBay, as a path list.
SETTINGS_ENV = "SESSIONBAY_TASKS_SETTINGS"
OWN_FOLDERS_ENV = "SESSIONBAY_TASKS_OWN_FOLDERS"
#: The one folder in SessionBay's own where databases may be. No uninstall removes it.
BOARDS_ENV = "SESSIONBAY_TASKS_BOARDS"
#: "1" when this Python is the environment that SessionBay made for the MCP server.
SERVER_ENV = "SESSIONBAY_TASKS_SERVER"
#: The user's choice of a project.
PROJECT_ENV = "SESSIONBAY_TASKS_PROJECT"
#: What SessionBay says in its sessions. It counts only in a folder of no project.
DEFAULT_ENV = "SESSIONBAY_TASKS_DEFAULT"


@dataclasses.dataclass(frozen=True)
class Places:
    settings: Path
    #: No board may be in these: an uninstall removes things there.
    own: tuple[Path, ...] = ()
    #: But for this one, for databases.
    boards: Path | None = None

    @classmethod
    def from_environment(cls, env: Mapping[str, str] = os.environ) -> Places:
        settings, own, boards = (env.get(name, "") for name in (SETTINGS_ENV, OWN_FOLDERS_ENV, BOARDS_ENV))
        if not settings or not own or not boards:
            raise ProjectChoiceError("start this program as: sessionbay taskctl")
        folders = tuple(Path(folder) for folder in own.split(os.pathsep) if folder)
        return cls(Path(settings), folders, Path(boards))

    def file(self, name: str) -> Path:
        return self.settings / f"{name}.json"


# ---------------------------------------------------------------------- which one


@dataclasses.dataclass(frozen=True)
class Registry:
    """All settings files, read once. One that is refused does not hide the others."""

    places: Places
    projects: Mapping[str, Project]
    refused: Mapping[str, SettingsError]

    @classmethod
    def read(cls, places: Places) -> Registry:
        projects: dict[str, Project] = {}
        refused: dict[str, SettingsError] = {}
        try:
            files = sorted(places.settings.glob("*.json"))
        except OSError as exc:
            raise ProjectChoiceError(f"cannot read {places.settings}: {exc}") from exc
        for file in files:
            try:
                projects[file.stem] = load_project(file)
            except SettingsError as exc:
                refused[file.stem] = exc
        return cls(places, projects, refused)

    @property
    def names(self) -> list[str]:
        return sorted({*self.projects, *self.refused})

    def databases(self) -> set[Path] | None:
        """Every file that a project has as its database, or had last. None if that cannot be told, as the settings of
        one are refused."""
        if self.refused:
            return None
        return {project.sqlite_path.resolve() for project in self.projects.values() if project.sqlite_path is not None}

    def choose(
        self, name: str | None, folder: Path, variable: str | None = None, default: str | None = None
    ) -> Project:
        """The project of that *name*, else the one that *folder* belongs to. Never a guess.

        *variable* is a name that the caller may only have inherited. It counts, unless the
        folder is in another project: that would send tickets to a wrong board. *default* counts
        only if the folder is in none."""
        if name is not None:
            project = self._named(name)
        elif variable is not None:
            project = self._named(variable)
            here = self._of_folder(folder)
            if here is not None and here.name != project.name:
                raise ProjectChoiceError(
                    f"{PROJECT_ENV} says {project.name}, and {folder} is in project {here.name}: "
                    "say which one with --project"
                )
        else:
            project = self._only_of_folder(folder, default)
        self.refuse_twins(project)
        return project

    def _named(self, name: str) -> Project:
        if name in self.refused:
            raise self.refused[name]
        if name not in self.projects:
            raise ProjectChoiceError(f"there is no project {name!r}. {self._known()}")
        return self.projects[name]

    def _only_of_folder(self, folder: Path, default: str | None = None) -> Project:
        for error in self.refused.values():
            # It could be the one that is meant.
            raise ProjectChoiceError(f"{error}\nCorrect the file, or name another project with --project")
        found = self._of_folder(folder)
        if found is None and default in self.projects and self.projects[default].root.is_dir():
            found = self.projects[default]
        if found is None:
            raise ProjectChoiceError(
                f"{folder.resolve()} is in no project: name one with --project or {PROJECT_ENV}. {self._known()}"
            )
        if not found.root.is_dir():
            raise ProjectChoiceError(
                f"{folder} belongs to project {found.name}, whose root does not exist: {found.root}. "
                "Name another one with --project"
            )
        return found

    def _of_folder(self, folder: Path) -> Project | None:
        """The project with the deepest root around the folder.

        The projects of its own repository come first, seen from their checkout: so a linked
        worktree belongs to its project wherever it is, also inside another project. A root
        that does not exist, as another branch may lack the folder, counts too. Without it an
        outer project would take its place."""
        here = folder.resolve()
        mine = git.repository(here)
        if mine is not None and mine.top is not None:
            place = here.relative_to(mine.top)
            seen = [
                (len(root.parts), project, moved) for project, root, moved in self._places_in(mine)
                if place.is_relative_to(root)
            ]
            if seen:
                _depth, project, moved = max(seen, key=lambda entry: entry[0])
                if moved:
                    raise ProjectChoiceError(
                        f"{folder} belongs to project {project.name}, but its root {project.root} now leads "
                        "elsewhere. Name a project with --project"
                    )
                return project
        around = [p for p in self.projects.values() if here.is_relative_to(p.root.resolve())]
        return max(around, key=lambda project: len(project.root.resolve().parts), default=None)

    def _places_in(
        self, repository: Repository, *, readable_only: bool = False
    ) -> Iterator[tuple[Project, Path, bool]]:
        """The projects of a repository, with the place of each root in its worktree. True for a
        root that now leads elsewhere: another branch can have a link there. With
        *readable_only*, a root whose repository Git cannot read counts as elsewhere."""
        for project in self.projects.values():
            try:
                found = self._place_in(repository, project)
            except GitStateError:
                if not readable_only:
                    raise
                continue
            if found is not None:
                yield project, *found

    @staticmethod
    def _place_in(repository: Repository, project: Project) -> tuple[Path, bool] | None:
        theirs = git.repository(project.root)
        if theirs is not None and theirs.top is not None and theirs.common == repository.common:
            place = project.root.resolve().relative_to(theirs.top)
            for folder in (project.root, *project.root.parents):
                if folder.resolve() == theirs.top:
                    named = project.root.relative_to(folder)
                    return named, named != place
            return place, False
        for parent in project.root.parents:
            around = git.repository(parent)
            if around is not None and around.top is not None and around.common == repository.common:
                return parent.resolve().relative_to(around.top) / project.root.relative_to(parent), True
        return None

    def refuse_twins(self, project: Project, *, new: bool = False, publishes: bool = False) -> None:
        """Refuse a project beside another one for the same folder, also as another worktree
        has it, with the same database, or with the same folder of tickets if one of them keeps
        its tickets there: also a copy that an import left is no board for another one. For a
        *new* one all others must be readable, and for one that *publishes* from now on the
        repositories of the others: an ordinary write must not depend on those."""
        root = project.root.resolve()
        others = [other for other in self.projects.values() if other.name != project.name]
        self._refuse(project, f"have the same root {root}", (o for o in others if o.root.resolve() == root))
        if project.backend == SQLITE:
            path = project.sqlite_path.resolve()
            self._refuse(project, f"have the same database {path}", (
                o for o in others if o.backend == SQLITE and _same_file(o.sqlite_path, path)
            ))
            self.refuse_same_target(project, strict=publishes)
        folder = project.tasks_dir.resolve()
        self._refuse(project, f"have the same folder of tickets {folder}", (
            o for o in others if FILES in (project.backend, o.backend) and o.tasks_dir.resolve() == folder
        ))
        mine = git.repository(root)
        if mine is None:
            return
        if mine.top is None:
            raise ProjectChoiceError(f"the root of project {project.name} is inside a Git folder: {root}")
        place = root.relative_to(mine.top)
        self._refuse(project, "are the same folder in two worktrees of one repository", (
            other for other, at, moved in self._places_in(mine, readable_only=not new)
            if other.name != project.name and at == place and not moved
        ))

    def refuse_same_target(self, project: Project, *, strict: bool) -> None:
        """Refuse a project that is published where another one is. Only a *strict* look finds
        two folders that lead to one repository."""
        self._refuse(project, "are published to the same branch of one repository", (
            other for other in self.projects.values()
            if other.name != project.name and None not in (other.publish, project.publish)
            and other.publish.branch == project.publish.branch
            and same_repository(other.publish.remote, project.publish.remote, strict=strict)
        ))

    @staticmethod
    def _refuse(project: Project, why: str, others: Iterable[Project]) -> None:
        if names := [other.name for other in others]:
            raise ProjectChoiceError(
                f"these projects {why}: {', '.join(sorted([project.name, *names]))}. Change all but one"
            )

    def _known(self) -> str:
        if not self.names:
            return "There are no projects yet: sessionbay taskctl project add NAME --root FOLDER"
        return f"Projects: {', '.join(self.names)}"


def _same_file(one: Path, other: Path) -> bool:
    try:
        return one.resolve() == other.resolve() or one.samefile(other)
    except OSError:  # one of them is not there
        return False


# ---------------------------------------------------------------------- its board


def check_places(project: Project, places: Places) -> None:
    """What the settings alone cannot tell: whether the board can be where they put it."""
    if not project.root.is_dir():
        raise BoardError(f"the root of project {project.name} is no folder: {project.root}")
    if project.backend != FILES:
        _check_database_place(project, places)
        if project.publish is not None and project.publish.local_path is not None:
            _refuse_own_folder(project.publish.local_path, places, "a published board")
        return
    folder = project.tasks_dir
    _refuse_own_folder(folder, places)
    existing = project.root
    for part in Path(project.files.folder).parts:
        step = existing / part
        if step.is_symlink():
            raise BoardError(f"the board must be a real folder, and {step} is a link")
        if not step.exists():
            break
        if not step.is_dir():
            raise BoardError(f"the board must be a folder, and {step} is a file")
        existing = step
    FilesBackend(folder, project).refuse_linked_folders()
    worktree = git.worktree_root(project.root)
    if git.worktree_root(existing) != worktree:
        raise BoardError(f"the board is in another repository than its project: {folder}")
    if git.ignored(project.root, [folder / index_file.FILE_NAME]):
        raise BoardError(f"Git ignores the board, so it could not be committed: {folder}")


def _refuse_own_folder(path: Path, places: Places, what: str = "the board") -> None:
    for own in places.own:
        if path.resolve().is_relative_to(own.resolve()):
            raise BoardError(f"{what} cannot be in SessionBay's own folder {own}: {path}")


def _check_database_place(project: Project, places: Places) -> None:
    """Not where SessionBay removes things, nor where Git does: with a worktree that is removed
    or cleaned the board would be gone."""
    named = project.sqlite_path
    if named.is_symlink():
        raise BoardError(f"a board must be a real file, and {named} is a link")
    path = named.resolve()
    in_boards = places.boards is not None and path.parent == _real_boards(places.boards)
    if not in_boards:
        _refuse_own_folder(path, places)
    root = project.root.resolve()
    advice = "put it elsewhere (sqlite.path)"
    if path.is_relative_to(root):
        raise BoardError(f"the database cannot be in the project's own folder {root}: {advice}")
    mine = git.repository(root)
    if mine is None:
        return
    if path.is_relative_to(mine.common):
        raise BoardError(f"the database cannot be in the Git folder {mine.common}: {advice}")
    for folder in path.parents:  # a repository can be inside a worktree of this one
        around = git.repository(folder)
        if around is None:
            return
        if around.common == mine.common and (around.linked or not in_boards):
            raise BoardError(f"the database cannot be in {around.top}, a worktree of the project: {advice}")


def _real_boards(boards: Path) -> Path:
    """Only the folder itself: a link in its place could lead to what an uninstall removes."""
    return boards.parent.parent.resolve() / boards.parent.name / boards.name


def open_backend(project: Project, places: Places) -> TaskBackend:
    """The project's board, which must be there: a lost one must not look like an empty one."""
    check_places(project, places)
    backend = (
        FilesBackend(project.tasks_dir, project) if project.backend == FILES
        else SqliteBackend(project.sqlite_path, project)
    )
    backend.check_settings = lambda: require_same_settings(project, places)
    if isinstance(backend, SqliteBackend):
        backend.before_write = lambda board: backups.daily(
            project, board, in_use=lambda: Registry.read(places).databases()
        )
        backend.before_restructure = lambda: backups.make(project, backups.folder_of(project))
        backend.after_write = lambda: publish_process.start(project.name)
        backend.check_target = lambda: Registry.read(places).refuse_same_target(project, strict=True)
    return backend


def settings_changed(project: Project, places: Places) -> bool:
    """Whether the settings file gives another project by now, or none."""
    try:
        return load_project(places.file(project.name)) != project
    except SettingsError:
        return True


def require_same_settings(project: Project, places: Places) -> None:
    if settings_changed(project, places):
        raise ProjectChoiceError(
            f"the settings of project {project.name} have changed since this command began. Nothing was "
            "written: run it again"
        )


# ---------------------------------------------------------------------- making one


@contextmanager
def registering(places: Places) -> Iterator[None]:
    """One at a time adds a project or makes its board, so that what was checked stays true."""
    places.settings.mkdir(mode=0o700, parents=True, exist_ok=True)
    folder = os.open(places.settings, os.O_RDONLY | os.O_DIRECTORY)
    try:
        fcntl.flock(folder, fcntl.LOCK_EX)
        yield
    finally:
        os.close(folder)


@dataclasses.dataclass(frozen=True)
class Made:
    #: False for a board that was there already.
    new: bool
    #: How many tickets a board holds that was there. None for a new one, or one without any
    #: in files.
    tickets: int | None = None


def init_board(project: Project, places: Places, *, adopt: bool = False) -> Made:
    """Make the project's empty board, or find it there. With *adopt* a database that has
    another name or root becomes this project's."""
    check_new_board(project, places, adopt=adopt)
    if project.backend == FILES:
        files = FilesBackend(project.tasks_dir, project)
        return Made(files.make_board(), files.board()["total"] or None)
    path = project.sqlite_path
    if adopt:
        database.Database(path, project).adopt()
    elif not path.exists() and database.make(path, project):
        return Made(True)
    return Made(False, SqliteBackend(path, project).board()["total"])


def check_new_board(project: Project, places: Places, *, adopt: bool = False) -> None:
    """All that can be known before anything is written."""
    check_places(project, places)
    if project.backend == FILES:
        if adopt:
            raise BoardError("only a database can be adopted: a board of files belongs to its folder")
        _refuse_half_a_board(project)
        return
    path = project.sqlite_path
    if path.exists():
        found = database.Database(path, project)
        with found.adoptable() if adopt else found.read():
            return
    if adopt:
        raise BoardError(f"there is no board to adopt at {path}")
    database.refuse_leftovers(path)
    if tickets := _tickets_of(project).any:
        raise BoardError(
            f"{project.tasks_dir} holds tickets, like {tickets[0]}, and an empty database would give their "
            f"ids again. If they were moved into a database, put it back at {path}. If they never were, let "
            f'{places.file(project.name)} say "backend": "{FILES}" and run: '
            f"sessionbay taskctl project import {project.name}"
        )


@dataclasses.dataclass(frozen=True)
class _Tickets:
    """The ticket files in a project's folder, with any prefix, by their names in there."""

    on_disk: tuple[str, ...]
    #: Those that the checked-out commit has, and the disk not: a sparse checkout hides them.
    only_committed: tuple[str, ...]
    index: bool

    @property
    def any(self) -> tuple[str, ...]:
        return self.on_disk + self.only_committed


_ANY_TICKET = re.compile(r"([^/]+)/([A-Z][A-Z0-9]*)-\d+-P[0-3]-[^/]+\.md")


def _tickets_of(project: Project) -> _Tickets:
    """A folder that cannot be read is an error: what is in there is not known."""
    folder = project.tasks_dir
    try:
        with os.scandir(folder) as found:
            folders = [entry.name for entry in found if entry.is_dir()]
        names = [f"{name}/{file}" for name in folders for file in os.listdir(folder / name)]
    except (FileNotFoundError, NotADirectoryError):
        names = []
    except OSError as exc:
        raise BoardError(f"cannot tell whether {folder} holds tickets: {exc}") from exc
    mine = git.repository(project.root)
    in_worktree = mine is not None and mine.top is not None and folder.resolve().is_relative_to(mine.top)
    committed = git.committed(project.root, folder) if in_worktree else {}
    here = sorted(name for name in names if _ANY_TICKET.fullmatch(name))
    return _Tickets(
        tuple(here),
        tuple(sorted(name for name in committed if _ANY_TICKET.fullmatch(name) and name not in here)),
        os.path.lexists(folder / index_file.FILE_NAME) or index_file.FILE_NAME in committed,
    )


def has_ticket_files(project: Project) -> bool:
    return bool(_tickets_of(project).any)


def _refuse_half_a_board(project: Project) -> None:
    """Where some tickets are not seen, their numbers would be given again."""
    FilesBackend(project.tasks_dir, project).settle()
    found = _tickets_of(project)
    for name in found.any:
        if (prefix := _ANY_TICKET.fullmatch(name)[2]) != project.ids.prefix:
            raise BoardError(
                f"{project.tasks_dir} holds tickets with the prefix {prefix}, like {name}, and ids.prefix is "
                f"{project.ids.prefix}"
            )
    if found.only_committed:
        raise BoardError(
            f"these tickets are in the commit and not in {project.tasks_dir}: {', '.join(found.only_committed)}. "
            "Get them back first, from a sparse checkout with: git sparse-checkout disable"
        )


def _refuse_board_beside(project: Project, places: Places, *, adopt: bool) -> None:
    """``project add`` only makes new boards. One that is there needs settings that a few
    options cannot give: its folder, the form of its ids, components, labels."""
    file, asked = places.file(project.name), project.sqlite_path if project.backend == SQLITE else None
    found = _tickets_of(project)
    if (found.any or found.index and asked is None) and not (adopt and asked is not None):
        what = f"holds tickets, like {found.any[0]}" if found.any else f"has an {index_file.FILE_NAME}"
        raise BoardError(
            f"{project.tasks_dir} {what}, and project add only makes new boards. Write the settings file {file}, "
            f"or put the old one back, and run: sessionbay taskctl project init {project.name}. If the tickets were "
            "moved into a database once, these files are an old copy, and sqlite.path of the old settings names "
            "the database"
        )
    refuse_database_beside(project, places)


def refuse_database_beside(project: Project, places: Places) -> None:
    """Refuse a new project while a board of its name is at the usual place, or where a restore
    puts one."""
    if places.boards is None:
        return
    asked = project.sqlite_path if project.backend == SQLITE else None
    usual = places.boards / f"{project.name}.db"
    # No project's name has a dot in it.
    for found in (usual, *sorted(places.boards.glob(f"{project.name}.*.db"))):
        if os.path.lexists(found) and (asked is None or not _same_file(found, asked)):
            advice = "or add the project with --database alone" if found == usual else "with this path in it (sqlite.path)"
            raise BoardError(
                f"there is a database for a project of this name at {found}. If it is this one's, put the settings "
                f"file {places.file(project.name)} back, {advice}. Else move the database away"
            )


def add_project(
    places: Places, name: str, root: Path, prefix: str | None, *,
    database_path: Path | None = None, use_database: bool = False, adopt: bool = False,
) -> Project:
    """Write a settings file with only what is given. The board is made after it, so a cut
    leaves a project that ``project init`` completes. Hold :func:`registering` for both."""
    file = places.file(name)
    project, text = new_settings(
        places, name, root, prefix, database_path=database_path, use_database=use_database
    )
    registry = Registry.read(places)
    if name in registry.names:
        raise ProjectChoiceError(f"there is a project {name!r} already: {file}")
    registry.refuse_twins(project, new=True)
    refuse_linked_worktree(project)
    _refuse_board_beside(project, places, adopt=adopt)
    check_new_board(project, places, adopt=adopt)
    write_new_settings(places, name, text)
    return project


def write_new_settings(places: Places, name: str, text: str) -> None:
    """Hold :func:`registering`."""
    file = places.file(name)
    temporary = file.with_name(f".{file.name}.tmp-{os.getpid()}")
    try:
        temporary.write_text(text, encoding="utf-8")
        os.link(temporary, file)  # unlike a rename, never over a file that is there
    except FileExistsError as exc:
        raise ProjectChoiceError(f"there is a project {name!r} already: {file}") from exc
    except OSError as exc:
        raise ProjectChoiceError(f"cannot write {file}: {exc}") from exc
    finally:
        temporary.unlink(missing_ok=True)


def require_name(name: str) -> None:
    if not valid_name(name):
        raise ProjectChoiceError(
            f"{name!r} is no project name: use a-z, 0-9, _ and -, and start with a letter or digit"
        )


def new_settings(
    places: Places, name: str, root: Path, prefix: str | None, *,
    database_path: Path | None = None, use_database: bool = False,
) -> tuple[Project, str]:
    """The project and its file's text; nothing is written. A database is given with its full
    path: from then on the file alone says where it is."""
    require_name(name)
    settings: dict[str, object] = {"version": VERSION, "root": str(root.resolve())}
    if prefix is not None:
        settings["ids"] = {"prefix": prefix}
    if use_database:
        path = places.boards / f"{name}.db"
        if database_path is not None:  # ".." after a link is another folder than the text says
            path = database_path.parent.resolve() / database_path.name
        settings |= {"backend": SQLITE, "sqlite": {"path": str(path)}}
    text = json.dumps(settings, indent=2, ensure_ascii=False) + "\n"
    return parse_project(name, text, file=str(places.file(name))), text


def moved_settings(project: Project, places: Places, backend: str, path: Path) -> tuple[Project, str]:
    """The settings with the board in another store, and their text. Nothing is written, and
    all other keys stay as they are."""
    file = places.file(project.name)
    raw = json.loads(file.read_text(encoding="utf-8"))
    raw = {**raw, "backend": backend, "sqlite": {**raw.get("sqlite", {}), "path": str(path)}}
    text = json.dumps(raw, indent=2, ensure_ascii=False) + "\n"
    return parse_project(project.name, text, file=str(file)), text


def published_settings(
    project: Project, places: Places, publish: Mapping[str, str] | None
) -> tuple[Project, str]:
    """The settings with another address for publishing, or with none, and their text."""
    file = places.file(project.name)
    raw = {key: value for key, value in json.loads(file.read_text(encoding="utf-8")).items() if key != "publish"}
    if publish is not None:
        raw["publish"] = dict(publish)
    text = json.dumps(raw, indent=2, ensure_ascii=False) + "\n"
    return parse_project(project.name, text, file=str(file)), text


def replace_settings(places: Places, name: str, text: str) -> None:
    """In one step, so that every reader finds the old file or the new one. A link stays, and
    the file that it leads to is replaced. Hold :func:`registering`."""
    file = Path(os.path.realpath(places.file(name)))
    number, temporary = tempfile.mkstemp(prefix=f".{file.name}.", suffix=".tmp", dir=file.parent)
    try:
        with os.fdopen(number, "w", encoding="utf-8") as new:
            os.fchmod(new.fileno(), stat.S_IMODE(file.stat().st_mode))
            new.write(text)
            new.flush()
            os.fsync(new.fileno())
        os.replace(temporary, file)
    except BaseException:
        Path(temporary).unlink(missing_ok=True)
        raise
    folder = os.open(file.parent, os.O_RDONLY)
    try:
        os.fsync(folder)
    finally:
        os.close(folder)


def refuse_to_dirty(project: Project, places: Places, path: Path) -> None:
    """Refuse a move between stores that would itself leave an uncommitted change in the
    project's repository: with one, a board of files cannot be written."""
    mine = git.repository(project.root)
    if mine is None:
        return
    file = Path(os.path.realpath(places.file(project.name)))
    around = git.repository(file.parent)
    if around is not None and around.common == mine.common:
        raise BoardError(
            f"the settings file {file} is in the project's own repository, where changing it would leave an "
            f"uncommitted change. Move it out of there, and let {places.file(project.name)} lead to it"
        )
    around = git.repository(path.parent)
    if project.files.clean == CLEAN_REPOSITORY and around is not None and around.common == mine.common:
        names = [f"{path.resolve()}{suffix}" for suffix in ("", *database.SIDE_SUFFIXES)]
        if set(git.ignored(around.top, map(Path, names))) != set(names):
            raise BoardError(
                f"the database {path} would be an uncommitted file in {around.top}, and files.clean is "
                f'"{CLEAN_REPOSITORY}". Put it elsewhere (--database FILE), or let Git ignore it'
            )


def refuse_linked_worktree(project: Project) -> None:
    """A worktree comes and goes. Its project belongs to the main checkout, if there is one."""
    mine = git.repository(project.root)
    if mine is None or not mine.linked:
        return
    main = git.main_checkout(mine)
    if main is not None:
        place = main / project.root.resolve().relative_to(mine.top)
        raise ProjectChoiceError(
            f"{project.root} is in a worktree beside the main checkout. Give that one, and the project "
            f"is found from all its worktrees: --root {place}"
        )


def problems(project: Project, registry: Registry) -> list[str]:
    """Everything that keeps the project from working, for ``project check``."""
    found: list[str] = []

    def attempt(*calls) -> None:
        for call in calls:
            try:
                call()
            except (TaskCoreError, ValueError, OSError) as exc:
                found.append(str(exc))

    attempt(
        lambda: registry.refuse_twins(project),
        lambda: _read_something(open_backend(project, registry.places)),
    )
    if not found and project.backend == FILES:
        found += FilesBackend(project.tasks_dir, project).link_errors()
    if project.labels.contract is not None:
        attempt(lambda: load_contract(
            project.labels.contract, project.labels, project.release, project.ids
        ))
    if project.release is not None:
        attempt(lambda: load_mapping(project.release.mapping))
    return found


def _read_something(backend: TaskBackend) -> None:
    backend.next_number()


def names_or_all(registry: Registry, name: str | None) -> Iterable[str]:
    if name is None:
        return registry.names
    if name not in registry.names:
        registry.choose(name, Path.cwd())  # raises, with the names that exist
    return [name]
