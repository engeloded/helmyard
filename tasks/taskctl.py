"""The start file. Python runs it with -I, so nothing in the caller's folder is imported."""

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from sessionbay_tasks.cli import main  # noqa: E402

if __name__ == "__main__":
    raise SystemExit(main())
