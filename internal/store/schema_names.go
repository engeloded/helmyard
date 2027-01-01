package store

// schemaV15 keeps, beside the label of a session, what its agent is known to call the
// conversation. No row means that nobody has looked yet, which is so for all sessions from before.
const schemaV15 = `
CREATE TABLE agent_names (
	session_id      TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	conversation_id TEXT NOT NULL DEFAULT '',
	seen            TEXT NOT NULL DEFAULT '',
	wanted          TEXT NOT NULL DEFAULT ''
);
`
