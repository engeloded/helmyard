"""Test labels, checked by a command of the project."""

from __future__ import annotations

import sys

import pytest

from sessionbay_tasks import catalog
from sessionbay_tasks.catalog import TestCatalog, TestLabelRule, read_catalog, read_expression
from sessionbay_tasks.errors import CatalogError
from tests.support import files_backend, label_command, make_ticket, write_ticket_file

LABELS = ("release:v1", "test:auth", "test:stock:ct")


def _backend(tasks_dir, checkout, rule):
    return files_backend(tasks_dir, checkout=checkout, test_labels=rule)


def _rule(folder, code: str) -> TestLabelRule:
    script = folder / "command.py"
    script.write_text(code)
    return TestLabelRule("test", (sys.executable, "-I", str(script)))


def test_without_a_rule_the_labels_are_free(tasks_dir, checkout):
    backend = _backend(tasks_dir, checkout, None)

    created = backend.create_next(make_ticket(labels=("release:v1", "test:anything")))

    assert "test:anything" in created.labels
    assert backend.resolve_test_labels(created.id)["atoms"] == []


def test_a_rule_without_a_command_refuses_them(tasks_dir, checkout):
    backend = _backend(tasks_dir, checkout, TestLabelRule("test"))

    with pytest.raises(ValueError, match="no test-label catalog is configured"):
        backend.create_next(make_ticket(labels=LABELS))
    assert backend.create_next(make_ticket(labels=("release:v1",))).number


def test_a_known_label_is_taken_and_an_unknown_one_refused(tasks_dir, checkout, tmp_path):
    backend = _backend(tasks_dir, checkout, label_command(tmp_path))

    created = backend.create_next(make_ticket(labels=LABELS))

    assert set(created.labels) == set(LABELS)
    assert backend.resolve_test_labels(created.id)["marker_expr"] == "auth or stock:ct"
    for wrong, reason in (("test:typo", "not a marker"), ("test:ct", "test:stock:ct"), ("test:auth:ct", "stock")):
        with pytest.raises(ValueError, match=reason):
            backend.update(created.id, labels=("release:v1", wrong))


def test_a_board_is_checked_with_one_run_of_the_command(tasks_dir, checkout, tmp_path, monkeypatch):
    backend = _backend(tasks_dir, checkout, label_command(tmp_path))
    for number in range(1, 5):
        write_ticket_file(tasks_dir, make_ticket(number=number, labels=("release:v1", "test:typo")))
    asked = []
    original = catalog._ask
    monkeypatch.setattr(catalog, "_ask", lambda *args: asked.append(args) or original(*args))

    errors = [e for e in backend.validate()["errors"] if "test:typo" in e]

    assert len(errors) == 4
    assert len(asked) == 1


@pytest.mark.parametrize(
    ("code", "reason"),
    [
        ("import sys; sys.exit('no list today')", "no list today"),
        ("print('auth')", "did not print JSON"),
        ("print('[]')", "did not print a JSON object"),
        ("print('{}')", "domains"),
        ('print(\'{"domains": ["a:b"]}\')', "domains"),
        ('print(\'{"domains": [], "components": {"a": "ct"}}\')', "components of 'a'"),
    ],
)
def test_a_bad_answer_is_an_error_and_never_an_empty_catalog(tmp_path, tasks_dir, checkout, code, reason):
    rule = _rule(tmp_path, code)

    with pytest.raises(CatalogError, match=reason):
        read_catalog(rule, tmp_path)
    with pytest.raises((CatalogError, ValueError), match=reason):
        _backend(tasks_dir, checkout, rule).create_next(make_ticket(labels=LABELS))
    assert not list((tasks_dir / "todo").iterdir())


def test_a_missing_program_and_a_slow_one(tmp_path, monkeypatch):
    with pytest.raises(CatalogError, match="cannot run"):
        read_catalog(TestLabelRule("test", (str(tmp_path / "none"),)), tmp_path)

    monkeypatch.setattr(catalog, "TIMEOUT", 0.2)
    waiting = _rule(tmp_path, "import threading; threading.Event().wait(20)")
    with pytest.raises(CatalogError, match="took longer"):
        read_catalog(waiting, tmp_path)


def test_the_command_runs_in_the_root_and_without_a_shell(tmp_path):
    rule = _rule(tmp_path, "import json, os, sys; print(json.dumps({'expression': os.getcwd() + sys.argv[2]}))")
    root = tmp_path / "project"
    root.mkdir()

    assert read_expression(rule, root, ["a; rm -rf $HOME"]) == f"{root}a; rm -rf $HOME"
    with pytest.raises(CatalogError, match="no expression"):
        read_expression(_rule(tmp_path, "print('{\"expression\": \" \"}')"), root, ["a"])


def test_a_component_needs_its_domain():
    found = TestCatalog(frozenset({"auth", "stock"}), {"stock": frozenset({"ct"})})

    assert found.has("stock:ct") and found.has("auth")
    assert not any(found.has(atom) for atom in ("ct", "auth:ct", "stock:", ""))
