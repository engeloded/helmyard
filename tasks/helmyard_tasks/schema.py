"""The tables of a board in a database, and the steps from one version of them to the next."""

from __future__ import annotations

#: Marks a file as one of ours, whatever tables it has. "HyTk".
APPLICATION_ID = 0x4879546B

#: Version 1. Plain SQL that other databases know too.
#:
#: Lists keep the order in which they were given, so their key is the position: models are in
#: order of preference, and an entry may be there twice, as in a ticket file.
TABLES = (
    """CREATE TABLE board (
        id      TEXT NOT NULL,     -- random, so that a revision fits this board only
        project TEXT NOT NULL,
        root    TEXT NOT NULL,
        prefix  TEXT NOT NULL,
        width   INTEGER NOT NULL
    )""",
    """CREATE TABLE tickets (
        id              TEXT NOT NULL PRIMARY KEY,
        title           TEXT NOT NULL,
        type            TEXT NOT NULL,
        priority        TEXT NOT NULL,
        status          TEXT NOT NULL,
        component       TEXT NOT NULL,
        created         TEXT NOT NULL,
        updated         TEXT NOT NULL,
        effort          TEXT NOT NULL,
        related         TEXT NOT NULL,
        body            TEXT NOT NULL,
        classification  TEXT NOT NULL,
        revision        INTEGER NOT NULL
    )""",
    # Not "ticket_deps": the first engine knows a board by that table, and would write to this
    # one without counting revisions.
    """CREATE TABLE ticket_dependencies (
        ticket_id  TEXT NOT NULL REFERENCES tickets(id),
        position   INTEGER NOT NULL,
        depends_on TEXT NOT NULL,  -- an id or free text, and the ticket need not exist
        PRIMARY KEY (ticket_id, position)
    )""",
    """CREATE TABLE ticket_labels (
        ticket_id TEXT NOT NULL REFERENCES tickets(id),
        position  INTEGER NOT NULL,
        label     TEXT NOT NULL,
        PRIMARY KEY (ticket_id, position)
    )""",
    """CREATE TABLE ticket_allowed_models (
        ticket_id TEXT NOT NULL REFERENCES tickets(id),
        position  INTEGER NOT NULL,
        model     TEXT NOT NULL,
        PRIMARY KEY (ticket_id, position)
    )""",
    # What an Epic bundles. Its text only shows these rows.
    """CREATE TABLE chunk_members (
        epic_id   TEXT NOT NULL REFERENCES tickets(id),
        position  INTEGER NOT NULL,
        member_id TEXT NOT NULL,
        PRIMARY KEY (epic_id, position)
    )""",
    "CREATE INDEX idx_dependencies_depends_on ON ticket_dependencies(depends_on)",
)

#: Each entry holds the statements from one version to the next, the first from 1 to 2. Never
#: change one that was released; add another.
STEPS: tuple[tuple[str, ...], ...] = (
    (
        # The long text of a ticket that was shortened as a file. See history.py.
        """CREATE TABLE ticket_details (
            ticket_id TEXT NOT NULL PRIMARY KEY REFERENCES tickets(id),
            text      TEXT NOT NULL
        )""",
    ),
)

#: A board that is older than this must have no tickets. Version 1 kept some texts as the author
#: gave them and some as whole documents, and did not say which.
EMPTY_BEFORE = 2


def version() -> int:
    """The version that this engine reads and writes."""
    return 1 + len(STEPS)
