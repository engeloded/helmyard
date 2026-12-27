package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A result that no page came back for holds message text: a daemon that starts deletes the old ones.
func TestOldChatResultsGoAtStart(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, chatResultsFolder)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old, young := filepath.Join(dir, "old.json"), filepath.Join(dir, "young.json")
	for _, file := range []string{old, young} {
		if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-keepResults - time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	cfg := newRig(t).server.cfg
	cfg.DataDir = data
	if _, err := New(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the old one is there: %v", err)
	}
	if _, err := os.Stat(young); err != nil {
		t.Error(err)
	}
}
