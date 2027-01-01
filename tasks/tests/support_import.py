"""A project whose board of files has some of everything, for the tests of ``project import``."""

from __future__ import annotations

import json
import re
import tempfile
from pathlib import Path

import pytest

from sessionbay_tasks import history
from sessionbay_tasks.ids import TicketIds
from tests.support import git
from tests.support_projects import Home, home, shop  # noqa: F401  (fixtures)

IDS = TicketIds("TASK", 3)
ROWS = (
    "Ticket", "Title", "Type", "Priority", "Status", "Component", "Created", "Updated", "Depends On", "Effort",
    "Related", "Classification", "Labels", "Allowed Models",
)
FOLDER_OF = {"Todo": "todo", "In Progress": "in-progress", "Future": "future", "Done": "archived", "Rejected": "archived"}


def document(number: int, *, heading: str | None = None, text: str = "## Description\n\nText.\n", drop=(),
             extra: str = "", above: str = "", **cells: str) -> str:
    """A ticket file written by hand. A cell is given with "_" for a space and as it is in the file."""
    values = {
        "Ticket": IDS.format(number), "Title": f"Ticket {number}", "Type": "Task", "Priority": "P2",
        "Status": "Todo", "Component": "Till", "Created": "2026-01-02", "Updated": "2026-02-03",
        "Depends On": "None", "Effort": "S", "Related": "None", "Classification": "other", "Labels": "None",
        "Allowed Models": "None", **{name.replace("_", " "): value for name, value in cells.items()},
    }
    rows = "".join(f"| {name} | {values[name]} |\n" for name in ROWS if name not in drop)
    title = heading if heading is not None else values["Title"]
    return (
        f"# {IDS.format(number)}: {title}\n\n{above}| Field | Value |\n|---|---|\n{rows}{extra}\n{text}"
    )


def file_of(number: int, *, status: str = "Todo", priority: str = "P2", slug: str = "a-ticket") -> str:
    return f"{FOLDER_OF[status]}/{IDS.format(number)}-{priority}-{slug}.md"


class Shop:
    """The project "shop", its board and the commands on it."""

    def __init__(self, home: Home, root: Path, **settings) -> None:
        self.home, self.root, self.folder = home, root, root / "tasks"
        self.settings = home.places.file("shop")
        self.database = home.places.boards / "shop.db"
        home.settings("shop", root, **settings)
        home.data_of("project", "init", "shop")

    # ------------------------------------------------------------------ files by hand

    def write(self, name: str, content: str | bytes) -> Path:
        path = self.folder / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(content.encode("utf-8") if isinstance(content, str) else content)
        return path

    def ticket(self, number: int, **more) -> Path:
        name = file_of(
            number, status=more.get("Status", "Todo"), priority=more.get("Priority", "P2"),
            slug=more.pop("slug", "a-ticket"),
        )
        return self.write(name, document(number, **more))

    def members(self, number: int, *members: str, **more) -> Path:
        epic = IDS.format(number)
        return self.write(f"chunks/{epic}.json", json.dumps(
            {"epic_id": epic, "members": list(members), "created_at": "2026-01-02", **more}
        ))

    def detail(self, number: int, text: str = "Long.\n") -> tuple[str, str]:
        """Writes a detail text. Its content, and the link that a ticket has to it."""
        content = f"# TASK-{number:03d}: Long\n\n| Ticket | TASK-{number:03d} |\n\n{text}"
        self.write(f"_history/{number:03d}.md", content)
        return content, history.render_history_reference(IDS, IDS.format(number), content)

    def commit(self, *, index: bool = True) -> None:
        """All that is there, with an index by the names of the files."""
        if index:
            rows = {
                part: "".join(
                    f"| [{found[0]}](x) |\n" for path in sorted(self.folder.glob(f"{part}/*.md"))
                    if (found := re.match(r"TASK-\d+", path.name))
                ) for part in ("todo", "in-progress", "future", "archived")
            }
            archived = rows.pop("archived")
            self.write("INDEX.md", f"# Task index\n\n{''.join(rows.values())}\n## Recently Archived\n\n{archived}")
        git(self.root, "add", "-A", "-f", "tasks")
        git(self.root, "commit", "--quiet", "--allow-empty", "-m", "by hand")

    # ------------------------------------------------------------------ commands

    def move(self, *args: str, at: Path | None = None) -> dict:
        """The answer of ``project import``, whether the move can be made or not."""
        code, answer = self.home.run("project", "import", "shop", *args, at=at)
        assert answer["ok"] is True, answer
        assert code == (0 if answer["data"]["ok"] else 1)
        return answer["data"]

    def moved(self, *args: str) -> dict:
        answer = self.move("--apply", *args)
        assert answer["applied"], answer
        return answer

    def run(self, *args: str) -> object:
        return self.home.data_of(*args, at=self.root)

    def problems(self) -> str:
        """What a rehearsal finds, which must not be able to go on."""
        answer = self.move()
        assert not answer["ok"] and answer["fingerprint"] is None
        assert answer["notes"] == ["Nothing was changed"]
        return "\n".join(answer["problems"])

    # ------------------------------------------------------------------ what is there

    def state(self) -> dict[str, bytes]:
        """Every file of the project, the settings and the data, and the private folders."""
        places = (self.root, self.home.config, self.home.data, Path(tempfile.gettempdir()))
        return {
            str(path): path.read_bytes() if path.is_file() else b""
            for place in places for path in place.rglob("*")
            if path.name != "task-core-write.lock" and path != self.root / ".git/index"
        }


@pytest.fixture()
def board(home, shop) -> Shop:
    return Shop(home, shop, components={"aliases": {"till": "Till", "ui": "UI"}})


@pytest.fixture()
def full(board) -> Shop:
    """Every status, type and priority, texts of all kinds, lists and gaps."""
    board.ticket(1, Title="Pipe \\| and \\\\ and, comma", heading="Pipe \\| and \\\\ and, comma", Priority="P0")
    board.ticket(2, Status="In Progress", Type="Bug", Depends_On="TASK-001, the printer, TASK-1005", Labels="b, a, b",
                 Allowed_Models="two, one", Effort="M")
    board.ticket(3, Status="Future", Type="Feature", Priority="P3", Effort="L", Classification="tech_debt")
    board.ticket(4, Status="Done", Type="Epic", Priority="P1", Related="TASK-001 (first)")
    board.ticket(5, Status="Rejected", Type="Epic", extra="| Team | north |\n")
    content, link = board.detail(7)
    board.ticket(7, text=f"## Description\n\nShort.\n\n{link}\n")
    board.detail(3)
    board.members(4, "TASK-002", "TASK-005", "TASK-002")
    board.ticket(1005, Created="soon", Updated="0000", text="## Description\n\n| Ticket | x |\n|---|---|\n| a | b |\n")
    board.write("notes.txt", "mine")
    board.commit()
    return board
