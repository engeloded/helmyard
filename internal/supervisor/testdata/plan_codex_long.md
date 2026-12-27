# Python CLI Shopping List App

## 1. Project Overview

Build a small, lightweight command-line shopping list application in the current folder using Python.

The application will allow users to manage their shopping list directly from a terminal.

Shopping list data will persist between sessions using a local JSON file.

The application will require no external dependencies, database server, or internet connection.

## 2. Project Goals

1. Provide a simple and intuitive command-line interface.
2. Allow users to add shopping items.
3. Support item quantities.
4. Allow users to view their entire shopping list.
5. Allow users to mark items as purchased.
6. Allow users to remove individual items.
7. Allow users to clear purchased items.
8. Preserve shopping list data between executions.
9. Handle invalid input gracefully.
10. Keep the code easy to understand, maintain, and extend.

## 3. Technology Stack

| Component | Technology | Purpose |
|---|---|---|
| Programming language | Python 3.10+ | Application development |
| CLI framework | `argparse` | Command parsing and help |
| Data storage | JSON | Persistent local storage |
| File management | `pathlib` | Cross-platform file operations |
| Data modeling | `dataclasses` | Represent shopping items |
| Testing | `unittest` | Automated testing |
| Temporary files | `tempfile` | Safe writes and isolated tests |

All required libraries are included in the Python standard library.

## 4. Project Structure

Create the application directly inside the current working folder.

```text
shop/
├── shopping.py
├── storage.py
├── test_shopping.py
├── README.md
├── .gitignore
└── shopping_list.json
```

### File Responsibilities

1. `shopping.py` will contain the CLI, item model, and shopping list operations.
2. `storage.py` will handle loading, validating, and saving JSON data.
3. `test_shopping.py` will contain automated tests.
4. `README.md` will document installation, commands, and examples.
5. `.gitignore` will exclude generated data and Python cache files.
6. `shopping_list.json` will be generated automatically on the first successful modification.

## 5. Command-Line Interface

Use a command-based interface with descriptive subcommands.

| Command | Description |
|---|---|
| `python shopping.py add milk` | Add milk with a quantity of one |
| `python shopping.py add eggs -q 12` | Add twelve eggs |
| `python shopping.py list` | Display all items |
| `python shopping.py list --pending` | Display unpurchased items |
| `python shopping.py buy 1` | Mark item 1 as purchased |
| `python shopping.py unbuy 1` | Mark item 1 as pending |
| `python shopping.py remove 1` | Remove item 1 |
| `python shopping.py clear` | Remove purchased items |
| `python shopping.py clear --all` | Clear the entire list after confirmation |
| `python shopping.py --help` | Display available commands |

### CLI Behavior

1. Display help when the application runs without arguments.
2. Support both `-q` and `--quantity` for item quantities.
3. Accept multi-word item names enclosed in quotes.
4. Display a confirmation message after successful changes.
5. Display actionable error messages for invalid commands.
6. Send error messages to standard error.
7. Return exit code `0` for successful operations.
8. Return exit code `1` for application or storage errors.
9. Return exit code `2` for invalid command-line arguments.

## 6. Data Model

Represent each shopping item using a Python dataclass named `ShoppingItem`.

| Field | Type | Default | Description |
|---|---|---|---|
| `id` | `int` | Automatically assigned | Unique item identifier |
| `name` | `str` | Required | Shopping item name |
| `quantity` | `int` | `1` | Number of units |
| `purchased` | `bool` | `False` | Purchase status |

### Example JSON Storage

```json
{
  "next_id": 4,
  "items": [
    {
      "id": 1,
      "name": "Milk",
      "quantity": 2,
      "purchased": false
    },
    {
      "id": 2,
      "name": "Bread",
      "quantity": 1,
      "purchased": true
    },
    {
      "id": 3,
      "name": "Eggs",
      "quantity": 12,
      "purchased": false
    }
  ]
}
```

### Data Rules

1. Assign sequential positive integer identifiers starting at one.
2. Preserve existing identifiers when items are removed.
3. Never reuse previously assigned identifiers.
4. Trim leading and trailing whitespace from item names.
5. Reject empty or whitespace-only names.
6. Accept only positive integer quantities.
7. Compare item names case-insensitively when checking for duplicates.
8. Increase the quantity when adding an existing pending item.
9. Create a new pending item when the matching item was already purchased.

## 7. Application Logic

### Add Items

1. Read the item name and optional quantity.
2. Validate and normalize the input.
3. Search for an existing pending item with the same name.
4. Update its quantity or create a new item.
5. Save the updated shopping list.
6. Display the resulting item and quantity.

### Display Items

1. Load the shopping list from storage.
2. Apply the pending filter when requested.
3. Display items in ascending identifier order.
4. Show purchase status using `[ ]` and `[x]`.
5. Display a summary of pending and purchased items.
6. Display a friendly message when no items match.

### Mark Items as Purchased

1. Find the item using its identifier.
2. Set its purchased status to `True`.
3. Save the updated list.
4. Confirm the operation.
5. Treat an already purchased item as a successful no-op.

### Restore Purchased Items

1. Find the purchased item using its identifier.
2. Set its purchased status to `False`.
3. Preserve its original identifier and quantity.
4. Save the updated list.
5. Treat an already pending item as a successful no-op.

### Remove Items

1. Find the item using its identifier.
2. Return an error if the identifier does not exist.
3. Remove the matching item.
4. Save the remaining items.
5. Confirm which item was removed.

### Clear Items

1. Remove only purchased items by default.
2. Require interactive confirmation when `--all` is supplied.
3. Accept `y` or `yes` as confirmation, case-insensitively.
4. Cancel without modifying data for any other response or end-of-input.
5. Preserve the next available identifier.
6. Report the number of removed items.

## 8. Example Terminal Experience

Adding an item will produce a short confirmation.

```console
$ python shopping.py add "Whole Milk" -q 2
Added Whole Milk (quantity 2).
```

Displaying the shopping list will produce a readable table.

```console
$ python shopping.py list

Shopping List
--------------------------------
ID   Status   Qty   Item
--------------------------------
1    [ ]        2   Whole Milk
2    [x]        1   Bread
3    [ ]       12   Eggs
--------------------------------
3 items | 2 pending | 1 purchased
```

Marking an item as purchased will immediately persist the change.

```console
$ python shopping.py buy 1
Marked Whole Milk as purchased.
```

An invalid identifier will produce a clear error.

```console
$ python shopping.py remove 99
Error: No item found with ID 99.
```

## 9. Storage and Error Handling

1. Store the JSON file alongside `shopping.py`.
2. Resolve the storage path relative to the script location.
3. Use UTF-8 encoding for all file operations.
4. Initialize an empty shopping list when the file does not exist.
5. Validate the JSON structure before processing stored items.
6. Reject malformed records and duplicate identifiers.
7. Ensure `next_id` is greater than every existing identifier.
8. Preserve corrupted files and report the problem to the user.
9. Write updated data to a temporary file in the same directory.
10. Atomically replace the original file after a successful write.
11. Clean up temporary files after failed writes.
12. Handle permission errors without exposing unnecessary tracebacks.

## 10. Internal Function Interfaces

Organize the implementation around small, independently testable functions.

| Function | Responsibility |
|---|---|
| `load_list(path)` | Load and validate stored data |
| `save_list(path, data)` | Persist shopping list data safely |
| `add_item(data, name, quantity)` | Add or update an item |
| `find_item(data, item_id)` | Locate an item by identifier |
| `set_purchased(data, item_id, status)` | Update purchase status |
| `remove_item(data, item_id)` | Remove an individual item |
| `clear_items(data, clear_all)` | Remove matching items |
| `display_items(data, pending_only)` | Format and display items |
| `build_parser()` | Configure CLI arguments |
| `main(argv=None)` | Coordinate commands and return an exit code |

Keep shopping list operations independent of terminal input and file operations.

Use the CLI layer to coordinate validation, persistence, and user-facing messages.

## 11. Implementation Milestones

### Milestone 1 — Project Setup

1. Create the Python source files.
2. Define the shopping item dataclass.
3. Define the initial empty shopping list structure.
4. Configure the command-line parser.

### Milestone 2 — Persistent Storage

1. Implement JSON loading.
2. Implement storage validation.
3. Implement atomic JSON saving.
4. Handle missing and inaccessible files.

### Milestone 3 — Core Features

1. Implement adding items.
2. Implement listing and filtering items.
3. Implement purchase status changes.
4. Implement item removal.
5. Implement clearing purchased items and the entire list.

### Milestone 4 — User Experience

1. Format terminal output consistently.
2. Add command descriptions and usage examples.
3. Implement confirmation prompts.
4. Improve validation and error messages.

### Milestone 5 — Testing and Documentation

1. Write automated unit tests.
2. Run end-to-end CLI checks.
3. Verify data persistence across executions.
4. Complete the README.
5. Confirm that generated data is excluded from version control.

## 12. Testing Strategy

Use Python's built-in `unittest` framework.

Use temporary directories so tests never modify the user's shopping list.

| Test Scenario | Expected Result |
|---|---|
| Add a valid item | Item receives a unique ID |
| Add without quantity | Quantity defaults to one |
| Add duplicate pending item | Existing quantity increases |
| Add an empty name | Input is rejected |
| Add a negative quantity | Input is rejected |
| List an empty collection | Friendly empty-list message |
| Purchase an existing item | Status becomes purchased |
| Restore a purchased item | Status becomes pending |
| Remove an unknown ID | Clear error message |
| Clear purchased items | Pending items remain |
| Cancel clearing all items | Original data remains intact |
| Restart the application | Previous items remain available |
| Load corrupted JSON | Error appears and file is preserved |
| Save to an unwritable location | Storage error is reported |
| Add Unicode item names | Names are stored and displayed correctly |

Run the complete automated test suite with the following command.

```bash
python -m unittest discover -v
```

## 13. Documentation

The README will include the following sections.

1. Application description.
2. Python version requirements.
3. Getting started instructions.
4. Complete command reference.
5. Example shopping list workflow.
6. Storage file location and format.
7. Troubleshooting common errors.
8. Instructions for running automated tests.

## 14. Assumptions and Scope

1. The application is intended for a single local user.
2. The application manages one shopping list.
3. Quantities represent whole units.
4. The application runs directly from the current project folder.
5. Python 3.10 or newer is available.
6. Concurrent modifications from multiple processes are outside the initial scope.
7. Cloud synchronization and user accounts are excluded.
8. Pricing, budgets, categories, and graphical interfaces are excluded.
9. Existing unrelated files will remain untouched.
10. The proposed file structure assumes no conflicting files because folder exploration was explicitly excluded.

## 15. Acceptance Criteria

The application will be considered complete when all of the following conditions are satisfied.

- [ ] The application runs using Python without installing additional packages.
- [ ] Users can add items with optional quantities.
- [ ] Users can display and filter their shopping list.
- [ ] Users can mark items as purchased and restore them.
- [ ] Users can remove individual items.
- [ ] Users can clear purchased items.
- [ ] Clearing the entire list requires confirmation.
- [ ] Shopping list data persists between executions.
- [ ] Invalid input produces understandable error messages.
- [ ] Corrupted storage is preserved.
- [ ] All automated tests pass.
- [ ] The README contains working usage examples.
- [ ] The implementation remains small, readable, and maintainable.

