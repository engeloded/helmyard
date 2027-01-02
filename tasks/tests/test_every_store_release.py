"""Detail texts, the release report around a changing board, and the command line, for a board
in every store. What the report says is in ``test_release_readiness.py``, also for each."""

from __future__ import annotations

import contextlib
import dataclasses
import json
import sys

import pytest

from sessionbay_tasks import cli, release_report
from sessionbay_tasks.catalog import TestLabelRule
from sessionbay_tasks.errors import CatalogError, TaskCoreError
from sessionbay_tasks.files_backend import LOCK_NAME, FilesBackend
from sessionbay_tasks.history import history_path, render_history_reference
from sessionbay_tasks.model import Priority, TicketStatus
from tests.stores import new
from tests.support import CONTRACT, IDS, git, make_ticket, render_ticket, use_opened, write_ticket_file

# ---------------------------------------------------------------------- detail texts

DETAIL = "# DEMO-001: Long\n\n| Ticket | DEMO-001 |\n\nAll of it, \u00c9 and `code`.\n"


def shortened(opened, tasks_dir, checkout, *, link=DETAIL, text: str | None = DETAIL, number=1):
    """A board with one ticket that links the text *link*, and has the detail text *text*."""
    body = render_history_reference(IDS, IDS.format(number), link) if link is not None else "short"
    ticket = make_ticket(body=body)
    write_ticket_file(tasks_dir, _with_document(ticket))
    if text is not None:
        path = history_path(IDS, tasks_dir, "DEMO-001")
        path.parent.mkdir()
        path.write_text(text, encoding="utf-8")
    return opened(tasks_dir, checkout=checkout)


def _with_document(ticket):
    return dataclasses.replace(ticket, body=render_ticket(ticket, body_is_document=False))


def told(board) -> list[str]:
    return [error for error in board.validate()["errors"] if "historical detail" in error]


def test_a_detail_text_that_fits(opened, tasks_dir, checkout):
    board = shortened(opened, tasks_dir, checkout)
    detail = board.history("1")
    assert (detail.ticket_id, detail.text, detail.linked) == ("DEMO-001", DETAIL, True)
    assert told(board) == []


def test_a_ticket_without_a_detail_text(opened, tasks_dir, checkout):
    board = shortened(opened, tasks_dir, checkout, link=None, text=None)
    assert (board.history("1").text, board.history("1").linked) == (None, False)


@pytest.mark.parametrize("change, reason", [
    ({"text": DETAIL + "more"}, "digest does not match"),
    ({"text": None}, "is missing"),
    ({"text": DETAIL.replace("# DEMO-001", "# DEMO-002")}, "H1 does not match"),
    ({"text": DETAIL.replace("| DEMO-001", "| DEMO-002")}, "Ticket field does not match"),
    ({"number": 2}, "link must target"),
])
def test_a_detail_text_that_does_not_fit(opened, tasks_dir, checkout, change, reason):
    board = shortened(opened, tasks_dir, checkout, **change)
    with pytest.raises(TaskCoreError, match=f"DEMO-001: .*{reason}"):
        board.history("1")
    assert len(told(board)) == 1 and reason in told(board)[0]


def test_a_detail_text_that_no_ticket_names(opened, tasks_dir, checkout):
    board = shortened(opened, tasks_dir, checkout, link=None)
    assert (board.history("1").text, board.history("1").linked) == (DETAIL, False)
    assert told(board) == []


def test_one_that_no_ticket_names_and_is_of_another(opened, tasks_dir, checkout):
    board = shortened(opened, tasks_dir, checkout, link=None, text=DETAIL.replace("001", "002"))
    with pytest.raises(TaskCoreError, match="H1 does not match"):
        board.history("1")


@pytest.mark.parametrize("link", [DETAIL, None])
def test_the_history_command(opened, tasks_dir, checkout, monkeypatch, capsys, link):
    use_opened(monkeypatch, shortened(opened, tasks_dir, checkout, link=link))
    assert cli.main(["history", "1"]) == 0
    said = capsys.readouterr()
    assert said.out == DETAIL + "\n"
    assert ("does not name" in said.err) is (link is None)
    assert cli.main(["--json", "history", "1"]) == 0
    assert json.loads(capsys.readouterr().out)["data"] == {"ticket_id": "DEMO-001", "detail": DETAIL}


def test_the_history_command_without_one(board, monkeypatch, capsys):
    new(board)
    use_opened(monkeypatch, board)
    assert cli.main(["--json", "history", "1"]) == 0
    assert json.loads(capsys.readouterr().out)["data"] == {"ticket_id": "DEMO-001", "detail": None}
    assert cli.main(["--json", "history", "7"]) == cli.EXIT_NOT_FOUND
    assert "not found" in json.loads(capsys.readouterr().out)["error"]


# ---------------------------------------------------------------------- the report

LABELS = {role: ("release:v1", "capability:signin", f"role:{role}") for role in ("outcome", "enabler", "proof")}


def write_contract(root, **changes) -> None:
    contract = {
        "version": 1, "providers": ["nova"], "areas": [], "capabilities": ["signin"],
        "roles": ["outcome", "enabler", "proof"], "provider_capabilities": {"nova": ["signin"]},
        "coverage": [{
            "capability": "signin", "outcomes": ["DEMO-001"], "enablers": ["DEMO-002"], "proof": ["DEMO-003"],
        }],
        **changes,
    }
    (root / CONTRACT).parent.mkdir(parents=True, exist_ok=True)
    (root / CONTRACT).write_text(json.dumps(contract))


@pytest.fixture()
def release(store, tmp_path):
    """Makes a board where all is done but the proof, which is in progress."""
    def make(evidence: str = "See `README.md`.", **settings):
        board = store.make(tmp_path / "board", **settings)
        root = board.project.root
        write_contract(root)
        mapping = root / "mapping.json"
        mapping.write_text(json.dumps({"version": 1, "tickets": {f"DEMO-00{n}": [] for n in (1, 2, 3)}}))
        (root / "README.md").write_text("x")
        if store.commits:
            commit(board)
        for role, labels in LABELS.items():
            proof = role == "proof"
            new(board, title=role, labels=labels,
                status=TicketStatus.IN_PROGRESS if proof else TicketStatus.DONE,
                body=f"Text.\n\n## Release Evidence\n\n{evidence}" if proof else "Text.")
        return board

    return make


def commit(board) -> None:
    git(board.project.root, "add", "-A")
    git(board.project.root, "commit", "--quiet", "-m", "by hand")


def ready(board, **more) -> dict:
    root = board.project.root
    return board.release_readiness_report(
        root / CONTRACT, root / "mapping.json", anchors_reviewed=True, **more
    )


def proof(completeness: dict) -> dict:
    return next(a for a in completeness["coverage"][0]["anchors"] if a["role"] == "proof")


def test_ready_once_the_proof_is_done(release):
    """The database's project is no repository."""
    board = release()
    assert ready(board)["ready_for_v1_cut"] is False
    board.archive("3")
    report = ready(board)
    assert report["ready_for_v1_cut"] is True, report
    assert report["completeness"] == board.release_completeness(board.project.root / CONTRACT)


READS = {
    "completeness": lambda board: board.release_completeness(board.project.root / CONTRACT),
    "readiness": lambda board: ready(board)["completeness"],
}


@pytest.mark.parametrize("read", READS.values(), ids=READS)
def test_evidence_is_of_the_same_state_as_the_tickets(store, release, monkeypatch, read):
    """The proof names the file that it will have itself once it is finished, and is finished
    as soon as the report lets go of the board."""
    if not store.commits:
        pytest.skip("no ticket has a file in a database")
    board = release(evidence="See `docs/tasks/archived/DEMO-003-P2-proof.md`.")
    locked, todo = FilesBackend._locked, [lambda: board.archive("3")]

    @contextlib.contextmanager
    def then_finished(self, mode):
        with locked(self, mode):
            yield
        if todo:
            todo.pop()()

    monkeypatch.setattr(FilesBackend, "_locked", then_finished)
    found = proof(read(board))
    assert (found["status"], found["evidence_ok"]) == ("In Progress", False)
    assert (board.project.root / "docs/tasks/archived/DEMO-003-P2-proof.md").exists()
    assert proof(read(board))["evidence_ok"] is True


#: Fails if the caller keeps the board from others.
_READS_THE_BOARD = """\
import fcntl, json, os, sqlite3, sys
store, path = sys.argv[1:3]
if store == "files":
    fcntl.flock(os.open(path, os.O_RDWR | os.O_CREAT), fcntl.LOCK_EX | fcntl.LOCK_NB)
else:
    sqlite3.connect(path, timeout=0, isolation_level=None).execute("BEGIN IMMEDIATE")
print(json.dumps({"domains": ["auth"], "components": {}} if sys.argv[3] == "catalog" else {"expression": "auth"}))
"""


def test_the_projects_command_runs_while_the_board_is_free(store, release, tmp_path):
    path = tmp_path / "board" / ("checkout/.git/" + LOCK_NAME if store.commits else "board.db")
    command = (sys.executable, "-I", "-c", _READS_THE_BOARD, store.name, str(path))
    board = release(test_labels=TestLabelRule("test", command))
    board.archive("3")
    write_labels_by_hand(store, board, (*LABELS["outcome"], "test:auth"))

    assert ready(board)["ready_for_v1_cut"] is True
    assert "catalog" not in json.dumps(board.validate()["errors"])


def test_the_command_for_a_new_label_runs_while_the_board_is_free(store, release, tmp_path):
    path = tmp_path / "board" / ("checkout/.git/" + LOCK_NAME if store.commits else "board.db")
    command = (sys.executable, "-I", "-c", _READS_THE_BOARD, store.name, str(path))
    board = release(test_labels=TestLabelRule("test", command))
    labels = (*LABELS["outcome"], "test:auth")
    assert board.update("3", labels=labels).labels == labels
    one = make_ticket(9, labels=labels)
    for made in (
        board.create(one), board.create_next(one),
        board.create_chunk(["1"], "All", component="Testing", labels=labels),
    ):
        assert board.read(made.id).labels == labels
    with pytest.raises(ValueError, match="unknown test label 'test:other'"):
        board.create_next(make_ticket(labels=("release:v1", "test:other")))


def test_a_failing_command_is_told_after_what_is_wrong_before_it(store, release):
    fails = (sys.executable, "-I", "-c", "raise SystemExit(3)")
    board = release(test_labels=TestLabelRule("test", fails))
    with pytest.raises(ValueError, match="invalid release labels"):
        board.update("3", labels=("test:auth",))
    with pytest.raises(CatalogError):
        board.update("3", labels=("release:v1", "test:auth"))
    assert "test:auth" not in board.read("3").labels


def write_labels_by_hand(store, board, labels) -> None:
    """Past the check of a write, which runs the command too."""
    if store.commits:
        (path,) = (board.project.root / "docs/tasks/archived").glob("DEMO-001-*")
        path.write_text(path.read_text().replace(", ".join(LABELS["outcome"]), ", ".join(labels)))
        commit(board)
        return
    with board._database.write() as tx:
        board._store(tx, dataclasses.replace(board._one(tx, "1"), labels=labels))


def test_a_broken_board_is_told_before_a_broken_contract(store, release):
    fails = (sys.executable, "-I", "-c", "raise SystemExit(3)")
    board = release(test_labels=TestLabelRule("test", fails))
    write_labels_by_hand(store, board, (*LABELS["outcome"], "test:auth"))
    write_contract(board.project.root, coverage=[])
    with pytest.raises(CatalogError):
        ready(board)
    with pytest.raises(ValueError, match="missing capability"):
        board.release_completeness(board.project.root / CONTRACT)


# ---------------------------------------------------------------------- labels by a mapping


def test_labels_by_a_mapping_leave_all_else(store, release, monkeypatch):
    """Another client changes a text after the mapping was read."""
    board = release()
    mapping = board.project.root / "labels.json"
    mapping.write_text(json.dumps({"version": 1, "tickets": {
        "DEMO-001": ["release:v2"], "DEMO-002": list(LABELS["enabler"]),
    }}))
    if store.commits:
        commit(board)
    before = {ticket.id: ticket for ticket in board.list(include_archived=True)}
    load, other = release_report.load_mapping, store.again(board)

    def then_changed(path):
        found = load(path)
        other.update("1", body="newer words", updated="2025-05-05")
        return found

    assert board.migrate_release_labels(mapping)["tickets_changed"] == ["DEMO-001"]
    assert board.read("1") == before["DEMO-001"]
    monkeypatch.setattr(release_report, "load_mapping", then_changed)
    assert board.migrate_release_labels(mapping, dry_run=False)["tickets_changed"] == ["DEMO-001"]

    ticket = board.read("1")
    assert (ticket.labels, ticket.updated) == (("release:v2",), "2025-05-05")
    assert "newer words" in ticket.body and "| release:v2 " in ticket.body
    assert [board.read(n) for n in "23"] == [before["DEMO-002"], before["DEMO-003"]]


# ---------------------------------------------------------------------- the command line


def test_the_commands_answer_for_every_store(store, release, monkeypatch, capsys):
    board = release()
    use_opened(monkeypatch, board)
    contract = ("--contract", str(board.project.root / CONTRACT))
    mapping = ("--mapping", str(board.project.root / "mapping.json"))
    board.update("1", priority=Priority.P0)

    def run(*args) -> tuple[int, dict | str]:
        code = cli.main(list(args))
        said = capsys.readouterr().out
        if args[0] != "--json":
            return code, said
        answer = json.loads(said)
        return code, answer.get("data", answer)

    code, data = run("--json", "board-snapshot")
    assert (code, len(data["tickets"]), data["chunk_errors"]) == (0, 3, {})
    assert data["tickets"] == run("--json", "list", "--include-archived")[1]
    assert run("board-snapshot") == (0, "3 tickets, 0 blocked, 0 chunk Epics, 0 chunk errors\n")
    assert run("--json", "release-completeness", *contract)[0] == 1
    assert run("--json", "release-readiness-report", *contract, *mapping, "--anchors-reviewed")[0] == 1
    assert "NOT READY" in run("release-readiness-report", *contract, *mapping)[1]
    board.archive("3")
    assert run("--json", "release-completeness", *contract)[0] == 0
    code, data = run("--json", "release-readiness-report", *contract, *mapping, "--anchors-reviewed")
    assert (code, data["ready_for_v1_cut"]) == (0, True)
    assert run("--json", "release-migrate", *contract, *mapping)[0] == 1  # no labels in it
