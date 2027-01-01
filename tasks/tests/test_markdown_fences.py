
from __future__ import annotations

import ast
import inspect
import pathlib

import sessionbay_tasks

from sessionbay_tasks.markdown_fences import fenced_line_flags
from sessionbay_tasks.release_evidence import _blank_fenced_code
from tests.support import demote_h1s, h1s_outside_code


def _flags(text: str) -> list[bool]:
    return [inside for _, inside in fenced_line_flags(text.split("\n"))]


def test_opener_content_and_closer_are_all_inside_the_region():
    assert _flags("before\n```\ncode\n```\nafter") == [False, True, True, True, False]


def test_a_longer_opener_is_not_closed_by_a_shorter_inner_fence():
    """The divergence that made the inline trackers disagree on one document."""
    text = "````\n# inside four-fence\n```\n# still inside\n````\nafter"
    assert _flags(text) == [True, True, True, True, True, False]


def test_a_fence_indented_four_spaces_is_an_indented_code_block_not_a_fence():
    assert _flags("    ```\nplain\n") == [False, False, False]


def test_a_tab_indented_run_is_an_indented_code_block_not_a_fence():
    """A tab expands to the next 4-column stop, so it never indents a fence."""
    assert _flags("\t```\nplain\n") == [False, False, False]


def test_an_opener_may_carry_an_info_string_but_a_closer_may_not():
    # The trailing ```` ```python ```` names a language, so it OPENS a new
    # region rather than closing the first — the run never re-exposes prose.
    assert _flags("```python\ncode\n```\nprose\n```python") == [
        True, True, True, False, True,
    ]


def test_tildes_and_backticks_do_not_close_each_other():
    assert _flags("~~~\n```\nstill inside\n~~~\nout") == [True, True, True, True, False]


# --- all three consumers must agree on the same document --------------------

_NESTED = "# real heading\n\n````\n# shell comment\n```\n# still shell\n````\n"


def test_demotion_leaves_every_h1_inside_the_nested_fence_alone():
    out = demote_h1s(_NESTED)
    assert out.startswith("## real heading")
    assert "# shell comment" in out and "## shell comment" not in out
    assert "# still shell" in out and "## still shell" not in out


def test_the_h1_index_reports_only_the_prose_heading_of_the_nested_fence():
    assert [h for _, _, h in h1s_outside_code(_NESTED)] == ["# real heading"]


def test_blanking_hides_every_line_of_the_nested_fence_and_preserves_offsets():
    blanked = _blank_fenced_code(_NESTED)
    original = _NESTED.split("\n")
    assert [len(line) for line in blanked.split("\n")] == [len(line) for line in original]
    assert "shell" not in blanked
    assert "# real heading" in blanked


# --- structural ratchet: the tracker stays single ---------------------------

# A fence delimiter written as data — either the literal run itself or the
# regex that recognizes one. Either shape in a module means that module is
# deciding what a fence is, which is exactly what this package stopped doing.
_FENCE_DELIMITER_SHAPES = ("```", "~~~", "`{3,}", "~{3,}")


def _code_string_constants(tree: ast.Module):
    """Yield every string literal that is not a doc comment."""
    docstrings = set()
    for node in ast.walk(tree):
        body = getattr(node, "body", None)
        if isinstance(node, (ast.Module, ast.ClassDef, ast.FunctionDef, ast.AsyncFunctionDef)) and body:
            first = body[0]
            if isinstance(first, ast.Expr) and isinstance(first.value, ast.Constant):
                if isinstance(first.value.value, str):
                    docstrings.add(id(first.value))
    for node in ast.walk(tree):
        if isinstance(node, ast.Constant) and isinstance(node.value, str):
            if id(node) not in docstrings:
                yield node.value


def test_no_other_module_in_the_package_decides_what_a_fence_is():
    package = pathlib.Path(sessionbay_tasks.__file__).parent
    offenders = {}
    for path in sorted(package.glob("*.py")):
        if path.name == "markdown_fences.py":
            continue
        tree = ast.parse(path.read_text(encoding="utf-8"))
        hits = sorted(
            {
                value
                for value in _code_string_constants(tree)
                if any(shape in value for shape in _FENCE_DELIMITER_SHAPES)
            }
        )
        if hits:
            offenders[path.name] = hits
    assert offenders == {}, (
        "fence-delimiter literals outside markdown_fences.py — route the module "
        f"through fenced_line_flags instead of tracking fences itself: {offenders}"
    )


def test_each_consumer_delegates_rather_than_re_inlining_a_tracker():
    for consumer in (demote_h1s, h1s_outside_code, _blank_fenced_code):
        assert "fenced_line_flags" in inspect.getsource(consumer), consumer.__name__
