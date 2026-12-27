package api

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxFolders bounds the folders of one answer.
const maxFolders = 500

// Folder is a folder inside the one that was asked for.
type Folder struct {
	Name string `json:"name"`
	// Git says that it has a repository of its own.
	Git bool `json:"git,omitempty"`
}

// folders lists the folders inside a folder, for the page to choose one. It reads no file and
// names none.
func (s *Server) folders(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	path := query.Get("path")
	if path == "" {
		path = s.cfg.Home
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			writeError(w, r, err)
			return
		}
		path = home + path[1:]
	}
	if !filepath.IsAbs(path) {
		writeJSON(w, http.StatusBadRequest, apiError{Error: "the path has to start with / or ~/"})
		return
	}
	path = filepath.Clean(path)
	found, truncated, err := readFolders(path, query.Get("hidden") == "1")
	switch {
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

// maxRecentFolders bounds the folders of sessions among the choices.
const maxRecentFolders = 20

// folderChoices lists the folders to offer where one is asked for: those of the configured projects
// in the file's order, then those of sessions, the latest first, then the home folder. Only folders
// that are there, each once.
func (s *Server) folderChoices(w http.ResponseWriter, r *http.Request) {
	recent, err := s.cfg.Store.Folders(maxRecentFolders)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := []string{}
	add := func(folder string) {
		if info, err := os.Stat(folder); err == nil && info.IsDir() && !slices.Contains(out, folder) {
			out = append(out, folder)
		}
	}
	for _, key := range s.cfg.Config.ProjectOrder {
		add(s.cfg.Config.Projects[key].Folder)
	}
	for _, f := range recent {
		add(f.Cwd)
	}
	add(s.cfg.Home)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"folders": out})
}

// readFolders are the folders in dir, those that links lead to included, sorted by name.
func readFolders(dir string, hidden bool) ([]Folder, bool, error) {
	// Before it is opened: the opening of a pipe would wait for a writer.
	info, err := os.Stat(dir)
	if err != nil {
		return nil, false, err
	}
	if !info.IsDir() {
		return nil, false, errors.New("not a folder")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false, err
	}
	found := []Folder{}
	for _, entry := range entries {
		name := entry.Name()
		if !hidden && strings.HasPrefix(name, ".") {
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
			return found, true, nil
		}
		_, err := os.Stat(filepath.Join(full, ".git"))
		found = append(found, Folder{Name: name, Git: err == nil})
	}
	return found, false, nil
}
