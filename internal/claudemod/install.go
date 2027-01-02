// Package claudemod has the plugin with which Claude tells SessionBay its model, effort and permission
// mode as they change, and reads what it tells. The plugin only looks: it gives Claude nothing back.
package claudemod

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Folder is the one in the app's data folder that holds the plugin.
const Folder = "claude-mod"

//go:embed all:mod
var embedded embed.FS

// Install puts the plugin into the data folder and returns where it is. Each content of it has a
// folder of its own, so an upgrade never changes one that a running Claude has loaded.
func Install(dataDir string) (string, error) {
	files, name, err := contents()
	if err != nil {
		return "", fmt.Errorf("claudemod: %w", err)
	}
	parent := filepath.Join(dataDir, Folder)
	dir := filepath.Join(parent, name)
	if isWhole(dir, files) {
		return dir, nil
	}
	if err := install(parent, dir, files); err != nil {
		return "", fmt.Errorf("claudemod: install: %w", err)
	}
	return dir, nil
}

// contents are the files of the plugin by their path in it, and a name made of them.
func contents() (files map[string][]byte, name string, err error) {
	root, err := fs.Sub(embedded, "mod")
	if err != nil {
		return nil, "", err
	}
	files, sum := map[string][]byte{}, sha256.New()
	err = fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := fs.ReadFile(root, path)
		files[path] = body
		fmt.Fprintf(sum, "%s\x00%d\x00%s", path, len(body), body)
		return err
	})
	return files, hex.EncodeToString(sum.Sum(nil))[:16], err
}

func isWhole(dir string, files map[string][]byte) bool {
	for path, want := range files {
		if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path))); err != nil || !bytes.Equal(got, want) {
			return false
		}
	}
	return true
}

func install(parent, dir string, files map[string][]byte) error {
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	made, err := os.MkdirTemp(parent, ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(made) //nolint:errcheck // there is nothing left of it once it has its name
	for path, body := range files {
		to := filepath.Join(made, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(to, body, 0o600); err != nil {
			return err
		}
	}
	err = os.Rename(made, dir)
	if err == nil || isWhole(dir, files) { // another start was first
		return nil
	}
	if err := os.RemoveAll(dir); err != nil { // someone has changed it
		return err
	}
	return os.Rename(made, dir)
}

// IsLoadedBy reports that a command line loads the plugin of this data folder.
func IsLoadedBy(argv []string, dataDir string) bool {
	parent := filepath.Join(dataDir, Folder) + string(filepath.Separator)
	for i, arg := range argv[:max(0, len(argv)-1)] {
		if arg == "--" {
			break // the prompt comes next
		}
		if arg == PluginOption && strings.HasPrefix(argv[i+1], parent) {
			return true
		}
	}
	return false
}
