"""Test labels: ``<axis>:<domain>`` and ``<axis>:<domain>:<component>``.

A project may let its tickets name the tests that matter to them. Which names exist only the
project knows, so its settings name a command that prints them. The engine never reads the
project's test files.
"""

from __future__ import annotations

import dataclasses
import json
import subprocess
from collections.abc import Iterable, Mapping
from pathlib import Path

from sessionbay_tasks.errors import CatalogError
from sessionbay_tasks.labels import normal

#: Seconds that the project's command may take.
TIMEOUT = 60


@dataclasses.dataclass(frozen=True)
class TestLabelRule:
    """The axis of the test labels. Without a command its labels cannot be checked, and are
    refused."""

    __test__ = False

    axis: str
    command: tuple[str, ...] = ()

    def atom(self, label: str) -> str | None:
        """What a test label names, None for any other label."""
        axis, separator, atom = label.partition(":")
        return atom.strip() if separator and normal(axis) == self.axis else None

    def atoms(self, labels: Iterable[str]) -> tuple[str, ...]:
        return tuple(atom for label in labels if (atom := self.atom(label)) is not None)

    def errors(self, labels: Iterable[str], catalog: TestCatalog | None) -> list[str]:
        """An unknown name is always an error, so that the labels cannot drift away from the
        project's tests unseen. The same holds when there is no catalog to ask."""
        errors: list[str] = []
        for label in labels:
            atom = self.atom(label)
            if atom is None:
                continue
            if catalog is None:
                errors.append(
                    f"test label {label!r} declared but no test-label catalog is "
                    "configured for this backend"
                )
            elif not catalog.has(atom):
                errors.append(f"unknown test label {label!r}: {catalog.explain(atom, self.axis)}")
        return errors


def split_atom(atom: str) -> tuple[str, str | None]:
    domain, separator, component = atom.partition(":")
    return domain, component if separator else None


@dataclasses.dataclass(frozen=True)
class TestCatalog:
    """The names a test label may have. A component belongs to its domains: ``b`` can be
    right for one and mean nothing for another, where the label would select no test."""

    __test__ = False

    domains: frozenset[str]
    components: Mapping[str, frozenset[str]] = dataclasses.field(default_factory=dict)

    def has(self, atom: str) -> bool:
        domain, component = split_atom(atom)
        if component is None:
            return domain in self.domains
        return bool(component) and component in self.components.get(domain, frozenset())

    def explain(self, atom: str, axis: str) -> str:
        """Why the atom is wrong. A component that belongs to another domain is no typo, so
        the message says how to write it."""
        domain, component = split_atom(atom)
        wanted = atom if component is None else component
        owners = sorted(d for d, found in self.components.items() if wanted in found)
        if not owners:
            return f"{atom!r} is not a marker in the test-label catalog"
        written_as = ", ".join(f"{axis}:{owner}:{wanted}" for owner in owners)
        if component is None:
            return (
                f"{atom!r} is a component, not a domain — a ticket label "
                f"selects one domain, so write it as {written_as}"
            )
        return (
            f"{component!r} is a component of {', '.join(owners)}, not of "
            f"{domain!r} — no real test carries both marks, so write it as {written_as}"
        )


def _ask(command: tuple[str, ...], args: tuple[str, ...], root: Path) -> dict[str, object]:
    try:
        done = subprocess.run(
            [*command, *args], cwd=root, stdin=subprocess.DEVNULL,
            capture_output=True, text=True, timeout=TIMEOUT,
        )
    except (OSError, UnicodeError) as exc:
        raise CatalogError(f"cannot run {command[0]}: {exc}") from exc
    except subprocess.TimeoutExpired as exc:
        raise CatalogError(f"{command[0]} {args[0]} took longer than {TIMEOUT} seconds") from exc
    if done.returncode != 0:
        detail = done.stderr.strip() or done.stdout.strip() or "no message"
        raise CatalogError(f"{command[0]} {args[0]} failed ({done.returncode}): {detail}")
    try:
        answer = json.loads(done.stdout)
    except json.JSONDecodeError as exc:
        raise CatalogError(f"{command[0]} {args[0]} did not print JSON: {exc.msg}") from exc
    if not isinstance(answer, dict):
        raise CatalogError(f"{command[0]} {args[0]} did not print a JSON object")
    return answer


def _names(value: object, what: str) -> frozenset[str]:
    if not isinstance(value, list) or any(not isinstance(v, str) or not v or ":" in v for v in value):
        raise CatalogError(f"the catalog's {what} must be a list of names")
    return frozenset(value)


def read_catalog(rule: TestLabelRule, root: Path) -> TestCatalog:
    """Run ``COMMAND catalog``."""
    answer = _ask(rule.command, ("catalog",), root)
    components = answer.get("components", {})
    if not isinstance(components, dict):
        raise CatalogError("the catalog's components must be an object")
    return TestCatalog(
        _names(answer.get("domains"), "domains"),
        {domain: _names(found, f"components of {domain!r}") for domain, found in components.items()},
    )


def read_expression(rule: TestLabelRule, root: Path, atoms: Iterable[str]) -> str:
    """Run ``COMMAND expression ATOM...``: what to give the test runner."""
    expression = _ask(rule.command, ("expression", *atoms), root).get("expression")
    if not isinstance(expression, str) or not expression.strip():
        raise CatalogError("the command gave no expression")
    return expression
