"""Label axes: the labels of the form ``axis:value`` that a project gives a meaning.

A ticket's labels are free text. A project's settings may name axes among them, each with
the values it allows: a list in the settings, or one in the project's contract file. One
axis may be required, so that each ticket has exactly one of its labels. All other labels
stay free.
"""

from __future__ import annotations

import dataclasses
from collections.abc import Iterable, Mapping, Sequence
from enum import Enum
from pathlib import Path


class EnforcementMode(str, Enum):
    """How strict validation is with a ticket that lacks its required label."""

    LEGACY_READ_NEW_WRITE = "legacy-read-new-write"
    TRANSITIONAL = "transitional"
    STRICT = "strict"


class InvalidLabelFilter(ValueError):
    """A caller's filter names a value that its axis does not have.

    A contract that cannot be read stays a plain ``ValueError``, so that callers can tell
    a wrong filter from a board that cannot answer.
    """


def normal(value: str) -> str:
    """The form in which spellings of an axis or a value are equal."""
    return value.strip().casefold().replace("_", "-").replace(" ", "-")


@dataclasses.dataclass(frozen=True)
class LabelAxis:
    """One axis. Its values are either ``values`` or the contract's list ``contract_key``."""

    name: str
    values: tuple[str, ...] = ()
    contract_key: str = ""
    required: bool = False
    #: A value that only the label migration writes, for tickets nobody has sorted yet.
    fallback: str = ""

    @property
    def known(self) -> tuple[str, ...]:
        """The values that may be read, the fallback last."""
        return self.values + ((self.fallback,) if self.fallback else ())

    @property
    def fallback_label(self) -> str:
        return f"{self.name}:{self.fallback}" if self.fallback else ""


@dataclasses.dataclass(frozen=True)
class Vocabulary:
    """The values that a contract file gives its axes, by the axis's name."""

    version: int
    values: Mapping[str, frozenset[str]]

    @classmethod
    def from_contract(cls, raw: Mapping[str, object], rules: LabelRules) -> Vocabulary:
        version = raw.get("version")
        if not isinstance(version, int) or isinstance(version, bool) or version < 1:
            raise ValueError("release taxonomy version must be a positive integer")
        return cls(
            version,
            {axis.name: _contract_values(raw, axis.contract_key) for axis in rules.contract_axes},
        )

    def normalized_label(self, label: str) -> str:
        axis, separator, value = label.partition(":")
        axis, value = normal(axis), normal(value)
        if separator == "" or axis not in self.values or not value:
            raise ValueError(f"not a taxonomy label: {label!r}")
        if value not in self.values[axis]:
            raise ValueError(f"unsupported {axis} taxonomy value {value!r}")
        return f"{axis}:{value}"

    def errors(self, labels: Iterable[str]) -> list[str]:
        errors: list[str] = []
        for label in labels:
            axis, separator, _value = label.partition(":")
            if separator and normal(axis) in self.values:
                try:
                    self.normalized_label(label)
                except ValueError as exc:
                    errors.append(str(exc))
        return errors


def _contract_values(raw: Mapping[str, object], key: str) -> frozenset[str]:
    values = raw.get(key, ())
    if not isinstance(values, Sequence) or isinstance(values, (str, bytes)):
        raise ValueError(f"release taxonomy {key} must be a list")
    found = frozenset(normal(v) for v in values if isinstance(v, str) and v.strip())
    if len(found) != len(values):
        raise ValueError(f"release taxonomy {key} contains blank, duplicate, or non-string values")
    return found


@dataclasses.dataclass(frozen=True)
class LabelFilter:
    """Labels to filter by: any of the values of one axis, and every axis that has some."""

    wanted: tuple[tuple[str, tuple[str, ...]], ...] = ()

    def __bool__(self) -> bool:
        return any(values for _axis, values in self.wanted)

    def matches(self, labels: Iterable[str]) -> bool:
        actual: set[str] = set()
        for label in labels:
            axis, separator, value = label.partition(":")
            actual.add(f"{normal(axis)}:{normal(value)}" if separator else normal(label))
        return all(
            not values or any(f"{axis}:{value}" in actual for value in values)
            for axis, values in self.wanted
        )

    def as_dict(self) -> dict[str, list[str]]:
        return {axis: list(values) for axis, values in self.wanted}


@dataclasses.dataclass(frozen=True)
class LabelRules:
    """All axes of a project, and the file that lists the values of some of them."""

    axes: tuple[LabelAxis, ...] = ()
    contract: Path | None = None

    @property
    def required(self) -> LabelAxis | None:
        return next((axis for axis in self.axes if axis.required), None)

    @property
    def contract_axes(self) -> tuple[LabelAxis, ...]:
        return tuple(axis for axis in self.axes if axis.contract_key)

    def axis(self, name: str) -> LabelAxis | None:
        return next((axis for axis in self.axes if axis.name == normal(name)), None)

    def axis_of(self, label: str) -> LabelAxis | None:
        name, separator, _value = label.partition(":")
        return self.axis(name) if separator else None

    def free(self, labels: Iterable[str]) -> tuple[str, ...]:
        """The labels that belong to no axis. One that is only an axis's name, without a
        value, does belong to it."""
        return tuple(label for label in labels if self.axis(label.partition(":")[0]) is None)

    def needs_contract(self, labels: Iterable[str]) -> bool:
        """True when a label's value can only be checked with the contract."""
        return any((axis := self.axis_of(label)) is not None and axis.contract_key for label in labels)

    def errors(
        self,
        labels: Iterable[str],
        mode: EnforcementMode,
        vocabulary: Vocabulary | None = None,
    ) -> tuple[list[str], list[str]]:
        """``(errors, warnings)`` of a ticket that exists.

        A ticket that lacks its required label is a warning, and an error in the stricter
        modes. All else that is wrong is always an error. Values from the contract are
        checked only with a *vocabulary*.
        """
        labels = tuple(labels)
        required = self.required
        found: list[str] = []
        errors: list[str] = []
        for label in labels:
            axis = self.axis_of(label)
            if axis is None or axis.contract_key:
                continue
            value = normal(label.partition(":")[2])
            if value not in axis.known:
                errors.append(f"unsupported {axis.name} label {label!r}")
            elif axis is required:
                found.append(value)
        warnings: list[str] = []
        if required is not None:
            _check_required(required, found, mode, errors, warnings)
        if vocabulary is not None:
            errors.extend(vocabulary.errors(labels))
        return errors, warnings

    def write_errors(
        self,
        labels: Iterable[str],
        vocabulary: Vocabulary | None = None,
        *,
        allow_fallback: bool = False,
    ) -> list[str]:
        """What keeps a new ticket, or a replaced label set, from being written. Only the
        label migration may write the fallback."""
        labels = tuple(labels)
        errors, missing = self.errors(labels, EnforcementMode.LEGACY_READ_NEW_WRITE, vocabulary)
        errors = errors + missing
        required = self.required
        if required is None or not required.fallback or allow_fallback:
            return errors
        if required.fallback_label in self.canonical(labels):
            errors.append(f"{required.fallback_label} is reserved for migration only")
        return errors

    def canonical(self, labels: Iterable[str], vocabulary: Vocabulary | None = None) -> tuple[str, ...]:
        """The labels with those of an axis in their normal form, so that counting and
        filtering find them. Labels must be checked first."""
        out: list[str] = []
        for label in labels:
            axis = self.axis_of(label)
            if axis is None:
                out.append(label)
                continue
            text = f"{axis.name}:{normal(label.partition(':')[2])}"
            if vocabulary is not None and axis.contract_key:
                text = vocabulary.normalized_label(text)
            out.append(text)
        return tuple(out)

    def filter(
        self, wanted: Mapping[str, Iterable[str]], vocabulary: Vocabulary | None = None
    ) -> LabelFilter:
        """Check a caller's filter, given as values by axis name."""
        out: list[tuple[str, tuple[str, ...]]] = []
        for axis in self.axes:
            values = tuple(normal(value) for value in wanted.get(axis.name, ()))
            if axis.contract_key and values:
                if vocabulary is None:
                    raise InvalidLabelFilter(f"filtering by {axis.name} needs the project's contract")
                try:
                    values = tuple(
                        vocabulary.normalized_label(f"{axis.name}:{v}").split(":", 1)[1] for v in values
                    )
                except ValueError as exc:
                    raise InvalidLabelFilter(str(exc)) from exc
            elif unknown := next((v for v in values if v not in axis.known), None):
                raise InvalidLabelFilter(
                    f"invalid {axis.name} filter: {unknown!r} is not a valid {axis.name.title()}Label"
                )
            out.append((axis.name, values))
        return LabelFilter(tuple(out))

    def rollup(self, tickets: Iterable[object]) -> dict[str, object]:
        """How many tickets have each value of each axis."""
        counts: dict[str, dict[str, int]] = {axis.name: {} for axis in self.axes}
        total = 0
        for ticket in tickets:
            total += 1
            for label in getattr(ticket, "labels"):
                axis = self.axis_of(label)
                if axis is not None:
                    value = normal(label.partition(":")[2])
                    counts[axis.name][value] = counts[axis.name].get(value, 0) + 1
        return {"total": total, **{f"by_{name}": found for name, found in counts.items()}}


def _check_required(
    axis: LabelAxis, found: list[str], mode: EnforcementMode, errors: list[str], warnings: list[str]
) -> None:
    if len(found) > 1:
        errors.append(f"exactly one {axis.name} label is required; found {len(found)}")
    elif not found:
        if mode is EnforcementMode.LEGACY_READ_NEW_WRITE:
            warnings.append(f"missing {axis.name} label (migration debt)")
        elif mode is EnforcementMode.TRANSITIONAL:
            errors.append(f"missing {axis.name} label (migration debt)")
        else:
            errors.append(f"exactly one {axis.name} label is required; found 0")
    elif axis.fallback and found[0] == axis.fallback and mode is EnforcementMode.STRICT:
        errors.append(f"{axis.fallback_label} is not allowed in strict mode")
