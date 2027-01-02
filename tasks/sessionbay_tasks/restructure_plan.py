"""Reading the plan of a restructuring, strictly: what is not understood is refused and never
passed over, as there is no undo. What the operations mean is in :mod:`restructuring`."""

from __future__ import annotations

import dataclasses
import json
import re
import sys
from collections.abc import Callable, Mapping
from pathlib import Path
from typing import Any

from sessionbay_tasks.model import TERMINAL_STATUSES, Classification, Effort, Priority, TicketStatus, TicketType
from sessionbay_tasks.ticket_file import split_dependency_cell, split_list

CLOSE, KEEP, EPIC = "close", "keep", "epic"
_NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9_-]*")
#: The fields that are lists, which a change can also add to or remove from.
LISTS = ("labels", "allowed_models", "depends_on")


@dataclasses.dataclass(frozen=True)
class Merge:
    tickets: tuple[str, ...]
    into: str


@dataclasses.dataclass(frozen=True)
class Part:
    title: str
    name: str | None
    body: str | None
    depends_on: tuple[str, ...]
    #: None if nothing was said of members.
    members: tuple[str, ...] | None
    #: What the part does not take from the original.
    fields: Mapping[str, Any]


@dataclasses.dataclass(frozen=True)
class Split:
    ticket: str
    original: str
    parts: tuple[Part, ...]


@dataclasses.dataclass(frozen=True)
class Move:
    tickets: tuple[str, ...]
    #: None takes them only out.
    to: str | None
    source: str | None
    before: str | None


@dataclasses.dataclass(frozen=True)
class Change:
    tickets: tuple[str, ...]
    set: Mapping[str, Any]
    add: Mapping[str, tuple[str, ...]]
    remove: Mapping[str, tuple[str, ...]]
    #: What the caller saw in fields of ``set``. Another value by now keeps it from being written.
    was: Mapping[str, str] = dataclasses.field(default_factory=dict)


Operation = Merge | Split | Move | Change


@dataclasses.dataclass(frozen=True)
class Request:
    operations: tuple[Operation, ...]
    active: tuple[str, ...]
    #: The plan as it was given, for its digest.
    given: Mapping[str, Any]


def read_plan(given: object) -> Request:
    plan = _keys("the plan", given, needed=("operations",), others=("active",))
    operations = plan["operations"]
    if not isinstance(operations, list) or not operations:
        raise ValueError("the plan: operations has to be a list with at least one operation")
    return Request(
        tuple(_operation(f"operation {number}", one) for number, one in enumerate(operations, 1)),
        _texts("the plan: active", plan["active"], empty=True) if "active" in plan else (),
        plan,
    )


def _operation(where: str, given: object) -> Operation:
    kind = given.get("op") if isinstance(given, dict) else None
    if not isinstance(kind, str) or kind not in _READERS:
        raise ValueError(f"{where}: op has to be one of {', '.join(_READERS)}")
    return _READERS[kind](where, given)


def _merge(where: str, given: object) -> Merge:
    found = _keys(where, given, needed=("op", "tickets", "into"))
    return Merge(_texts(f"{where}: tickets", found["tickets"]), _text(f"{where}: into", found["into"]))


def _split(where: str, given: object) -> Split:
    found = _keys(where, given, needed=("op", "ticket", "original", "parts"))
    original = _one_of(f"{where}: original", found["original"], (CLOSE, KEEP, EPIC))
    parts = found["parts"]
    if not isinstance(parts, list) or not parts:
        raise ValueError(f"{where}: parts has to be a list with at least one part")
    if original == CLOSE and len(parts) < 2:
        raise ValueError(f"{where}: with original {CLOSE} there have to be at least two parts")
    return Split(
        _text(f"{where}: ticket", found["ticket"]), original,
        tuple(_part(f"{where}, part {number}", part) for number, part in enumerate(parts, 1)),
    )


_OF_A_PART = ("type", "priority", "component", "effort", "classification", "labels", "allowed_models")


def _part(where: str, given: object) -> Part:
    found = _keys(
        where, given, needed=("title",), others=("name", "body", "depends_on", "members", *_OF_A_PART)
    )
    name = _text(f"{where}: name", found["name"]) if "name" in found else None
    if name is not None and not _NAME.fullmatch(name):
        raise ValueError(f"{where}: name can have letters, digits, - and _, and {name!r} has others")
    return Part(
        title=_text(f"{where}: title", found["title"]), name=name,
        body=_text(f"{where}: body", found["body"]) if "body" in found else None,
        depends_on=_entries(f"{where}: depends_on", found.get("depends_on", []), empty=True),
        members=_texts(f"{where}: members", found["members"]) if "members" in found else None,
        fields={key: _FIELDS[key](f"{where}: {key}", found[key]) for key in _OF_A_PART if key in found},
    )


def _move(where: str, given: object) -> Move:
    found = _keys(where, given, needed=("op", "tickets", "to"), others=("from", "before"))
    to = _text(f"{where}: to", found["to"]) if found["to"] is not None else None
    if to is None and "before" in found:
        raise ValueError(f"{where}: before needs an Epic in to")
    return Move(
        _texts(f"{where}: tickets", found["tickets"]), to,
        _text(f"{where}: from", found["from"]) if "from" in found else None,
        _text(f"{where}: before", found["before"]) if "before" in found else None,
    )


def _change(where: str, given: object) -> Change:
    found = _keys(where, given, needed=("op", "tickets"), others=("set", "add", "remove", "was"))
    tickets = _texts(f"{where}: tickets", found["tickets"])
    said = [key for key in ("set", "add", "remove") if key in found]
    if not said:
        raise ValueError(f"{where}: it changes nothing. Give set, add or remove")
    values: dict[str, dict[str, Any]] = {"set": {}, "add": {}, "remove": {}}
    for key in said:
        inner = _keys(f"{where}: {key}", found[key], others=tuple(_FIELDS) if key == "set" else LISTS)
        if not inner:
            raise ValueError(f"{where}: {key} is empty")
        for name, value in inner.items():
            read = _FIELDS[name] if key == "set" else _entries
            values[key][name] = read(f"{where}: {key}: {name}", value)
    if twice := sorted(set(values["set"]) & (set(values["add"]) | set(values["remove"]))):
        raise ValueError(f"{where}: {twice[0]} is in set, so it cannot be in add or remove")
    for name in ("title", "body"):
        if name in values["set"] and len(tickets) > 1:
            raise ValueError(f"{where}: {name} can be set for one ticket only")
    return Change(tickets, values["set"], values["add"], values["remove"], _was(where, found, values["set"]))


def _was(where: str, given: Mapping[str, Any], values: Mapping[str, Any]) -> dict[str, str]:
    single = tuple(name for name in _FIELDS if name not in LISTS)
    found = _keys(f"{where}: was", given.get("was", {}), others=single)
    for name, value in found.items():
        if name not in values:
            raise ValueError(f"{where}: was: {name} is not in set")
        if not isinstance(value, str):
            raise ValueError(f"{where}: was: {name}: has to be a text")
    return found


_READERS: dict[str, Callable[[str, object], Operation]] = {
    "merge": _merge, "split": _split, "move": _move, "change": _change,
}


# ---------------------------------------------------------------------- values


def _keys(where: str, given: object, *, needed: tuple[str, ...] = (), others: tuple[str, ...] = ()) -> dict[str, Any]:
    if not isinstance(given, dict):
        raise ValueError(f"{where}: has to be an object")
    for key in given:
        if key not in needed and key not in others:
            raise ValueError(f"{where}: unknown key {key!r}. Known are {', '.join((*needed, *others))}")
    for key in needed:
        if key not in given:
            raise ValueError(f"{where}: {key} is missing")
    return given


def _text(where: str, value: object) -> str:
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{where}: has to be a text that is not empty")
    try:
        value.encode("utf-8")
    except UnicodeEncodeError:
        raise ValueError(f"{where}: has half a character, which no file can hold") from None
    return value


def _texts(where: str, value: object, *, empty: bool = False) -> tuple[str, ...]:
    if not isinstance(value, list) or not value and not empty:
        raise ValueError(f"{where}: has to be a list" + ("" if empty else " that is not empty"))
    found = tuple(_text(where, entry) for entry in value)
    if len(set(found)) != len(found):
        raise ValueError(f"{where}: an entry is there twice")
    return found


def _entries(where: str, value: object, *, empty: bool = False) -> tuple[str, ...]:
    """The entries of a list that a cell of the ticket's table holds, with commas between them. Only the note of a
    dependency can have some of its own."""
    found = _texts(where, value, empty=empty)
    split = split_dependency_cell if where.endswith(": depends_on") else split_list
    for entry in found:
        if split(entry) != (entry,) or len(entry.splitlines()) != 1:
            raise ValueError(
                f"{where}: {entry!r} is not one entry. Give each on its own, without commas, line breaks and blanks around it"
            )
    return found


def _one_of(where: str, value: object, known: tuple[str, ...]) -> str:
    if not isinstance(value, str) or value not in known:
        raise ValueError(f"{where}: has to be one of {', '.join(known)}")
    return value


def _word(kind) -> Callable[[str, object], Any]:
    return lambda where, value: kind(_one_of(where, value, tuple(word.value for word in kind)))


#: What can be set, and how each value is read. A list may be set to an empty one.
_FIELDS: dict[str, Callable[[str, object], Any]] = {
    "status": _word(TicketStatus), "priority": _word(Priority), "type": _word(TicketType),
    "effort": _word(Effort), "classification": _word(Classification),
    "component": _text, "related": _text, "title": _text, "body": _text,
    **{name: lambda where, value: _entries(where, value, empty=True) for name in LISTS},
}


_OF_A_NEW = ("status", "body", "related", "depends_on", "classification", "labels", "allowed_models")


def read_new(given: object) -> dict[str, Any]:
    """The fields of a new ticket, as strictly as those of a change."""
    where = "the ticket"
    found = _keys(where, given, needed=("title", "type", "priority", "component", "effort"), others=_OF_A_NEW)
    values = {name: _FIELDS[name](f"{where}: {name}", value) for name, value in found.items()}
    if values.get("status") in TERMINAL_STATUSES:
        raise ValueError(f"{where}: status: a new ticket is not finished yet")
    return values


def from_file(name: str) -> Any:
    """The JSON of a plan or a new ticket from a file, or with ``-`` from standard input."""
    text = sys.stdin.read() if name == "-" else Path(name).read_text(encoding="utf-8")
    return json.loads(text, object_pairs_hook=_no_key_twice)


def _no_key_twice(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    found = dict(pairs)
    if len(found) != len(pairs):
        raise ValueError("an object has a key twice: " + ", ".join(key for key, _value in pairs))
    return found
