package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An agent that is a script finds what runs it as in a session, whose PATH is not the daemon's, and
// gets none of the daemon's own tokens.
func TestTheVersionOfAnAgentIsAskedAsInASession(t *testing.T) {
	r := newRig(t)
	const withheld = "TEST_NTFY_TOKEN"
	t.Setenv(withheld, "made-up")
	r.opts.Config.Alerts.Ntfy.TokenEnv = withheld
	// As in an installed SessionBay: nothing names the PATH, so the supervisor finds it.
	t.Setenv("SESSIONBAY_SESSION_PATH", r.opts.SessionPath)
	r.opts.SessionPath = ""
	bin, asked := filepath.Join(r.dir, "bin"), filepath.Join(r.dir, "asked")
	r.check(os.WriteFile(filepath.Join(bin, "made-up-node"), []byte("#!/bin/sh\necho \"token:$"+withheld+"\" >"+asked+"\necho codex-cli 1.2.3\n"), 0o700))
	program := filepath.Join(bin, "codex")
	r.check(os.Remove(program))
	r.check(os.WriteFile(program, []byte("#!/usr/bin/env made-up-node\n"), 0o700))
	d, _ := r.serve()
	if _, got := r.get(d, "/api/agents/versions"); !strings.Contains(got, `"version":"1.2.3"`) {
		t.Errorf("no version in %s", got)
	}
	if got, err := os.ReadFile(asked); err != nil || string(got) != "token:\n" {
		t.Errorf("%q %v", got, err)
	}
}
