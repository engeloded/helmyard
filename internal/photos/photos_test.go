package photos

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

const png = "\x89PNG\r\n\x1a\n"

func TestSave(t *testing.T) {
	for _, tc := range []struct{ name, head, extension string }{
		{"png", png, ".png"},
		{"jpeg", "\xff\xd8\xff\xe0", ".jpg"},
		{"gif", "GIF89a", ".gif"},
		{"webp", "RIFF\x00\x00\x00\x00WEBPVP8 ", ".webp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "photos")
			// Longer than the part the type is read from.
			content := append([]byte(tc.head), bytes.Repeat([]byte("x"), 5000)...)
			path, err := New(dir).Save(iotest.OneByteReader(bytes.NewReader(content)))
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Dir(path) != dir || filepath.Ext(path) != tc.extension {
				t.Fatalf("stored at %s", path)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, content) {
				t.Fatalf("the stored photo differs: %d bytes, %v", len(got), err)
			}
			for path, want := range map[string]os.FileMode{path: 0o600, dir: 0o700} {
				if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
					t.Fatalf("%s: mode %v, %v, want %v", path, info.Mode(), err, want)
				}
			}
		})
	}
}

func TestSaveLeavesNothingBehindWhenItFails(t *testing.T) {
	broken := errors.New("connection lost")
	for _, tc := range []struct {
		name    string
		content io.Reader
		want    error
	}{
		{"empty", strings.NewReader(""), ErrNotPhoto},
		{"text", strings.NewReader("#!/bin/sh\n"), ErrNotPhoto},
		{"svg", strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"/>`), ErrNotPhoto},
		{"cut off", io.MultiReader(strings.NewReader(png+strings.Repeat("x", 5000)), iotest.ErrReader(broken)), broken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if path, err := New(dir).Save(tc.content); !errors.Is(err, tc.want) {
				t.Fatalf("got %q, %v, want %v", path, err, tc.want)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("left behind: %v, %v", entries, err)
			}
		})
	}
}

func TestPruneDeletesOldFilesOnly(t *testing.T) {
	now := time.Now()
	outside := filepath.Join(t.TempDir(), "outside.png")
	dir := t.TempDir()
	write := func(path string, age time.Duration) {
		t.Helper()
		if err := os.WriteFile(path, []byte(png), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	write(outside, 3*time.Hour)
	write(filepath.Join(dir, "photo-old.png"), 2*time.Hour)
	write(filepath.Join(dir, ".upload-old"), 2*time.Hour)
	write(filepath.Join(dir, "photo-new.png"), 0)
	if err := os.Symlink(outside, filepath.Join(dir, "photo-link.png")); err != nil {
		t.Fatal(err)
	}
	if n, err := New(dir).Prune(now.Add(-time.Hour)); err != nil || n != 2 {
		t.Fatalf("pruned %d, %v, want 2", n, err)
	}
	for _, path := range []string{outside, filepath.Join(dir, "photo-new.png"), filepath.Join(dir, "photo-link.png")} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s is gone: %v", path, err)
		}
	}
	if n, err := New(filepath.Join(dir, "none")).Prune(now); n != 0 || err != nil {
		t.Fatalf("no directory yet: %d, %v", n, err)
	}
}
