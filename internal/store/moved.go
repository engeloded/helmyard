package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// movedBoot begins what stands for the boot in a ledger whose sessions were closed to move the
// install. The time says when: recovery treats it as it treats a reboot at that time.
const movedBoot = "moved@"

// Moved prepares a copied ledger whose terminals are about to end: the next start of the daemon
// reopens the sessions through recovery. Their tmux sessions get the prefix of today.
func (s *Store) Moved(ctx context.Context, at time.Time, earlierPrefix, prefix string) error {
	return s.write(func(tx *sql.Tx, now string) error {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET tmux_session=?||substr(tmux_session,?) WHERE substr(tmux_session,1,?)=?`,
			prefix, len(earlierPrefix)+1, len(earlierPrefix), earlierPrefix); err != nil {
			return fmt.Errorf("store: rename the terminals: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE host_boot SET boot_id=?, recorded_at=?`, movedBoot+formatTime(at), now); err != nil {
			return fmt.Errorf("store: note the move: %w", err)
		}
		return nil
	})
}

// MovedAt is the time of a move, when bootID is what Moved left.
func MovedAt(bootID string) (time.Time, bool) {
	text, ok := strings.CutPrefix(bootID, movedBoot)
	if !ok {
		return time.Time{}, false
	}
	at, err := time.Parse(timeFormat, text)
	return at, err == nil
}
