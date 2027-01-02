"""Every command that only reads, with each of its filters and modes."""

from __future__ import annotations

import dataclasses
import json

from sessionbay_tasks.labels import EnforcementMode
from sessionbay_tasks.model import Classification, Effort, Priority, TicketStatus, TicketType
from tests.compare_cases import REFUSED, Board, Case, Components, Step, Tools
from tests.compare_sides import Answer

NO_TICKET = 2
EDGE = ("", " , ", "a / b", "A/B (c, d), e", "(x)", "x (y", "`ui`", "e2e_infra", "R&D", "c++", "API gateway", "ünï")


def on_branch(answer: Answer) -> Answer:
    """``check-branch`` names no branch in its key now."""
    return dataclasses.replace(answer, out=answer.out.replace('"on_develop"', '"on_branch"'))


def _case(*args: str, **step) -> Case:
    return Case("read " + " ".join(args)[:90], [Step(args, **step)])


def _both(*args: str, **step) -> list[Case]:
    """As JSON and as text for people."""
    return [_case("--json", *args, **step), _case(*args, **step)]


def reads(board: Board) -> list:
    todo, archived = board.ids("Todo"), board.ids("Done")
    chunk = next(iter(board.snapshot["chunk_members"]))
    blocked = next(iter(board.snapshot["blocked_by"]))
    unknown = board.project.ids.format(99999)
    return [
        *_lists(board),
        *_filters(board),
        *_reports(board),
        *_both("read", todo[0]), *_both("read", archived[0]), *_both("read", chunk),
        _case("--json", "read", todo[1].lower()), _case("--json", "read", todo[1].split("-")[1]),
        *_both("read", unknown, outcome=REFUSED, code=NO_TICKET), _case("read", "nothing", outcome=REFUSED),
        *_both("search", "release"), _case("--json", "search", "RELEASE", "--exclude-archived"),
        _case("--json", "search", "no ticket has this text"),
        *_both("next-number"), *_both("board"), _case("status"), *_both("board-snapshot"),
        *_both("deps", blocked), _case("--json", "deps", unknown, outcome=REFUSED, code=NO_TICKET),
        *_both("is-blocked", blocked), _case("is-blocked", archived[0]),
        _case("--json", "is-blocked", unknown, outcome=REFUSED),
        *_both("chunk-members", chunk), _case("--json", "chunk-members", todo[0]),
        *_both("graph", "--root", blocked), _case("--json", "graph"), *_both("test-labels", todo[0]),
        *(_case("--json", "graph", "--root", blocked, "--root", todo[0], "--direction", direction)
          for direction in ("depends_on", "depended_on_by", "both")),
        _case("--json", "graph", "--root", unknown, outcome=REFUSED),
        _case("--json", "check-branch", differs=on_branch),
        # What the parser refuses. Its usage text differs, as the help does.
        *(_case(*args, outcome=REFUSED, code=2, silent=True) for args in (
            ("nothing",), ("list", "--status", "Lost"), ("create", "--title", "x"), ("update", todo[0], "--what", "x"),
        )),
        Components([*board.raw_components(), *_spellings(board), *EDGE]),
        _tools(board, blocked, chunk, todo),
    ]


def _spellings(board: Board) -> list[str]:
    rules = board.project.components
    words = [*board.spellings, *rules.aliases, rules.container]
    return [form for word in words for form in (
        word, word.upper(), f"{word} (detail)", f"{rules.container} ({word})", f"{rules.container} / {word}",
        f"{word} / other", f"other, {word}", f"{word}, {rules.container}",
    )]


def _lists(board: Board) -> list[Case]:
    everything = ("--json", "list", "--include-archived")
    needed = next(iter(board.snapshot["blocked_by"].values()))[0]["id"]
    components = sorted({t["component"] for t in board.tickets})
    return [
        *_both("list"), _case(*everything), _case("list", "--include-archived"),
        *(_case(*everything, "--status", value) for value in TicketStatus),
        *(_case("--json", "list", "--priority", value) for value in Priority),
        *(_case("--json", "list", "--type", value) for value in TicketType),
        *(_case("--json", "list", "--effort", value) for value in Effort),
        *(_case(*everything, "--classification", value) for value in Classification),
        *(_case(*everything, "--component", value) for value in (*components[:3], "ui, testing", "no such")),
        _case(*everything, "--depends-on", needed), _case("--json", "list", "--depends-on", "x"),
        _case(*everything, "--labels", board.required[0]), _case(*everything, "--labels", ",".join(board.required)),
        _case(*everything, "--priority", "P1", "--type", "Bug", "--effort", "M"),
    ]


def _filters(board: Board) -> list[Case]:
    axis = board.project.labels.required
    contract = ("--contract", board.contract_path)
    cases = [_case("--json", "list", "--include-archived", f"--{axis.name}", value) for value in axis.known]
    every: list[str] = []
    for name, labels in board.labels.items():
        first, second = (label.split(":", 1)[1] for label in labels)
        every += [f"--{name}", first]
        if name != axis.name:
            cases.append(_case(
                "--json", "list", "--include-archived", f"--{name}", first, f"--{name}", second.upper(), *contract
            ))
            cases.append(_case("--json", "list", f"--{name}", "no-such-value", *contract, outcome=REFUSED))
    return [
        *cases,
        _case("--json", "list", f"--{axis.name}", "no-such-value", outcome=REFUSED),
        _case("--json", "list", *every, *contract),
        *_both("validate-release-filter", *every, *contract),
        _case("--json", "validate-release-filter", *every, "--contract", "missing.json", outcome=REFUSED),
    ]


def _reports(board: Board) -> list[Case]:
    contract, mapping = ("--contract", board.contract_path), ("--mapping", board.mapping_path)
    # Whether the real board is fine is not known here: both have to say the same.
    either = {"outcome": REFUSED}
    todo = board.ids("Todo")[0]
    return [
        *_both("release-rollup"),
        *(_case("--json", "validate", "--release-enforcement", mode.value, **_verdict(board, mode)) for mode in EnforcementMode),
        _case("--json", "migrate"), _case("migrate", "--ticket", todo), _case("--json", "reconcile-index"),
        _case("--json", "migrate", "--ticket", board.project.ids.format(99999), **either),
        *_both("release-migrate", *contract, *mapping),
        _case("--json", "release-migrate", *contract, "--mapping", "missing.json", **either),
        *_both("release-completeness", *contract, outcome=REFUSED, code=1),
        *_both("release-readiness-report", *contract, outcome=REFUSED, code=1),
        _case("--json", "release-readiness-report", *contract, *mapping, "--anchors-reviewed", outcome=REFUSED, code=1),
        _case("--json", "release-completeness", "--contract", "missing.json", **either),
    ]


def _verdict(board: Board, mode: EnforcementMode) -> dict:
    """``validate`` fails in the stricter modes when a ticket lacks the label."""
    axis = board.project.labels.required
    values = [[l for l in t["labels"] if l.startswith(f"{axis.name}:")] for t in board.tickets]
    fails = mode is not EnforcementMode.LEGACY_READ_NEW_WRITE and not all(values)
    fails |= mode is EnforcementMode.STRICT and any(axis.fallback_label in found for found in values)
    return {"outcome": REFUSED, "code": 1} if fails else {}


def _tools(board: Board, blocked: str, chunk: str, todo: list[str]) -> Tools:
    everything = {"include_archived": True, "limit": 100}
    axes = {name: [labels[0].split(":", 1)[1]] for name, labels in board.labels.items()}
    calls = [
        ("task_list", {}), ("task_list", {**everything, "detail": "ids"}), ("task_list", {"limit": 3, "detail": "full"}),
        *(("task_list", {**everything, name: values}) for name, values in axes.items()),
        ("task_search", {"term": "release"}), ("task_search", {"term": "release", "detail": "full", "limit": 5}),
        ("task_read", {"ticket_id": todo[0]}), ("task_next_number", {}), ("task_deps", {"ticket_id": blocked}),
        ("task_test_labels", {"ticket_id": todo[0]}), ("task_graph", {"ticket_id": blocked}),
        ("task_graph", {"roots": [blocked, todo[0]], "direction": "depends_on", "detail": "ids", "limit": 50}),
        ("task_chunk_members", {"ticket_id": chunk}), ("task_is_blocked", {"ticket_id": blocked}),
        ("task_release_rollup", {}), ("task_board", {}), ("task_validate", {}), ("task_check_branch", {"path": "."}),
    ]
    refused = [
        ("task_read", {"ticket_id": board.project.ids.format(99999)}), ("task_list", {"limit": 0}),
        ("task_list", {"cursor": "x"}), ("task_validate", {"release_enforcement": "x"}),
    ]
    return Tools(
        "MCP reads", [*((t, a, "answered") for t, a in calls), *((t, a, "refused") for t, a in refused)], tool_differs,
        writes=False,
    )


def tool_differs(tool: str, old: str) -> str:
    if tool != "task_check_branch":
        return old
    result = json.loads(old)
    result["content"][0]["text"] = result["content"][0]["text"].replace('"on_develop"', '"on_branch"')
    return json.dumps(result, sort_keys=True)
