"""The commands that both engines get, made from the project's settings and its board."""

from __future__ import annotations

import dataclasses
import json
import re
from collections.abc import Callable, Sequence

from sessionbay_tasks import index_file, ticket_file
from sessionbay_tasks.contract import PROOF
from sessionbay_tasks.model import Effort, Priority, Ticket, TicketStatus, TicketType
from sessionbay_tasks.settings import Project
from tests.compare_sides import Answer, Difference, Pair, Server

#: Tools that an engine from before them does not have. Everything else has to be the same.
NEW_TOOLS = frozenset({"task_publication", "task_restructure"})
CHANGED, REFUSED, ANSWERED = "changed", "refused", "answered"


@dataclasses.dataclass(frozen=True)
class Step:
    """One command with the outcome it must have. *differs* turns the old engine's answer into
    the one that is wanted now; *silent* compares only outcome and code."""

    args: tuple[str, ...]
    outcome: str = ANSWERED
    code: int | None = None
    differs: Callable[[Answer], Answer] | None = None
    silent: bool = False
    #: The exit code is a verdict that is not known here. Both have to give the same.
    any_verdict: bool = False
    #: Looks at the JSON answer's data: an own check beside the comparison.
    holds: Callable[[object], bool] | None = None

    def run(self, pair: Pair, before: dict) -> dict:
        old, new = pair.both(lambda side: side.run(self.args))
        what = " ".join(self.args)[:200]
        wanted = self.differs(old) if self.differs else old
        same = old.code == new.code if self.silent else wanted == new
        if not same:
            raise Difference(f"{what}\n--- old {wanted.code}\n{wanted.out[:1500]}{wanted.err[-1500:]}\n"
                             f"--- new {new.code}\n{new.out[:1500]}{new.err[-1500:]}")
        after = pair.same_state()
        outcome = CHANGED if after != before else REFUSED if new.code else ANSWERED
        if self.any_verdict and outcome != CHANGED:
            return after
        if self.code is not None and new.code == self.code and outcome != CHANGED:
            outcome = self.outcome  # a verdict that is told by the exit code
        if outcome != self.outcome or new.code != (self.code or 0) and self.outcome != REFUSED:
            raise Difference(f"{what}: {outcome} ({new.code}), not {self.outcome}\n{new.out[:800]}{new.err[-800:]}")
        if self.holds and not self.holds(json.loads(new.out)["data"]):
            raise Difference(f"{what}: both say the same and it is wrong\n{new.out[:3000]}")
        return after


@dataclasses.dataclass(frozen=True)
class Case:
    name: str
    steps: Sequence[Step]
    files: Callable[[Pair], dict[str, str | None]] | None = None
    prepare: Callable[[Pair], object] | None = None
    writes: bool = False

    def run(self, pair: Pair) -> int:
        if self.files:
            pair.prepare(self.files(pair))
        if self.prepare:
            self.prepare(pair)
        state = pair.same_state()
        for step in self.steps:
            state = step.run(pair, state)
        return len(self.steps)


@dataclasses.dataclass(frozen=True)
class Components:
    """Every spelling on the board and every alias, through both readers."""

    values: Sequence[str]
    name: str = "components"
    writes: bool = False

    def run(self, pair: Pair) -> int:
        old, new = pair.both(lambda side: side.run([], mode="components", stdin=json.dumps(self.values)))
        if old != new or old.code:
            wrong = [t for t in zip(self.values, json.loads(old.out), json.loads(new.out)) if t[1] != t[2]]
            raise Difference(f"{wrong[:20]} {old.err} {new.err}")
        return 1


@dataclasses.dataclass(frozen=True)
class Tools:
    """MCP calls: ``(tool, arguments, outcome)``. ``$n`` in an argument is the id made last."""

    name: str
    calls: Sequence[tuple[str, dict, str]]
    differs: Callable[[str, str], str]
    writes: bool = True

    def run(self, pair: Pair) -> int:
        servers = pair.both(Server)
        try:
            self._same_tools(*(server.ask("tools/list", {})["tools"] for server in servers))
            state, made = pair.same_state(), ""
            for tool, args, outcome in self.calls:
                args = json.loads(json.dumps(args).replace("$n", made))
                old, new = (server.call(tool, args) for server in servers)
                if self.differs(tool, old) != new:
                    raise Difference(f"{tool} {args}\n--- old\n{old[:2000]}\n--- new\n{new[:2000]}")
                answer = _answer_of(new)
                after = pair.same_state()
                found = CHANGED if after != state else ANSWERED if answer["ok"] else REFUSED
                if found != outcome:
                    raise Difference(f"{tool} {args}: {found}, not {outcome}: {new[:800]}")
                state = after
                if tool in ("task_create", "task_create_chunk") and answer["ok"]:
                    made = answer["data"]["id"]
        finally:
            for server in servers:
                server.close()
        return len(self.calls)

    @staticmethod
    def _same_tools(old: list[dict], new: list[dict]) -> None:
        def shape(value):
            """A tool without its descriptions."""
            if isinstance(value, dict):
                return {k: shape(v) for k, v in value.items() if not (k == "description" and isinstance(v, str))}
            return [shape(v) for v in value] if isinstance(value, list) else value

        before = {tool["name"] for tool in old}
        new = [tool for tool in new if tool["name"] in before or tool["name"] not in NEW_TOOLS]
        for one, other in zip(sorted(old, key=lambda t: t["name"]), sorted(new, key=lambda t: t["name"]), strict=True):
            if shape(one) != shape(other):
                raise Difference(f"tool {one['name']}\n--- old\n{shape(one)}\n--- new\n{shape(other)}")


def _answer_of(result: str) -> dict:
    """What a tool said. The MCP package itself refuses a wrong argument, in plain text."""
    text = json.loads(result)["content"][0]["text"]
    return json.loads(text) if text.startswith("{") else {"ok": False, "error": text}


def build(project: Project, pair: Pair) -> list:
    from tests.compare_reads import reads
    from tests.compare_writes import writes

    board = Board(project, pair)
    return [*writes(board), *reads(board)]


class Board:
    """What is on the board to be compared. It is read once, before any clone is changed."""

    def __init__(self, project: Project, pair: Pair) -> None:
        self.project, self.folder = project, project.files.folder
        clone = pair.old.clone
        self._texts = {
            str(path.relative_to(clone)): path.read_text(encoding="utf-8")
            for path in sorted((clone / self.folder).rglob("*")) if path.is_file()
        }
        self._texts |= {
            name: (clone / name).read_text(encoding="utf-8")
            for name in (str(project.labels.contract.relative_to(project.root)),
                         str(project.release.mapping.relative_to(project.root)))
        }
        answer = pair.old.run(["--json", "board-snapshot"])
        self.snapshot = json.loads(answer.out)["data"]
        self.tickets = self.snapshot["tickets"]
        contract = project.labels.contract
        #: From the old engine, as the settings may lack one.
        self.spellings = json.loads(pair.old.run([], mode="spellings").out)
        self.contract_path = str(contract.relative_to(project.root))
        self.contract = json.loads(self.text(self.contract_path))
        self.mapping_path = str(project.release.mapping.relative_to(project.root))
        #: ``axis:value`` of the first two values of each axis.
        self.labels = {
            axis.name: [f"{axis.name}:{value}" for value in (axis.values or self.contract[axis.contract_key])[:2]]
            for axis in project.labels.axes
        }
        self.required = self.labels[project.labels.required.name]

    def ids(self, status: str) -> list[str]:
        chunks = self.snapshot["chunk_members"]
        found = [t["id"] for t in self.tickets if t["status"] == status and t["id"] not in chunks and t["type"] != "Epic"]
        assert found, f"the board has no ticket in {status}"
        return found

    def path_of(self, ticket_id: str) -> str:
        return next(name for name in self._texts if f"/{ticket_id}-" in name)

    def text(self, name: str) -> str:
        return self._texts[name]

    def raw_components(self) -> list[str]:
        found = set()
        for text in self._texts.values():
            found.update(re.findall(r"(?m)^\|\s*Component\s*\|\s*(.*?)\s*\|\s*$", text))
        return sorted(found)

    # ------------------------------------------------------------------ a small board that is ready

    def ready(self, *, evidence: bool = True, done: bool = True, labelled: bool = True, mapped: bool = True) -> dict:
        """Files that make the whole board a few finished tickets, one condition at a time lost."""
        report, ids = self.project.release, self.project.ids
        subject, group = "one-subject", "one-group"
        tickets, fields = [], {}
        for number, anchor in enumerate(report.anchors, 1):
            labels = (f"{report.axis}:{report.target}", f"{report.subject}:{subject}", f"{report.role_axis}:{anchor.role}")
            ticket = Ticket(
                id=ids.format(number), title=f"The {anchor.role}", type=TicketType.TASK, priority=Priority.P1,
                status=TicketStatus.DONE, component="Testing", created="2026-01-01", updated="2026-01-02",
                depends_on=(), effort=Effort.S, related="None", body="", labels=labels,
            )
            if number == 1 and not done:
                ticket = dataclasses.replace(ticket, status=TicketStatus.TODO)
            if number == 1 and not labelled:
                ticket = dataclasses.replace(ticket, labels=labels[:1])
            text = ticket_file.render(ids, ticket)
            if anchor.counts_as == PROOF and evidence:
                text += "\n## Release Evidence\n\nShown in `README.md`.\n"
            tickets.append((ticket, text))
            fields[anchor.field] = [ticket.id]
        contract = {
            **self.contract, report.subjects: [subject], report.groups: [group],
            report.relation: {group: [subject]}, "coverage": [{report.subject: subject, **fields}],
        }
        files: dict[str, str | None] = {name: None for name in self._texts if name.startswith(f"{self.folder}/")}
        files |= {f"{self.folder}/{t.status.to_dir()}/{ticket_file.file_name(t)}": text for t, text in tickets}
        files[f"{self.folder}/{index_file.FILE_NAME}"] = index_file.render(
            self.project.files.index_title, [t for t, _text in tickets]
        )
        files["README.md"] = "evidence\n"
        files[self.contract_path] = json.dumps(contract)
        files[self.mapping_path] = json.dumps(
            {"version": 1, "tickets": {t.id: list(t.labels) for t, _text in tickets[0 if mapped else 1:]}}
        )
        return files
