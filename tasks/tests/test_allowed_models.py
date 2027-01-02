from __future__ import annotations

from sessionbay_tasks.model import Effort, Priority, Ticket, TicketStatus, TicketType
from tests.support import (
    meta_fields,
    parse_meta,
    render_ticket,
    split_list,
)


def _ticket(**overrides) -> Ticket:
    base = dict(
        id="DEMO-001",
        title="orders billing hardening",
        type=TicketType.TASK,
        priority=Priority.P1,
        status=TicketStatus.TODO,
        component="orders",
        created="2026-06-30",
        updated="2026-06-30",
        depends_on=(),
        effort=Effort.M,
        related="None",
        body="",
        labels=("release:v1",),
    )
    base.update(overrides)
    return Ticket(**base)


# --- model defaults ---------------------------------------------------------

def test_allowed_models_defaults_to_empty():
    t = _ticket()
    assert t.allowed_models == ()


def test_with_allowed_models_is_an_immutable_copy():
    t = _ticket(allowed_models=("claude", "codex"))
    t2 = t.with_allowed_models(("glm",))
    assert t.allowed_models == ("claude", "codex")   # original untouched
    assert t2.allowed_models == ("glm",)


def test_files_meta_fields_include_allowed_models():
    t = _ticket(allowed_models=("claude", "codex"))
    fields = meta_fields(t)
    assert fields["Allowed Models"] == "claude, codex"


def test_files_allowed_models_round_trip_through_render_parse():
    t = _ticket(allowed_models=("claude", "codex"))
    parsed = split_list(parse_meta(render_ticket(t))["Allowed Models"])
    assert parsed == ("claude", "codex")


def test_files_allowed_model_with_pipe_is_escaped_and_round_trips():
    # A literal pipe must not inflate the metadata row into extra cells (the
    # exact corruption escape_cell exists to prevent) — mirrors the labels test.
    t = _ticket(allowed_models=("a|b",))
    parsed = split_list(parse_meta(render_ticket(t))["Allowed Models"])
    assert parsed == ("a|b",)


def test_files_missing_allowed_models_field_is_empty():
    # A legacy ticket file predating the field must parse with no error/backfill.
    body = (
        "# DEMO-001: legacy\n\n"
        "| Field        | Value                          |\n"
        "|--------------|--------------------------------|\n"
        "| Ticket       | DEMO-001                        |\n"
        "| Title        | legacy                         |\n"
        "| Type         | Task                           |\n"
        "| Priority     | P1                             |\n"
        "| Status       | Todo                           |\n"
        "| Component    | orders                        |\n"
        "| Created      | 2026-06-30                     |\n"
        "| Updated      | 2026-06-30                     |\n"
        "| Depends On   | None                           |\n"
        "| Effort       | M                              |\n"
        "| Related      | None                           |\n\n"
        "## Description\n\nbody\n"
    )
    meta = parse_meta(body)
    assert "Allowed Models" not in meta
    assert split_list(meta.get("Allowed Models", "")) == ()

