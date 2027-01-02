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
    (
        # What a published board still has to send. See publication_state.py.
        """CREATE TABLE publication (
            changes          INTEGER NOT NULL,  -- the number of the last change
            gap_at           TEXT NOT NULL,     -- since when the queue lacks something, '' if it does not
            settings         TEXT NOT NULL,     -- as they were last queued
            settings_by      INTEGER NOT NULL,  -- the whole board that alone tells them, 0 if a change does
            seen             TEXT NOT NULL,     -- the settings file for which nothing was left to do
            target           TEXT NOT NULL,     -- the remote and branch that the owner accepted
            vouched          TEXT NOT NULL,     -- the target that the owner calls private
            expected         TEXT NOT NULL,     -- the commit that has to be there, '' for no branch
            accepted_change  INTEGER NOT NULL,  -- the whole board that the last acceptance queued
            confirmed_commit TEXT NOT NULL,
            confirmed_change INTEGER NOT NULL,
            confirmed_at     TEXT NOT NULL,
            tried_at         TEXT NOT NULL,
            failure          TEXT NOT NULL,
            failing_since    TEXT NOT NULL,
            stopped          TEXT NOT NULL
        )""",
        "INSERT INTO publication VALUES (0, CURRENT_TIMESTAMP, '', 0, '', '', '', '', 0, '', 0, '', '', '', '', '')",
        """CREATE TABLE queued_changes (
            change    INTEGER NOT NULL,
            position  INTEGER NOT NULL,
            at        TEXT NOT NULL,
            action    TEXT NOT NULL,
            ticket_id TEXT NOT NULL,  -- '' for a change of the settings, and for the whole board
            revision  INTEGER NOT NULL,
            fields    TEXT NOT NULL,
            document  TEXT NOT NULL,
            tickets   INTEGER NOT NULL,  -- how many the board had then
            PRIMARY KEY (change, position)
        )""",
        """CREATE TABLE sent_commits (
            commit_id TEXT NOT NULL PRIMARY KEY,
            parent    TEXT NOT NULL,
            change    INTEGER NOT NULL,
            whole     INTEGER NOT NULL,  -- 1 for a whole board, whose number is that of its place in the queue
            covers    INTEGER NOT NULL   -- the last change that it contains
        )""",
        # Pushes whose own answer is not known. Nothing else ends one.
        """CREATE TABLE open_pushes (
            target  TEXT NOT NULL,
            base    TEXT NOT NULL,
            tip     TEXT NOT NULL,
            count   INTEGER NOT NULL,
            since   TEXT NOT NULL,
            PRIMARY KEY (target, base, tip)
        )""",
    ),
    (
        # Where the work of a closed ticket is now. See restructuring.py.
        """CREATE TABLE ticket_replacements (
            ticket_id   TEXT NOT NULL REFERENCES tickets(id),
            position    INTEGER NOT NULL,
            replaced_by TEXT NOT NULL,
            PRIMARY KEY (ticket_id, position)
        )""",
    ),
    (
        # What changed in each ticket, and since when that is noted. See change_log.py.
        """CREATE TABLE ticket_changes (
            ticket_id TEXT NOT NULL REFERENCES tickets(id),
            revision  INTEGER NOT NULL,  -- the one that the write left
            position  INTEGER NOT NULL,
            at        TEXT NOT NULL,
            action    TEXT NOT NULL,
            field     TEXT NOT NULL,
            old       TEXT NOT NULL,
            new       TEXT NOT NULL,
            PRIMARY KEY (ticket_id, revision, position)
        )""",
        "CREATE TABLE change_log_start (at TEXT NOT NULL)",
        "INSERT INTO change_log_start VALUES (CURRENT_TIMESTAMP)",
    ),
)

#: A board that is older than this must have no tickets. Version 1 kept some texts as the author
#: gave them and some as whole documents, and did not say which.
EMPTY_BEFORE = 2


def version() -> int:
    """The version that this engine reads and writes."""
    return 1 + len(STEPS)
