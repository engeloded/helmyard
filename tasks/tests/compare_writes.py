"""Every command that writes, each from a committed state of its own, and every refusal."""

from __future__ import annotations

import dataclasses
import json
import re

from tests.compare_cases import CHANGED, REFUSED, Board, Case, Step, Tools
from tests.compare_reads import on_branch, tool_differs
from tests.compare_sides import Answer, git


def _write(name: str, *steps: Step, **case) -> Case:
    return Case(f"write {name}", steps, writes=True, **case)


def _does(*args: str) -> Step:
    return Step(("--json", *args), CHANGED)


def _refuses(*args: str, **step) -> Step:
    return Step(("--json", *args), REFUSED, **step)


def writes(board: Board) -> list:
    return [*_creates(board), *_updates(board), *_moves(board), *_chunks(board), *_git_states(board),
            *_repairs(board), *_readiness(board), _tools(board)]


def _new(board: Board, title: str, *more: str, labels: str | None = None) -> tuple[str, ...]:
    return ("create", "--title", title, "--type", "Task", "--priority", "P2", "--component", "ui", "--effort", "S",
            "--labels", labels if labels is not None else board.required[0], *more)


def _creates(board: Board) -> list[Case]:
    axis, todo = board.project.labels.required, board.ids("Todo")
    every = ",".join([values[0].upper() for values in board.labels.values()] + ["own label"])
    too_long = "word " * ((board.project.files.max_ticket_bytes or 0) // 5 + 10)
    unknown = board.project.ids.format(99999)
    contract_axis = board.project.labels.contract_axes[0].name
    refused = {
        "no label": _new(board, "x", labels=""),
        "two labels": _new(board, "x", labels=",".join(board.required)),
        "the fallback": _new(board, "x", labels=axis.fallback_label),
        "an unknown value": _new(board, "x", labels=f"{axis.name}:nine"),
        "an unknown contract value": _new(board, "x", labels=f"{board.required[0]},{contract_axis}:nine"),
    }
    # These are taken today, and stay so: this drop changes no rule.
    taken = {
        "an unknown dependency": _new(board, "x", "--depends-on", unknown),
        "a dependency that is no id": _new(board, "x", "--depends-on", "x"),
        "a long text": _new(board, "x", "--body", too_long),
        "an empty title": _new(board, " "),
        "no component": ("create", "--title", "x", "--type", "Task", "--priority", "P2", "--component", " ",
                         "--effort", "S", "--labels", board.required[0]),
    }
    return [
        _write("create", _does(*_new(board, "A first | with a pipe & `code`: ünï")), _does(*_new(board, "A second"))),
        _write("create in text", Step(_new(board, "For people"), CHANGED)),
        _write("create with all", _does(*_new(
            board, "All of it", "--depends-on", f"{todo[0]},{todo[1]}", "--related", "a, b", "--body",
            "Text\n\n# Heading\n\n| a | b |\n|---|---|\n| 1 | 2 |\n", "--classification", "tech_debt",
            "--allowed-models", "one, two", "--status", "In Progress", labels=every,
        ))),
        _write("create parked", _does(*_new(board, "Parked", "--status", "Future"))),
        _write("create without a commit", _does(*_new(board, "Open", "--no-commit")),
               _refuses(*_new(board, "Next"))),
        *(_write(f"create refused: {name}", _refuses(*args)) for name, args in refused.items()),
        *(_write(f"create with {name}", _does(*args), Step(("--json", "validate"), code=None, any_verdict=True))
          for name, args in taken.items()),
        # Until the project names a command, no name of a test can be checked.
        *([_write("create with a test label", _refuses(
            *_new(board, "x", labels=f"{board.required[0]},{board.project.test_labels.axis}:none"), silent=True,
        ))] if board.project.test_labels else []),
    ]


def _updates(board: Board) -> list[Case]:
    one, two, three = board.ids("Todo")[:3]
    done = board.ids("Done")[0]
    unknown = board.project.ids.format(99999)
    every = ",".join(values[1] for values in board.labels.values())
    return [
        _write("update fields", _does("update", one, "--priority", "P0"), _does("update", one, "--priority", "P3"),
               _does("update", one, "--component", "testing (x), ui"), _does("update", one, "--classification", "tech_debt"),
               _does("update", one, "--labels", every), _does("update", one, "--allowed-models", "one,two"),
               _does("update", one, "--allowed-models", "")),
        _write("update in text and in one", Step(
            ("update", one, "--priority", "P0", "--status", "In Progress", "--body", "New text."), CHANGED)),
        _write("update body", _does("update", one, "--body", "Short."),
               _does("update", one, "--body", "## Description\n\nA | B\n\n```\n# no heading\n```\n")),
        _write("update dependencies", _does("update", one, "--depends-on", f"{two}, {three}"),
               _refuses("update", two, "--depends-on", one), _does("update", one, "--depends-on", ""),
               _refuses("update", one, "--depends-on", one), _refuses("update", one, "--depends-on", unknown),
               _refuses("update", one, "--depends-on", f"{two},,"), _refuses("update", one, "--depends-on", f"{two},{two}")),
        _write("update refused", _refuses("update", unknown, "--priority", "P1", code=2),
               _refuses("update", done, "--status", "Todo"), _refuses("update", one, "--labels", ""),
               _refuses("update", one, "--labels", board.project.labels.required.fallback_label),
               _refuses("update", one, "--labels", ",".join(board.required))),
        _write("update without a commit", _does("update", one, "--priority", "P0", "--no-commit"),
               _refuses("update", two, "--priority", "P0")),
    ]


def _moves(board: Board) -> list[Case]:
    one, two = board.ids("Todo")[:2]
    done, rejected = board.ids("Done")[0], board.ids("Rejected")[0]
    unknown = board.project.ids.format(99999)
    return [
        _write("a life", _does("update", one, "--status", "In Progress"), _does("archive", one), _does("reopen", one),
               _does("update", one, "--status", "Future"), _does("update", one, "--status", "Todo"), _does("reject", one)),
        _write("moves in text", Step(("update", two, "--status", "In Progress"), CHANGED), Step(("archive", two), CHANGED),
               Step(("reopen", two), CHANGED), Step(("reject", two), CHANGED)),
        *(_write(f"{what} without a commit", _does(what, ticket, "--no-commit"))
          for what, ticket in (("reopen", done), ("reject", two))),
        _write("moves refused", _refuses("archive", done), _refuses("reject", done), _refuses("reopen", one),
               _refuses("reopen", rejected), *(_refuses(what, unknown, code=2) for what in ("archive", "reject", "reopen"))),
    ]


def _chunks(board: Board) -> list[Case]:
    one, two, three = board.ids("Todo")[:3]
    chunk = next(iter(board.snapshot["chunk_members"]))
    unknown = board.project.ids.format(99999)
    label = ("--component", "ui", "--labels", board.required[0])
    epic = board.project.ids.format(max(int(t["id"].split("-")[1]) for t in board.tickets) + 1)
    return [
        _write("a chunk", _does("chunk-create", "--members", f"{one}, {two.lower()}", "--title", "All", *label),
               _does("chunk-attach-members", epic, "--members", three), Step(("chunk-members", epic),)),
        _write("chunks without a commit", _does(
            "chunk-create", "--members", one, "--title", "All", "--priority", "P0", "--effort", "S", "--related", "x",
            "--classification", "tech_debt", "--allowed-models", "one", *label, "--no-commit")),
        _write("a chunk in text", Step(("chunk-create", "--members", one, "--title", "All", *label), CHANGED),
               Step(("chunk-attach-members", epic, "--members", two, "--no-commit"), CHANGED)),
        _write("chunks refused", _refuses("chunk-create", "--members", unknown, "--title", "All", *label, code=2),
               _refuses("chunk-create", "--members", "", "--title", "All", *label),
               _refuses("chunk-attach-members", one, "--members", two), _refuses("chunk-attach-members", chunk, "--members", unknown, code=2),
               _refuses("chunk-attach-members", unknown, "--members", one, code=2)),
    ]


def _git_states(board: Board) -> list[Case]:
    index = f"{board.folder}/INDEX.md"

    def on_all(*args):
        return lambda pair: pair.both(lambda side: git(side.clone, *args))

    def write_on_all(name, content):
        return lambda pair: pair.both(lambda side: (side.clone / name).write_text(content(side)))

    create = _new(board, "Not now")
    return [
        _write("on another branch", _refuses(*create, differs=_branch_words), Step(
            ("--json", "check-branch"), REFUSED, code=3, differs=_off_branch,
        ), Step(("--json", "next-number"),), prepare=on_all("checkout", "--quiet", "-b", "other")),
        _write("beside an untracked file", _refuses(*create), prepare=write_on_all("new.txt", lambda _side: "x")),
        _write("beside a changed index", _refuses(*create), Step(("--json", "board"),),
               prepare=write_on_all(index, lambda side: (side.clone / index).read_text() + "\n")),
        _write("in a merge", _refuses(*create),
               prepare=write_on_all(".git/MERGE_HEAD", lambda side: git(side.clone, "rev-parse", "HEAD"))),
    ]


def _branch_words(answer: Answer) -> Answer:
    """The message points to no document of the project."""
    return dataclasses.replace(answer, out=re.sub(r" \(see [^)]*\)", "", answer.out))


def _off_branch(answer: Answer) -> Answer:
    from sessionbay_tasks.branch import off_branch_message

    data = json.loads(on_branch(answer).out)
    data["data"]["message"] = off_branch_message("other", re.search(r"allowed on (\S+)", data["data"]["message"])[1])
    return dataclasses.replace(answer, out=json.dumps(data, indent=2) + "\n")


def _repairs(board: Board) -> list[Case]:
    one, two = board.ids("Todo")[:2]
    done = board.ids("Done")[0]
    index = f"{board.folder}/INDEX.md"
    contract, mapping = ("--contract", board.contract_path), ("--mapping", board.mapping_path)

    def without_labels(_pair):
        return {board.path_of(t): re.sub(r"(?m)^\| Labels .*\n", "", board.text(board.path_of(t))) for t in (one, two)}

    def bad_table(_pair):
        path = board.path_of(one)
        changed = re.sub(r"(?m)^(\| Status\s*\| Todo)", r"\1 (legacy)", board.text(path))
        assert changed != board.text(path)
        return {path: changed}

    def without_row(_pair):
        return {index: "".join(l for l in board.text(index).splitlines(True) if f"[{done}]" not in l)}

    def new_mapping(_pair):
        files = without_labels(_pair)
        path, axis = board.path_of(one), board.project.labels.axes[-1].name
        # A label that is only an axis's name goes, another stays.
        files[path] = re.sub(r"(?m)^(\| Priority .*\n)", rf"\1| Labels | {axis}, own label |\n", files[path], count=1)
        assert "own label" in files[path]
        raw = json.loads(board.text(board.mapping_path))
        raw["tickets"][one] = [values[0] for values in board.labels.values()]
        raw["tickets"].pop(two, None)
        return {**files, board.mapping_path: json.dumps(raw)}

    def bare_label(_pair):
        path = board.path_of(one)
        raw = json.loads(board.text(board.mapping_path))
        raw["tickets"].pop(one, None)
        text = re.sub(r"(?m)^\| Labels .*\n", "", board.text(path))
        row = f"| Labels | {board.project.labels.required.name}, own label |"
        return {path: re.sub(r"(?m)^(\| Priority .*\n)", rf"\1{row}\n", text, count=1),
                board.mapping_path: json.dumps(raw)}

    return [
        _write("migrate one", Step(("--json", "migrate", "--ticket", one)), _does("migrate", "--ticket", one, "--apply"),
               Step(("--json", "read", one)), files=bad_table),
        _write("migrate all", _does("migrate", "--apply"), Step(("--json", "migrate", "--apply")), files=bad_table),
        _write("migrate without a commit", Step(("migrate", "--apply", "--no-commit"), CHANGED), files=bad_table),
        _write("repair the index",
               Step(("--json", "reconcile-index"), holds=lambda data: data["rows_added"] == [done]),
               Step(("--json", "reconcile-index", "--apply"), CHANGED, holds=lambda data: data["rows_added"] == [done]),
               Step(("--json", "reconcile-index", "--apply")), files=without_row),
        _write("repair the index without a commit", Step(("reconcile-index", "--apply", "--no-commit"), CHANGED),
               files=without_row),
        _write("migrate labels", Step(("--json", "release-migrate", *contract, *mapping)),
               _does("release-migrate", *contract, *mapping, "--apply"), Step(("--json", "read", one), holds=lambda t: "own label" in t["labels"]),
               Step(("--json", "read", two), holds=lambda t: board.project.labels.required.fallback_label in t["labels"]),
               Step(("--json", "release-rollup")), files=new_mapping),
        _write("migrate labels without a commit", Step(
            ("release-migrate", *contract, *mapping, "--apply", "--no-commit"), CHANGED), files=new_mapping),
        # Such a label is not taken for a missing one, so both stop.
        _write("migrate labels with only the axis's name", _refuses(
            "release-migrate", *contract, *mapping, "--apply"), files=bare_label),
        _write("an old ticket without labels", _does("update", one, "--priority", "P0"),
               Step(("--json", "validate", "--release-enforcement", "strict"), REFUSED, code=1), files=without_labels),
    ]


def _readiness(board: Board) -> list[Case]:
    key = board.project.release.ready_key
    report = ("--json", "release-readiness-report", "--contract", board.contract_path)

    def says(wanted):
        return lambda data: data[key] is wanted

    def unready(*more):
        return Step((*report, *more), REFUSED, code=1, holds=says(False))

    ready = Step((*report, "--anchors-reviewed"), holds=says(True))
    complete = ("--json", "release-completeness", "--contract", board.contract_path)
    return [
        _write("report: ready, or not reviewed", ready, unready(), Step(complete),
               Step(report[1:] + ("--anchors-reviewed",)), files=lambda _pair: board.ready()),
        *(_write(f"report: not {lost}", unready("--anchors-reviewed"), *steps,
                 files=lambda _pair, lost=lost: board.ready(**{lost: False}))
          for lost, steps in {
              "evidence": [Step(complete, REFUSED, code=1)], "done": [Step(complete, REFUSED, code=1)],
              "labelled": [Step(complete, REFUSED, code=1)], "mapped": [Step(complete)],
          }.items()),
    ]


def _tools(board: Board) -> Tools:
    one, two = board.ids("Todo")[:2]
    new = {"title": "Over MCP", "type": "Bug", "priority": "P1", "component": "ui", "effort": "S",
           "labels": [values[0] for values in board.labels.values()]}
    return Tools("MCP writes", [
        ("task_create", {**new, "depends_on": [one], "allowed_models": ["one"]}, "changed"),
        ("task_read", {"ticket_id": "$n"}, "answered"),
        ("task_update", {"ticket_id": "$n", "status": "In Progress", "body": "Text", "depends_on": []}, "changed"),
        ("task_archive", {"ticket_id": "$n"}, "changed"), ("task_archive", {"ticket_id": "$n"}, "refused"),
        ("task_create_chunk", {"members": [one], "title": "All", "component": "ui", "labels": [board.required[0]]}, "changed"),
        ("task_attach_chunk_members", {"epic_id": "$n", "members": [two]}, "changed"),
        ("task_chunk_members", {"ticket_id": "$n"}, "answered"),
        ("task_reject", {"ticket_id": "$n"}, "changed"),
        ("task_create", {**new, "labels": []}, "refused"), ("task_create", {**new, "effort": "XL"}, "refused"),
        ("task_create", {**new, "commit": False}, "changed"), ("task_update", {"ticket_id": one, "priority": "P0"}, "refused"),
    ], tool_differs)
