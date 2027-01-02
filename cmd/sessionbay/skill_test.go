package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/agentskill"
)

// The folders are those below the temporary home only, as for the hooks.
func TestSkillInstallStatusAndUninstall(t *testing.T) {
	h := newHome(t)
	bin := filepath.Join(h.dir, "bin")
	h.more = []string{"SESSIONBAY_SESSION_PATH=" + bin, "PATH=" + bin}
	claude := filepath.Join(h.dir, ".claude", "skills", "sessionbay", "SKILL.md")
	codex := filepath.Join(h.dir, ".agents", "skills", "sessionbay", "SKILL.md")
	there := func(path string) bool { _, err := os.Stat(path); return err == nil }
	says := func(code int, want string, args ...string) {
		t.Helper()
		if got, out := h.exit(append([]string{"skill"}, args...)...); got != code || !strings.Contains(out, want) {
			t.Errorf("%q: %d %s", args, got, out)
		}
	}
	says(exitFailed, "neither Claude Code nor Codex is found", "install")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	says(exitOK, claude+": not installed", "status")
	says(exitOK, claude+": would write the skill", "install", "--dry-run")
	if there(claude) {
		t.Error("the dry run wrote")
	}
	// Only the agent that is here gets it, unless the other one is named.
	says(exitOK, "tokens to every session", "install")
	if !there(claude) || there(codex) {
		t.Error("not for the agents of this machine")
	}
	says(exitOK, codex+": write the skill", "install", "codex")
	says(exitOK, "nothing to change", "install", "claude")
	says(exitOK, codex+": installed", "status", "codex")
	says(exitOK, codex+": remove the skill", "uninstall")
	if there(claude) || there(codex) {
		t.Error("it stays")
	}
	// A link of the user to the other agent's folder, which is not there yet.
	if err := os.Symlink(filepath.Dir(codex), filepath.Dir(claude)); err != nil {
		t.Fatal(err)
	}
	says(exitOK, claude+": nothing to change: ", "install", "claude", "codex")
	says(exitOK, codex+": remove the skill", "uninstall")
	// The same with one folder of all skills for both.
	skills := func(file string) string { return filepath.Dir(filepath.Dir(file)) }
	for _, folder := range []string{skills(claude), skills(codex)} {
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(skills(codex), skills(claude)); err != nil {
		t.Fatal(err)
	}
	says(exitOK, codex+": ", "install", "claude", "codex")
	if !there(claude) || !there(codex) {
		t.Error("it is not installed through the link")
	}
	says(exitOK, codex+": remove the skill", "uninstall")
	says(exitUsage, "sessionbay skill install", "install", "cursor")
	says(exitUsage, "sessionbay skill install")
}

func TestHelpOfOneCommand(t *testing.T) {
	for name, want := range map[string][]string{
		"list": {"--all", "--json"}, "label": {"group NAME | label NAME", "--session"}, "wait": {"exit code 4", "(default 30m0s)", "(default finished,needs_you,crashed,stopped)"},
		"send": {"a message to a session; FILE can be -", "--json", "the same id is not sent twice"}, "skill": {"install|uninstall|status"},
	} {
		code, out := command(name, "--help")
		if code != exitOK || strings.Count(out, "\n  sessionbay ") != 1 {
			t.Errorf("%s: %d %s", name, code, out)
		}
		for _, one := range want {
			if !strings.Contains(out, one) {
				t.Errorf("%s: no %q in %s", name, one, out)
			}
		}
	}
	if code, out := command("send", "--nonsense"); code != exitUsage || !strings.Contains(out, "not defined: -nonsense") || !strings.Contains(out, usage()) {
		t.Errorf("a mistake: %d %s", code, out)
	}
	if code, out := command("help"); code != exitOK || out != usage() {
		t.Errorf("%d %s", code, out)
	}
	for name := range commands {
		if name != "tasks" && name != "taskctl" && usageOf(name) == "" {
			t.Errorf("the usage does not name %s", name)
		}
	}
}

// What the skill tells the agents has to be true of this program.
func TestTheSkillNamesWhatThereIs(t *testing.T) {
	text := agentskill.Text()
	names := regexp.MustCompile("`sessionbay ([a-z]+)").FindAllStringSubmatch(text, -1)
	_, list, _ := strings.Cut(text, "Session commands: ")
	list, _, _ = strings.Cut(list, "\n")
	names = append(names, regexp.MustCompile("`([a-z]+)`").FindAllStringSubmatch(list, -1)...)
	if len(names) < 13 {
		t.Error("too few commands were found:", names)
	}
	for _, one := range names {
		if one[1] != "help" && commands[one[1]] == nil {
			t.Errorf("there is no command %s", one[1])
		}
	}
}
