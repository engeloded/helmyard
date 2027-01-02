package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// migrations are applied in order, each once. The index plus one is the version. Never
// edit one that was released; add the next.
var migrations = []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5, schemaV6, schemaV7, schemaV8, schemaV9, schemaV10, schemaV11, schemaV12, schemaV13, schemaV14, schemaV15, schemaV16, schemaV17, schemaV18, schemaV19, schemaTicketProject}

// schemaV18 keeps whether a session is stopped by itself once its work is finished.
const schemaV18 = `ALTER TABLE sessions ADD COLUMN temporary INTEGER NOT NULL DEFAULT 0 CHECK(temporary IN (0,1));`

// schemaTicketProject keeps which project of the configuration a ticket is of: keys are only
// unique in one, and the folder can belong to another one later.
const schemaTicketProject = `ALTER TABLE sessions ADD COLUMN ticket_project TEXT NOT NULL DEFAULT '';`

const schemaV1 = `
CREATE TABLE sessions (
	id                TEXT PRIMARY KEY,
	agent             TEXT NOT NULL,
	harness           TEXT NOT NULL CHECK (harness IN ('claude','codex')),
	model             TEXT NOT NULL DEFAULT '',
	permission_mode   TEXT NOT NULL CHECK (permission_mode IN ('ask','accept_edits','yolo')),
	cwd               TEXT NOT NULL,
	config_dir        TEXT NOT NULL DEFAULT '',
	tmux_session      TEXT NOT NULL,
	conversation_id   TEXT NOT NULL DEFAULT '',
	state             TEXT NOT NULL CHECK (state IN ('pending','running','stopping','dead')),
	label             TEXT NOT NULL DEFAULT '',
	ticket_key        TEXT,
	group_name        TEXT,
	parent_session_id TEXT,
	action            TEXT,
	recovery          TEXT CHECK (recovery IN ('resume','continue','ask','off')),
	created_at        TEXT NOT NULL,
	updated_at        TEXT NOT NULL
);
CREATE INDEX idx_sessions_state ON sessions(state);
CREATE INDEX idx_sessions_conversation ON sessions(conversation_id);
CREATE INDEX idx_sessions_ticket ON sessions(ticket_key);
CREATE INDEX idx_sessions_parent ON sessions(parent_session_id);

CREATE TABLE runs (
	id              TEXT PRIMARY KEY,
	session_id      TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	kind            TEXT NOT NULL CHECK (kind IN ('launch','resume')),
	argv            TEXT NOT NULL,
	conversation_id TEXT NOT NULL DEFAULT '',
	started_at      TEXT NOT NULL
);
CREATE INDEX idx_runs_session ON runs(session_id);

-- At most one start or kill owns a session. An expired row belongs to a process that died.
CREATE TABLE session_lifecycle_leases (
	session_id        TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	lease_kind        TEXT NOT NULL CHECK (lease_kind IN ('start','kill')),
	owner_token       TEXT NOT NULL,
	run_id            TEXT NOT NULL,
	expires_at        TEXT NOT NULL,
	updated_at        TEXT NOT NULL,
	kill_request_id   TEXT NOT NULL DEFAULT '',
	kill_requested_at TEXT NOT NULL DEFAULT '',
	last_attempt_at   TEXT NOT NULL DEFAULT '',
	attempt_count     INTEGER NOT NULL DEFAULT 0,
	reason            TEXT NOT NULL DEFAULT ''
);

CREATE TABLE session_terminal_actions (
	session_id  TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	action      TEXT NOT NULL CHECK (action = 'delete'),
	owner_token TEXT NOT NULL,
	expires_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);

CREATE TABLE lifecycle_events (
	id         TEXT PRIMARY KEY,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	run_id     TEXT NOT NULL DEFAULT '',
	kind       TEXT NOT NULL,
	exit_code  INTEGER,
	signal     TEXT NOT NULL DEFAULT '',
	request_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX idx_lifecycle_events_session ON lifecycle_events(session_id);

CREATE TABLE session_owners (
	session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	owner_id   TEXT NOT NULL,
	created_at TEXT NOT NULL
);

-- The host boot the daemon last started in. It has one row.
CREATE TABLE host_boot (
	id          INTEGER PRIMARY KEY CHECK (id = 1),
	boot_id     TEXT NOT NULL,
	recorded_at TEXT NOT NULL
);

-- The sessions a reboot closed, and what became of them. follows is no reference: a session
-- that was deleted is one that does not come back.
CREATE TABLE boot_recoveries (
	session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	boot_id    TEXT NOT NULL,
	run_id     TEXT NOT NULL,
	setting    TEXT NOT NULL CHECK (setting IN ('resume','continue','ask','off')),
	follows    TEXT NOT NULL DEFAULT '',
	state      TEXT NOT NULL CHECK (state IN ('waiting','back','listed','left','closed')),
	reason     TEXT NOT NULL DEFAULT '',
	attempts   INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL
);

-- AUTOINCREMENT keeps the last id even after its event is gone, so a browser that resumes
-- the stream by id never sees one used twice.
CREATE TABLE bell_events (id INTEGER PRIMARY KEY AUTOINCREMENT, body BLOB NOT NULL);

-- The browsers that are logged in. Only a hash is kept, so the file lets nobody in.
CREATE TABLE logins (
	id           TEXT PRIMARY KEY,
	hash         TEXT NOT NULL UNIQUE,
	created_at   TEXT NOT NULL,
	last_used_at TEXT NOT NULL
);

-- A subscription belongs to a login: a browser that was logged out gets no more alerts.
CREATE TABLE push_subscriptions (
	id         TEXT PRIMARY KEY,
	login_id   TEXT NOT NULL REFERENCES logins(id) ON DELETE CASCADE,
	endpoint   TEXT NOT NULL UNIQUE,
	p256dh     TEXT NOT NULL,
	auth       TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX idx_push_subscriptions_login ON push_subscriptions(login_id);
`

// schemaV2 remembers what became of each message to a session, and never its text. The id is
// the sender's, so that a request that is repeated types nothing twice.
const schemaV2 = `
CREATE TABLE session_messages (
	id         TEXT PRIMARY KEY,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	outcome    TEXT NOT NULL CHECK (outcome IN ('delivered','unconfirmed','refused')),
	reason     TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX idx_session_messages_session ON session_messages(session_id);
`

// schemaV3 admits sessions that are only a shell. SQLite cannot change a CHECK, so the table is
// made anew. The rowids are kept, since they are the order in which sessions were made.
const schemaV3 = `
CREATE TABLE sessions_new (
	id                TEXT PRIMARY KEY,
	agent             TEXT NOT NULL,
	harness           TEXT NOT NULL CHECK (harness IN ('claude','codex','shell')),
	model             TEXT NOT NULL DEFAULT '',
	permission_mode   TEXT NOT NULL CHECK (permission_mode IN ('ask','accept_edits','yolo') OR (harness='shell' AND permission_mode='')),
	cwd               TEXT NOT NULL,
	config_dir        TEXT NOT NULL DEFAULT '',
	tmux_session      TEXT NOT NULL,
	conversation_id   TEXT NOT NULL DEFAULT '',
	state             TEXT NOT NULL CHECK (state IN ('pending','running','stopping','dead')),
	label             TEXT NOT NULL DEFAULT '',
	ticket_key        TEXT,
	group_name        TEXT,
	parent_session_id TEXT,
	action            TEXT,
	recovery          TEXT CHECK (recovery IN ('resume','continue','ask','off')),
	created_at        TEXT NOT NULL,
	updated_at        TEXT NOT NULL
);
INSERT INTO sessions_new(rowid, id, agent, harness, model, permission_mode, cwd, config_dir, tmux_session, conversation_id, state, label,
		ticket_key, group_name, parent_session_id, action, recovery, created_at, updated_at)
	SELECT rowid, id, agent, harness, model, permission_mode, cwd, config_dir, tmux_session, conversation_id, state, label,
		ticket_key, group_name, parent_session_id, action, recovery, created_at, updated_at FROM sessions;
DROP TABLE sessions;
ALTER TABLE sessions_new RENAME TO sessions;
CREATE INDEX idx_sessions_state ON sessions(state);
CREATE INDEX idx_sessions_conversation ON sessions(conversation_id);
CREATE INDEX idx_sessions_ticket ON sessions(ticket_key);
CREATE INDEX idx_sessions_parent ON sessions(parent_session_id);
`

// schemaV6 keeps whether a session has its subagents as the user configured them. Of the sessions from
// before nobody knows who started them, so they have none.
const schemaV6 = `ALTER TABLE sessions ADD COLUMN own_subagents INTEGER NOT NULL DEFAULT 0 CHECK(own_subagents IN (0,1));`

// schemaV8 keeps the reasoning effort that a session was given, "" for the agent's own.
const schemaV8 = `ALTER TABLE sessions ADD COLUMN effort TEXT NOT NULL DEFAULT '';`

// schemaV11 keeps what a logged-in browser is called, "" for those from before. The browser proposes
// it, so it is anybody's text.
const schemaV11 = `ALTER TABLE logins ADD COLUMN name TEXT NOT NULL DEFAULT '';`

// schemaV9 are the other SessionBays that this one reaches. The key is what the pages call one, and never
// changes; server_id is what it calls itself. No secret is here: a private key is a file.
const schemaV9 = `
CREATE TABLE servers (
	key        TEXT PRIMARY KEY,
	server_id  TEXT NOT NULL UNIQUE,
	name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
	transport  TEXT NOT NULL CHECK (transport IN ('ssh','https')),
	address    TEXT NOT NULL,
	credential TEXT NOT NULL CHECK (credential IN ('own_key','user_ssh','token')),
	created_at TEXT NOT NULL,
	seen_at    TEXT NOT NULL DEFAULT ''
);
`

// schemaV10 keeps how far the bell of a server was taken over, -1 before it was first read.
const schemaV10 = `ALTER TABLE servers ADD COLUMN bell_mark INTEGER NOT NULL DEFAULT -1;`

// schemaV12 keeps what the user chose on a page and what counts at once. The configuration has
// the rest. No secret is here.
const schemaV12 = `CREATE TABLE preferences (name TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL);`

// schemaV13 keeps the last turn of a session whose end the user has seen.
const schemaV13 = `
CREATE TABLE seen_turns (
	session_id      TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	conversation_id TEXT NOT NULL,
	turn_ended_at   TEXT NOT NULL
);
`

// schemaV14 keeps the worktree that the user chose for the editor of a session.
const schemaV14 = `CREATE TABLE editor_folders (
  session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
  folder     TEXT NOT NULL
);`

// schemaV4 is the queue of messages between sessions. seq is the order in which they came. The
// sessions are no references: what became of a message can be asked after either is deleted. The
// text is kept only until the message has ended.
const schemaV4 = `
CREATE TABLE mail (
	seq         INTEGER PRIMARY KEY AUTOINCREMENT,
	id          TEXT NOT NULL UNIQUE,
	kind        TEXT NOT NULL CHECK (kind IN ('message','notice')),
	recipient   TEXT NOT NULL,
	sender      TEXT NOT NULL DEFAULT '',
	sender_name TEXT NOT NULL DEFAULT '',
	body        TEXT NOT NULL,
	tell        INTEGER NOT NULL CHECK (tell IN (0,1)),
	state       TEXT NOT NULL CHECK (state IN ('waiting','typing','delivered','unclear','refused','expired','cancelled')),
	reason      TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL,
	expires_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);
CREATE INDEX idx_mail_state ON mail(state);
`

// migrate brings the database to the newest version. Each step commits with its version,
// so an interrupted upgrade continues where it stopped. A database that holds something is copied
// first; without a copy nothing is changed.
func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("store: create migration table: %w", err)
	}
	var current int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	if current > len(migrations) {
		return fmt.Errorf("store: database has schema version %d, this program knows only %d", current, len(migrations))
	}
	if current == len(migrations) {
		return nil
	}
	if current > 0 {
		if err := s.backup(current); err != nil {
			return err
		}
	}
	return s.withoutForeignKeys(func(conn *sql.Conn) error {
		for i := current; i < len(migrations); i++ {
			if err := s.migrateStep(conn, i+1, migrations[i]); err != nil {
				return fmt.Errorf("store: migrate to version %d: %w", i+1, err)
			}
		}
		return nil
	})
}

// withoutForeignKeys calls do with a connection that does not enforce references. With them,
// dropping a table to make it anew would delete all that refers to its rows. The setting cannot
// be changed within a transaction.
func (s *Store) withoutForeignKeys(do func(*sql.Conn) error) (err error) {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	defer func() {
		if _, on := conn.ExecContext(ctx, `PRAGMA foreign_keys=ON`); on != nil {
			err = errors.Join(err, fmt.Errorf("store: enforce references again: %w", on))
		}
	}()
	return do(conn)
}

func (s *Store) migrateStep(conn *sql.Conn, version int, script string) error {
	ctx := context.Background()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	if _, err := tx.Exec(script); err != nil {
		return err
	}
	var broken int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil {
		return err
	}
	if broken > 0 {
		return fmt.Errorf("%d rows would refer to nothing", broken)
	}
	if _, err := tx.Exec(`INSERT INTO schema_migrations(version,applied_at) VALUES(?,?)`, version, formatTime(s.now())); err != nil {
		return err
	}
	return tx.Commit()
}
