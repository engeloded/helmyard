package tasks

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Uninstall removes what Install made and nothing else: no project settings, no board, and
// nothing behind a link. It works twice.
func (t *Tasks) Uninstall(ctx context.Context) error {
	info, err := os.Lstat(t.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("tasks: %w", err)
	}
	if !info.IsDir() {
		t.say("kept: %s, which is not a folder of SessionBay", t.path())
		return nil
	}
	return t.locked(ctx, func() error {
		// The records go first: with none, nothing starts what is half removed.
		for _, name := range []string{installedDir, mcpDir, engineDir} {
			path := t.path(name)
			info, err := os.Lstat(path)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				continue
			case err != nil:
				return fmt.Errorf("tasks: %w", err)
			case !info.IsDir():
				t.say("kept: %s, which is not a folder of SessionBay", path)
				continue
			}
			if err := os.RemoveAll(path); err != nil {
				return fmt.Errorf("tasks: %w", err)
			}
		}
		_ = os.Remove(t.path()) // only an empty folder goes
		return nil
	})
}

var (
	settingsName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*\.json$`)
	// cutName is what the engine leaves when it is cut off, both in its projects.py: ".NAME.json.tmp-PID" of
	// "project add", and ".NAME.json.XXXXXXXX.tmp" of a change of the settings.
	cutName = regexp.MustCompile(`^\.[a-z0-9][a-z0-9_-]*\.json\.(tmp-[0-9]+|[a-z0-9_]{8}\.tmp)$`)
	// settingsKeys are the engine's, in its settings.py.
	settingsKeys = map[string]bool{
		"version": true, "root": true, "ids": true, "backend": true, "files": true, "sqlite": true,
		"components": true, "labels": true, "release": true, "test_labels": true, "publish": true, "backup": true,
	}
)

// SettingsFiles are the names in the folder that are projects' settings, which a purge
// deletes. A board, a link or a file of the user's is none.
func SettingsFiles(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type().IsRegular() && (cutName.MatchString(name) || settingsName.MatchString(name) && isSettings(filepath.Join(folder, name))) {
			names = append(names, name)
		}
	}
	return names, err
}

func isSettings(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var found map[string]json.RawMessage
	var root string
	if json.Unmarshal(raw, &found) != nil || json.Unmarshal(found["root"], &root) != nil || !strings.HasPrefix(root, "/") {
		return false
	}
	for key := range found {
		if !settingsKeys[key] {
			return false
		}
	}
	return true
}

// Place is where the board of one project is, as its settings say.
type Place struct {
	Project string
	// Board is the database or the folder of the tickets, Publish the address that the board is sent to,
	// without a login, or "".
	Board, Publish string
	Database       bool
}

// Places reads where the boards are from the settings that SettingsFiles names. After those are gone nothing
// else says it.
func Places(folder string) ([]Place, error) {
	names, err := SettingsFiles(folder)
	if err != nil {
		return nil, err
	}
	var out []Place
	for _, name := range names {
		project, ok := strings.CutSuffix(name, ".json")
		if !ok || strings.HasPrefix(name, ".") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			return nil, err
		}
		var s struct {
			Root, Backend string
			Files         struct{ Folder string }
			SQLite        struct{ Path string }
			Publish       struct{ Remote string }
		}
		// A value of the wrong kind leaves the others, which are still worth saying.
		_ = json.Unmarshal(raw, &s)
		place := Place{Project: project, Board: filepath.Join(s.Root, cmp.Or(s.Files.Folder, "tasks"))}
		if s.Backend == "sqlite" {
			place.Board, place.Database, place.Publish = s.SQLite.Path, true, withoutLogin(s.Publish.Remote)
		}
		out = append(out, place)
	}
	return out, nil
}

// withoutLogin is an address as it may be shown. The engine refuses a password in one, but a file can be edited.
func withoutLogin(address string) string {
	if !strings.Contains(address, "://") {
		// A path, or user@host:path, where a ":" before the "@" can only be before a password.
		if login, rest, found := strings.Cut(address, "@"); found && !strings.HasPrefix(address, "/") && strings.Contains(login, ":") {
			return rest
		}
		return address
	}
	u, err := url.Parse(address)
	if err != nil {
		return "(an address that cannot be read)"
	}
	// An SSH user such as git is no secret and is part of the address.
	if u.User != nil {
		if _, has := u.User.Password(); has || u.Scheme != "ssh" {
			u.User = nil
		}
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}
