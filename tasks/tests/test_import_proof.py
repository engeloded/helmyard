"""The proof finds whatever differs between ticket files and a database, and reads for itself."""

from __future__ import annotations

import ast
import dataclasses
import sqlite3
from contextlib import closing
from pathlib import Path

import pytest

from sessionbay_tasks import import_proof, ticket_file
from sessionbay_tasks.files_backend import FilesBackend
from sessionbay_tasks.projects import Registry
from tests.support_import import board, full  # noqa: F401  (fixtures)
from tests.support_projects import home, shop  # noqa: F401  (fixtures)
from tests.stores import filled_from


@pytest.fixture()
def proof(full, tmp_path):
    """A filled database, and what the proof finds in it."""
    project = Registry.read(full.home.places).projects["shop"]
    files = FilesBackend(project.tasks_dir, project)
    stored = filled_from(files, tmp_path / "filled.db")

    def prove(**numbers: int) -> import_proof.Proof:
        with stored._database.read() as tx:
            return import_proof.prove(tx, stored.project, project.tasks_dir, next_numbers={
                "files": files.next_number(), "database": stored.next_number(), **numbers,
            })

    prove.change = lambda *statements: _change(tmp_path / "filled.db", *statements)
    return prove


def _change(path: Path, *statements: str) -> None:
    with closing(sqlite3.connect(path, isolation_level=None)) as connection:  # without foreign keys
        for statement in statements:
            assert connection.execute(statement).rowcount != 0, statement


def test_a_true_copy(proof):
    found = proof()

    assert (found.discrepancies, dict(found.explained), found.next_number) == ([], {}, 1006)


@pytest.mark.parametrize("statement,where", [
    ("DELETE FROM tickets WHERE id = 'TASK-003'", "TASK-003 is not in the database"),
    ("UPDATE tickets SET id = 'TASK-006' WHERE id = 'TASK-005'", "TASK-006 is in the database and not in"),
    ("UPDATE tickets SET body = replace(body, 'Text.', 'text.') WHERE id = 'TASK-001'", "its text differs"),
    ("UPDATE tickets SET body = body || ' ' WHERE id = 'TASK-001'", "its text differs"),
    ("UPDATE tickets SET title = title || '.' WHERE id = 'TASK-001'", "TASK-001: Title is"),
    ("UPDATE tickets SET type = 'Task' WHERE id = 'TASK-002'", "TASK-002: Type is"),
    ("UPDATE tickets SET priority = 'P2' WHERE id = 'TASK-001'", "TASK-001: Priority is"),
    ("UPDATE tickets SET status = 'Done' WHERE id = 'TASK-005'", "TASK-005: Status is"),
    ("UPDATE tickets SET component = 'UI' WHERE id = 'TASK-001'", "TASK-001: Component is"),
    ("UPDATE tickets SET created = '2026-01-03' WHERE id = 'TASK-001'", "TASK-001: Created is"),
    ("UPDATE tickets SET updated = '' WHERE id = 'TASK-001'", "TASK-001: Updated is"),
    ("UPDATE tickets SET effort = 'M' WHERE id = 'TASK-001'", "TASK-001: Effort is"),
    ("UPDATE tickets SET related = 'None' WHERE id = 'TASK-004'", "TASK-004: Related is"),
    ("UPDATE tickets SET classification = 'other' WHERE id = 'TASK-003'", "TASK-003: Classification is"),
    ("UPDATE tickets SET revision = 2 WHERE id = 'TASK-003'", "TASK-003 was written in the database"),
    ("UPDATE ticket_dependencies SET depends_on = 'the scanner' WHERE position = 1", "TASK-002: Depends On is"),
    ("UPDATE ticket_allowed_models SET position = 1 - position + 5", "TASK-002: Allowed Models is"),
    ("DELETE FROM ticket_labels WHERE position = 2", "TASK-002: Labels is"),
    ("DELETE FROM chunk_members WHERE position = 2", "TASK-004: the list of members is"),
    ("UPDATE chunk_members SET epic_id = 'TASK-005'", "TASK-005: the list of members is"),
    ("UPDATE ticket_details SET text = text || '.' WHERE ticket_id = 'TASK-003'", "TASK-003: its detail text is not"),
    ("DELETE FROM ticket_details WHERE ticket_id = 'TASK-003'", "TASK-003: its detail text is not"),
    ("INSERT INTO ticket_details VALUES ('TASK-001', 'x')", "TASK-001: its detail text is in the database"),
    ("INSERT INTO ticket_labels VALUES ('TASK-900', 0, 'x')", "refers to no row of tickets"),
])
def test_a_fault_in_the_database(proof, statement, where):
    proof.change(statement)

    found = proof().discrepancies
    assert any(where in one for one in found), found


@pytest.mark.parametrize("store", ["files", "database"])
def test_a_wrong_next_number(proof, store):
    assert proof(**{store: 6}).discrepancies == [
        f"the next number is 6 in the {store}, and the names of the files give 1006"
    ]


def test_a_board_of_another_owner(full, tmp_path):
    project = Registry.read(full.home.places).projects["shop"]
    stored = filled_from(FilesBackend(project.tasks_dir, project), tmp_path / "filled.db")
    with stored._database.read() as tx:
        found = import_proof.prove(
            tx, dataclasses.replace(stored.project, name="other"), project.tasks_dir, next_numbers={}
        )
    assert "the board: its project" in found.discrepancies[0]


@pytest.mark.parametrize("name,fault,where", [
    ("unescape_cell", lambda real: lambda value: value.replace("\\", ""), "Title is"),
    ("split_list", lambda real: lambda raw: tuple(dict.fromkeys(real(raw))), "Labels is"),
    ("_read_own_file", lambda real: lambda path: real(path).replace("Text.", "Text"), "its text differs"),
])
def test_a_fault_in_the_reader_that_all_share(full, monkeypatch, name, fault, where):
    """What the import and the store both get wrong, only another reader can find."""
    monkeypatch.setattr(ticket_file, name, fault(getattr(ticket_file, name)))

    answer = full.move("--apply")

    assert not answer["applied"] and any(where in problem for problem in answer["problems"]), answer["problems"]
    assert not full.database.exists()
    assert list(full.home.places.boards.iterdir()) == []


def test_two_links_in_a_true_copy(full, tmp_path):
    """The proof judges the links as well, not only whether the text is the same."""
    path = next(full.folder.glob("todo/TASK-007-*"))
    text = path.read_text()
    link = text[text.index("## Historical detail"):]
    digest = link.rpartition("sha256:")[2][:64]
    for name, both in enumerate((link + "\n" + link.replace(digest, "0" * 64), link.replace(digest, "0" * 64) + "\n" + link)):
        path.write_text(text.replace(link, both))
        project = Registry.read(full.home.places).projects["shop"]
        stored = filled_from(FilesBackend(project.tasks_dir, project), tmp_path / f"{name}.db")
        with stored._database.read() as tx:
            found = import_proof.prove(tx, stored.project, project.tasks_dir, next_numbers={}).discrepancies
        assert "TASK-007: it links to different detail texts" in found


def test_a_detail_text_of_two_tickets_in_a_true_copy(full, tmp_path):
    full.write("_history/003.md", "# TASK-003: Long\n\n| Ticket | TASK-003 |\n| Ticket | TASK-001 |\n")
    project = Registry.read(full.home.places).projects["shop"]
    stored = filled_from(FilesBackend(project.tasks_dir, project), tmp_path / "x.db")
    with stored._database.read() as tx:
        found = import_proof.prove(tx, stored.project, project.tasks_dir, next_numbers={}).discrepancies
    assert len(found) == 1 and "of TASK-003 alone" in found[0]


def test_the_import_and_the_proof_have_to_name_the_same_copies(full, monkeypatch):
    full.ticket(1, heading="Else", Priority="P0")
    full.commit()
    monkeypatch.setattr(FilesBackend, "copies_in", lambda self, whole: [])

    assert "name different further values" in full.problems()


def test_the_fingerprint_leaves_out_what_is_by_chance(full, tmp_path):
    project = Registry.read(full.home.places).projects["shop"]
    files = FilesBackend(project.tasks_dir, project)
    one, other = (filled_from(files, tmp_path / name) for name in ("one.db", "other.db"))

    def digest(board) -> str:
        with board._database.read() as tx:
            return import_proof.fingerprint(tx)

    assert digest(one) == digest(other)
    _change(tmp_path / "other.db", "UPDATE tickets SET revision = 7")
    assert digest(one) == digest(other)
    _change(tmp_path / "other.db", "UPDATE ticket_labels SET label = 'c' WHERE position = 0")
    assert digest(one) != digest(other)


def test_it_uses_none_of_what_it_judges():
    tree = ast.parse(Path(import_proof.__file__).read_text(encoding="utf-8"))
    imported = {node.module for node in ast.walk(tree) if isinstance(node, ast.ImportFrom)}
    imported |= {alias.name for node in ast.walk(tree) if isinstance(node, ast.Import) for alias in node.names}

    assert {name for name in imported if name.startswith("sessionbay_tasks")} == {
        "sessionbay_tasks.database", "sessionbay_tasks.settings"
    }
