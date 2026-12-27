package tmux

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A systemd below 253 refuses OOMPolicy on a scope. The server still gets a scope of its own,
// without that property.
func TestAScopeIsTriedAgainWithoutOOMPolicy(t *testing.T) {
	r := newRig(t)
	stubs := t.TempDir()
	calls := filepath.Join(stubs, "calls")
	script := "#!/bin/sh\necho \"$*\" >>'" + calls + "'\n" +
		"case \"$*\" in *OOMPolicy*) echo 'Unknown assignment: OOMPolicy=continue' >&2; exit 1;; esac\n" +
		"while [ \"$1\" != -- ]; do shift; done; shift; exec \"$@\"\n"
	if err := os.WriteFile(filepath.Join(stubs, "systemd-run"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	r.useSystemd = true
	if err := r.ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "OOMPolicy") || strings.Contains(lines[1], "OOMPolicy") ||
		!strings.Contains(lines[1], "--scope") || !strings.Contains(lines[1], "start-server") {
		t.Errorf("%q", lines)
	}
	r.run("show-options", "-gv", "exit-empty") // the server answers
}
