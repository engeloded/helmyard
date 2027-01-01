package browser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileUpdateRetainsOriginal(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "old", "public")
	if err := os.MkdirAll(old, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(old, "Cookies")
	if err := os.WriteFile(path, []byte("made-up cookies"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(old, "SingletonSocket")); err != nil {
		t.Fatal(err)
	}
	if err := copyProfiles(t.Context(), root, "old", "new"); err != nil {
		t.Fatal(err)
	}
	newProfile := filepath.Join(root, "new", "public")
	data, err := os.ReadFile(filepath.Join(newProfile, "Cookies"))
	if err != nil || string(data) != "made-up cookies" {
		t.Fatalf("new profile: %q %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(newProfile, "SingletonSocket")); !os.IsNotExist(err) {
		t.Fatalf("unexpected copied link: %v", err)
	}
	if err := markProfilesActive(root, "new"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newProfile, "Cookies"), []byte("migrated"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil || string(data) != "made-up cookies" {
		t.Fatalf("old profile: %q %v", data, err)
	}
	if err := copyProfiles(t.Context(), root, "old", "new"); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(newProfile, "Cookies"))
	if err != nil || string(data) != "migrated" {
		t.Fatalf("activated profile was replaced: %q %v", data, err)
	}
}

func TestProfileUpdateRetryRefreshesUncommittedCopy(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "old")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	cookies := filepath.Join(old, "Cookies")
	if err := os.WriteFile(cookies, []byte("first snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyProfiles(t.Context(), root, "old", "new"); err != nil {
		t.Fatal(err)
	}
	// The first runtime activation failed and the old Chromium resumed browsing.
	if err := os.WriteFile(cookies, []byte("latest cookies"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyProfiles(t.Context(), root, "old", "new"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "new", "Cookies"))
	if err != nil || string(got) != "latest cookies" {
		t.Fatalf("retried profile was stale: %q, %v", got, err)
	}
}
