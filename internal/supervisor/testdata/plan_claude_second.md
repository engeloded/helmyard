# Plan: CLI Shopping List App in Python

## Context

You asked for a small command-line shopping list app in this folder. It adds, lists, checks off
and removes items, and keeps the list between runs in a SQLite database.
As requested, the folder was not explored, so this plan assumes no existing code to reuse.
The untracked `c.txt` and `notes.txt` shown in git status are left untouched.

**Why SQLite instead of JSON:** each change is a transaction, so an interrupted write cannot
leave a half-saved list.

## Decisions

| # | Choice | Reason |
|---|---|---|
| 1 | Python 3.10 or newer | Supports the modern type hints used below |
| 2 | Standard library only at runtime | Nothing to install before using it |
| 3 | `argparse` subcommands | Gives help text and argument checks for free |
| 4 | SQLite through `sqlite3` | Safe transactional writes with no server |
| 5 | Database at `~/.shopping_list.db` | The same list from any working directory |
| 6 | `SHOPPING_DB` overrides the path | Tests and trials stay away from your real list |
| 7 | Frozen `Item` dataclass | Returned items cannot be changed by accident |
| 8 | Repository class for all SQL | Keeps storage details out of the CLI |
| 9 | `pytest` and `pytest-cov` for development | Short tests and a coverage figure |

## Commands

`shop` below stands for `python -m shopping`, which needs no packaging step.

| Command | Behavior | Reason |
|---|---|---|
| `shop add milk -q 2` | Adds an item, quantity 1 by default | One is the common case |
| `shop list` | Shows id, check mark, name, quantity | The id is needed by other commands |
| `shop check 3` | Marks item 3 as bought | Ids avoid retyping names |
| `shop uncheck 3` | Marks item 3 as not bought | Undoes a mistaken check |
| `shop remove 3` | Deletes item 3 | Handles items added by mistake |
| `shop clear --done` or `--all` | Deletes bought items or everything | A required flag prevents accidental wipes |

## Files to Create

1. `shopping/__init__.py`: marks the package, so `-m` works predictably.
2. `shopping/__main__.py`: calls `cli.main()`, which keeps the entry point trivial.
3. `shopping/models.py`: `Item`, separate so both layers can import it.
4. `shopping/repository.py`: schema and queries, so SQL lives in one place.
5. `shopping/cli.py`: parsing and output, the only user-facing code.
6. `tests/test_repository.py`: real temporary databases, because mocks would hide SQL errors.
7. `tests/test_cli.py`: each command end to end, because that is what you actually run.
8. `README.md`: usage and database location, so the data is easy to find.

## Schema

The checks in the database back up the CLI validation, so bad rows are refused twice.

```sql
CREATE TABLE IF NOT EXISTS items (
    id       INTEGER PRIMARY KEY,
    name     TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    quantity INTEGER NOT NULL DEFAULT 1 CHECK (quantity > 0),
    done     INTEGER NOT NULL DEFAULT 0 CHECK (done IN (0, 1))
);
```

## Repository Interface

1. `add(name, quantity)` returns the new `Item`, so the CLI can print its id.
2. `list_all()` returns a tuple ordered by id, so output is stable.
3. `set_done(item_id, done)` serves both `check` and `uncheck`, avoiding duplicate code.
4. `remove(item_id)` raises `KeyError` for an unknown id, so typos are reported.
5. `clear(done_only)` returns the number deleted, so the CLI can confirm it.

## Validation and Errors

1. Names are trimmed and must not be empty, to avoid blank entries.
2. Names are limited to 100 printable characters, to keep the list readable.
3. Quantity must be a positive integer, since zero or less has no meaning.
4. All queries use `?` parameters, which prevents SQL injection.
5. An unknown id prints `No item with id N` and exits 1, so scripts can detect failure.
6. A damaged or unreadable database prints its path, not a traceback, and is left as it is.
7. Connections are closed explicitly, because `with connection` only ends the transaction.

## Behavior Details

1. SQLite assigns ids, which is simpler than computing them; a removed highest id can be reused.
2. A repeated name makes a new entry, which avoids guessing how to merge quantities.
3. An empty list prints `Your list is empty.`, so it does not look like a failure.
4. Simultaneous commands rely on SQLite locking, which is enough for one person.

## Implementation Order

Tests come first in each step, to prove they can fail before the code exists.

1. Create the package and test folders.
2. Write repository tests, then `models.py` and `repository.py`, since the CLI depends on them.
3. Write CLI tests, then `cli.py` and `__main__.py`.
4. Write the README once the commands are final.
5. Review the code and fix serious findings before calling it done.

## Verification

1. Run `python -m pytest --cov=shopping --cov-report=term-missing`; expect all tests to pass
   with at least 80% coverage. CLI tests call `cli.main()` directly so coverage counts them,
   plus one subprocess test for the real entry point.
2. Set `SHOPPING_DB` to a temporary path, then run `add`, `list`, `check`, `clear --done`
   and `list` by hand to confirm the results persist between runs.
3. Point `SHOPPING_DB` at a text file and confirm a readable error and an unchanged file.

## Out of Scope

Categories, prices, multiple lists, syncing, installation packaging, a graphical interface and
import from JSON (no earlier version exists). No commit is made unless you ask for one.
