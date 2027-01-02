package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// EditorFolder is the folder that the user chose for the editor of a session, "" when none.
func (s *Store) EditorFolder(sessionID string) (string, error) {
	var folder string
	err := s.db.QueryRow(`SELECT folder FROM editor_folders WHERE session_id=?`, sessionID).Scan(&folder)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: editor folder: %w", err)
	}
	return folder, nil
}

// SetEditorFolder keeps the choice, and "" takes it back. The session has to be there.
func (s *Store) SetEditorFolder(sessionID, folder string) error {
	return s.write(func(tx *sql.Tx, _ string) error {
		query, args := `INSERT INTO editor_folders(session_id, folder) VALUES(?,?)
			ON CONFLICT(session_id) DO UPDATE SET folder=excluded.folder`, []any{sessionID, folder}
		if folder == "" {
			query, args = `DELETE FROM editor_folders WHERE session_id=?`, args[:1]
		}
		if _, err := tx.Exec(query, args...); err != nil {
			return fmt.Errorf("store: editor folder: %w", err)
		}
		return nil
	})
}
