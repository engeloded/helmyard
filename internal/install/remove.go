package install

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/hooks"
)

// removeHooks takes the app's hooks out of every file that can hold them: those of the
// manifest, and those of the login shell, of this terminal and the usual ones, where the app,
// "sessionbay hooks install" or an install whose manifest is lost can have put them. The skill for the
// agents goes with them.
// Hooks that run the program of another home, which the manifest of a shared folder or a copied home lists, are left.
func (h *Host) removeHooks(ctx context.Context, m *manifest, p paths) error {
	other, _ := m.other(p)
	files := slices.Clone(m.Hooks)
	login := map[string]string{}
	if h.LoginEnv != nil {
		var err error
		if login, err = h.LoginEnv(ctx); err != nil {
			h.say("warning: your login shell could not be asked where Claude Code and Codex keep their files: %v.\n"+
				"If your profile sets CLAUDE_CONFIG_DIR or CODEX_HOME, look for hooks of sessionbay in settings.json and hooks.json in those folders and for skills/sessionbay-agent-sessions, and delete them.", err)
		}
	}
	for _, getenv := range h.environments(login) {
		for _, file := range hooks.DefaultFiles(h.Home, getenv) {
			if !slices.ContainsFunc(files, func(f hookFile) bool { return f.Path == file.Path }) && hooks.Mentioned(file.Path) {
				files = append(files, hookFile{Harness: file.Harness, Path: file.Path})
			}
		}
	}
	for _, file := range h.skills(login) {
		h.removeSkill(file, other)
	}
	for _, file := range files {
		if other != "" && runs(file.Path, other) {
			continue
		}
		if err := h.removeHooksOf(file); err != nil {
			return err
		}
	}
	return nil
}

// environments are where the agents' folders can be named: the login shell, this terminal, and nowhere.
func (h *Host) environments(login map[string]string) []func(string) string {
	return []func(string) string{
		func(name string) string { return login[name] },
		func(name string) string { return h.Env[name] },
		func(string) string { return "" },
	}
}

// skills are all places where the skill for the agents can be.
func (h *Host) skills(login map[string]string) []agentskill.File {
	var out []agentskill.File
	for _, getenv := range h.environments(login) {
		for _, file := range agentskill.DefaultFiles(h.Home, getenv) {
			if !slices.Contains(out, file) {
				out = append(out, file)
			}
		}
	}
	return agentskill.LinksLast(out)
}

// skillEnv is what the login shell says of the agents' folders, to look for the skill.
func (h *Host) skillEnv(ctx context.Context) map[string]string {
	if h.LoginEnv == nil {
		return nil
	}
	login, err := h.LoginEnv(ctx)
	if err != nil {
		h.say("warning: your login shell could not be asked where Claude Code keeps its files: %v.\n"+
			"If your profile sets CLAUDE_CONFIG_DIR and you have the skill for agents there, check it with: sessionbay skill status", err)
	}
	return login
}

// updateSkills gives a skill that the user installed the text of this version. None is added, and an edited
// one stays. It comes last and never fails an install: the agents can work with the old text.
func (h *Host) updateSkills(ctx context.Context) {
	for _, file := range h.skills(h.skillEnv(ctx)) {
		switch changed, err := agentskill.Update(file); {
		case err != nil:
			h.say("warning: %s is from another version and was not updated: %v", file.Path, err)
		case changed:
			h.say("updated the skill for agents: %s", file.Path)
		}
	}
}

// removeSkill takes out the skill for the agents. It names no program, so beside the program of another
// home only the one in the usual folders of this home goes, and not through a link that leads out of it.
func (h *Host) removeSkill(file agentskill.File, other string) {
	usual := agentskill.DefaultFiles(h.Home, func(string) string { return "" })
	if other != "" && (!slices.Contains(usual, file) || !inside(file.Path, h.Home)) {
		if state := agentskill.Of(file).State; state != agentskill.StateMissing && state != agentskill.StateBlocked {
			h.say("warning: %s stays: it can be for the SessionBay at %s", file.Path, other)
		}
		return
	}
	if err := agentskill.Remove(file); err != nil {
		h.say("warning: %s stays: %v", file.Path, err)
	}
}

// inside reports that the file is in the folder once all links are followed.
func inside(file, folder string) bool {
	file, err := filepath.EvalSymlinks(file)
	if err != nil {
		return false
	}
	if folder, err = filepath.EvalSymlinks(folder); err != nil {
		return false
	}
	rel, err := filepath.Rel(folder, file)
	return err == nil && filepath.IsLocal(rel)
}

// removeHooksOf takes them out of one file. A file that the install made and that is empty
// again goes too, with the backup that this made.
func (h *Host) removeHooksOf(file hookFile) error {
	before, err := filepath.Glob(file.Path + ".bak.*")
	if err != nil {
		return err
	}
	result, err := hooks.Uninstall(hooks.File{Harness: file.Harness, Path: file.Path}, false)
	if err != nil {
		h.say("warning: the hooks stay: %v", err)
		return nil
	}
	for _, warning := range result.Warnings {
		h.say("%s: warning: %s", file.Path, warning)
	}
	content, exists, err := present(file.Path)
	if err != nil || !exists || !file.Created || string(bytes.TrimSpace(content)) != "{}" {
		return nil
	}
	after, err := filepath.Glob(file.Path + ".bak.*")
	if err != nil {
		return err
	}
	for _, path := range append(newOf(before, after), file.Path) {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func newOf(before, after []string) []string {
	old := map[string]bool{}
	for _, path := range before {
		old[path] = true
	}
	var out []string
	for _, path := range after {
		if !old[path] {
			out = append(out, path)
		}
	}
	return out
}
