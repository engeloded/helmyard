package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const sessionColumns = `id, agent, harness, model, permission_mode, cwd, config_dir, tmux_session, conversation_id, state, label,
	COALESCE(ticket_key,''), COALESCE(group_name,''), COALESCE(parent_session_id,''), COALESCE(action,''), COALESCE(recovery,''),
	own_subagents, effort, temporary, ticket_project, created_at, updated_at`

type scanner interface{ Scan(dest ...any) error }

func scanSession(row scanner) (Session, error) {
	var out Session
	var created, updated string
	err := row.Scan(&out.ID, &out.Agent, &out.Harness, &out.Model, &out.PermissionMode, &out.Cwd, &out.ConfigDir, &out.TmuxSession,
		&out.ConversationID, &out.State, &out.Label, &out.TicketKey, &out.GroupName, &out.ParentSessionID, &out.Action,
		&out.Recovery, &out.OwnSubagents, &out.Effort, &out.Temporary, &out.TicketProject, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("store: read session: %w", err)
	}
	if out.CreatedAt, err = time.Parse(timeFormat, created); err != nil {
		return Session{}, fmt.Errorf("store: read session time: %w", err)
	}
	if out.UpdatedAt, err = time.Parse(timeFormat, updated); err != nil {
		return Session{}, fmt.Errorf("store: read session time: %w", err)
	}
	return out, nil
}

func insertSession(tx *sql.Tx, in Session, now string) error {
	_, err := tx.Exec(`INSERT INTO sessions(id, agent, harness, model, permission_mode, cwd, config_dir, tmux_session, conversation_id,
			state, label, ticket_key, group_name, parent_session_id, action, recovery, own_subagents, effort, temporary, ticket_project, created_at, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		in.ID, in.Agent, in.Harness, in.Model, in.PermissionMode, in.Cwd, in.ConfigDir, in.TmuxSession, in.ConversationID, in.State, in.Label,
		nullable(in.TicketKey), nullable(in.GroupName), nullable(in.ParentSessionID), nullable(in.Action), nullable(string(in.Recovery)),
		in.OwnSubagents, in.Effort, in.Temporary, in.TicketProject, now, now)
	if err != nil {
		return fmt.Errorf("store: insert session: %w", err)
	}
	return nil
}

func sessionTx(tx *sql.Tx, id string) (Session, error) {
	return scanSession(tx.QueryRow(`SELECT `+sessionColumns+` FROM sessions WHERE id=?`, id))
}

// GetSession returns the row, or ErrNotFound.
func (s *Store) GetSession(id string) (Session, error) { return s.view().GetSession(id) }

// GetSession returns the row, or ErrNotFound.
func (v View) GetSession(id string) (Session, error) {
	return scanSession(v.q.QueryRowContext(v.ctx, `SELECT `+sessionColumns+` FROM sessions WHERE id=?`, id))
}

// FindByConversation returns the session that has the conversation: the live one when
// there is one, else the newest.
func (s *Store) FindByConversation(conversationID string) (Session, error) {
	if conversationID == "" {
		return Session{}, ErrNotFound
	}
	return scanSession(s.db.QueryRow(`SELECT `+sessionColumns+` FROM sessions WHERE conversation_id=?
		ORDER BY state='dead', rowid DESC LIMIT 1`, conversationID))
}

// Filter narrows a listing. Zero fields do not filter.
type Filter struct {
	States          []State
	TicketKey       string
	GroupName       string
	ParentSessionID string
	Agent           string
	Cwd             string
	// Search matches part of the label, ticket, group, folder, model, agent or action, the start of
	// the session's id or of its conversation's, or the whole name of its tmux session.
	Search string
	// LastChanged lists what changed last first, not what was started last.
	LastChanged bool
}

// minID is how much of an id a search has to have: a shorter one would be part of many.
const minID = 4

func (f Filter) where() (string, []any) {
	var parts []string
	var args []any
	add := func(part string, values ...any) {
		parts, args = append(parts, part), append(args, values...)
	}
	if len(f.States) > 0 {
		values := make([]any, len(f.States))
		for i, state := range f.States {
			values[i] = state
		}
		add(`state IN (?`+strings.Repeat(`,?`, len(values)-1)+`)`, values...)
	}
	if f.TicketKey != "" {
		add(`ticket_key=?`, f.TicketKey)
	}
	if f.GroupName != "" {
		add(`group_name=?`, f.GroupName)
	}
	if f.ParentSessionID != "" {
		add(`parent_session_id=?`, f.ParentSessionID)
	}
	if f.Agent != "" {
		add(`agent=?`, f.Agent)
	}
	if f.Cwd != "" {
		add(`cwd=?`, f.Cwd)
	}
	if f.Search != "" {
		text := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Search)
		var ways []string
		var values []any
		for _, column := range []string{"label", "ticket_key", "group_name", "cwd", "model", "agent", "action"} {
			in := column
			if column == "group_name" {
				// What starts with a control character is no name, see internal/overview.
				in = `CASE WHEN substr(group_name,1,1)=char(1) THEN NULL ELSE group_name END`
			}
			ways, values = append(ways, in+` LIKE ? ESCAPE '\'`), append(values, "%"+text+"%")
		}
		ways, values = append(ways, `tmux_session=?`), append(values, f.Search)
		if len(f.Search) >= minID {
			ways, values = append(ways, `id LIKE ? ESCAPE '\'`, `conversation_id LIKE ? ESCAPE '\'`), append(values, text+"%", text+"%")
		}
		add(`(`+strings.Join(ways, ` OR `)+`)`, values...)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return ` WHERE ` + strings.Join(parts, ` AND `), args
}

// ListSessions returns the newest sessions first. A limit of zero or less means all.
func (s *Store) ListSessions(filter Filter, limit, offset int) ([]Session, error) {
	return s.view().ListSessions(filter, limit, offset)
}

// ListSessions returns the newest sessions first, or those that changed last when the filter says
// so. A limit of zero or less means all.
func (v View) ListSessions(filter Filter, limit, offset int) ([]Session, error) {
	if limit <= 0 {
		limit = -1
	}
	where, args := filter.where()
	order := `rowid DESC`
	if filter.LastChanged {
		order = `updated_at DESC, rowid DESC`
	}
	rows, err := v.q.QueryContext(v.ctx, `SELECT `+sessionColumns+` FROM sessions`+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
		append(args, limit, max(offset, 0))...)
	if err != nil {
		return nil, fmt.Errorf("store: list sessions: %w", err)
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		row, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// CountSessions returns how many sessions match.
func (s *Store) CountSessions(filter Filter) (int, error) { return s.view().CountSessions(filter) }

// CountSessions returns how many sessions match.
func (v View) CountSessions(filter Filter) (int, error) {
	where, args := filter.where()
	var n int
	if err := v.q.QueryRowContext(v.ctx, `SELECT COUNT(*) FROM sessions`+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count sessions: %w", err)
	}
	return n, nil
}

// setField changes one column that the lifecycle does not depend on.
func (s *Store) setField(id, column string, value any) (Session, error) {
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE sessions SET `+column+`=?, updated_at=? WHERE id=?`, value, now, id)
		if err := changedOne(res, err, ErrNotFound); err != nil {
			return err
		}
		out, err = sessionTx(tx, id)
		return err
	})
	if err != nil {
		return Session{}, fmt.Errorf("store: set %s: %w", column, err)
	}
	return out, nil
}

// SetSettings sets what the next run starts with.
func (s *Store) SetSettings(id string, set Settings) (Session, error) {
	return s.setSettings(id, "", Noted{Settings: set})
}

// Noted is what a run was seen to have.
type Noted struct {
	Settings
	// At is when it was seen.
	At time.Time
	// ModelAt is when the user chose the model, zero when that is not known.
	ModelAt time.Time
}

// NoteSettings is SetSettings for what the run was seen to have. Only what its conversation says
// later can be newer. It refuses another run than the newest with ErrRunChanged.
func (s *Store) NoteSettings(id, runID string, seen Noted) (Session, error) {
	if runID == "" || seen.At.IsZero() {
		return Session{}, errors.New("store: settings of no run or time")
	}
	return s.setSettings(id, runID, seen)
}

func (s *Store) setSettings(id, runID string, seen Noted) (Session, error) {
	set := seen.Settings
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		row, err := sessionTx(tx, id)
		if err != nil {
			return err
		}
		if row.Settings() != set {
			if _, err := tx.Exec(`UPDATE sessions SET model=?, effort=?, permission_mode=?, updated_at=? WHERE id=?`, set.Model, set.Effort, set.PermissionMode, now, id); err != nil {
				return err
			}
		}
		if runID != "" {
			var latest string
			if err := tx.QueryRow(`SELECT id FROM runs WHERE session_id=? ORDER BY rowid DESC LIMIT 1`, id).Scan(&latest); err != nil || latest != runID {
				return errors.Join(err, ErrRunChanged)
			}
			if err := noteTime(tx, id, EventSettings, runID, seen.At); err != nil {
				return err
			}
			if !seen.ModelAt.IsZero() {
				if err := noteTime(tx, id, EventModel, runID, seen.ModelAt); err != nil {
					return err
				}
			}
		}
		out, err = sessionTx(tx, id)
		return err
	})
	if err != nil {
		return Session{}, fmt.Errorf("store: set the settings: %w", err)
	}
	return out, nil
}

// NoTicket stands for a ticket when the user said that the session is about none, whatever its name says.
const NoTicket = "-"

// SetTicket links the session to a ticket of the project. An empty key says that it is about none.
func (s *Store) SetTicket(id, project, key string) (Session, error) {
	if key == "" {
		project, key = "", NoTicket
	}
	var out Session
	err := s.write(func(tx *sql.Tx, now string) error {
		res, err := tx.Exec(`UPDATE sessions SET ticket_key=?, ticket_project=?, updated_at=? WHERE id=?`, key, project, now, id)
		if err := changedOne(res, err, ErrNotFound); err != nil {
			return err
		}
		out, err = sessionTx(tx, id)
		return err
	})
	if err != nil {
		return Session{}, fmt.Errorf("store: set the ticket: %w", err)
	}
	return out, nil
}

// AdoptTickets names the project of each link that an older version made, as far as projectOf knows one.
func (s *Store) AdoptTickets(projectOf func(Session) string) error {
	rows, err := s.ListSessions(Filter{}, 0, 0)
	if err != nil {
		return err
	}
	found := map[string]string{}
	for _, row := range rows {
		if row.TicketKey == "" || row.TicketKey == NoTicket || row.TicketProject != "" {
			continue
		}
		if project := projectOf(row); project != "" {
			found[row.ID] = project
		}
	}
	if len(found) == 0 {
		return nil
	}
	err = s.write(func(tx *sql.Tx, _ string) error {
		for id, project := range found {
			if _, err := tx.Exec(`UPDATE sessions SET ticket_project=? WHERE id=? AND ticket_project=''`, project, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("store: name the projects of tickets: %w", err)
	}
	return nil
}

// noteTime keeps when something happened last to a run.
func noteTime(tx *sql.Tx, id string, kind EventKind, runID string, at time.Time) error {
	_, err := tx.Exec(`INSERT INTO lifecycle_events(id,session_id,run_id,kind,created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET created_at=excluded.created_at`, EventID(id, kind, runID), id, runID, kind, formatTime(at))
	return err
}

// SettingsNoted is when NoteSettings was last told of the run, zero for never.
func (s *Store) SettingsNoted(id, runID string) (time.Time, error) {
	return s.timeNoted(id, EventSettings, runID)
}

// ModelChosen is the last ModelAt that NoteSettings was told of the run, zero for none.
func (s *Store) ModelChosen(id, runID string) (time.Time, error) {
	return s.timeNoted(id, EventModel, runID)
}

func (s *Store) timeNoted(id string, kind EventKind, runID string) (time.Time, error) {
	var raw string
	err := s.db.QueryRow(`SELECT created_at FROM lifecycle_events WHERE id=?`, EventID(id, kind, runID)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("store: settings of a run: %w", err)
	}
	at, err := time.Parse(timeFormat, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: settings of a run: %w", err)
	}
	return at, nil
}

// SetGroup puts the session in a group; an empty name takes it out.
func (s *Store) SetGroup(id, group string) (Session, error) {
	return s.setField(id, "group_name", nullable(group))
}

// SetRecovery sets what happens to the session after a reboot.
func (s *Store) SetRecovery(id string, r Recovery) (Session, error) {
	if !r.Valid() {
		return Session{}, fmt.Errorf("store: unknown recovery setting %q", r)
	}
	return s.setField(id, "recovery", nullable(string(r)))
}

// SetTemporary sets whether the session is stopped by itself once its work is finished.
func (s *Store) SetTemporary(id string, on bool) (Session, error) {
	return s.setField(id, "temporary", on)
}

// SetSessionOwner records which session launched this one. The first record stands.
func (s *Store) SetSessionOwner(id, ownerID string) error {
	return s.write(func(tx *sql.Tx, now string) error { return setOwnerTx(tx, id, ownerID, now) })
}

func setOwnerTx(tx *sql.Tx, id, ownerID, now string) error {
	if id == "" || ownerID == "" || id == ownerID {
		return errors.New("store: a session owner needs two different sessions")
	}
	var known int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sessions WHERE id IN (?,?)`, id, ownerID).Scan(&known); err != nil {
		return fmt.Errorf("store: record session owner: %w", err)
	}
	if known != 2 {
		return fmt.Errorf("store: session owner not recorded: %w", ErrNotFound)
	}
	if _, err := tx.Exec(`INSERT INTO session_owners(session_id,owner_id,created_at) VALUES(?,?,?) ON CONFLICT(session_id) DO NOTHING`,
		id, ownerID, now); err != nil {
		return fmt.Errorf("store: record session owner: %w", err)
	}
	if _, err := tx.Exec(`UPDATE sessions SET parent_session_id=(SELECT owner_id FROM session_owners WHERE session_id=sessions.id) WHERE id=?`, id); err != nil {
		return fmt.Errorf("store: record session owner: %w", err)
	}
	return nil
}

// SessionOwner returns the session that launched this one, "" when none is recorded.
func (s *Store) SessionOwner(ctx context.Context, id string) (string, error) {
	var owner string
	err := s.db.QueryRowContext(ctx, `SELECT owner_id FROM session_owners WHERE session_id=?`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read session owner: %w", err)
	}
	return owner, nil
}
