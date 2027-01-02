package scripts_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Both tools find each skill of this repository, by a name that says what it is for. Codex reads
// .agents/skills and lists only the names. Claude Code reads .claude/skills, which has a link to each.
func TestBothToolsFindTheSkills(t *testing.T) {
	texts, err := filepath.Glob("../.agents/skills/*/SKILL.md")
	if err != nil || len(texts) == 0 {
		t.Fatalf("no skills: %v", err)
	}
	guide, err := os.ReadFile("../docs/agents.md")
	if err != nil {
		t.Fatal(err)
	}
	head := regexp.MustCompile(`\A---\nname: ([a-z0-9-]+)\ndescription: (.+)\n---\n`)
	for _, path := range texts {
		// Codex skips a skill whose SKILL.md is itself a link.
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			t.Errorf("%s is no regular file: %v", path, err)
		}
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(filepath.Dir(path))
		want := "../../.agents/skills/" + name
		if target, err := os.Readlink("../.claude/skills/" + name); err != nil || target != want {
			t.Errorf("Claude Code does not find %s. Run: mkdir -p .claude/skills && ln -s %s .claude/skills/ && git add -f .claude/skills/%s", name, want, name)
		}
		found := head.FindStringSubmatch(string(text))
		switch {
		case found == nil:
			t.Errorf("%s does not begin with a name and a description of one line each", path)
		case found[1] != name:
			t.Errorf("%s is named %q", path, found[1])
		case len(found[2]) > 1024:
			t.Errorf("%s: the description has %d characters", path, len(found[2]))
		}
		if !strings.Contains(string(guide), "`"+name+"`") {
			t.Errorf("docs/agents.md does not say when to use %s", name)
		}
	}
	links, err := filepath.Glob("../.claude/skills/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range links {
		if _, err := os.Stat(link); err != nil {
			t.Errorf("a link to a skill that is gone: %v", err)
		}
	}
}
