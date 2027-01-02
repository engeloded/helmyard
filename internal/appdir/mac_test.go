package appdir_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/service"
)

func TestPlacesOnAMac(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{"XDG_RUNTIME_DIR": "/run/elsewhere"}
	get := func(name string) string { return env[name] }
	p, err := appdir.FindOn("darwin", home, get)
	if err != nil {
		t.Fatal(err)
	}
	// There is no runtime folder, and one that only a shell names would split it from the daemon.
	if want := filepath.Join(home, ".local", "share", "sessionbay", "run"); p.TmuxDir != want || len(p.Set) != 0 {
		t.Errorf("tmux folder %q, set %v", p.TmuxDir, p.Set)
	}
	unit := appdir.UnitFileOn("darwin", home)
	if want := filepath.Join(home, "Library", "LaunchAgents", "local.sessionbay.plist"); unit != want {
		t.Errorf("unit file %q", unit)
	}
	// A shell without the variables of the install finds them in the property list.
	plist, err := service.LaunchAgent(service.Agent{Shell: "/bin/zsh", Program: "/p", Log: "/l",
		Env: map[string]string{"SESSIONBAY_DATA_DIR": "/elsewhere/data", "PATH": "/bin"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(unit), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unit, plist, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err = appdir.FindOn("darwin", home, func(string) string { return "" })
	if err != nil || p.Data != "/elsewhere/data" || p.TmuxDir != "/elsewhere/data/run" {
		t.Errorf("%+v %v", p, err)
	}
	// Linux reads its own unit and knows nothing of that list.
	p, err = appdir.FindOn("linux", home, get)
	if err != nil || p.TmuxDir != "/run/elsewhere/sessionbay" || p.Data == "/elsewhere/data" {
		t.Errorf("%+v %v", p, err)
	}
}
