package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/service"
)

// launchd restarts whatever ends badly, so what a restart cannot mend ends well under it.
func TestServeUnderLaunchd(t *testing.T) {
	h := newHome(t)
	t.Setenv("HOME", h.dir)
	t.Setenv("SESSIONBAY_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", h.dir)
	t.Setenv("SESSIONBAY_DATA_DIR", filepath.Join(h.dir, "data"))
	t.Setenv("SESSIONBAY_TMUX_DIR", filepath.Join(h.dir, "run"))
	h.config("nope: 1\n")
	var out strings.Builder
	if code := run([]string{"serve", "--launchd"}, &out, &out); code != exitOK || !strings.Contains(out.String(), "unknown key") {
		t.Errorf("%d %s", code, out.String())
	}
	if code := run([]string{"serve"}, &out, &out); code != service.ExitRefused {
		t.Errorf("without the flag: %d", code)
	}
}

func TestVSCodeOnAMac(t *testing.T) {
	home := editorHome(t)
	goos = "darwin"
	defer func() { goos = hostOS }()
	h, err := host(&strings.Builder{})
	if err != nil {
		t.Fatal(err)
	}
	if h.Editor == nil || h.OS != "darwin" || h.Home != home || h.InEditor {
		t.Errorf("%+v", h)
	}
	e, err := editorOf(h)
	if err != nil {
		t.Fatal(err)
	}
	if e.OS != "darwin" || e.UID != h.UID || !strings.Contains(e.Env["PATH"], "/opt/homebrew/bin") {
		t.Errorf("%+v", e)
	}
	t.Setenv("TMPDIR", editor.MacSocketDir(e.DataDir))
	if h, err = host(&strings.Builder{}); err != nil || !h.InEditor {
		t.Errorf("a terminal of the editor: %v", err)
	}
}

func TestTheEditorIsNotChangedFromItsOwnTerminal(t *testing.T) {
	editorHome(t)
	goos = "darwin"
	defer func() { goos = hostOS }()
	h, err := host(&strings.Builder{})
	if err != nil {
		t.Fatal(err)
	}
	e, err := editorOf(h)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", editor.MacSocketDir(e.DataDir))
	for verb, want := range map[string]int{"install": exitFailed, "uninstall": exitFailed, "status": exitOK} {
		var out, errs strings.Builder
		if got := editorCommand([]string{verb}, &out, &errs); got != want || (want == exitFailed) != strings.Contains(errs.String(), "inside SessionBay's VS Code") {
			t.Errorf("%s: %d %s", verb, got, errs.String())
		}
	}
}

func TestLoginOnAMacTellsOfSafari(t *testing.T) {
	atADesk(t)
	c := loginCode{Links: []string{"http://ab.sessionbay.localhost:7171/login#code=X", "https://app.example/login#code=X"}}
	for system, want := range map[string]int{"darwin": 1, "linux": 0} {
		goos = system
		var out strings.Builder
		c.print(&out)
		if got := strings.Count(out.String(), "\n  127.0.0.1 ab.sessionbay.localhost\n"); got != want || strings.Count(out.String(), "Safari") != want {
			t.Errorf("%s: %s", system, out.String())
		}
	}
	goos = "darwin"
	defer func() { goos = hostOS }()
	t.Setenv("SSH_CONNECTION", "10.0.0.2 5000 10.0.0.1 22") // then the browser is on another computer
	var out strings.Builder
	c.print(&out)
	if strings.Contains(out.String(), "/etc/hosts") || !strings.Contains(out.String(), "Other ways") {
		t.Errorf("%s", out.String())
	}
}
