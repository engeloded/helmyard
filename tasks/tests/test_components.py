

from tests.support import component_matches, component_parts, normalize_component


def test_slash_compound_collapses_to_family():
    # The component is the coarse family; the qualifier (SSO) is a label concern.
    assert normalize_component("Auto / SSO") == "Auth"
    assert normalize_component("Auth/SSO") == "Auth"
    assert normalize_component("Portal / ACME") == "Portal"
    # A non-aliased compound falls back to its slash head, title-cased.
    assert normalize_component("Proto / Schemas") == "Proto"


def test_comma_separated_components_are_independent():
    value = "catalog, Planning"
    assert component_parts(value) == ("Catalog", "Planning")
    assert component_matches(value, "catalog")
    assert component_matches(value, "PLANNING")


def test_commas_inside_parentheses_do_not_split():
    # The comma inside (...) is qualifier detail, not a family separator: the value
    # is Portal + Planning, never a mangled "Portal / Acme (fe".
    assert normalize_component("Portal / ACME (FE, platform, nova plugin), Planning") == "Portal, Planning"


def test_platform_is_not_emitted_as_component():
    assert normalize_component("Platform (registry)") == "Registry"
    assert normalize_component("Platform, Observers, Orders") == "Observers, Orders"
    assert normalize_component("Platform") == "Planning"


def test_parenthetical_detail_is_dropped_to_the_family():
    assert normalize_component("Testing (E2E infra)") == "Testing"
    assert normalize_component("web (features/registry)") == "Web"
    # Pure-noise parentheticals (ticket refs, paths) never leak into a component.
    assert normalize_component("Orders (DEMO-313)") == "Orders"
    assert normalize_component("Agent-framework (docs/)") == "Agent Framework"


def test_demo_dev_component_preserves_existing_camel_case():
    assert normalize_component("demo-dev") == "Demo Dev"
    assert normalize_component("Demo Dev") == "Demo Dev"
