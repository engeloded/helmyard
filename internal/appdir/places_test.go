package appdir

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/engeloded/sessionbay/internal/service"
)

func TestAShellWithoutTheVariablesFindsTheFolders(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{DataEnv, ConfigEnv, TmuxEnv, "XDG_DATA_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_RUNTIME_DIR", "/run/me")
	expect := func(data, config, tmux string, named bool) {
		t.Helper()
		gotData, err := DataDir()
		gotConfig, gotNamed, err2 := ConfigFile()
		gotTmux, err3 := TmuxDir()
		if err != nil || err2 != nil || err3 != nil || gotData != data || gotConfig != config || gotTmux != tmux || gotNamed != named {
			t.Errorf("%q %q %v %q, %v %v %v", gotData, gotConfig, gotNamed, gotTmux, err, err2, err3)
		}
	}
	usual := filepath.Join(home, ".local", "share", "sessionbay")
	usualConfig := filepath.Join(home, ".config", "sessionbay", "config.yaml")
	// macOS has no runtime folder: there the socket is with the data.
	sockets := func(data string) string {
		if runtime.GOOS == "darwin" {
			return filepath.Join(data, "run")
		}
		return "/run/me/sessionbay"
	}
	expect(usual, usualConfig, sockets(usual), false)

	kept := Places{Set: map[string]string{DataEnv: "/old data", ConfigEnv: "/old.yaml", AddrEnv: "127.0.0.1:1"}}
	if err := kept.Remember(home); err != nil {
		t.Fatal(err)
	}
	expect("/old data", "/old.yaml", sockets("/old data"), true)

	// The unit of an install that is there counts more, and the shell's own variable most.
	unit, err := service.DaemonUnit(map[string]string{DataEnv: "/my data", TmuxEnv: "/sockets"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(UnitFile(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(UnitFile(home), unit, 0o600); err != nil {
		t.Fatal(err)
	}
	expect("/my data", usualConfig, "/sockets", false)
	t.Setenv(DataEnv, "/now")
	expect("/now", usualConfig, "/sockets", false)
	t.Setenv(DataEnv, "")

	if err := os.Remove(UnitFile(home)); err != nil {
		t.Fatal(err)
	}
	if err := (Places{}).Remember(home); err != nil {
		t.Fatal(err)
	}
	expect(usual, usualConfig, sockets(usual), false)
}
