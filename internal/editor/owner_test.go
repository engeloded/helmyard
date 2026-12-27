package editor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func eachSystem(t *testing.T, do func(t *testing.T, r *rig, started string)) {
	t.Run("linux", func(t *testing.T) { do(t, newRig(t), "systemctl --user restart") })
	t.Run("mac", func(t *testing.T) { do(t, newMac(t), "launchctl bootstrap") })
}

// The editor's terminals must outlive an install from another terminal, or from the daemon.
func TestAnotherTerminalDoesNotRestartTheEditorOnAMac(t *testing.T) {
	r := newMac(t)
	r.check(r.install(true))
	before, err := os.ReadFile(r.e.unitPath())
	r.check(err)
	r.calls = nil
	other := map[string]string{"PATH": "/other:/usr/bin", "LANG": "he_IL.UTF-8", "SHELL": "/bin/bash"}
	r.e.Env = other
	r.check(r.install(false))
	after, err := os.ReadFile(r.e.unitPath())
	r.check(err)
	if !bytes.Equal(before, after) || r.count("launchctl boot") != 0 {
		t.Errorf("%q\n%s", r.calls, after)
	}
	// One that has to start anew takes what the terminal has now.
	r.e.Pin.Commit = "other"
	r.check(r.install(false))
	if after, err = os.ReadFile(r.e.unitPath()); err != nil || !strings.Contains(string(after), "/other:/usr/bin") || r.count("launchctl bootstrap") != 1 {
		t.Errorf("%v %q\n%s", err, r.calls, after)
	}
}

func TestTheEditorOfAnotherDataFolderIsLeftAlone(t *testing.T) {
	eachSystem(t, func(t *testing.T, r *rig, _ string) {
		r.check(r.install(true))
		before, err := os.ReadFile(r.e.unitPath())
		r.check(err)
		r.calls, r.downloads = nil, 0
		second := *r.e
		second.DataDir = filepath.Join(r.home, "d") // the beginning of the other's name on a Mac
		if err := second.Install(context.Background(), true); err == nil || !strings.Contains(err.Error(), "another data folder") {
			t.Errorf("%v", err)
		}
		r.check(second.Uninstall(context.Background(), true))
		after, err := os.ReadFile(r.e.unitPath())
		if err != nil || !bytes.Equal(before, after) || !r.state().Running() || r.downloads != 0 {
			t.Errorf("%v %q", err, r.calls)
		}
		for _, verb := range []string{"launchctl boot", "systemctl --user restart", "systemctl --user disable", "systemctl --user enable"} {
			if r.count(verb) != 0 {
				t.Errorf("%q", r.calls)
			}
		}
	})
}

func TestInstallRepairsAnEditorThatDoesNotListen(t *testing.T) {
	eachSystem(t, func(t *testing.T, r *rig, started string) {
		r.e.Grace = 20 * time.Millisecond
		r.check(r.install(true))
		r.stop()
		r.active = true
		r.calls = nil
		r.check(r.install(false))
		if r.count(started) != 1 || !r.state().Running() {
			t.Errorf("%q", r.calls)
		}
	})
}
