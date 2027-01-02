"""The ``## Release Evidence`` section of a ticket that proves something.

A ticket that the release contract counts as proof must say what shows it: the section must
hold more than the template's placeholder, and name at least one of

* another ticket of the board,
* a file or folder in the repository, which must exist,
* a commit or a pull request. Only the form is checked, nothing is looked up.

The functions work on text and hold no state."""

from __future__ import annotations

import re
from pathlib import Path
from typing import Collection, Optional, Sequence

from sessionbay_tasks.ids import TicketIds
from sessionbay_tasks.markdown_fences import fenced_line_flags
from sessionbay_tasks.model import TICKET_TEMPLATE_PLACEHOLDERS, Ticket


_RELEASE_EVIDENCE_HEADING_RE = re.compile(
    r"^##[ \t]+Release Evidence[ \t]*$", re.IGNORECASE | re.MULTILINE
)
# Any OTHER level-2 heading (never a deeper ``###`` one) — the boundary the
# Release Evidence section stops at, per the convention's "next `## ` heading"
# rule.
_MARKDOWN_H2_HEADING_RE = re.compile(r"^##(?!#)[ \t]+\S", re.MULTILINE)
# A `## ` line inside a fence is displayed text, not a heading, so both heading
# searches above skip fenced regions — via `markdown_fences.fenced_line_flags`,
# the package's one fence tracker, never a second copy of the rules here.

# Delimiters that WRAP a path reference in prose without being part of it.
# None of them may appear inside a path token, so trimming them off a token's
# ends can never expose a candidate that was not the whole token already. `.`
# closes (a sentence period) but never opens (``.github/...`` is a real path);
# `_` and `/` are path syntax and so are trimmed at neither end.
_RELEASE_EVIDENCE_TOKEN_OPENERS = "`'\"([{<*"
_RELEASE_EVIDENCE_TOKEN_CLOSERS = "`'\")]}>*,;!?."
# One path segment: `.`/`..`, or a name carrying interior dots and at most one
# leading dot (``README.md``, ``.github``). Segments are `/`-separated and contain
# no `/`, so a token has exactly ONE possible parse — matching is linear and
# cannot explore alternative splits of the same input. `@` is a name character
# like any other (``worker@.service``, a systemd template unit, is a real
# file name); admitting it costs nothing, because the grammar only decides
# whether a token is path-SHAPED — a compound like ``evil.example@docs/x.md``
# matches the shape and is then rejected for naming nothing in the tree.
_RELEASE_EVIDENCE_PATH_SEGMENT = r"(?:\.{1,2}|\.?[A-Za-z0-9_@\-]+(?:\.[A-Za-z0-9_@\-]+)*)"
_RELEASE_EVIDENCE_PATH_TOKEN_RE = re.compile(
    rf"/?{_RELEASE_EVIDENCE_PATH_SEGMENT}(?:/{_RELEASE_EVIDENCE_PATH_SEGMENT})*"
)
# A commit sha (7-40 hex chars) or a PR URL — PATTERN-MATCHED ONLY, per the
# per-kind strength table; neither is resolved against anything.
_RELEASE_EVIDENCE_COMMIT_SHA_RE = re.compile(r"\b[0-9a-f]{7,40}\b", re.IGNORECASE)
# A sha genuinely written as a sha is conventionally introduced by one of
# these words immediately before it ("commit a1b2c3d", "sha: 1234567").
# Checked against the WHOLE text preceding a candidate match, so the leading
# `\b` sees the real character before the keyword: the keyword must be a word
# of its own, never the tail of a longer one ("Sasha", "megahash",
# "precommit"), which would otherwise re-open the fail-open path.
_RELEASE_EVIDENCE_COMMIT_SHA_CONTEXT_RE = re.compile(
    r"\b(?:commit|sha|hash|rev(?:ision)?)\b[\s:#-]*\Z", re.IGNORECASE,
)
# A pull-request / merge-request URL, matched against a WHOLE trimmed token
# exactly as the path kind is: the id must be a complete path component, so it
# either ends the URL or is followed by a real `/`, `?` or `#` delimiter.
# Both boundaries carry weight — without the id's, an ordinary documentation
# URL (`…/docs/pull/2024-plan.md`) reads as a PR reference; without the
# token's, a compound word (`see-also-https://x.io/pull/1`) donates a match out
# of its middle, the same donation the path kind rejects. The two are one
# mechanism, not two: the trailing group only bounds the id because the match
# must cover the whole token — searched for instead, this pattern happily
# matches the prefix of either.
_RELEASE_EVIDENCE_PR_URL_RE = re.compile(
    r"https?://\S+/(?:pull|pulls|merge_requests)/\d+(?:[/?#]\S*)?", re.IGNORECASE
)


def _blank_fenced_code(body: str) -> str:
    """Return *body* with every fenced-code line blanked, offsets preserved.

    Headings are located in this projection and sliced out of the ORIGINAL, so
    each blanked line keeps its exact length. A ticket that quotes the body
    template — as the convention's own documentation does — would otherwise
    have its fenced ``## Release Evidence`` example read as a real section and
    whatever follows it read as evidence, and a genuine section containing a
    fenced ``## `` line would be truncated at it.

    Only STRUCTURE is hidden, deliberately: the section's content is returned
    from *body* verbatim, so a reference cited inside a transcript or a code
    block still counts — that is an honest way to present evidence, unlike a
    fence that manufactures a section the ticket never wrote.
    """
    return "\n".join(
        " " * len(line) if inside else line
        for line, inside in fenced_line_flags(body.split("\n"))
    )


def extract_release_evidence_section(body: str) -> Optional[str]:
    """Return the raw content of *body*'s ``## Release Evidence`` section.

    The section runs from just after a ``## Release Evidence`` heading
    (case-insensitive, tolerant of trailing whitespace on the heading line) up
    to — but not including — the next level-2 (``## ``) heading, or the end of
    *body* when the section is last. Both headings are found in the
    fence-blanked projection (`_blank_fenced_code`) so a quoted template is not
    mistaken for structure, while the returned content comes from *body*
    itself and keeps any fenced block the section genuinely contains. Returns
    ``None`` when no such heading is present. Parses the already-scanned
    ``Ticket.body`` handed in by the caller; never re-reads from disk.
    """
    scannable = _blank_fenced_code(body)
    heading_match = _RELEASE_EVIDENCE_HEADING_RE.search(scannable)
    if heading_match is None:
        return None
    start = heading_match.end()
    next_heading = _MARKDOWN_H2_HEADING_RE.search(scannable, start)
    end = next_heading.start() if next_heading is not None else len(body)
    return body[start:end]


def _release_evidence_tokens(content: str) -> list[str]:
    """Return *content*'s whitespace-delimited tokens, each trimmed of its
    wrapping prose delimiters and nothing else.

    Both kinds matched on extracted text — the in-tree path and the PR URL —
    match one COMPLETE token from here, never a substring lifted out of a
    larger one. That boundary is the whole rule: scanning free-form prose for
    path- or URL-shaped runs instead lets a reference embedded in a bigger
    token (a URL fragment, a query string, a `+`-joined path, a prefixed
    ``see-also-https://…`` link) donate a bare SUFFIX that resolves inside the
    checkout or reads as a PR id, so an out-of-tree reference is read as an
    in-tree one. A compound token is consequently not a reference at all — a
    `file://` URL and a `path:line` citation are both rejected deliberately,
    since `:` cannot occur in a path token; write the reference as a token of
    its own.
    """
    return [
        token.lstrip(_RELEASE_EVIDENCE_TOKEN_OPENERS).rstrip(
            _RELEASE_EVIDENCE_TOKEN_CLOSERS
        )
        for token in content.split()
    ]


def _release_evidence_path_candidates(tokens: Sequence[str]) -> list[str]:
    """Return the in-tree path candidates among *tokens* — whole trimmed
    tokens from `_release_evidence_tokens`, which carries that rule's why.

    A candidate must additionally be path-SHAPED, and needs a `.` or a `/` to
    be a path at all — otherwise a bare prose word ("docs") would resolve
    against the checkout as a directory — and that requirement also drops a
    token trimming emptied.
    """
    candidates: list[str] = []
    for trimmed in tokens:
        if "/" not in trimmed and "." not in trimmed:
            continue
        if _RELEASE_EVIDENCE_PATH_TOKEN_RE.fullmatch(trimmed) is None:
            continue
        candidates.append(trimmed)
    return candidates


def _is_in_tree_path(candidate: str, checkout: Path) -> bool:
    """Return whether *candidate* names an existing path (a file or a
    directory) INSIDE *checkout*.

    Both halves carry weight. Joining a candidate onto the checkout can land
    OUTSIDE it — an absolute candidate discards the root entirely
    (``Path.__truediv__``), and a `..` segment walks out of it — so existence
    alone would accept a real file this kind does not cover. Containment is
    what makes it the IN-TREE kind, and it is decided on the resolved path, so
    a candidate that leaves the tree and comes back (or an absolute one already
    inside it) is correctly accepted.
    """
    # The empty string joins to the checkout root itself, which exists and is
    # trivially contained — it names no reference, so it is not one.
    if not candidate:
        return False
    root = checkout.resolve()
    try:
        resolved = (checkout / candidate).resolve()
        return resolved.is_relative_to(root) and resolved.exists()
    except OSError:
        # The filesystem cannot even name this candidate — a component past
        # its length limit, an unreadable ancestor. It names nothing in the
        # tree, so it is not a reference; letting the error escape would
        # abort the whole readiness run on one malformed prose token instead
        # of reporting that anchor's evidence as missing.
        return False


def _looks_like_commit_sha(candidate: str, preceding_text: str) -> bool:
    """Return whether *candidate* is an acceptable commit-sha reference.

    A real (abbreviated or full) sha almost always mixes digits and hex
    letters, so that alone is accepted. But a git object id has NO actual
    requirement to mix both classes, so a genuinely single-class sha must
    still be accepted when *preceding_text* (everything in the section before
    the match) ends with a whole sha-context word — "commit 1234567",
    "sha: abcdef1" — the way real evidence prose conventionally cites one. A
    word that merely ENDS in one of those keywords ("Sasha", "megahash",
    "precommit") is not such a citation and does not count. Absent either
    signal, reject: a bare decimal run (``20260801``, a date) or an
    all-letters run (``defaced``, an ordinary word that happens to fall in
    a-f) both match the bare ``[0-9a-f]{7,40}`` shape without being a sha at
    all, and carry no such context.
    """
    lowered = candidate.lower()
    if any(c.isdigit() for c in lowered) and any(c in "abcdef" for c in lowered):
        return True
    return _RELEASE_EVIDENCE_COMMIT_SHA_CONTEXT_RE.search(preceding_text) is not None


def _has_accepted_release_evidence_reference(
    ids: TicketIds,
    content: str,
    known_ticket_ids: Collection[str],
    checkout: Path,
    own_ticket_id: str,
) -> bool:
    """Return whether *content* carries at least one accepted reference.

    Checks all three kinds independently (any one is sufficient): a
    ticket id resolved against *known_ticket_ids* (the already-scanned
    corpus) — excluding *own_ticket_id*, since a ticket citing its own id
    references nothing external — an in-tree path resolved on disk against
    *checkout*, or a commit sha / PR URL, pattern-matched only —
    never resolved, and never reported as if it were.

    The path and PR-URL kinds are matched against whole trimmed tokens
    (`_release_evidence_tokens`, which carries that rule's why), since both
    shapes would otherwise take a match out of the middle of a larger token.
    The other two are word-anchored searches over the text: a ticket id and the
    bare sha shape carry their own boundaries.
    """
    own_ticket_id_upper = own_ticket_id.upper()
    for found in ids.in_text.findall(content):
        normalized = found.upper()
        if normalized != own_ticket_id_upper and normalized in known_ticket_ids:
            return True
    tokens = _release_evidence_tokens(content)
    for candidate in _release_evidence_path_candidates(tokens):
        if _is_in_tree_path(candidate, checkout):
            return True
    for token in tokens:
        if _RELEASE_EVIDENCE_PR_URL_RE.fullmatch(token) is not None:
            return True
    for match in _RELEASE_EVIDENCE_COMMIT_SHA_RE.finditer(content):
        if _looks_like_commit_sha(match.group(0), content[:match.start()]):
            return True
    return False


def proof_anchor_has_release_evidence(
    ids: TicketIds, ticket: Ticket, known_ticket_ids: Collection[str], checkout: Path,
) -> bool:
    """Return whether *ticket*, which the contract counts as proof, satisfies the
    release-evidence rule.

    Its ``## Release Evidence`` body section must, after stripping, be
    non-empty, not solely a template placeholder
    (`TICKET_TEMPLATE_PLACEHOLDERS`), and carry at least one accepted
    reference other than the ticket's own id (see
    `_has_accepted_release_evidence_reference`). A ticket with no such
    section at all fails this outright — `taskctl create` never writes
    it, so a fresh proof anchor legitimately starts incomplete.
    """
    section = extract_release_evidence_section(ticket.body)
    if section is None:
        return False
    stripped = section.strip()
    if not stripped or stripped in TICKET_TEMPLATE_PLACEHOLDERS:
        return False
    return _has_accepted_release_evidence_reference(
        ids, stripped, known_ticket_ids, checkout, ticket.id,
    )
