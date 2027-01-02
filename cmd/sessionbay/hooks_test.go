package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The hook files are those below the temporary home only: the program gets nothing of the
// test's environment.
func TestHooksInstallStatusAndUninstall(t *testing.T) {
	h := newHome(t)
	h.more = []string{"SESSIONBAY_SESSION_PATH=/usr/bin:/bin"} // and no agents of this machine
	claude := filepath.Join(h.dir, ".claude", "settings.json")
	codex := filepath.Join(h.dir, ".codex", "hooks.json")

	code, out := h.exit("hooks", "status")
	if code != exitOK || !strings.Contains(out, claude+": not installed") || !strings.Contains(out, codex+": not installed") {
		t.Fatal(code, out)
	}
	code, out = h.exit("hooks", "install", "--dry-run")
	if code != exitOK || !strings.Contains(out, "would set the Stop hook") {
		t.Fatal(code, out)
	}
	if _, err := os.Stat(claude); err == nil {
		t.Fatal("the dry run wrote")
	}
	code, out = h.exit("hooks", "install")
	if code != exitOK || !strings.Contains(out, "set the Notification hook") || !strings.Contains(out, "approve") {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "status"); code != exitOK || !strings.Contains(out, claude+": installed") {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "install"); code != exitOK || !strings.Contains(out, "nothing to change") {
		t.Fatal(code, out)
	}
	// There is no Codex in this PATH, so nothing is approved.
	if code, out = h.exit("hooks", "status"); !strings.Contains(out, "approval not known") {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "approve"); code != exitFailed || !strings.Contains(out, "type /hooks") {
		t.Fatal(code, out)
	}
	fake, err := filepath.Abs("../../internal/hooks/testdata/fake-codex.py")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(h.dir, "codex")
	if err := os.Symlink(fake, bin); err != nil {
		t.Fatal(err)
	}
	h.config("agents: {mine: {harness: codex, command: [" + bin + "]}}\n")
	if code, out = h.exit("hooks", "approve", "--dry-run"); code != exitOK || !strings.Contains(out, "would approve the Stop hook: ") {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "status"); !strings.Contains(out, "not approved") {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "approve"); code != exitOK || !strings.Contains(out, filepath.Join(h.dir, ".codex", "config.toml")) {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "status"); !strings.Contains(out, codex+": installed, approved") {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "uninstall"); code != exitOK || !strings.Contains(out, "remove the Stop hook") {
		t.Fatal(code, out)
	}

	other := filepath.Join(h.dir, "other.json")
	if code, out = h.exit("hooks", "install", "--claude-settings", other, "--codex-hooks", filepath.Join(h.dir, "c.json")); code != exitOK {
		t.Fatal(code, out)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	// One agent's unusable file does not keep the other from being served.
	if err := os.WriteFile(claude, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out = h.exit("hooks", "install"); code != exitFailed || !strings.Contains(out, "codex") && !strings.Contains(out, ".codex") {
		t.Fatal(code, out)
	}
	if code, out = h.exit("hooks", "status"); code != exitFailed {
		t.Fatal(code, out)
	}
	for _, args := range [][]string{{"hooks"}, {"hooks", "other"}, {"hooks", "install", "extra"}, {"hooks", "install", "--nope"}} {
		if code, out = h.exit(args...); code != exitUsage {
			t.Fatal(args, code, out)
		}
	}
}

// Without an answer of the login shell the files are those of this terminal, which is said in its words.
func TestHooksWithoutTheLoginShell(t *testing.T) {
	h := newHome(t)
	named := filepath.Join(h.dir, "named")
	h.more = []string{"SHELL=/bin/bash", "CLAUDE_CONFIG_DIR=" + named, "SESSIONBAY_SESSION_PATH=/usr/bin:/bin"}
	if err := os.WriteFile(filepath.Join(h.dir, ".profile"), []byte("exit 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := h.exit("hooks", "install")
	if code != exitOK || !strings.Contains(out, "your login shell could not be asked") || !strings.Contains(out, "this terminal's own") ||
		strings.Contains(out, "daemon") || !strings.Contains(out, filepath.Join(named, "settings.json")+": set the Stop hook") {
		t.Fatal(code, out)
	}
}

// A hook says nothing and succeeds, whatever it gets.
func TestHookIsSilent(t *testing.T) {
	h := newHome(t)
	for _, args := range [][]string{{"hook", "claude"}, {"hook", "codex"}, {"hook"}, {"hook", "x", "y"}} {
		if code, out := h.exit(args...); code != exitOK || out != "" {
			t.Fatal(args, code, out)
		}
	}
}
