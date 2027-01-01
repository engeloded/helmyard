package main

import (
	"slices"
	"strings"
	"testing"
)

func TestLoginAndLogout(t *testing.T) {
	atADesk(t)
	d := daemonIn(t)
	code, out := command("login")
	if code != exitOK || !strings.Contains(out, "Code: ABCDEFGH1234") || !strings.Contains(out, "http://app.example/login#code=ABCDEFGH1234\n") {
		t.Errorf("%d %q", code, out)
	}
	if code, out = command("login", "--json"); code != exitOK || out != loginJSON {
		t.Errorf("%d %q", code, out)
	}
	if code, out = command("logout"); code != exitOK || !strings.Contains(out, "ended: 2") {
		t.Errorf("%d %q", code, out)
	}
	want := []string{"POST /api/login/code", "POST /api/login/code", "DELETE /api/logins"}
	if !slices.Equal(d.asked, want) {
		t.Errorf("%q", d.asked)
	}
	for _, args := range [][]string{{"login", "x"}, {"logout", "x"}, {"login", "--", "x"}} {
		if code, _ := command(args...); code != exitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
	t.Setenv("SESSIONBAY_DATA_DIR", t.TempDir())
	if code, _ := command("login"); code != exitNoDaemon {
		t.Errorf("without a daemon: %d", code)
	}
}

// atADesk has the test run as in a terminal on the machine's own screen.
func atADesk(t *testing.T) {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("DISPLAY", ":0")
}
