// Package tasks installs the ticket engine that the program carries, starts it and removes it.
//
// In the folder "tasks" of the data there is
//
//	engine/<hash of the engine>/            the engine's files
//	mcp/<hash of packages and Python>/      a Python environment for the MCP server
//	installed/<hash of the engine>.json     a record, written last
//	boards/<project>.db                     tickets, made by the engine and removed by nobody
//
// Nothing of an older program is replaced: a server that runs keeps its files, and an older
// program that is put back finds its own again. Only an uninstall removes them.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/service"
)

const (
	folderName    = "tasks"
	engineDir     = "engine"
	mcpDir        = "mcp"
	installedDir  = "installed"
	boardsDir     = "boards"
	recordSuffix  = ".json"
	stagePattern  = ".new-*"
	installAdvice = "run sessionbay tasks install"
)

// Folders are all that an install makes in the tasks folder of the data, and an uninstall
// removes. The folder "boards" beside them holds the databases of projects, so it is not here.
var Folders = []string{engineDir, mcpDir, installedDir}

// Tasks is the ticket engine of one user.
type Tasks struct {
	DataDir, ConfigDir string
	// Engine holds the engine's files.
	Engine   fs.FS
	Run      service.Runner
	LookPath func(string) (string, error)
	Out      io.Writer
}

// Dir is the engine's folder in the app's data folder.
func Dir(dataDir string) string { return filepath.Join(dataDir, folderName) }

// SettingsDir holds one file for each project, in the folder of the configuration.
func SettingsDir(configDir string) string { return filepath.Join(configDir, folderName) }

func (t *Tasks) path(names ...string) string {
	return filepath.Join(append([]string{Dir(t.DataDir)}, names...)...)
}

func (t *Tasks) say(format string, args ...any) { fmt.Fprintf(t.Out, format+"\n", args...) }

// record says that an engine is complete, and which Python runs it.
type record struct {
	Python string `json:"python"`
	// Version is the Python's, such as 3.13.
	Version     string    `json:"version"`
	InstalledAt time.Time `json:"installed_at"`
}

func (t *Tasks) recordPath(engine string) string {
	return t.path(installedDir, engine+recordSuffix)
}

// read returns the record of one engine, nil when there is none.
func (t *Tasks) read(engine string) (*record, error) {
	path := t.recordPath(engine)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	r := &record{}
	if err == nil {
		err = json.Unmarshal(raw, r)
	}
	if err == nil && (r.Python == "" || r.Version == "") {
		err = errors.New("it names no Python")
	}
	if err != nil {
		return nil, fmt.Errorf("tasks: %s cannot be read: %w: %s", path, err, installAdvice)
	}
	return r, nil
}

// latest returns the newest record of any engine, nil when there is none.
func (t *Tasks) latest() (*record, error) {
	entries, err := os.ReadDir(t.path(installedDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("tasks: %w", err)
	}
	var newest *record
	for _, entry := range entries {
		engine, ok := strings.CutSuffix(entry.Name(), recordSuffix)
		if !ok || strings.HasPrefix(engine, ".") {
			continue
		}
		r, err := t.read(engine)
		if err != nil {
			return nil, err
		}
		if r != nil && (newest == nil || r.InstalledAt.After(newest.InstalledAt)) {
			newest = r
		}
	}
	return newest, nil
}

// Status is how the engine is.
type Status struct {
	Installed bool
	// Python runs the engine, and is there or Missing.
	Python, Version string
	Missing         bool
	// MCP says that the MCP server can start.
	MCP bool
}

// Status reads it from the files. An engine of another program counts as installed, since the
// first use unpacks this one's.
func (t *Tasks) Status() (Status, error) {
	engine, list, err := t.hashes()
	if err != nil {
		return Status{}, err
	}
	r, err := t.read(engine)
	if err == nil && r == nil {
		r, err = t.latest()
	}
	if err != nil || r == nil {
		return Status{}, err
	}
	_, missing := os.Stat(r.Python)
	_, noServer := os.Stat(t.environment(list, r.Version).python())
	return Status{Installed: true, Python: r.Python, Version: r.Version, Missing: missing != nil, MCP: noServer == nil}, nil
}

// locked runs do while no other process changes the tasks folder, which it makes. The lock is
// on the folder itself, so that nothing is left of it.
func (t *Tasks) locked(ctx context.Context, do func() error) error {
	if err := appdir.Prepare(t.DataDir); err != nil {
		return err
	}
	for {
		if err := t.makeFolder(t.path()); err != nil {
			return err
		}
		folder, err := os.Open(t.path())
		if errors.Is(err, fs.ErrNotExist) {
			continue // an uninstall was faster
		}
		if err != nil {
			return fmt.Errorf("tasks: %w", err)
		}
		if err = lock(ctx, folder); err == nil && same(folder, t.path()) {
			err = do()
			return errors.Join(err, folder.Close())
		}
		if err = errors.Join(err, folder.Close()); err != nil {
			return fmt.Errorf("tasks: %w", err)
		}
	}
}

func lock(ctx context.Context, f *os.File) error {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// same reports that the open folder is still the one at path.
func same(f *os.File, path string) bool {
	open, err := f.Stat()
	at, atErr := os.Lstat(path)
	return err == nil && atErr == nil && os.SameFile(open, at)
}

// makeFolder makes a private folder, and refuses a link or a file in its place: what is
// behind a link is not ours to change.
func (t *Tasks) makeFolder(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("tasks: %w", err)
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // removed again; whoever uses it finds out
	}
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s is not a folder: move it away", path)
	}
	if err != nil {
		return fmt.Errorf("tasks: %w", err)
	}
	return nil
}
