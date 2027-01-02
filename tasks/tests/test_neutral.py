"""The engine knows no project: what is one project's belongs in its settings."""

from __future__ import annotations

import ast
import re
import sys
from pathlib import Path

import sessionbay_tasks

PACKAGE = Path(sessionbay_tasks.__file__).parent
SOURCES = sorted([*PACKAGE.rglob("*.py"), PACKAGE.parent / "taskctl.py"])

#: Paths and addresses of a person, and the values that only a project's settings may hold.
FOREIGN = re.compile(
    r"/home/|/Users/|/root\b|[\w.+-]+@[\w-]+\.\w+|\b\d{1,3}(?:\.\d{1,3}){3}\b"
    r"|\bdevelop\b|\bv1\b|\bpre-v1\b|docs/tasks|docs/dev"
    r"|\bcapabilit(?:y|ies)\b|\benablers?\b|\boutcomes?\b|\breliability\b"
    r"|\b(?!TASK-|P[0-3]-|UTF-)[A-Z]{2,}-\d+",
)


def test_no_projects_words_in_the_engine():
    found = [
        f"{path.name}:{number}: {match.group()}"
        for path in SOURCES
        for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1)
        if (match := FOREIGN.search(line))
    ]
    assert found == []


def test_only_plain_text_and_the_standard_library():
    """Packages are for the MCP server alone, which is an extra."""
    for path in SOURCES:
        text = path.read_text(encoding="utf-8")
        imported = {
            name.split(".")[0]
            for node in ast.walk(ast.parse(text))
            for name in (
                [alias.name for alias in node.names] if isinstance(node, ast.Import)
                else [node.module or ""] if isinstance(node, ast.ImportFrom) else []
            )
        }
        others = imported - set(sys.stdlib_module_names) - {"sessionbay_tasks"}
        assert others <= ({"mcp"} if path.name.startswith("mcp_") else set()), path.name


# What only one kind of database knows. "?" is the only placeholder.
NOT_PORTABLE = re.compile(
    r"\b(?:PRAGMA|AUTOINCREMENT|ROWID|STRICT|GLOB|LIKE|INSERT\s+OR|REPLACE\s+INTO"
    r"|BEGIN\s+(?:IMMEDIATE|EXCLUSIVE|DEFERRED))\b|(?<![:\w])[:@$][A-Za-z_]\w*|\?\d",
    re.IGNORECASE,
)
#: A statement, or a condition to be put into one.
SQL = re.compile(
    r"\s*(?:(?:SELECT|INSERT|UPDATE|DELETE|CREATE|ALTER|DROP|REPLACE|PRAGMA|WHERE|WITH|BEGIN|AND|OR)\b"
    r"|[\w.]+\s+(?:NOT\s+)?(?:IN\s*\(|GLOB\b|LIKE\b)|[\w.]+\s*(?:[<>!]=?|<>|=)\s*[?:@$'])",
    re.IGNORECASE,
)


def sql_texts(source: str) -> list[str]:
    """The texts of a module that are SQL, with an "x" for each value put into them."""
    tree = ast.parse(source)
    parts = {part for node in ast.walk(tree) if isinstance(node, ast.JoinedStr) for part in node.values}
    remarks = {node.value for node in ast.walk(tree) if isinstance(node, ast.Expr)}  # docstrings
    whole = [
        "".join(p.value if isinstance(p, ast.Constant) else "x" for p in node.values)
        for node in ast.walk(tree) if isinstance(node, ast.JoinedStr)
    ]
    plain = [
        node.value for node in ast.walk(tree)
        if isinstance(node, ast.Constant) and isinstance(node.value, str) and node not in parts | remarks
    ]
    return [text for text in (*whole, *plain) if SQL.match(text)]


def knows_sqlite(source: str) -> list[str]:
    """What a module outside of database.py has that another database could not take."""
    tree = ast.parse(source)
    found = [
        name for node in ast.walk(tree)
        for name in (
            [alias.name for alias in node.names] if isinstance(node, ast.Import)
            else [node.module or ""] if isinstance(node, ast.ImportFrom) else []
        )
        if name.split(".")[0] == "sqlite3"
    ]
    return found + [match.group() for text in sql_texts(source) for match in NOT_PORTABLE.finditer(text)]


def test_only_one_module_knows_sqlite():
    for path in SOURCES:
        if path.name != "database.py":
            assert knows_sqlite(path.read_text(encoding="utf-8")) == [], path.name
    for name in ("schema.py", "sqlite_backend.py"):
        assert len(sql_texts((PACKAGE / name).read_text(encoding="utf-8"))) >= 7


def test_the_guard_finds_what_is_planted():
    source = (PACKAGE / "sqlite_backend.py").read_text(encoding="utf-8")
    for planted in (
        "import sqlite3", "from sqlite3 import Row", "x = 'PRAGMA user_version'",
        "x = 'SELECT a FROM b WHERE c LIKE ?'", "x = f'SELECT {1} FROM b WHERE c = :name'",
        "x = 'INSERT OR IGNORE INTO a VALUES (?)'", "x = 'REPLACE INTO a VALUES (?)'",
        "x = 'SELECT rowid FROM a'", "x = 'CREATE TABLE a (b INTEGER PRIMARY KEY AUTOINCREMENT)'",
        "x = 'pragma user_version'", "x = 'BEGIN IMMEDIATE'", "x = \"status GLOB 'D*'\"",
        "x = 'SELECT a FROM b WHERE c = @name'", "x = 'c = $name'", "x = 'SELECT a FROM b WHERE c = ?1'",
        "x = f'{name} = :value'", "x = 'tickets.status GLOB ?'", "x = 'status != :status'", "x = 'a <> @b'",
    ):
        assert len(knows_sqlite(f"{source}\n{planted}\n")) == 1, planted


def opens_a_write(source: str) -> list[str]:
    """The functions that begin a write transaction of a database. A file's write takes a text."""
    return [
        function.name for function in ast.walk(ast.parse(source)) if isinstance(function, ast.FunctionDef)
        for node in ast.walk(function)
        if isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute)
        and (node.func.attr == "write" and not node.args or node.func.attr in ("write_to", "write_left"))
    ]


def test_every_write_to_a_database_goes_through_the_check_of_the_settings():
    """Leaving a database is no write to the board, and holds the settings itself. So do an import, whose new database
    nobody knows yet, and the way back."""
    found = {path.name: opens_a_write(path.read_text(encoding="utf-8")) for path in SOURCES}

    assert {name: names for name, names in found.items() if names} == {
        "sqlite_backend.py": ["_write", "publication_write", "publication_settle"], "importing.py": ["_make", "_go_back", "complete"],
        "restoring.py": ["_leave"], "returning.py": ["write_back", "write_back"],
    }
    source = (PACKAGE / "sqlite_backend.py").read_text(encoding="utf-8")
    planted = "def late(self):\n    with self._database.write() as tx:\n        pass\n"
    assert opens_a_write(f"{source}\n{planted}") == ["late", "_write", "publication_write", "publication_settle"]


def starts_a_process(source: str) -> bool:
    return any(
        isinstance(node, ast.Attribute) and isinstance(node.value, ast.Name)
        and (node.value.id, node.attr) in {("subprocess", name) for name in ("run", "Popen", "check_output", "check_call", "call")}
        for node in ast.walk(ast.parse(source))
    )


def test_only_one_module_starts_git():
    """One starts this engine, and one the command that a project names in its settings."""
    found = {path.name for path in SOURCES if starts_a_process(path.read_text(encoding="utf-8"))}
    assert found == {"git.py", "publish_process.py", "catalog.py"}
    source = (PACKAGE / "publication_git.py").read_text(encoding="utf-8")
    assert starts_a_process(f"{source}\nsubprocess.run(['git'])\n")
