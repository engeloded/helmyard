package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestParseVersion(t *testing.T) {
	for out, want := range map[string]string{
		"2.1.358 (Claude Code)\n":                        "2.1.358",
		"codex-cli 0.180.0\n":                            "0.180.0",
		"warning: node 22.1.0 is old\ncodex-cli 0.181.0": "0.181.0",
		"0.181.0-alpha.2":                                "0.181.0",
		"no number":                                      "",
	} {
		if got := parseVersion(out); got != want {
			t.Errorf("%q: %q, want %q", out, got, want)
		}
	}
}

func TestNewerThanTested(t *testing.T) {
	tested := Tested(store.HarnessCodex)
	for version, want := range map[string]bool{tested: false, "0.1.0": false, "0.999.0": true, "1.0.0": true, "": false} {
		if got := NewerThanTested(store.HarnessCodex, version); got != want {
			t.Errorf("%q: %v", version, got)
		}
	}
	if Tested(store.HarnessClaude) == "" || NewerThanTested(store.HarnessShell, "9.0.0") {
		t.Error("only the agents are tested")
	}
}

func TestVersionsReadsAProgramOnceUntilItChanges(t *testing.T) {
	dir := t.TempDir()
	program, runs := filepath.Join(dir, "codex"), filepath.Join(dir, "runs")
	write := func(version string) {
		script := "#!/bin/sh\necho run >>" + runs + "\necho codex-cli " + version + "\n"
		if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write("1.2.3")
	v := &Versions{Env: func() []string { return []string{"PATH=/usr/bin:/bin"} }}
	for range 2 {
		if got := v.Of(context.Background(), program); got != "1.2.3" {
			t.Fatalf("got %q", got)
		}
	}
	write("1.2.45")
	if got := v.Of(context.Background(), program); got != "1.2.45" {
		t.Fatalf("after an update: %q", got)
	}
	out, err := os.ReadFile(runs)
	if err != nil || string(out) != "run\nrun\n" {
		t.Fatalf("%q %v", out, err)
	}
	// One that does not answer is not run again at once: each look at the Settings would wait for it.
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho run >>"+runs+"\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if got := v.Of(context.Background(), program); got != "" {
			t.Fatalf("of a program that fails: %q", got)
		}
	}
	if out, err = os.ReadFile(runs); err != nil || string(out) != "run\nrun\nrun\n" {
		t.Fatalf("%q %v", out, err)
	}
	if got := v.Of(context.Background(), filepath.Join(dir, "gone")); got != "" {
		t.Fatalf("of no program: %q", got)
	}
}
