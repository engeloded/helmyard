package tasks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (r *rig) ready() Ready {
	r.t.Helper()
	out, err := r.Ready(context.Background())
	r.check(err)
	return out
}

func TestReadySaysWhatStartWouldDo(t *testing.T) {
	r := newRig(t)
	if got := r.ready(); got != (Ready{Version: "3.13"}) {
		t.Errorf("before an install: %+v", got)
	}
	if _, err := os.Stat(r.DataDir); err == nil {
		t.Error("asking made a folder")
	}
	r.check(r.install(false))
	if got := r.ready(); got != (Ready{Installed: true, Usable: true, Version: "3.13"}) {
		t.Errorf("without the server: %+v", got)
	}
	r.check(r.install(true))
	all := Ready{Installed: true, Usable: true, MCP: true, Version: "3.13"}
	if got := r.ready(); got != all {
		t.Errorf("with all: %+v", got)
	}

	r.fails[askServer] = "No module named mcp"
	if got := r.ready(); !got.Usable || got.MCP {
		t.Errorf("with packages that do not work: %+v", got)
	}
	delete(r.fails, askServer)
	r.fails[askSQLite] = "No module named _sqlite3"
	if got := r.ready(); got.Usable || !strings.Contains(got.Problem, "no SQLite") {
		t.Errorf("a Python without SQLite: %+v", got)
	}
	if err := r.install(false); err == nil || !strings.Contains(err.Error(), "no SQLite") {
		t.Errorf("an install takes a Python without SQLite: %v", err)
	}
	delete(r.fails, askSQLite)

	// The engine of another program is taken over at the first start, which asks the recorded Python.
	r.Engine = files("two")
	if got := r.ready(); got != all {
		t.Errorf("after an upgrade: %+v", got)
	}
	r.version = "3 10"
	if got := r.ready(); got.Usable || !got.Installed || !strings.HasPrefix(got.Problem, "Python 3.11 or later is needed (") || got.Version != "" {
		t.Errorf("a Python that became older: %+v", got)
	}
	r.version = "3 13"
	r.check(os.Remove(r.python()))
	if got := r.ready(); got.Usable || !strings.Contains(got.Problem, "none was found") {
		t.Errorf("a Python that is gone: %+v", got)
	}
}

func TestReadyNeedsAWholeEngine(t *testing.T) {
	r := newRig(t)
	r.check(r.install(false))
	name, _, err := r.hashes()
	r.check(err)
	r.check(os.Remove(filepath.Join(r.enginePath(name), startFile)))
	if got := r.ready(); got.Usable || got.Problem != "" {
		t.Errorf("a file is missing: %+v", got)
	}
	r.check(r.install(false))
	r.write(r.recordPath(name), "{")
	if got := r.ready(); got.Installed || got.Problem != "" {
		t.Errorf("a broken record: %+v", got)
	}
}
