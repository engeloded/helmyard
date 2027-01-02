package tasks

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite" // the "sqlite" driver
)

const (
	// boardVersion is the form of a board that is understood here, as the engine's schema.py counts.
	boardVersion = 5
	sqliteStore  = "sqlite"
	// prepareTimeout ends a start that waits for an install. The next look tries again.
	prepareTimeout = time.Minute
)

// Publisher starts the engine for each board that has something to send to its private
// repository. It keeps no record of what waits: the board's own database says so.
type Publisher struct {
	Tasks *Tasks
	// Spawn starts a process that outlives this one, and calls done with how it ended.
	Spawn func(start Start, done func(error)) error
	// Skips says whether nothing is sent of a board with this root; nil sends all.
	Skips func(root string) bool
	// Env is the environment of the process, before the engine's own variables. git and what it starts get it too, so
	// it has none of what the daemon keeps to itself.
	Env func() []string

	mu      sync.Mutex
	running map[string]bool
	failed  map[string]error
}

// Look starts what is needed and waits for none of it. The error names what went wrong now or
// since the last look, and never what Git said.
func (p *Publisher) Look(ctx context.Context) error {
	folder := SettingsDir(p.Tasks.ConfigDir)
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tasks: %w", err)
	}
	entries = slices.DeleteFunc(entries, func(e fs.DirEntry) bool { return !settingsName.MatchString(e.Name()) })
	if len(entries) == 0 {
		return errors.Join(p.ended()...)
	}
	// Without an engine no board is looked at: nothing could send it.
	if status, err := p.Tasks.Status(); err != nil || !status.Installed {
		return errors.Join(append(p.ended(), err)...)
	}
	var due []string
	var failures []error
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		waits, err := p.waits(ctx, filepath.Join(folder, entry.Name()), name)
		if err != nil {
			failures = append(failures, fmt.Errorf("project %s: %w", name, err))
		}
		if waits {
			due = append(due, name)
		}
	}
	if len(due) > 0 {
		failures = append(failures, p.startAll(ctx, due))
	}
	return errors.Join(append(failures, p.ended()...)...)
}

func (p *Publisher) startAll(ctx context.Context, names []string) error {
	var failures []error
	for _, name := range names {
		if err := p.start(ctx, name); err != nil {
			failures = append(failures, fmt.Errorf("project %s: publish: %w", name, err))
		}
	}
	return errors.Join(failures...)
}

func (p *Publisher) start(ctx context.Context, name string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running[name] {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, prepareTimeout)
	defer cancel()
	start, err := p.Tasks.Start(ctx, []string{"--project", name, "publish", "--background"}, p.Env())
	if err != nil {
		return err
	}
	if p.running == nil {
		p.running, p.failed = map[string]bool{}, map[string]error{}
	}
	p.running[name] = true
	spawn := p.Spawn
	if spawn == nil {
		spawn = spawnApart
	}
	if err := spawn(start, func(err error) { p.end(name, err) }); err != nil {
		delete(p.running, name)
		return err
	}
	return nil
}

func (p *Publisher) end(name string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.running, name)
	if err != nil {
		p.failed[name] = fmt.Errorf("project %s: publish: %w: see sessionbay taskctl --project %s publication", name, err, name)
	}
}

// ended returns what failed since the last look.
func (p *Publisher) ended() []error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var failures []error
	for name, err := range p.failed {
		failures = append(failures, err)
		delete(p.failed, name)
	}
	return failures
}

// spawnApart starts it in a session of its own, so that the end of the daemon does not end it.
func spawnApart(start Start, done func(error)) error {
	cmd := exec.Command(start.Program, start.Args[1:]...)
	cmd.Env, cmd.Dir, cmd.SysProcAttr = start.Env, "/", &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { done(cmd.Wait()) }()
	return nil
}

// waits says whether the engine has to look at a project: something waits, or the settings are
// others than when nothing did. If that cannot be told, it does too, and says what is wrong.
func (p *Publisher) waits(ctx context.Context, file, name string) (bool, error) {
	raw, err := os.ReadFile(file) // a link is followed, as the engine does
	if err != nil {
		return false, err
	}
	var settings struct {
		Root    string          `json:"root"`
		Backend string          `json:"backend"`
		Publish json.RawMessage `json:"publish"`
		SQLite  struct {
			Path string `json:"path"`
		} `json:"sqlite"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return false, fmt.Errorf("its settings cannot be read: %w", err)
	}
	if settings.Backend != sqliteStore || settings.Publish == nil || !filepath.IsAbs(settings.SQLite.Path) {
		return false, nil
	}
	if p.Skips != nil && p.Skips(settings.Root) {
		return false, nil
	}
	pending, seen, err := askBoard(ctx, settings.SQLite.Path)
	if err != nil {
		return true, nil // the engine says what is wrong with it
	}
	return pending || seen != settingsDigest(name, raw), nil
}

func settingsDigest(name string, raw []byte) string {
	sum := sha256.Sum256(append([]byte(name+"\x00"), raw...))
	return hex.EncodeToString(sum[:])
}

// askBoard is the one read of a look. A board that is not there is not made, and the folder
// keeps no side files, which a read-only connection would leave behind.
func askBoard(ctx context.Context, path string) (pending bool, seen string, err error) {
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{
		"mode": {"rw"}, "_pragma": {"busy_timeout(1000)"},
	}.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return false, "", err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	db.SetMaxOpenConns(1)
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return false, "", err
	}
	if version != boardVersion {
		return false, "", fmt.Errorf("the board has version %d", version)
	}
	err = db.QueryRowContext(ctx,
		"SELECT gap_at <> '' OR EXISTS (SELECT 1 FROM queued_changes), seen FROM publication").Scan(&pending, &seen)
	return pending, seen, err
}
