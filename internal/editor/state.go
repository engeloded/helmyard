package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"time"
)

const (
	recordName  = "installed.json"
	dialTimeout = time.Second
)

// State is what others see of the editor. It is read anew each time, so an install or an
// uninstall needs no restart of the daemon.
type State struct {
	Installed bool
	Version   string
	Commit    string
	// Socket is where the editor listens.
	Socket string
}

// Running reports whether the editor listens. A socket can outlive an editor that was killed.
func (s State) Running() bool {
	if !s.Installed {
		return false
	}
	info, err := os.Stat(s.Socket)
	if err != nil || info.Mode()&fs.ModeSocket == 0 {
		return false
	}
	conn, err := net.DialTimeout("unix", s.Socket, dialTimeout)
	if err != nil {
		return false
	}
	_ = conn.Close() // it was only a look
	return true
}

// Read is the state of the editor in the app's data folder.
func Read(dataDir string) (State, error) {
	r, err := readRecord(Dir(dataDir))
	return r.state(), err
}

func (r record) state() State {
	return State{Installed: r.Version != "", Version: r.Version, Commit: r.Commit, Socket: r.Socket}
}

// Dir is the editor's folder in the app's data folder.
func Dir(dataDir string) string { return filepath.Join(dataDir, "editor") }

// SettingsFile holds the settings of the editor's host, which hold for every browser.
func SettingsFile(dataDir string) string {
	return filepath.Join(serverData(Dir(dataDir)), "data", "Machine", "settings.json")
}

// serverData is the user's part: settings and extensions.
func serverData(dir string) string { return filepath.Join(dir, "data") }

// record is installed.json. Version is set once the editor's service was started.
type record struct {
	License license `json:"license"`
	Version string  `json:"version,omitempty"`
	Commit  string  `json:"commit,omitempty"`
	Socket  string  `json:"socket,omitempty"`
	// Started is the hash of the unit that the service was last started with.
	Started string `json:"started,omitempty"`
}

// license is the user's acceptance.
type license struct {
	Version    string    `json:"version"`
	Link       string    `json:"link"`
	AcceptedAt time.Time `json:"accepted_at"`
}

// readRecord returns an empty one where there is none.
func readRecord(dir string) (record, error) {
	path := filepath.Join(dir, recordName)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, nil
	}
	var r record
	if err == nil {
		err = json.Unmarshal(raw, &r)
	}
	if err != nil {
		return record{}, fmt.Errorf("editor: %s cannot be read: %w", path, err)
	}
	return r, nil
}

func (r record) save(dir string) error {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, recordName), append(raw, '\n'), 0o600)
}

// writeFile replaces the file in one step.
func writeFile(path string, content []byte, mode fs.FileMode) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.Write(content)
	if err = errors.Join(err, f.Chmod(mode), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
