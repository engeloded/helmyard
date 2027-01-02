"""The files of a published or exported board."""

from __future__ import annotations

import hashlib
import json
import os

import pytest

from sessionbay_tasks import export
from tests.support_import import board, full  # noqa: F401  (fixtures)
from tests.support_publish import home, published, shop  # noqa: F401  (fixtures)
from tests.test_publication_queue import Opened


def files_of(backend, change: int = 7) -> dict[str, str]:
    with backend.publication_read() as tx:
        return export.whole_board(backend.project, tx.board, backend.stored(tx), change)


def test_a_whole_board(full):  # noqa: F811
    full.moved()
    backend = Opened(full).backend
    files = files_of(backend)

    ids = [f"TASK-{number:03d}" for number in (1, 2, 3, 4, 5, 7)] + ["TASK-1005"]
    assert set(files) == {
        "INDEX.md", "board.json", "_history/003.md", "_history/007.md",
        *(f"tickets/{one}.md" for one in ids), *(f"json/{one}.json" for one in ids),
    }
    for one in ids:
        ticket, told = backend.read(one), json.loads(files[f"json/{one}.json"])
        assert files[f"tickets/{one}.md"] == ticket.body
        assert told["document_sha256"] == hashlib.sha256(ticket.body.encode()).hexdigest()
        assert (told["title"], told["status"], told["revision"]) == (ticket.title, ticket.status.value, 1)
        assert told["depends_on"] == list(ticket.depends_on) and told["labels"] == list(ticket.labels)
        assert files["INDEX.md"].count(f"[{one}](tickets/{one}.md)") == 1
    head = json.loads(files["board.json"])
    assert (head["format"], head["project"], head["tickets"], head["change"]) == (1, "shop", 7, 7)
    assert head["settings"] == {"components": {"aliases": {"till": "Till", "ui": "UI"}}}
    assert "taskctl migrate" not in files["INDEX.md"]


def test_the_component_is_the_stored_word_and_not_todays_alias(published):  # noqa: F811
    ticket = published.ticket(component="kasse")
    published.settings(components={"aliases": {"kasse": "Till"}})
    backend = published.open()

    files = files_of(backend)
    assert json.loads(files[f"json/{ticket.id}.json"])["component"] == "kasse"
    assert "| kasse |" in files["INDEX.md"]


def test_nothing_of_this_computer_is_in_there(published):  # noqa: F811
    contract = published.root / "docs/contract.json"
    contract.parent.mkdir(parents=True)
    contract.write_text(json.dumps({"version": 1, "teams": ["a"]}))
    published.settings(
        labels={"contract": "docs/contract.json", "axes": [{"name": "team", "contract_key": "teams"}]},
        test_labels={"axis": "test", "command": ["/opt/secret/run"]},
    )
    published.publishes()
    published.ticket()
    everything = "\n".join(files_of(published.open()).values())
    everything += "".join(entry.fields + entry.document for entry in published.queue())
    for private in (
        str(published.home.folder), str(published.root), str(published.path), str(published.remote), "/opt/secret",
        os.path.expanduser("~"),
    ):
        assert private not in everything
    assert "docs/contract.json" in everything


def test_all_files_or_none(tmp_path, monkeypatch):
    files = {"INDEX.md": "x\r\n", "tickets/A-1.md": "ä"}
    export.write_folder(tmp_path / "new", files)
    assert (tmp_path / "new/INDEX.md").read_bytes() == b"x\r\n"
    assert (tmp_path / "new/tickets/A-1.md").read_text(encoding="utf-8") == "ä"
    (tmp_path / "empty").mkdir()
    export.write_folder(tmp_path / "empty", files)

    with pytest.raises(export.BoardError, match="no empty folder"):
        export.write_folder(tmp_path / "new", files)
    with pytest.raises(export.BoardError, match="no folder"):
        export.write_folder(tmp_path / "gone/new", files)

    def cut(*_args):
        raise OSError("cut")

    monkeypatch.setattr(os, "rename", cut)
    with pytest.raises(OSError):
        export.write_folder(tmp_path / "third", files)
    assert sorted(path.name for path in tmp_path.iterdir()) == ["empty", "new"]
