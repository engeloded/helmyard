package api

import (
	"context"
	"errors"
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
	// childWait is how long the folders in it are waited for, so that one that hangs does not hide the others.
	childWait = listWait / 4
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

// folderList is what was read of a folder.
type folderList struct {
	entries []fs.DirEntry
	err     error
}

// folderChild is what a look at an entry of a folder found.
type folderChild struct{ dir, git bool }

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
	var wanted []fs.DirEntry
	for _, entry := range read.entries {
		name := entry.Name()
		if (hidden || !strings.HasPrefix(name, ".")) && strings.HasPrefix(strings.ToLower(name), prefix) && (entry.IsDir() || entry.Type()&fs.ModeSymlink != 0) {
			wanted = append(wanted, entry)
		}
	}
	found := []Folder{}
	// As many at a time as there is room for, since links can lead to no folder. One more says that the list is cut.
	for len(wanted) > 0 && len(found) <= maxFolders {
		if ctx.Err() != nil {
			return found, true, nil
		}
		some := wanted[:min(len(wanted), maxFolders+1-len(found))]
		wanted = wanted[len(some):]
		found = append(found, s.foldersAmong(ctx, dir, some)...)
	}
	if len(found) > maxFolders {
		return found[:maxFolders], true, nil
	}
	return found, false, nil
}

// foldersAmong are the entries that are folders. One that does not answer in time is listed too: it
// is a folder, or a link that may lead to one.
func (s *Server) foldersAmong(ctx context.Context, dir string, entries []fs.DirEntry) []Folder {
	ctx, cancel := context.WithTimeout(ctx, childWait)
	defer cancel()
	// Takes only names below dir, without "..", and still follows links to anywhere.
	inside := os.DirFS(dir)
	looks := make([]*job[folderChild], len(entries))
	for i, entry := range entries {
		name, isDir := entry.Name(), entry.IsDir()
		full := filepath.Join(dir, name)
		looks[i] = s.looks.children.run(full, func() folderChild {
			s.looks.touching(full)
			if !isDir {
				target, err := fs.Stat(inside, name)
				if err != nil || !target.IsDir() {
					return folderChild{}
				}
			}
			_, err := fs.Stat(inside, name+"/.git")
			return folderChild{dir: true, git: err == nil}
		})
	}
	var found []Folder
	for i, entry := range entries {
		if child, answered := looks[i].wait(ctx); child.dir || !answered {
			found = append(found, Folder{Name: entry.Name(), Git: child.git})
		}
	}
	return found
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
