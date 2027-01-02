package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ProgressReport is how far some work is, in the words of whoever reports it. Nothing here
// gives any of it a meaning.
type ProgressReport struct {
	Title string   `json:"title,omitempty"`
	Steps []string `json:"steps,omitempty"`
	// Current is the number of the step under way, from 1; 0 for none.
	Current int            `json:"current,omitempty"`
	Status  string         `json:"status,omitempty"`
	Blocker string         `json:"blocker,omitempty"`
	Links   []ProgressLink `json:"links,omitempty"`
}

// ProgressLink is an address with its name.
type ProgressLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// ProgressOf names whose report it is: a session, or a group by its key. One of them is set.
type ProgressOf struct{ SessionID, GroupKey string }

func (p ProgressOf) where() (string, string, error) {
	switch {
	case (p.SessionID == "") == (p.GroupKey == ""):
		return "", "", errors.New("store: progress is of a session or of a group")
	case p.SessionID != "":
		return `session_id=?`, p.SessionID, nil
	}
	return `group_key=?`, p.GroupKey, nil
}

// Progress is a report as it is stored.
type Progress struct {
	ProgressOf
	ProgressReport
	UpdatedAt time.Time
}

const progressColumns = `COALESCE(session_id,''), COALESCE(group_key,''), report, updated_at`

func scanProgress(row scanner) (p Progress, err error) {
	var report, at string
	err = row.Scan(&p.SessionID, &p.GroupKey, &report, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return Progress{}, ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal([]byte(report), &p.ProgressReport)
	}
	if err == nil {
		p.UpdatedAt, err = time.Parse(timeFormat, at)
	}
	if err != nil {
		return Progress{}, fmt.Errorf("store: read progress: %w", err)
	}
	return p, nil
}

// UpdateProgress replaces the report by what change makes of it, which gets the empty one when
// there is none yet. ErrNotFound means that there is no such session.
func (s *Store) UpdateProgress(of ProgressOf, change func(ProgressReport) (ProgressReport, error)) (Progress, error) {
	where, id, err := of.where()
	if err != nil {
		return Progress{}, err
	}
	var out Progress
	err = s.write(func(tx *sql.Tx, now string) error {
		if of.SessionID != "" {
			if _, err := sessionTx(tx, of.SessionID); err != nil {
				return err
			}
		}
		old, err := scanProgress(tx.QueryRow(`SELECT `+progressColumns+` FROM progress WHERE `+where, id))
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		next, err := change(old.ProgressReport)
		if err != nil {
			return err
		}
		report, err := json.Marshal(next)
		if err != nil {
			return fmt.Errorf("store: encode progress: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM progress WHERE `+where, id); err != nil {
			return fmt.Errorf("store: replace progress: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO progress(session_id,group_key,report,updated_at) VALUES(?,?,?,?)`,
			nullable(of.SessionID), nullable(of.GroupKey), string(report), now); err != nil {
			return fmt.Errorf("store: save progress: %w", err)
		}
		out, err = scanProgress(tx.QueryRow(`SELECT `+progressColumns+` FROM progress WHERE `+where, id))
		return err
	})
	return out, err
}

// ListProgress returns every report, the one that changed last first.
func (s *Store) ListProgress() ([]Progress, error) {
	rows, err := s.db.Query(`SELECT ` + progressColumns + ` FROM progress ORDER BY updated_at DESC, rowid DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list progress: %w", err)
	}
	defer rows.Close()
	var out []Progress
	for rows.Next() {
		one, err := scanProgress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// RenameGroups gives the reports of groups the key that to says, "" for one that keeps its own. Where there is a report
// under the new key too, the one that changed last stays.
func (s *Store) RenameGroups(to func(groupKey string) string) error {
	all, err := s.ListProgress()
	if err != nil {
		return err
	}
	renamed := map[string]string{}
	for _, one := range all {
		if one.GroupKey == "" {
			continue
		}
		if key := to(one.GroupKey); key != "" && key != one.GroupKey {
			renamed[one.GroupKey] = key
		}
	}
	if len(renamed) == 0 {
		return nil
	}
	err = s.write(func(tx *sql.Tx, _ string) error {
		for old, key := range renamed {
			// The times compare as texts: they are all written in the same form.
			if _, err := tx.Exec(`DELETE FROM progress WHERE group_key=? AND updated_at<(SELECT updated_at FROM progress WHERE group_key=?)`, key, old); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE progress SET group_key=? WHERE group_key=? AND NOT EXISTS (SELECT 1 FROM progress WHERE group_key=?)`, key, old, key); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM progress WHERE group_key=?`, old); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("store: rename the groups of progress: %w", err)
	}
	return nil
}

// DropProgress removes the report, or returns ErrNotFound.
func (s *Store) DropProgress(of ProgressOf) error {
	where, id, err := of.where()
	if err != nil {
		return err
	}
	return s.write(func(tx *sql.Tx, _ string) error {
		res, err := tx.Exec(`DELETE FROM progress WHERE `+where, id)
		return changedOne(res, err, ErrNotFound)
	})
}
