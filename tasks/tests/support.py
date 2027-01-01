"""What the tests share: a demo project that uses every setting, and boards for it."""

from __future__ import annotations

import re
import subprocess
import sys
import textwrap
from pathlib import Path

from sessionbay_tasks import cli, contract, database, graph, history, index_file, projects, ticket_file
from sessionbay_tasks.catalog import TestLabelRule
from sessionbay_tasks.components import ComponentRules
from sessionbay_tasks.contract import IMPLEMENTATION, PROOF, Anchor, ReleaseReport
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.index_file import build_row, row_key  # noqa: F401  (for the tests)
from sessionbay_tasks.labels import LabelAxis, LabelRules, Vocabulary
from sessionbay_tasks.model import Effort, Priority, Ticket, TicketStatus, TicketType
from sessionbay_tasks.settings import CLEAN_REPOSITORY, FilesSettings, Project
from sessionbay_tasks.sqlite_backend import SqliteBackend
from sessionbay_tasks.ticket_file import (  # noqa: F401  (for the tests)
    STATUS_DIRS,
    demote_h1s,
    escape_cell,
    file_name,
    first_table,
    h1s_outside_code,
    meta_fields,
    meta_row,
    open_own_file,
    parse_meta,
    split_list,
    status_cell,
    status_of_cell,
    unescape_cell,
)

IDS = TicketIds("DEMO", 3)
FILE_PATTERN = IDS.file_name
CONTRACT = Path("docs/release/contract.json")
MAPPING = Path("docs/release/mapping.json")
MAX_TICKET_BYTES = 12 * 1024
COMPONENTS = ComponentRules(
    families=True,
    aliases={
        "auto": "Auth", "sso": "Auth", "auth": "Auth", "ordering": "Orders", "demo app": "DemoApp",
        "demoapp": "DemoApp",
    },
    acronyms=frozenset({"api", "ci", "db", "ui"}),
    container="platform",
    container_alone="Planning",
)
AXES = (
    LabelAxis("release", ("v1", "v1.1", "v2", "later", "pre-v1"), required=True, fallback="untriaged"),
    LabelAxis("provider", contract_key="providers"),
    LabelAxis("area", contract_key="areas"),
    LabelAxis("capability", contract_key="capabilities"),
    LabelAxis("role", contract_key="roles"),
)


def demo_project(root: Path, **changes) -> Project:
    """The settings of the demo project, with everything set."""
    values = {
        "name": "demo",
        "root": Path(root),
        "ids": IDS,
        "files": FilesSettings(
            folder="docs/tasks", branch="trunk", clean=CLEAN_REPOSITORY, commit_prefix="docs(tasks)",
            index_title="Demo Task Index", max_ticket_bytes=MAX_TICKET_BYTES,
        ),
        "components": COMPONENTS,
        "labels": LabelRules(AXES, Path(root) / CONTRACT),
        "release": ReleaseReport(
            axis="release", target="v1", mapping=Path(root) / MAPPING, subject="capability",
            subjects="capabilities", group="provider", groups="providers", role_axis="role",
            anchors=(
                Anchor("outcomes", "outcome", IMPLEMENTATION),
                Anchor("enablers", "enabler", IMPLEMENTATION),
                Anchor("proof", "proof", PROOF),
            ),
        ),
    }
    return Project(**{**values, **changes})


PROJECT = demo_project(Path("/nonexistent"))


def files_backend(tasks_dir: Path, *, checkout: Path, today: str | None = None, **changes) -> FilesBackend:
    return FilesBackend(tasks_dir, demo_project(checkout, **changes), today=today)


def sqlite_backend(
    db_path: str | Path = ":memory:", *, today: str | None = None, **changes
) -> SqliteBackend:
    """An empty board in memory, or in a file, which is made when it is not there."""
    project = demo_project(Path("/nonexistent"), **changes)
    if str(db_path) != ":memory:" and not Path(db_path).exists():
        database.make(Path(db_path), project)
    return SqliteBackend(db_path, project, today=today)


# ---------------------------------------------------------------------- the command line


def use_board(monkeypatch, tasks_dir: Path, checkout: Path | str, **changes) -> Project:
    """Let the command line work on this board, without a settings file."""
    project = demo_project(Path(checkout), **changes)
    _use(monkeypatch, project, lambda: FilesBackend(Path(tasks_dir), project))
    return project


def use_database(monkeypatch, path: Path | str, **changes) -> Project:
    project = demo_project(Path("/nonexistent"), backend="sqlite", sqlite_path=Path(path), **changes)
    if not Path(path).exists():
        database.make(Path(path), project)
    _use(monkeypatch, project, lambda: SqliteBackend(path, project))
    return project


def use_opened(monkeypatch, backend) -> None:
    """Let the command line work on this board, in whichever store it is."""
    _use(monkeypatch, backend.project, lambda: backend)


def _use(monkeypatch, project: Project, open_backend) -> None:
    monkeypatch.setattr(cli, "_choose", lambda _name, _rest: project)
    monkeypatch.setattr(
        projects.Places, "from_environment", classmethod(lambda cls: cls(Path("/nonexistent")))
    )
    monkeypatch.setattr(projects, "open_backend", lambda _project, _places: open_backend())


#: What a project gives as the command that knows its test labels.
_CATALOG_COMMAND = """\
import json, sys
if sys.argv[1] == "catalog":
    print(json.dumps({"domains": ["auth", "stock"], "components": {"stock": ["ct"]}}))
else:
    print(json.dumps({"expression": " or ".join(sorted(sys.argv[2:]))}))
"""


def label_command(folder: Path) -> TestLabelRule:
    """Test labels ``test:...``, answered by a real command."""
    script = folder / "test-labels.py"
    script.write_text(_CATALOG_COMMAND, encoding="utf-8")
    return TestLabelRule("test", (sys.executable, "-I", str(script)))


# ---------------------------------------------------------------------- the engine's parts, for the demo


def normalize_component(value: str) -> str:
    return COMPONENTS.normalize(value)


def component_parts(value: str) -> tuple[str, ...]:
    return COMPONENTS.parts(value)


def component_matches(value: str, wanted: str) -> bool:
    return COMPONENTS.matches(value, wanted)


def render_ticket(ticket: Ticket, **kwargs) -> str:
    return ticket_file.render(IDS, ticket, **kwargs)


def parse_ticket_file(path: Path, dir_name: str) -> Ticket | None:
    return ticket_file.parse_ticket(PROJECT, path, dir_name)


def chunk_body(ticket: Ticket, members: list[Ticket]) -> str:
    return ticket_file.chunk_body(ticket, members)


def insert_index_row(text: str, row: str, status: TicketStatus, **kwargs) -> str:
    return index_file.insert_row(IDS, text, row, status, **kwargs)


def render_index(tickets) -> str:
    return index_file.render("Demo Task Index", tickets)


def canonical_root(ticket_id: str) -> str:
    return graph.canonical_root(IDS, ticket_id)


def build_graph(tickets, **kwargs):
    return graph.build_graph(IDS, tickets, **kwargs)


def is_blocked(tickets, ticket_id: str):
    return graph.is_blocked(IDS, tickets, ticket_id)


def render_history_reference(ticket_id: str, text: str) -> str:
    return history.render_history_reference(IDS, ticket_id, text)


def load_demo_contract(path: Path):
    return contract.load_contract(path, PROJECT.labels, PROJECT.release, IDS)


# ---------------------------------------------------------------------- tickets and files


def make_ticket(
    number: int = 1,
    title: str = "Test ticket",
    status: TicketStatus = TicketStatus.TODO,
    priority: Priority = Priority.P2,
    depends_on: tuple[str, ...] = (),
    component: str = "Testing",
    effort: Effort = Effort.M,
    related: str = "None",
    body: str = "",
    created: str = "2026-06-27",
    updated: str = "2026-06-27",
    labels: tuple[str, ...] = ("release:v1",),
) -> Ticket:
    return Ticket(
        id=IDS.format(number),
        title=title,
        type=TicketType.TASK,
        priority=priority,
        status=status,
        component=component,
        created=created,
        updated=updated,
        depends_on=depends_on,
        effort=effort,
        related=related,
        body=body,
        labels=labels,
    )


def write_ticket_file(tasks_dir: Path, ticket: Ticket) -> Path:
    folder = tasks_dir / ticket.status.to_dir()
    folder.mkdir(parents=True, exist_ok=True)
    path = folder / file_name(ticket)
    path.write_text(ticket.body or render_ticket(ticket), encoding="utf-8")
    return path


def make_index(tasks_dir: Path) -> Path:
    """An index as people left them: the archive comes first and holds rows, so that code that
    looks for the last row above it goes wrong, and a table of its own under a subsection."""
    index = tasks_dir / "INDEX.md"
    index.write_text(textwrap.dedent("""\
        # Demo Task Index

        > See README.md for layout rules and ticket conventions.

        ## Recently Archived

        | Ticket | Type | Pri | Component | Title | Effort | Depends On |
        |--------|------|-----|-----------|-------|--------|------------|
        | [DEMO-900](archived/DEMO-900-P1-already-done.md) | Feature | P1 | Product | Already done thing | M | None |
        | [DEMO-901](archived/DEMO-901-P2-also-done.md) | Bug | P2 | Testing | Also done thing | S | None |

        ## Active Todo

        ## In Progress

        | Ticket | Type | Pri | Component | Title | Effort | Depends On |
        |--------|------|-----|-----------|-------|--------|------------|

        ### Path 1: Core

        | Order | Ticket | Type | Pri | Component | Title | Effort | Depends On |
        |-------|--------|------|-----|-----------|-------|--------|------------|
        | 1 | [DEMO-902](todo/DEMO-902-P1-existing-active.md) | Feature | P1 | Product | Existing active ticket | M | None |

        ## Future (Parked)

        | Ticket | Type | Pri | Component | Title | Notes |
        |--------|------|-----|-----------|-------|-------|
    """), encoding="utf-8")
    return index


def make_checkout(folder: Path, branch: str = "trunk") -> Path:
    """A clean repository with one commit."""
    folder.mkdir(parents=True)
    git(folder, "init", "-b", branch)
    git(folder, "config", "user.email", "test@example.com")
    git(folder, "config", "user.name", "Test")
    (folder / "README.md").write_text("a checkout\n")
    git(folder, "add", "README.md")
    git(folder, "commit", "-m", "init")
    return folder


def git(folder: Path, *args: str) -> str:
    done = subprocess.run(["git", "-C", str(folder), *args], check=True, capture_output=True, text=True)
    return done.stdout


# ---------------------------------------------------------------------- the form of a file, read without
# the engine, so that a fault in its reader does not hide one in its writer

_FILE_NAME = re.compile(r"^DEMO-(\d{3,})-P([0-3])-(.+)\.md$")
_FIELD = re.compile(r"^\|\s*(?P<key>[A-Za-z ]+?)\s*\|\s*(?P<val>.*?)\s*\|$", re.MULTILINE)
_FIELDS = (
    "Ticket", "Title", "Type", "Priority", "Status", "Component",
    "Created", "Updated", "Depends On", "Effort", "Related",
)
_FOLDER_OF_STATUS = {
    "Todo": "todo", "In Progress": "in-progress", "Future": "future", "Done": "archived",
    "Rejected": "archived",
}


def assert_golden_ticket_format(path: Path, expected_status_dir: str) -> None:
    name = _FILE_NAME.match(path.name)
    assert name, f"{path.name} is no ticket's name"
    table = re.search(r"(?m)^\|.*\|\n(?:\|.*\|\n?)+", path.read_text(encoding="utf-8")).group(0)
    fields = {found["key"].strip(): found["val"].strip() for found in _FIELD.finditer(table)}
    assert set(_FIELDS) <= set(fields)
    assert _FOLDER_OF_STATUS[fields["Status"]] == expected_status_dir == path.parent.name
    assert fields["Priority"] == f"P{name.group(2)}"


def count_ticket_files(tasks_dir: Path) -> int:
    return sum(
        1 for folder in _FOLDER_OF_STATUS_NAMES if (tasks_dir / folder).is_dir()
        for path in (tasks_dir / folder).iterdir() if _FILE_NAME.match(path.name)
    )


_FOLDER_OF_STATUS_NAMES = sorted(set(_FOLDER_OF_STATUS.values()))


# ---------------------------------------------------------------------- labels


def vocabulary(raw: dict) -> Vocabulary:
    return Vocabulary.from_contract(raw, PROJECT.labels)


def validate_ticket_labels(labels, mode, values=None):
    return PROJECT.labels.errors(labels, mode, values)


def validate_new_ticket_labels(labels, values=None):
    return PROJECT.labels.write_errors(labels, values)


def canonicalize_managed_labels(labels, values=None):
    return PROJECT.labels.canonical(labels, values)


def validate_release_contract(raw: dict, *, taxonomy: Vocabulary):
    return contract.coverage_errors(raw, taxonomy, PROJECT.release, IDS)
