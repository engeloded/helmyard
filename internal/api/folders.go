package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// maxFolders bounds the folders of one answer.
	maxFolders = 500
	// listWait is how long a folder is waited for.
	listWait = 2 * time.Second
)

// Folder is a folder inside the one that was asked for.
type Folder struct {
	Name string `json:"name"`
	// Git says that it has a repository of its own.
	Git bool `json:"git,omitempty"`
}

// folders lists the folders inside a folder, for the page to choose one. It reads no file and
// names none. With prefix only those whose names start so, in any case.
func (s *Server) folders(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	path := query.Get("path")
	if path == "" {
		path = s.cfg.Home
	}
	path, err := expandHome(path)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !filepath.IsAbs(path) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "the path has to start with / or ~/"})
		return
	}
	path = filepath.Clean(path)
	ctx, cancel := context.WithTimeout(r.Context(), listWait)
	defer cancel()
	found, truncated, err := s.listFolders(ctx, path, query.Get("hidden") == "1", query.Get("prefix"))
	switch {
	case errors.Is(err, errNoAnswer):
		writeJSON(w, http.StatusServiceUnavailable, apiError{Error: "this folder does not answer"})
	case errors.Is(err, fs.ErrNotExist):
		writeJSON(w, http.StatusNotFound, apiError{Error: "there is no such folder"})
	case errors.Is(err, fs.ErrPermission):
		writeJSON(w, http.StatusForbidden, apiError{Error: "this folder may not be read"})
	case err != nil:
		writeJSON(w, http.StatusBadRequest, apiError{Error: "this is not a folder that can be read"})
	default:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"path": path, "folders": found, "truncated": truncated})
	}
}

// expandHome puts the user's home folder in the place of a leading ~.
func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return home + path[1:], nil
}

var errNoAnswer = errors.New("no answer in time")

// folderList is what was read of a folder: its entries, or the folders among them.
type folderList struct {
	entries   []fs.DirEntry
	folders   []Folder
	truncated bool
	err       error
}

// listFolders are the folders in dir, those that links lead to included, sorted by name.
func (s *Server) listFolders(ctx context.Context, dir string, hidden bool, prefix string) ([]Folder, bool, error) {
	// For all prefixes together, so that typing in a folder that hangs leaves one reader and not many.
	read, ok := s.looks.lists.run(dir, func() folderList {
		s.looks.touching(dir)
		entries, err := readEntries(dir)
		return folderList{entries: entries, err: err}
	}).wait(ctx)
	if !ok {
		return nil, false, errNoAnswer
	}
	if read.err != nil {
		return nil, false, read.err
	}
	prefix = strings.ToLower(prefix)
	// The separator is in no path.
	found, ok := s.looks.lists.run(fmt.Sprintf("%s\x00%t\x00%s", dir, hidden, prefix), func() folderList {
		folders, truncated := foldersAmong(dir, read.entries, hidden, prefix)
		return folderList{folders: folders, truncated: truncated}
	}).wait(ctx)
	if !ok {
		return nil, false, errNoAnswer
	}
	return found.folders, found.truncated, nil
}

func readEntries(dir string) ([]fs.DirEntry, error) {
	// Before it is opened: the opening of a pipe would wait for a writer.
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("not a folder")
	}
	return os.ReadDir(dir)
}

func foldersAmong(dir string, entries []fs.DirEntry, hidden bool, prefix string) ([]Folder, bool) {
	found := []Folder{}
	for _, entry := range entries {
		name := entry.Name()
		if !hidden && strings.HasPrefix(name, ".") || !strings.HasPrefix(strings.ToLower(name), prefix) {
			continue
		}
		full := filepath.Join(dir, name)
		isDir := entry.IsDir()
		if entry.Type()&fs.ModeSymlink != 0 {
			target, err := os.Stat(full)
			isDir = err == nil && target.IsDir()
		}
		if !isDir {
			continue
		}
		if len(found) == maxFolders {
			return found, true
		}
		_, err := os.Stat(filepath.Join(full, ".git"))
		found = append(found, Folder{Name: name, Git: err == nil})
	}
	return found, false
}
