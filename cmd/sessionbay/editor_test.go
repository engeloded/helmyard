package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/install"
)

// editorHome is a home of its own, with stubs in place of the host's commands. No test here
// accepts the license, so none downloads.
func editorHome(t *testing.T) string {
	t.Helper()
	home, stubs := t.TempDir(), t.TempDir()
	for _, name := range append([]string{"SESSIONBAY_BIN"}, install.Variables...) {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", stubs)
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(home, "run"))
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	if err := os.WriteFile(filepath.Join(stubs, "systemctl"), []byte("#!/bin/sh\necho running\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestEditorCommand(t *testing.T) {
	home := editorHome(t)
	stdin := os.Stdin
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = null
	defer func() { os.Stdin = stdin; _ = null.Close() }()
	call := func(args ...string) (int, string) {
		var out, errs strings.Builder
		code := editorCommand(args, &out, &errs)
		return code, out.String() + errs.String()
	}
	for _, args := range [][]string{nil, {"what"}, {"status", "x"}, {"uninstall", "--accept-vscode-license"}} {
		if code, _ := call(args...); code != exitUsage {
			t.Errorf("%q: %d", args, code)
		}
	}
	if os.Getuid() == 0 {
		t.Skip("root is refused")
	}
	if code, out := call("install"); code != exitFailed || !strings.Contains(out, "vscode-server-license") || !strings.Contains(out, "--accept-vscode-license") {
		t.Errorf("%d %s", code, out)
	}
	for _, args := range []string{"status", "uninstall"} {
		if code, out := call(args); code != exitOK || !strings.Contains(out, "VS Code is not installed") {
			t.Errorf("%s: %d %s", args, code, out)
		}
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Errorf("something was written: %v %v", entries, err)
	}
	record := filepath.Join(home, ".local", "share", "sessionbay", "editor", "installed.json")
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(`{"version":"0.1","socket":"/unused.sock"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := call("status"); code != exitOK || !strings.Contains(out, "VS Code 0.1: not running") || !strings.Contains(out, "comes with ") {
		t.Errorf("%d %s", code, out)
	}
}
