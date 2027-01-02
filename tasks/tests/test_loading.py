"""What each command has to wait for before it begins."""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

ENGINE = Path(__file__).resolve().parent.parent
RARE = ("configuring", "importing", "mcp_server", "publication_status", "publish_commands", "publishing", "restoring", "returning",
        "document_edit", "restructure_files", "restructure_plan", "restructure_result", "restructuring", "staged_write")


def test_what_few_commands_need_is_not_loaded_for_all():
    code = (
        f"import sys; sys.path.insert(0, {str(ENGINE)!r}); import sessionbay_tasks.cli; "
        f"print(*[m for m in {RARE!r} if 'sessionbay_tasks.' + m in sys.modules])"
    )
    done = subprocess.run([sys.executable, "-I", "-B", "-c", code], capture_output=True, text=True, check=True)
    assert done.stdout.strip() == ""
