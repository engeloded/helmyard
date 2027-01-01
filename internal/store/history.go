package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Outcome is how a run ended, in one word.
type Outcome string

const (
	// OutcomeFinished means the agent ended by itself or the user left it.
	OutcomeFinished Outcome = "finished"
	OutcomeCrashed  Outcome = "crashed"
	OutcomeStopped  Outcome = "stopped"
	// OutcomeLost means its terminal was gone while the host stayed up.
	OutcomeLost       Outcome = "lost"
	OutcomeRebooted   Outcome = "rebooted"
	OutcomeNotStarted Outcome = "not_started"
)

const (
	// stopTakes is the most that lies between the end of an agent and that of the stop that ended
	// it. An agent that ended earlier did so by itself, and only its terminal was stopped.
	stopTakes = 90 * time.Second
	// rebootNoticed is how long after a boot was recorded the terminals it took are missed.
	rebootNoticed = 2 * time.Minute
)

// PastRun is one start of a session, and how it ended.
type PastRun struct {
	ID        string
	SessionID string
	Kind      RunKind
	StartedAt time.Time
	// End is nil while the run goes on, or when nothing saw it end.
	End *RunEnd
}

// RunEnd is the end of a run.
type RunEnd struct {
	Outcome Outcome
	// ExitCode is nil when none was observed.
	ExitCode *int
	At       time.Time
}

// RecentRuns are the runs that started or ended last, the newest first, up to limit of each.
func (s *Store) RecentRuns(limit int) ([]PastRun, error) {
	return s.pastRuns(`r.id IN (SELECT id FROM runs ORDER BY rowid DESC LIMIT ?) OR r.id IN
		(SELECT run_id FROM (SELECT run_id FROM lifecycle_events WHERE kind NOT IN ('`+string(EventSettings)+`','`+string(EventModel)+`') ORDER BY rowid DESC LIMIT ?))`, 2*limit, limit, limit)
}

// SessionRuns are the runs of a session, the newest first.
func (s *Store) SessionRuns(sessionID string, limit int) ([]PastRun, error) {
	return s.pastRuns(`r.session_id=?`, limit, sessionID)
}

// LastRuns is the latest run of each of the sessions.
func (s *Store) LastRuns(sessionIDs []string) (map[string]PastRun, error) {
	if len(sessionIDs) == 0 {
		return map[string]PastRun{}, nil
	}
	in, args := placeholders(sessionIDs)
	runs, err := s.pastRuns(`r.session_id IN `+in+` AND r.rowid=(SELECT MAX(n.rowid) FROM runs n WHERE n.session_id=r.session_id)`, len(sessionIDs), args...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]PastRun, len(runs))
	for _, run := range runs {
		out[run.SessionID] = run
	}
	return out, nil
}

func placeholders(values []string) (string, []any) {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	return `(?` + strings.Repeat(`,?`, len(values)-1) + `)`, args
}

func (s *Store) pastRuns(where string, limit int, args ...any) ([]PastRun, error) {
	rows, err := s.db.Query(`SELECT r.id, r.session_id, r.kind, r.started_at, s.harness FROM runs r JOIN sessions s ON s.id=r.session_id
		WHERE `+where+` ORDER BY r.rowid DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, fmt.Errorf("store: past runs: %w", err)
	}
	defer rows.Close()
	var out []PastRun
	shells, sessions, seen := map[string]bool{}, []string{}, map[string]bool{}
	for rows.Next() {
		var run PastRun
		var started string
		var harness Harness
		if err := rows.Scan(&run.ID, &run.SessionID, &run.Kind, &started, &harness); err != nil {
			return nil, fmt.Errorf("store: past runs: %w", err)
		}
		if run.StartedAt, err = time.Parse(timeFormat, started); err != nil {
			return nil, fmt.Errorf("store: past runs: %w", err)
		}
		if shells[run.ID] = harness.IsShell(); !seen[run.SessionID] {
			seen[run.SessionID], sessions = true, append(sessions, run.SessionID)
		}
		out = append(out, run)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(out) == 0 {
		return out, err
	}
	events, err := s.eventsOf(sessions)
	if err != nil {
		return nil, err
	}
	booted, err := s.bootRecordedAt()
	if err != nil {
		return nil, err
	}
	for i, run := range out {
		out[i].End = endOf(events[run.ID], shells[run.ID], booted)
	}
	return out, nil
}

// eventsOf returns the events of the sessions by their run.
func (s *Store) eventsOf(sessionIDs []string) (map[string][]Event, error) {
	in, args := placeholders(sessionIDs)
	rows, err := s.db.Query(`SELECT run_id, kind, exit_code, created_at FROM lifecycle_events WHERE session_id IN `+in+` ORDER BY rowid`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: past runs: %w", err)
	}
	defer rows.Close()
	out := map[string][]Event{}
	for rows.Next() {
		var e Event
		var code sql.NullInt64
		var created string
		if err := rows.Scan(&e.RunID, &e.Kind, &code, &created); err != nil {
			return nil, fmt.Errorf("store: past runs: %w", err)
		}
		if code.Valid {
			n := int(code.Int64)
			e.ExitCode = &n
		}
		if e.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
			return nil, fmt.Errorf("store: past runs: %w", err)
		}
		out[e.RunID] = append(out[e.RunID], e)
	}
	return out, rows.Err()
}

func (s *Store) bootRecordedAt() (time.Time, error) {
	var raw string
	err := s.db.QueryRow(`SELECT recorded_at FROM host_boot`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("store: last boot: %w", err)
	}
	at, err := time.Parse(timeFormat, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: last boot: %w", err)
	}
	return at, nil
}

// endOf makes one end of what was recorded about a run. A stop is on record also for a session
// that had ended before it, where it says nothing new.
func endOf(events []Event, shell bool, booted time.Time) *RunEnd {
	by := map[EventKind]Event{}
	for _, e := range events {
		by[e.Kind] = e
	}
	exit, exited := by[EventAgentExit]
	if _, again := by[EventAgentAgain]; again { // then its end counts, of which no more is known
		exit, exited = by[EventAgainEnded]
	}
	killed, stopped := by[EventKilled]
	missing, lost := by[EventMissing]
	failed, unstarted := by[EventLaunchFailed]
	switch {
	case exited && !(stopped && killed.CreatedAt.Sub(exit.CreatedAt) < stopTakes):
		end := &RunEnd{Outcome: OutcomeFinished, ExitCode: exit.ExitCode, At: exit.CreatedAt}
		// As for recovery: the status of a shell says nothing, and 130 is the user's Ctrl+C.
		if !shell && exit.ExitCode != nil && *exit.ExitCode != 0 && *exit.ExitCode != 130 {
			end.Outcome = OutcomeCrashed
		}
		return end
	case unstarted:
		return &RunEnd{Outcome: OutcomeNotStarted, At: failed.CreatedAt}
	case lost:
		end := &RunEnd{Outcome: OutcomeLost, At: missing.CreatedAt}
		if since := missing.CreatedAt.Sub(booted); !booted.IsZero() && since >= 0 && since < rebootNoticed {
			end.Outcome = OutcomeRebooted
		}
		return end
	case stopped:
		return &RunEnd{Outcome: OutcomeStopped, At: killed.CreatedAt}
	}
	return nil
}

// Folder is a folder that sessions ran in.
type Folder struct {
	Cwd      string
	Sessions int
	Live     int
	LastUsed time.Time
}

// Folders are the folders that were used last, up to limit.
func (s *Store) Folders(limit int) ([]Folder, error) {
	rows, err := s.db.Query(`SELECT cwd, COUNT(*), SUM(state<>'dead'), MAX(updated_at) AS used FROM sessions GROUP BY cwd ORDER BY used DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: folders: %w", err)
	}
	defer rows.Close()
	var out []Folder
	for rows.Next() {
		var f Folder
		var used string
		if err := rows.Scan(&f.Cwd, &f.Sessions, &f.Live, &used); err != nil {
			return nil, fmt.Errorf("store: folders: %w", err)
		}
		if f.LastUsed, err = time.Parse(timeFormat, used); err != nil {
			return nil, fmt.Errorf("store: folders: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// StartedSince is when each session since then was first started, oldest first, up to limit.
func (s *Store) StartedSince(since time.Time, limit int) ([]time.Time, error) {
	rows, err := s.db.Query(`SELECT created_at FROM (SELECT rowid AS n, created_at FROM sessions WHERE created_at>=? ORDER BY n DESC LIMIT ?) ORDER BY n`, formatTime(since), limit)
	if err != nil {
		return nil, fmt.Errorf("store: starts: %w", err)
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("store: starts: %w", err)
		}
		at, err := time.Parse(timeFormat, raw)
		if err != nil {
			return nil, fmt.Errorf("store: starts: %w", err)
		}
		out = append(out, at)
	}
	return out, rows.Err()
}

// Stamp is a text that is another one once a session was added, changed or removed.
func (s *Store) Stamp() (string, error) {
	var stamp string
	if err := s.db.QueryRow(`SELECT count(*) || ' ' || coalesce(max(updated_at), '') FROM sessions`).Scan(&stamp); err != nil {
		return "", fmt.Errorf("store: stamp: %w", err)
	}
	return stamp, nil
}
