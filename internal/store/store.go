package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	_ "modernc.org/sqlite" // the "sqlite" driver
)

// timeFormat has a fixed width, so stored times also compare correctly as text.
const timeFormat = "2006-01-02T15:04:05.000000000Z"

// LeaseDuration is how long a start, stop or delete is left alone after its owner's last
// sign of life. Owners renew well before it ends.
const LeaseDuration = time.Minute

// Clock returns the current time.
type Clock func() time.Time

// Store is the open ledger. It is safe for concurrent use.
type Store struct {
	db    *sql.DB
	path  string
	lock  *os.File
	clock Clock
	// mu makes each read-then-write one step within the process; the transactions make it
	// one step in the file.
	mu sync.Mutex
	// writes counts the writes that were committed, see Writes.
	writes atomic.Uint64
	// telling is closed when a write recorded a signal, which told says of the one under way.
	telling chan struct{}
	told    bool
	changed chan struct{} // see Changed
}

// Open opens or creates the ledger at path and keeps it locked until Close.
func Open(path string) (*Store, error) { return OpenWithClock(path, time.Now) }

// OpenWithClock is Open with the time taken from clock.
func OpenWithClock(path string, clock Clock) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("store: database path %q is not absolute", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("store: create data folder: %w", err)
	}
	lock, err := lockFile(path + ".lock")
	if err != nil {
		return nil, err
	}
	s, err := openLocked(path, lock, clock)
	if err != nil {
		return nil, errors.Join(err, unlock(lock))
	}
	return s, nil
}

func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: open ledger lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: %s", ErrInUse, path)
		}
		return nil, fmt.Errorf("store: lock ledger: %w", err)
	}
	return f, nil
}

// unlock gives the lock up and closes its file. Closing alone is not enough: a child process that is
// between fork and exec has a copy of the descriptor, which would keep the lock.
func unlock(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if err != nil {
		err = fmt.Errorf("store: unlock ledger: %w", err)
	}
	return errors.Join(err, f.Close())
}

func openLocked(path string, lock *os.File, clock Clock) (*Store, error) {
	// Create the file ourselves: SQLite would make it readable to others.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: create database: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("store: create database: %w", err)
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{
		"_txlock": {"immediate"},
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)"},
	}.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("store: open database: %w", err)
	}
	s := &Store{db: db, path: path, lock: lock, clock: clock, changed: make(chan struct{}, 1)}
	if err := errors.Join(s.migrate(), s.expireLeases()); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// expireLeases ends what an earlier process held. The file lock proves that it is gone, so
// nobody has to wait for its leases to run out.
func (s *Store) expireLeases() error {
	return s.write(func(tx *sql.Tx, now string) error {
		for _, table := range []string{"session_lifecycle_leases", "session_terminal_actions"} {
			if _, err := tx.Exec(`UPDATE `+table+` SET expires_at=? WHERE expires_at>?`, now, now); err != nil {
				return fmt.Errorf("store: expire leases: %w", err)
			}
		}
		return nil
	})
}

// Close closes the database and lets another process open it.
func (s *Store) Close() error { return errors.Join(s.db.Close(), unlock(s.lock)) }

func (s *Store) now() time.Time { return s.clock().UTC() }

func formatTime(t time.Time) string { return t.UTC().Format(timeFormat) }

// Writes moves with each change of the sessions, so that what was made of them is known to be current. Other writes
// can move it too.
func (s *Store) Writes() uint64 { return s.writes.Load() }

// Changed has something after a write, once for all that were since it was last read. It is for one reader.
func (s *Store) Changed() <-chan struct{} { return s.changed }

// write runs do in one transaction that commits only when do returns nil.
func (s *Store) write(do func(tx *sql.Tx, now string) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.told = false
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	if err := do(tx, formatTime(s.now())); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	s.writes.Add(1)
	select {
	case s.changed <- struct{}{}:
	default: // nobody has read the one before
	}
	if s.told && s.telling != nil {
		close(s.telling)
		s.telling = nil
	}
	return nil
}

// changedOne turns an update that matched no row into missing.
func changedOne(res sql.Result, err, missing error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return missing
	}
	return nil
}

// querier is a database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// View reads the ledger. One from Read answers every question from the same moment.
type View struct {
	ctx context.Context
	q   querier
}

func (s *Store) view() View { return View{ctx: context.Background(), q: s.db} }

// Read calls read with a view of one moment of the ledger.
func (s *Store) Read(ctx context.Context, read func(View) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("store: read: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // nothing was written
	return read(View{ctx: ctx, q: tx})
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
