package store

// schemaV5 has what sessions tell others: their events, and the progress they report.
//
// AUTOINCREMENT keeps an id from being used twice, so a reader can go on after the last it saw.
// once names what happened, so that it is told once however often it is seen. An event is over when
// it no longer says how its session stands.
const schemaV5 = `
CREATE TABLE signals (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	kind       TEXT NOT NULL CHECK (kind IN ('started','finished','needs_you','crashed','stopped','recovered')),
	reason     TEXT NOT NULL DEFAULT '',
	once       TEXT NOT NULL UNIQUE,
	over       INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX idx_signals_session ON signals(session_id);
CREATE INDEX idx_signals_standing ON signals(over) WHERE over=0;

-- How the sessions had ended that end no more: the rules are those of signalEndTx.
WITH latest AS (
	SELECT s.id, s.harness, s.state, s.updated_at, (SELECT r.id FROM runs r WHERE r.session_id=s.id ORDER BY r.rowid DESC LIMIT 1) AS run FROM sessions s
), ended AS (
	SELECT l.*, e.exit_code, e.id IS NOT NULL AS exited,
		(SELECT MIN(o.created_at) FROM lifecycle_events o WHERE o.session_id=l.id AND o.run_id=l.run) AS at,
		EXISTS (SELECT 1 FROM lifecycle_events k WHERE k.session_id=l.id AND k.run_id=l.run AND k.kind='killed') AS killed,
		EXISTS (SELECT 1 FROM lifecycle_events f WHERE f.session_id=l.id AND f.run_id=l.run AND f.kind='launch_failed') AS failed,
		EXISTS (SELECT 1 FROM boot_recoveries b WHERE b.session_id=l.id AND b.run_id=l.run AND b.state<>'back') AS rebooted
	FROM latest l LEFT JOIN lifecycle_events e ON e.session_id=l.id AND e.run_id=l.run AND e.kind='agent_exit'
	WHERE l.run IS NOT NULL AND (l.state='dead' OR l.state='running' AND e.id IS NOT NULL)
), told AS (
	SELECT id, run, COALESCE(at,updated_at) AS at, CASE
		WHEN killed THEN 'requested'
		WHEN rebooted THEN 'reboot'
		WHEN failed THEN 'start_failed'
		WHEN NOT exited THEN 'terminal_gone'
		WHEN harness='shell' OR COALESCE(exit_code,0) IN (0,130) THEN 'exited'
		ELSE 'failed' END AS reason
	FROM ended
)
INSERT INTO signals(session_id,kind,reason,once,created_at)
	SELECT id, CASE WHEN reason IN ('requested','reboot','exited') THEN 'stopped' ELSE 'crashed' END, reason, 'run|'||run||'|ended', at
	FROM told ORDER BY at, id;

-- A report is of a session, and then shown on the group it is in, or of a group by its key.
CREATE TABLE progress (
	session_id TEXT UNIQUE REFERENCES sessions(id) ON DELETE CASCADE,
	group_key  TEXT UNIQUE,
	report     TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	CHECK ((session_id IS NULL) <> (group_key IS NULL))
);
`
