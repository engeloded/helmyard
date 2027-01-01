"""The one answer to "is this line inside a fenced code block?".

Everything that looks for structure in a ticket asks here, so that two readers of one
ticket cannot disagree. `test_markdown_fences` keeps it so.

The rules are CommonMark's: an opener is indented at most 3 spaces and runs 3+
backticks or tildes; a closer matches its character, is at least as long, and
carries nothing after it, so an inner fence naming a language cannot end the
outer block early. Opener and closer count as inside the region — a caller
blanking a fence wants the markers gone, and a caller hunting headings must
never read a marker as one.
"""

from __future__ import annotations

import re
from typing import Iterable, Iterator, Optional

# Spaces only, deliberately: CommonMark expands a leading tab to the next
# 4-column stop, so a tab-indented run is an indented code block, never a fence.
_MARKDOWN_FENCE_RE = re.compile(r"^ {0,3}(`{3,}|~{3,})")


def fenced_line_flags(lines: Iterable[str]) -> Iterator[tuple[str, bool]]:
    """Yield ``(line, inside_fence)`` for each line of *lines*, in order.

    *lines* is any iterable of lines — split with or without line endings; a
    trailing newline never affects the verdict. ``inside_fence`` is True for a
    fence opener, every line it encloses, and its closer.
    """
    fence: Optional[str] = None
    for line in lines:
        marker_match = _MARKDOWN_FENCE_RE.match(line)
        marker = marker_match.group(1) if marker_match is not None else None
        if fence is None:
            inside = marker is not None
            fence = marker
        else:
            inside = True
            if (
                marker is not None
                and marker[0] == fence[0]
                and len(marker) >= len(fence)
                and not line[marker_match.end():].strip()
            ):
                fence = None
        yield line, inside
