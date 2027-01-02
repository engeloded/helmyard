from __future__ import annotations


from sessionbay_tasks.labels import EnforcementMode, LabelFilter
from sessionbay_tasks.model import Classification, Effort, Priority, Ticket, TicketStatus, TicketType
from tests.support import (
    PROJECT,
    canonicalize_managed_labels,
    meta_fields,
    parse_meta,
    render_ticket,
    split_list,
    validate_new_ticket_labels,
    validate_ticket_labels,
    vocabulary,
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
    )
    base.update(overrides)
    return Ticket(**base)


# --- model defaults ---------------------------------------------------------

def test_classification_defaults_to_other():
    t = _ticket()
    assert t.classification is Classification.OTHER
    assert t.labels == ()


def test_with_classification_and_labels_are_immutable_copies():
    t = _ticket(classification=Classification.STABILITY, labels=("billing", "invoices"))
    t2 = t.with_labels(("mail",))
    assert t.labels == ("billing", "invoices")        # original untouched
    assert t2.labels == ("mail",)
    assert t.with_classification(Classification.TECH_DEBT).classification is Classification.TECH_DEBT


def test_release_labels_require_exactly_one_and_accept_final_values():
    assert validate_ticket_labels(("release:v1", "provider:nova"), EnforcementMode.STRICT) == ([], [])
    assert validate_ticket_labels(("release:v1", "release:v2"), EnforcementMode.STRICT) == (
        ["exactly one release label is required; found 2"],
        [],
    )
    assert validate_ticket_labels(("release:untriaged",), EnforcementMode.STRICT) == (
        ["release:untriaged is not allowed in strict mode"],
        [],
    )


def test_missing_release_label_severity_is_staged_by_enforcement_mode():
    # LEGACY (pre-migration reads): non-blocking migration-debt WARNING.
    assert validate_ticket_labels((), EnforcementMode.LEGACY_READ_NEW_WRITE) == (
        [],
        ["missing release label (migration debt)"],
    )
    assert validate_ticket_labels((), EnforcementMode.TRANSITIONAL) == (
        ["missing release label (migration debt)"],
        [],
    )
    assert validate_ticket_labels((), EnforcementMode.STRICT) == (
        ["exactly one release label is required; found 0"],
        [],
    )


def test_transitional_still_tolerates_an_explicit_untriaged_label():
    # release:untriaged is allowed until STRICT — TRANSITIONAL only rejects a
    # MISSING label, not an explicit migration-state one.
    assert validate_ticket_labels(("release:untriaged",), EnforcementMode.TRANSITIONAL) == ([], [])
    assert validate_ticket_labels(("release:untriaged",), EnforcementMode.LEGACY_READ_NEW_WRITE) == ([], [])


def test_new_ticket_writes_reject_missing_or_duplicate_release_labels():
    assert validate_new_ticket_labels(()) == ["missing release label (migration debt)"]
    assert validate_new_ticket_labels(("release:v1", "release:v2")) == [
        "exactly one release label is required; found 2"
    ]
    assert validate_new_ticket_labels(("release:untriaged",)) == [
        "release:untriaged is reserved for migration only"
    ]


def test_has_taxonomy_label_detects_each_axis_and_ignores_release_only():
    assert not PROJECT.labels.needs_contract(("release:v1",))
    assert not PROJECT.labels.needs_contract(("release:v1", "some-opaque-topic"))
    for axis in ("provider", "area", "capability", "role"):
        assert PROJECT.labels.needs_contract(("release:v1", f"{axis}:x"))


def test_new_ticket_writes_validate_every_taxonomy_axis_against_the_matrix():
    matrix = vocabulary({
        "version": 1,
        "providers": ["nova"],
        "areas": ["portal"],
        "capabilities": ["portal.signin"],
        "roles": ["outcome"],
    })
    # Without a taxonomy, a bogus non-release value is silently accepted — the
    # exact P1 gap: the release axis alone passes.
    assert validate_new_ticket_labels(("release:v1", "provider:not-real")) == []
    # With the matrix, every axis is enforced the same way migration enforces it.
    for label, expected in (
        ("provider:not-real", "unsupported provider taxonomy value 'not-real'"),
        ("area:not-an-area", "unsupported area taxonomy value 'not-an-area'"),
        ("capability:totally-fake", "unsupported capability taxonomy value 'totally-fake'"),
        ("role:bogus", "unsupported role taxonomy value 'bogus'"),
    ):
        assert validate_new_ticket_labels(("release:v1", label), matrix) == [expected]
    # Valid axis values (and omitting optional axes) still pass.
    assert validate_new_ticket_labels(("release:v1", "provider:nova"), matrix) == []
    assert validate_new_ticket_labels(("release:v1",), matrix) == []


def test_canonicalize_managed_labels_rewrites_every_managed_axis_and_preserves_opaque():
    matrix = vocabulary({
        "version": 1,
        "providers": ["nova"],
        "areas": ["portal"],
        "capabilities": ["portal.signin"],
        "roles": ["proof"],
    })
    # Non-canonical casing/spacing on every managed axis + an opaque topic label.
    canonical = canonicalize_managed_labels(
        ("release:V1", "provider:NOVA", "area:Portal", "capability:PORTAL.SIGNIN",
         "role:PROOF", "topic:Some Free Form"),
        matrix,
    )
    assert canonical == (
        "release:v1", "provider:nova", "area:portal", "capability:portal.signin",
        "role:proof", "topic:Some Free Form",  # opaque label preserved verbatim
    )
    # Already-canonical input is returned identically (idempotent).
    assert canonicalize_managed_labels(canonical, matrix) == canonical
    # Without a matrix (release-only backend) the release axis is still
    # canonicalized; taxonomy labels are left as-is (that backend rejects them).
    assert canonicalize_managed_labels(("release:V2",)) == ("release:v2",)


def test_matrix_normalizes_and_validates_taxonomy_values():
    matrix = vocabulary({
        "version": 1,
        "providers": ["Nova"],
        "areas": ["Orders"],
        "capabilities": ["SIGNIN"],
        "roles": ["Proof"],
    })
    assert matrix.normalized_label("provider:NOVA") == "provider:nova"
    assert matrix.normalized_label("capability:signin") == "capability:signin"
    assert matrix.errors(("provider:unknown",)) == [
        "unsupported provider taxonomy value 'unknown'"
    ]


def test_release_filter_ors_values_within_an_axis_and_ands_across_axes():
    filter_ = LabelFilter((
        ("release", ("v1", "v2")), ("provider", ("nova", "orion")), ("area", ()), ("role", ("proof",)),
    ))
    assert filter_.matches(("release:v1", "provider:nova", "role:proof"))
    assert filter_.matches(("release:v2", "provider:orion", "role:proof"))
    assert not filter_.matches(("release:v1", "provider:nova", "role:enabler"))


def test_files_meta_fields_include_classification_and_labels():
    t = _ticket(classification=Classification.TECH_DEBT, labels=("billing", "orders"))
    fields = meta_fields(t)
    assert fields["Classification"] == "tech_debt"
    assert fields["Labels"] == "billing, orders"


def test_files_labels_round_trip_through_render_parse():
    t = _ticket(labels=("billing", "orders"))
    parsed = split_list(parse_meta(render_ticket(t))["Labels"])
    assert parsed == ("billing", "orders")


def test_files_label_with_pipe_is_escaped_and_round_trips():
    # A literal pipe in a label must not inflate the metadata row into extra
    # cells (the exact corruption escape_cell exists to prevent).
    t = _ticket(labels=("a|b",))
    parsed = split_list(parse_meta(render_ticket(t))["Labels"])
    assert parsed == ("a|b",)


def test_files_missing_classification_field_is_other():
    # A legacy ticket file with no Classification row must parse (no backfill).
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
    assert "Classification" not in meta
    assert split_list(meta.get("Labels", "")) == ()
