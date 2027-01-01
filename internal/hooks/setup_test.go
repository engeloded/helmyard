package hooks

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestMissingReadsTheFilesAndAsksNobody(t *testing.T) {
	dir := t.TempDir()
	claude := File{Harness: store.HarnessClaude, Path: filepath.Join(dir, "settings.json")}
	codex := File{Harness: store.HarnessCodex, Path: filepath.Join(dir, "hooks.json")}
	there := map[store.Harness]bool{store.HarnessClaude: true, store.HarnessCodex: true}
	s := &Setup{Files: []File{claude, codex}, Program: "/opt/sessionbay", Found: func(h store.Harness) bool { return there[h] },
		Codex: func() (Codex, error) { t.Error("asked Codex"); return Codex{}, errors.New("no") }}
	want := func(why string, all ...store.Harness) {
		t.Helper()
		if got := s.Missing(); got == nil || !slices.Equal(got, all) {
			t.Errorf("%s: %#v", why, got)
		}
	}
	want("none is installed", store.HarnessClaude, store.HarnessCodex)
	if _, err := Install(claude, s.Program, false); err != nil {
		t.Fatal(err)
	}
	want("Claude's are", store.HarnessCodex)
	there[store.HarnessCodex] = false
	want("no Codex here")
	s.Program = "/opt/other"
	want("they run another program", store.HarnessClaude)
	put(t, claude.Path, "{")
	want("a file that cannot be read says nothing")
}
