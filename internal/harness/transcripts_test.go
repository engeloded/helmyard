package harness

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestOnlyTheOldestTranscriptsAreLeftOut(t *testing.T) {
	before := maxTranscripts
	maxTranscripts = 1
	t.Cleanup(func() { maxTranscripts = before })
	// The newest is in the folder, and has the name, that comes first and last in turn.
	for _, newest := range []string{"a", "z"} {
		dir := t.TempDir()
		for _, project := range []string{"a", "z"} {
			path := filepath.Join(claudeProjects(dir), project, chatA+".jsonl")
			putFile(t, path, "{}")
			at := time.Now()
			if project != newest {
				at = at.Add(-time.Hour)
			}
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
		files, err := Transcripts(store.HarnessClaude, dir)
		if err != nil || len(files) != 1 || filepath.Base(filepath.Dir(files[0].Path)) != newest {
			t.Errorf("%s: %+v %v", newest, files, err)
		}
	}
}

func TestTheFolderOfTheNextConversation(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.Local)
	want := codexSessions(dir)
	for _, name := range []string{"", "2026", "12", "31"} {
		want = filepath.Join(want, name)
		if name != "" {
			if err := os.MkdirAll(want, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if got := CodexDay(dir, now); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
