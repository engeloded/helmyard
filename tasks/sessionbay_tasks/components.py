"""The canonical form of a ticket's component.

Reads, writes and filters all go through a project's :class:`ComponentRules`, so that no
reader has to repair the field. Commas separate components, except inside parentheses.

Without rules a component stays as it is written, and is compared without case.

With rules a component is a family, one word or name without a slash. An alias maps a
spelling to its family. Of ``Family / Detail`` only the family stays, and a detail in
parentheses is dropped. A project may name a *container*, a word that is no family of its
own: in ``container (api)`` the parentheses hold the family.
"""

from __future__ import annotations

import re
from collections.abc import Mapping
from dataclasses import dataclass, field

_PARENS_RE = re.compile(r"\(([^)]*)\)")
_SEP_RE = re.compile(r"[\s_.`-]+")


@dataclass(frozen=True)
class ComponentRules:
    #: False keeps components as written.
    families: bool = False
    #: Spelling, in the form of :func:`component_key`, to family.
    aliases: Mapping[str, str] = field(default_factory=dict)
    #: Words that a family without an alias shows in capitals.
    acronyms: frozenset[str] = frozenset()
    #: The word that is no family, and the family of a ticket that has nothing else.
    container: str = ""
    container_alone: str = ""

    def parts(self, value: str) -> tuple[str, ...]:
        """The components of a metadata field, each once, in their order."""
        raw_parts = _split_top_level_commas(value)
        if not self.families:
            return _as_written(raw_parts)
        single = len(raw_parts) == 1
        families = (self._family_of(part, container_counts=single) for part in raw_parts)
        return tuple(dict.fromkeys(family for family in families if family))

    def normalize(self, value: str) -> str:
        return ", ".join(self.parts(value))

    def matches(self, value: str, wanted: str) -> bool:
        wanted_parts = self._comparable(wanted)
        return not wanted_parts or bool(self._comparable(value) & wanted_parts)

    def _comparable(self, value: str) -> set[str]:
        parts = self.parts(value)
        return set(parts) if self.families else {part.casefold() for part in parts}

    def _family_of(self, part: str, *, container_counts: bool) -> str:
        """The family of one part: its text outside parentheses, or, when that is empty or
        only the container, the first component inside them."""
        stripped = part.strip()
        if not stripped:
            return ""
        base = _PARENS_RE.sub("", stripped).strip()
        base_key = component_key(base)
        if base_key and base_key != self.container:
            return self._family(base)
        for detail in _PARENS_RE.findall(stripped):
            family = self._family(_split_top_level_commas(detail)[0])
            if family:
                return family
        if base_key and container_counts:
            return self.container_alone
        return ""

    def _family(self, token: str) -> str:
        """The alias, else the first part of a slash compound in title case. The container
        is skipped, so ``container / api`` is the family of ``api``."""
        key = component_key(token)
        if not key or key == self.container:
            return ""
        if key in self.aliases:
            return self.aliases[key]
        segments = [segment.strip() for segment in key.split("/")]
        head = next((s for s in segments if s and s != self.container), "")
        return self.aliases.get(head) or self._title(head)

    def _title(self, text: str) -> str:
        return " ".join(
            word.upper() if word in self.acronyms else word.capitalize() for word in text.split()
        )


def component_key(value: str) -> str:
    """The form in which spellings of one component are equal."""
    text = value.strip().strip("`")
    text = text.replace("&", " and ").replace("+", " ").replace("/", " / ")
    text = _SEP_RE.sub(" ", text)
    text = re.sub(r"\s*/\s*", " / ", text)
    return re.sub(r"\s+", " ", text).strip().lower()


def _as_written(raw_parts: list[str]) -> tuple[str, ...]:
    kept: dict[str, str] = {}
    for part in raw_parts:
        text = " ".join(part.split())
        if text:
            kept.setdefault(text.casefold(), text)
    return tuple(kept.values())


def _split_top_level_commas(value: str) -> list[str]:
    """Split on commas outside parentheses; one inside belongs to the detail."""
    parts: list[str] = []
    depth = 0
    current: list[str] = []
    for ch in value:
        if ch == "," and depth == 0:
            parts.append("".join(current))
            current = []
            continue
        if ch == "(":
            depth += 1
        elif ch == ")":
            depth = max(0, depth - 1)
        current.append(ch)
    parts.append("".join(current))
    return parts
