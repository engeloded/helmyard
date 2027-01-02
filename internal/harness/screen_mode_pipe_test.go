package harness

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// A project is not trusted: a pipe in the place of its settings must not hold up a start.
func TestScreenChosenDoesNotWaitForAPipe(t *testing.T) {
	for h, name := range map[store.Harness]string{store.HarnessClaude: ".claude/settings.json", store.HarnessCodex: ".codex/config.toml"} {
		dir := t.TempDir()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan bool, 1)
		go func() {
			done <- ScreenChosen(h, ScreenSetup{ConfigDir: dir, Cwd: dir, HasEnv: func(string) bool { return false }})
		}()
		select {
		case chosen := <-done:
			if chosen {
				t.Errorf("%s: a pipe chose", name)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: waits for the pipe", name)
			// A writer lets the reader go.
			if w, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
				_ = w.Close()
			}
		}
	}
}
