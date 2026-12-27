# Plan: CLI Shopping List App in Python

## Context

You asked for a small command-line shopping list app in this folder. The goal is a tool that
adds, lists, checks off and removes items, and keeps the list between runs.
As requested, the folder was not explored, so this plan assumes no existing code to reuse.
The untracked `c.txt` and `notes.txt` shown in git status are left untouched.

## Decisions

1. Python 3.10 or newer, standard library only at runtime.
2. `argparse` for subcommands.
3. A JSON file for storage, by default `~/.shopping_list.json`.
4. The `SHOPPING_FILE` environment variable overrides the storage path.
5. Items are immutable dataclasses; every change returns a new list.
6. `pytest` and `pytest-cov` as development-only dependencies.

## Commands

| Command | Example | Behavior |
|---|---|---|
| `add` | `shop add milk -q 2` | Adds an item; quantity defaults to 1 |
| `list` | `shop list` | Shows items with id, check mark, name, quantity |
| `check` | `shop check 3` | Marks item 3 as bought |
| `uncheck` | `shop uncheck 3` | Marks item 3 as not bought |
| `remove` | `shop remove 3` | Deletes item 3 |
| `clear` | `shop clear --done` | Deletes bought items; `--all` empties the list |

Here `shop` stands for `python -m shopping`.

## Files to Create

1. `shopping/__init__.py`: package marker.
2. `shopping/__main__.py`: calls `cli.main()` and exits with its return code.
3. `shopping/models.py`: the `Item` dataclass.
4. `shopping/operations.py`: pure functions `add`, `set_done`, `remove`, `clear`.
5. `shopping/storage.py`: a repository with `load()` and `save(items)`.
6. `shopping/cli.py`: parsing, dispatch, output and error messages.
7. `tests/test_operations.py`: unit tests.
8. `tests/test_storage.py`: integration tests against real temporary files.
9. `tests/test_cli.py`: end-to-end tests that run the module as a subprocess.
10. `README.md`: usage and storage location.

## Core Model

```python
from dataclasses import dataclass, replace


@dataclass(frozen=True)
class Item:
    id: int
    name: str
    quantity: int = 1
    done: bool = False


def set_done(items: tuple[Item, ...], item_id: int, done: bool) -> tuple[Item, ...]:
    if not any(item.id == item_id for item in items):
        raise KeyError(item_id)
    return tuple(
        replace(item, done=done) if item.id == item_id else item
        for item in items
    )
```

## Validation and Errors

1. Names are stripped of surrounding whitespace and must not be empty.
2. Names are limited to 100 characters and must contain only printable characters.
3. Quantity must be a positive integer.
4. An unknown id prints `No item with id N` to stderr and exits with code 1.
5. A missing storage file means an empty list.
6. A corrupt or wrongly shaped file produces a clear error naming the path; it is never overwritten.
7. Read and write failures print a short message instead of a traceback.
8. Saving writes to a temporary file in the same directory, then uses `os.replace`, so an
   interrupted write cannot leave a half-written list.

## Behavior Details

1. A new id is the highest existing id plus one.
2. Adding a name that already exists creates a separate entry.
3. `clear` requires exactly one of `--done` or `--all`.
4. An empty list prints `Your list is empty.`
5. Two commands running at the same moment are not coordinated; the last save wins.

## Implementation Order

Each step follows test first, see it fail, implement, see it pass.

1. Create the package skeleton and test folder.
2. Write operation tests, then `models.py` and `operations.py`.
3. Write storage tests (round trip, missing file, corrupt file), then `storage.py`.
4. Write CLI tests (each command and each error), then `cli.py` and `__main__.py`.
5. Write the README.
6. Review the code and fix any serious findings.

## Verification

1. Run `python -m pytest --cov=shopping --cov-report=term-missing` and expect all tests to pass
   with at least 80% coverage. Subprocess runs do not count toward coverage by default, so
   `test_cli.py` also calls `cli.main()` directly.
2. Set `SHOPPING_FILE` to a temporary path, then run `add`, `list`, `check`, `clear --done`
   and `list` by hand and confirm the output matches the table above.
3. Put invalid JSON in that file and confirm the error is readable and the file is unchanged.

## Out of Scope

Categories, prices, multiple lists, syncing, packaging for installation and a graphical interface.
No commit is made unless you ask for one.
