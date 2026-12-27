# Python CLI Shopping List App

## Overview
Build a lightweight shopping list CLI in the current folder using Python 3.10+, `argparse`, and SQLite, with no external dependencies.
## Implementation
1. Create `shopping.py`, `storage.py`, `test_shopping.py`, and `README.md`.
2. Automatically initialize `shopping.db` alongside the script using Python’s `sqlite3` module.
3. Create an `items` table with an auto-incrementing ID, name, positive integer quantity, and purchased flag.
4. Support `add`, `list`, `buy`, `unbuy`, `remove`, and `clear` commands.
5. Support `--quantity`, `--pending`, and `clear --all` with confirmation.
6. Merge duplicate pending items case-insensitively and validate all inputs.
7. Use parameterized SQL, transactions, readable terminal output, and clear error messages.
## Testing and Delivery
8. Test all commands, persistence, invalid inputs, and database errors using `unittest` and temporary databases.
9. Document usage, exclude generated database files from Git, and verify all tests pass.
