package agentskill

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func rig(t *testing.T) (File, func(string, State)) {
	t.Helper()
	f := File{store.HarnessClaude, filepath.Join(t.TempDir(), "skills", name, fileName)}
	return f, func(why string, want State) {
		t.Helper()
		if got := Of(f); got.State != want {
			t.Errorf("%s: %+v", why, got)
		}
	}
}

func copies(t *testing.T, f File) int {
	t.Helper()
	found, err := filepath.Glob(f.Path + ".bak.*")
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

func TestTheFoldersOfTheAgents(t *testing.T) {
	env := map[string]string{"CLAUDE_CONFIG_DIR": "/c", "CODEX_HOME": "/x"}
	files := DefaultFiles("/h", func(name string) string { return env[name] })
	if files[0].Path != "/c/skills/sessionbay-agent-sessions/SKILL.md" || files[1].Path != "/h/.agents/skills/sessionbay-agent-sessions/SKILL.md" {
		t.Error(files)
	}
	if files = DefaultFiles("/h", func(string) string { return "" }); files[0].Path != "/h/.claude/skills/sessionbay-agent-sessions/SKILL.md" {
		t.Error(files)
	}
}

func TestInstallAndRemoveLeaveNothing(t *testing.T) {
	f, is := rig(t)
	is("at first", StateMissing)
	for range 2 {
		if err := Install(f); err != nil {
			t.Fatal(err)
		}
		is("installed", StateOK)
	}
	for range 2 {
		if err := Remove(f); err != nil {
			t.Fatal(err)
		}
		is("removed", StateMissing)
	}
	if _, err := os.Stat(filepath.Dir(f.Path)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the folder stays:", err)
	}
}

func TestATextOfAnotherVersionIsReplacedWithoutACopy(t *testing.T) {
	f, is := rig(t)
	put(t, f.Path, "earlier\n"+markOf([]byte("earlier\n")))
	is("another version", StateOld)
	if err := Install(f); err != nil {
		t.Fatal(err)
	}
	is("updated", StateOK)
	if copies(t, f) != 0 {
		t.Error("a copy of a text that was not the user's")
	}
}

func TestEditsAreKept(t *testing.T) {
	for what, change := range map[string]func(File) error{"install": Install, "remove": Remove} {
		f, is := rig(t)
		put(t, f.Path, "mine\n"+Text())
		is("edited", StateEdited)
		if err := change(f); err != nil {
			t.Fatal(err)
		}
		if copies(t, f) != 1 {
			t.Errorf("%s: %d copies", what, copies(t, f))
		}
	}
}

func TestWhatIsNotOursIsLeftAlone(t *testing.T) {
	f, is := rig(t)
	put(t, f.Path, "---\nname: sessionbay\n---\nmine\n")
	untouched := func(why string) {
		t.Helper()
		is(why, StateBlocked)
		if Install(f) == nil || Remove(f) == nil {
			t.Error(why, "was changed")
		}
	}
	untouched("another skill")
	// A link can lead into a repository of the user.
	if err := os.RemoveAll(filepath.Dir(f.Path)); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	put(t, filepath.Join(elsewhere, fileName), Text())
	if err := os.Symlink(elsewhere, filepath.Dir(f.Path)); err != nil {
		t.Fatal(err)
	}
	is("through a link", StateLinked)
	if Install(f) == nil || Remove(f) == nil {
		t.Error("the link was followed")
	}
	put(t, filepath.Join(elsewhere, fileName), "mine\n")
	untouched("a link to something else")
}

func TestOneFolderForBothAgentsIsTold(t *testing.T) {
	home := t.TempDir()
	files := DefaultFiles(home, func(string) string { return "" })
	skills := func(f File) string { return filepath.Dir(filepath.Dir(f.Path)) }
	for _, f := range files {
		if Shared(files) {
			t.Error("two folders are one")
		}
		if err := os.MkdirAll(skills(f), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Remove(skills(files[1])), os.Symlink(skills(files[0]), skills(files[1]))); err != nil {
		t.Fatal(err)
	}
	for _, one := range (&Setup{Files: files}).Status() {
		if !one.Shared {
			t.Errorf("%+v", one)
		}
	}
}

func TestSetupChangesOnlyWhatWasShown(t *testing.T) {
	f, is := rig(t)
	here := false
	s := &Setup{Files: []File{f}, Found: func(store.Harness) bool { return here }}
	if len(s.Status()) != 0 || s.Install(f.Harness, StateMissing) == nil {
		t.Error("an agent that is not here")
	}
	here = true
	if err := s.Install(f.Harness, StateOld); !errors.Is(err, ErrChanged) {
		t.Error(err)
	}
	is("refused", StateMissing)
	if err := s.Install(f.Harness, StateMissing); err != nil || s.Status()[0].State != StateOK {
		t.Error(err, s.Status())
	}
	if err := s.Remove(f.Harness, StateOK); err != nil {
		t.Error(err)
	}
	is("removed", StateMissing)
}

// Every session pays for the first number, so the description stays short.
func TestTheSkillStaysSmall(t *testing.T) {
	if cost := CostOf(); cost.Always == 0 || cost.Always > 90 || cost.Used > 440 {
		t.Errorf("%+v", cost)
	}
	if !strings.HasPrefix(body, "---\nname: "+name+"\ndescription: ") || !strings.Contains(body, "\nuser-invocable: false\n---\n") {
		t.Error("the agents do not read this head")
	}
}
