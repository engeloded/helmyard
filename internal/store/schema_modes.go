package store

// schemaV7 admits sessions that begin in plan or auto mode. As in schemaV3 the table is made anew,
// with the rowids it has.
const schemaV7 = `
CREATE TABLE sessions_new (
	id                TEXT PRIMARY KEY,
	agent             TEXT NOT NULL,
	harness           TEXT NOT NULL CHECK (harness IN ('claude','codex','shell')),
	model             TEXT NOT NULL DEFAULT '',
	permission_mode   TEXT NOT NULL CHECK (permission_mode IN ('ask','accept_edits','plan','auto','yolo') OR (harness='shell' AND permission_mode='')),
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
	updated_at        TEXT NOT NULL,
	own_subagents     INTEGER NOT NULL DEFAULT 0 CHECK (own_subagents IN (0,1))
);
INSERT INTO sessions_new(rowid, id, agent, harness, model, permission_mode, cwd, config_dir, tmux_session, conversation_id, state, label,
		ticket_key, group_name, parent_session_id, action, recovery, created_at, updated_at, own_subagents)
	SELECT rowid, id, agent, harness, model, permission_mode, cwd, config_dir, tmux_session, conversation_id, state, label,
		ticket_key, group_name, parent_session_id, action, recovery, created_at, updated_at, own_subagents FROM sessions;
DROP TABLE sessions;
ALTER TABLE sessions_new RENAME TO sessions;
CREATE INDEX idx_sessions_state ON sessions(state);
CREATE INDEX idx_sessions_conversation ON sessions(conversation_id);
CREATE INDEX idx_sessions_ticket ON sessions(ticket_key);
CREATE INDEX idx_sessions_parent ON sessions(parent_session_id);
`
