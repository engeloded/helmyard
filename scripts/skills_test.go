package scripts_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// skillsRig is a repository with a copy of skills.sh.
type skillsRig struct {
	rig
}

func newSkillsRig(t *testing.T, skills ...string) skillsRig {
	t.Helper()
	r := skillsRig{newRig(t)}
	script, err := os.ReadFile("skills.sh")
	if err != nil {
		t.Fatal(err)
	}
	r.put("scripts/skills.sh", string(script))
	if err := os.Chmod(r.path("scripts/skills.sh"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range skills {
		r.put(".agents/skills/"+name+"/SKILL.md", "the text of "+name)
	}
	return r
}

func (r skillsRig) path(name string) string { return filepath.Join(r.main, name) }

func (r skillsRig) put(name, text string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(r.path(name)), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(r.path(name), []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r skillsRig) link(target, name string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(r.path(name)), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Symlink(target, r.path(name)); err != nil {
		r.t.Fatal(err)
	}
}

func (r skillsRig) skills(args ...string) (string, error) {
	r.t.Helper()
	// From another folder: the script finds its own repository.
	return r.run(filepath.Dir(r.main), r.path("scripts/skills.sh"), args...)
}

func readJSON[T any](t *testing.T, path string) (value T) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &value)
	}
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return value
}

func (r skillsRig) reads(name, want string) {
	r.t.Helper()
	if got, err := os.ReadFile(r.path(name)); err != nil || string(got) != want {
		r.t.Errorf("%s: %q, %v; want %q", name, got, err, want)
	}
}

func TestSkillsAreLinkedForClaude(t *testing.T) {
	r := newSkillsRig(t, "one", "two")
	if out, err := r.skills("--check"); err == nil || !strings.Contains(out, "one") || !strings.Contains(out, "two") {
		t.Errorf("the check before: %v, %q", err, out)
	}
	if _, err := os.Lstat(r.path(".claude")); !os.IsNotExist(err) {
		t.Errorf("the check changed something: %v", err)
	}
	for range 2 {
		if out, err := r.skills(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		r.reads(".claude/skills/one/SKILL.md", "the text of one")
		r.reads(".claude/skills/two/SKILL.md", "the text of two")
	}
	if target, err := os.Readlink(r.path(".claude/skills/one")); err != nil || target != "../../.agents/skills/one" {
		t.Errorf("a link to %q, %v: only a relative one works in every clone", target, err)
	}
	if out, err := r.skills("--check"); err != nil {
		t.Errorf("the check after: %v, %q", err, out)
	}
}

func TestSkillsOfOthersAreLeftAlone(t *testing.T) {
	r := newSkillsRig(t, "mine", "taken", "linked")
	r.put(".claude/skills/own/SKILL.md", "own")
	r.put(".claude/skills/taken/SKILL.md", "somebody's")
	r.put("elsewhere/SKILL.md", "elsewhere")
	r.link("../../elsewhere", ".claude/skills/linked")
	r.link("../../gone", ".claude/skills/broken")

	out, err := r.skills()
	if err == nil || !strings.Contains(out, "taken") || !strings.Contains(out, "linked") {
		t.Errorf("%v, %q; want both names that are taken", err, out)
	}
	r.reads(".claude/skills/mine/SKILL.md", "the text of mine")
	r.reads(".claude/skills/own/SKILL.md", "own")
	r.reads(".claude/skills/taken/SKILL.md", "somebody's")
	r.reads(".claude/skills/linked/SKILL.md", "elsewhere")
	if _, err := os.Lstat(r.path(".claude/skills/broken")); err != nil {
		t.Errorf("a link of somebody else is gone: %v", err)
	}
}

func TestTheLinkOfARemovedSkillGoes(t *testing.T) {
	r := newSkillsRig(t, "stays", "goes", "emptied")
	if out, err := r.skills(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// The folder can stay behind with a file that git ignores.
	r.put(".agents/skills/emptied/notes.log", "left over")
	if err := errors.Join(os.RemoveAll(r.path(".agents/skills/goes")), os.Remove(r.path(".agents/skills/emptied/SKILL.md"))); err != nil {
		t.Fatal(err)
	}
	if out, err := r.skills("--check"); err == nil || !strings.Contains(out, "goes") || !strings.Contains(out, "emptied") {
		t.Errorf("the check: %v, %q", err, out)
	}
	if out, err := r.skills(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, name := range []string{"goes", "emptied"} {
		if _, err := os.Lstat(r.path(".claude/skills/" + name)); !os.IsNotExist(err) {
			t.Errorf("the link of %s is still there: %v", name, err)
		}
	}
	r.reads(".claude/skills/stays/SKILL.md", "the text of stays")
}

func TestALinkedSkillsFolderIsNotWrittenTo(t *testing.T) {
	r := newSkillsRig(t, "one")
	r.put("home/skills/own/SKILL.md", "own")
	r.link("../home/skills", ".claude/skills")
	if out, err := r.skills(); err == nil || !strings.Contains(out, "is a link") {
		t.Errorf("%v, %q", err, out)
	}
	if _, err := os.Lstat(r.path("home/skills/one")); !os.IsNotExist(err) {
		t.Errorf("wrote through the link: %v", err)
	}
}

func TestSkillsStaysInItsRepositoryWithCDPATH(t *testing.T) {
	r := newSkillsRig(t, "one")
	r.put("other/scripts/file", "")
	r.put("other/.agents/skills/wrong/SKILL.md", "wrong")
	r.must(r.main, "env", "CDPATH="+r.path("other"), "scripts/skills.sh")
	if _, err := os.Lstat(r.path("other/.claude")); !os.IsNotExist(err) {
		t.Errorf("made links in another folder: %v", err)
	}
	r.reads(".claude/skills/one/SKILL.md", "the text of one")
}

func TestSkillsRefusesWhatItDoesNotKnow(t *testing.T) {
	r := newSkillsRig(t, "one")
	if out, err := r.skills("--remove"); err == nil || !strings.Contains(out, "usage") {
		t.Errorf("%v, %q", err, out)
	}
}

// Of this repository: both tools find each skill, by a name that says what it is for. Codex lists
// only the names.
func TestTheSkillsHereAreInstalled(t *testing.T) {
	if out, err := (rig{t, t.TempDir()}).run(".", "./skills.sh", "--check"); err != nil {
		t.Errorf("run scripts/skills.sh and commit its links: %s", out)
	}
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
}
