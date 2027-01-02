package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/tasks"
	engine "github.com/engeloded/sessionbay/tasks"
)

// waitingBoard installs an engine whose Python only notes that it was started, and a published
// board with one change that waits. It returns the note and the board.
func (r *rig) waitingBoard() (asked, board string) {
	r.t.Helper()
	asked, board = filepath.Join(r.dir, "asked"), filepath.Join(r.dir, "shop.db")
	python := filepath.Join(r.dir, "bin", "python3")
	r.check(os.WriteFile(python, fmt.Appendf(nil, "#!/bin/sh\necho \"$@\" >> '%s'\n", asked), 0o700))
	r.opts.Tasks = &tasks.Tasks{
		DataDir: r.opts.DataDir, ConfigDir: filepath.Join(r.dir, "config"), Engine: engine.Files, Out: io.Discard,
		LookPath: func(string) (string, error) { return python, nil },
		Run:      func(context.Context, string, ...string) (string, error) { return "3 13 " + python + "\n", nil },
	}
	r.check(r.opts.Tasks.Install(context.Background(), false))

	settings := filepath.Join(tasks.SettingsDir(r.opts.Tasks.ConfigDir), "shop.json")
	r.check(os.MkdirAll(filepath.Dir(settings), 0o700))
	raw := fmt.Appendf(nil, `{"root": %q, "backend": "sqlite", "sqlite": {"path": %q}, "publish": {"remote": "/srv/tickets.git"}}`, r.dir, board)
	r.check(os.WriteFile(settings, raw, 0o600))
	// The board knows these settings, so the change is the only reason to start the engine.
	seen := sha256.Sum256(append([]byte("shop\x00"), raw...))
	db, err := sql.Open("sqlite", "file:"+board)
	r.check(err)
	for _, statement := range []string{"PRAGMA user_version = 3", "CREATE TABLE publication (gap_at TEXT, seen TEXT)",
		fmt.Sprintf("INSERT INTO publication VALUES ('', '%x')", seen), "CREATE TABLE queued_changes (change INTEGER)", "INSERT INTO queued_changes VALUES (1)"} {
		_, err := db.Exec(statement)
		r.check(err)
	}
	r.check(db.Close())
	return asked, board
}

// A board that waits is sent without any setting, and only while the engine is installed. Without it nothing is
// started and the board is not touched.
func TestBoardsArePublishedOnlyWithTheEngine(t *testing.T) {
	r := newRig(t)
	asked, board := r.waitingBoard()
	r.check(r.opts.Tasks.Uninstall(context.Background()))
	before, err := os.ReadFile(board)
	r.check(err)

	d, stop := r.serve()
	r.check(d.publisher.Look(context.Background()))
	stop()
	if said, err := os.ReadFile(asked); err == nil {
		t.Errorf("the engine was started: %s", said)
	}
	after, err := os.ReadFile(board)
	r.check(err)
	if !bytes.Equal(before, after) {
		t.Error("the board was changed")
	}

	r.check(r.opts.Tasks.Install(context.Background(), false))
	_, stop = r.serve()
	defer stop()
	r.waitFor("the waiting change is not sent", func() bool {
		said, _ := os.ReadFile(asked)
		return bytes.HasSuffix(said, []byte("--project shop publish --background\n"))
	})
}

// Where there is no board, the publisher does nothing.
func TestNothingHappensWithoutABoard(t *testing.T) {
	r := newRig(t)
	asked := filepath.Join(r.dir, "asked")
	r.opts.Tasks = &tasks.Tasks{
		DataDir: r.opts.DataDir, ConfigDir: filepath.Join(r.dir, "config"), Engine: engine.Files, Out: io.Discard,
		LookPath: func(string) (string, error) { t.Error("Python was looked for"); return "", os.ErrNotExist },
		Run: func(context.Context, string, ...string) (string, error) {
			t.Error("a program was run")
			return "", os.ErrNotExist
		},
	}
	d, stop := r.serve()
	defer stop()
	r.check(d.publisher.Look(context.Background()))
	for _, path := range []string{asked, tasks.Dir(r.opts.DataDir), r.opts.Tasks.ConfigDir} {
		if _, err := os.Stat(path); err == nil {
			t.Error("made", path)
		}
	}
}
