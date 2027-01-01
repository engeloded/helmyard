package main

import (
	"bytes"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/store"
)

// The same refusals as above, in this process.
func TestRefusals(t *testing.T) {
	h := newHome(t)
	t.Setenv("HOME", h.dir)
	t.Setenv("SESSIONBAY_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", h.dir)
	t.Setenv("SESSIONBAY_DATA_DIR", filepath.Join(h.dir, "data"))
	t.Setenv("SESSIONBAY_TMUX_DIR", filepath.Join(h.dir, "run"))
	want := func(code int, said string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		if got := run(args, &out, &out); got != code || !strings.Contains(out.String(), said) {
			t.Errorf("%v: %d %q", args, got, out.String())
		}
	}
	want(exitOK, "no file", "config", "check")
	h.config("hook_folders: [~/nowhere]\n")
	want(exitOK, "warning", "config", "check")
	h.config("nope: 1\n")
	want(exitUsage, "unknown key", "config", "check")
	want(service.ExitRefused, "unknown key", "serve")
	h.config("")
	want(service.ExitRefused, "IP address", "serve", "--addr", ":7171")
	h.config("listen: here\n")
	want(service.ExitRefused, "listen: needs an IP address", "serve")
	h.config("")

	ledger, err := store.Open(filepath.Join(h.dir, "data", "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	want(service.ExitInUse, "runs already", "serve", "--addr", "127.0.0.1:0")
	if runtime.GOOS == "darwin" {
		return // it needs no runtime folder
	}
	t.Setenv("SESSIONBAY_TMUX_DIR", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	want(exitFailed, "XDG_RUNTIME_DIR", "serve", "--addr", "127.0.0.1:0")
}
