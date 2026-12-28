package main

import (
	"slices"
	"strings"
	"testing"
)

func TestLoginAndLogout(t *testing.T) {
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
	t.Setenv("HELMYARD_DATA_DIR", t.TempDir())
	if code, _ := command("login"); code != exitNoDaemon {
		t.Errorf("without a daemon: %d", code)
	}
}

func TestTheLinkOfThisMachineSaysHowToOpenItFromAnother(t *testing.T) {
	code := loginCode{Code: "X", Links: []string{"http://abc.helmyard.localhost:7199/login#code=X"}}
	const how = "ssh -L 7199:127.0.0.1:7199 "
	for name, test := range map[string]struct {
		ssh, display string
		want         bool
	}{
		"over SSH":  {"10.0.0.2 5000 10.0.0.1 22", ":0", true},
		"no screen": {"", "", true},
		"at a desk": {"", ":0", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("SSH_CONNECTION", test.ssh)
			t.Setenv("DISPLAY", test.display)
			t.Setenv("WAYLAND_DISPLAY", "")
			before := goos
			goos = "linux"
			defer func() { goos = before }()
			var out strings.Builder
			code.print(&out)
			if got := strings.Contains(out.String(), how); got != test.want {
				t.Errorf("%q", out.String())
			}
			out.Reset()
			loginCode{Code: "X", Links: []string{"https://helmyard.example.com/login#code=X"}}.print(&out)
			if strings.Contains(out.String(), "ssh -L") {
				t.Errorf("a link that opens anywhere: %q", out.String())
			}
		})
	}
}
