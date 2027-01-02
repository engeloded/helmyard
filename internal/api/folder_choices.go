package api

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/gitview"
)

const (
	// maxRecentFolders bounds the folders of sessions among the choices.
	maxRecentFolders = 20
	// maxUsedFolders bounds the folders of sessions that are looked at to find those.
	maxUsedFolders = 500
	// choiceWait is how long the folders are waited for. A mount that hangs must not hold the answer.
	choiceWait = 300 * time.Millisecond
	// The search for repositories goes so many levels below a project folder, lists so many folders
	// and takes so many repositories at most.
	repoDepth  = 3
	maxScanned = 2000
	maxRepos   = 200
)

// dependencyFolders hold what others wrote, so no repository is looked for in them.
var dependencyFolders = []string{"node_modules", "vendor", "target", "dist", "build", "venv", "__pycache__", "Pods"}

// FolderChoice says more about a folder that is offered.
type FolderChoice struct {
	Path     string     `json:"path"`
	LastUsed *time.Time `json:"last_used,omitempty"`
	Project  string     `json:"project,omitempty"`
	// Worktree says that it is in a linked git worktree.
	Worktree bool `json:"worktree,omitempty"`
	Home     bool `json:"home,omitempty"`
	// Unanswered says that its file system did not answer in time, so it may be gone.
	Unanswered bool `json:"unanswered,omitempty"`
}

// folderLooks are the looks at folders that run now: one for each folder, so that the requests for
// one that hangs do not pile up.
type folderLooks struct {
	// stat is os.Stat when nil. A test sets one that hangs.
	stat    func(string) (fs.FileInfo, error)
	folders sync.Map // folder -> *folderLook
	scans   sync.Map // project folder -> *repoScan
}

// folderLook is one look at a folder. there is set before stated is closed, the rest before done.
type folderLook struct {
	stated, done    chan struct{}
	there, worktree bool
	project         string
}

func (s *Server) lookAtFolder(folder string) *folderLook {
	look := &folderLook{stated: make(chan struct{}), done: make(chan struct{})}
	if running, ok := s.looks.folders.LoadOrStore(folder, look); ok {
		return running.(*folderLook)
	}
	stat := s.looks.stat
	if stat == nil {
		stat = os.Stat
	}
	go func() {
		defer close(look.done)
		defer s.looks.folders.Delete(folder)
		info, err := stat(folder)
		look.there = err == nil && info.IsDir()
		close(look.stated)
		if look.there {
			look.project, look.worktree = s.projectOf(folder), gitview.MainPlace(folder) != ""
		}
	}()
	return look
}

// answer is what the look found until ctx is done, and false when the folder is gone.
func (l *folderLook) answer(ctx context.Context, folder string) (FolderChoice, bool) {
	choice := FolderChoice{Path: folder}
	select {
	case <-l.done:
	case <-ctx.Done():
	}
	select {
	case <-l.done:
		choice.Project, choice.Worktree = l.project, l.worktree
		return choice, l.there
	default:
	}
	select {
	case <-l.stated:
		return choice, l.there
	default:
		choice.Unanswered = true
		return choice, true
	}
}

// repoScan is one search for the repositories below a project folder. What it has found can be read
// while it runs.
type repoScan struct {
	done  chan struct{}
	mu    sync.Mutex
	found []FolderChoice
}

func (s *Server) scanRepos(root string) *repoScan {
	scan := &repoScan{done: make(chan struct{})}
	if running, ok := s.looks.scans.LoadOrStore(root, scan); ok {
		return running.(*repoScan)
	}
	go func() {
		defer close(scan.done)
		defer s.looks.scans.Delete(root)
		s.findRepos(root, scan, time.Now().Add(choiceWait))
	}()
	return scan
}

// findRepos walks level by level, so that the limits cut off the deepest first. It follows no links
// and does not look inside a repository that it has found.
func (s *Server) findRepos(root string, scan *repoScan, deadline time.Time) {
	// Without links, as the folders of sessions are kept, so that one is not listed twice.
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return
	}
	level, scanned, found := []string{root}, 0, 0
	for depth := 0; depth < repoDepth; depth++ {
		var next []string
		for _, dir := range level {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				name := entry.Name()
				if !entry.IsDir() || strings.HasPrefix(name, ".") || slices.Contains(dependencyFolders, name) {
					continue
				}
				if scanned++; scanned > maxScanned || time.Now().After(deadline) {
					return
				}
				full := filepath.Join(dir, name)
				git, err := os.Lstat(filepath.Join(full, ".git"))
				if err != nil {
					next = append(next, full)
					continue
				}
				choice := FolderChoice{Path: full, Project: s.projectOf(full), Worktree: !git.IsDir() && gitview.MainPlace(full) != ""}
				scan.mu.Lock()
				scan.found = append(scan.found, choice)
				scan.mu.Unlock()
				if found++; found == maxRepos {
					return
				}
			}
		}
		level = next
	}
}

// folderChoices lists the folders to offer where one is asked for: those of the configured projects
// in the file's order, then those of sessions, the latest first, then the home folder. Only folders
// that are there or do not answer, each once. "folders" are their paths. "details" says more about
// them, and goes on with the repositories of the projects that are not among them.
func (s *Server) folderChoices(w http.ResponseWriter, r *http.Request) {
	recent, err := s.cfg.Store.Folders(maxUsedFolders)
	if err != nil {
		writeError(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), choiceWait)
	defer cancel()

	var projects []string
	for _, project := range s.projectFolders() {
		projects = append(projects, project.Folder)
	}
	looks := map[string]*folderLook{}
	used := map[string]time.Time{}
	for _, f := range recent {
		used[f.Cwd] = f.LastUsed.UTC()
		looks[f.Cwd] = s.lookAtFolder(f.Cwd)
	}
	for _, folder := range append(slices.Clone(projects), s.cfg.Home) {
		if looks[folder] == nil {
			looks[folder] = s.lookAtFolder(folder)
		}
	}
	scans := make([]*repoScan, len(projects))
	for i, folder := range projects {
		scans[i] = s.scanRepos(folder)
	}

	paths, details, listed := []string{}, []FolderChoice{}, map[string]bool{}
	list := func(choice FolderChoice) {
		if at, ok := used[choice.Path]; ok {
			choice.LastUsed = &at
		}
		listed[choice.Path] = true
		details = append(details, choice)
	}
	add := func(folder string) bool {
		if listed[folder] {
			return true
		}
		choice, ok := looks[folder].answer(ctx, folder)
		if ok {
			choice.Home = folder == s.cfg.Home
			paths = append(paths, folder)
			list(choice)
		}
		return ok
	}
	for _, folder := range projects {
		add(folder)
	}
	taken := 0
	for _, f := range recent {
		if taken < maxRecentFolders && add(f.Cwd) {
			taken++
		}
	}
	add(s.cfg.Home)
	for _, scan := range scans {
		select {
		case <-scan.done:
		case <-ctx.Done():
		}
		scan.mu.Lock()
		found := slices.Clone(scan.found)
		scan.mu.Unlock()
		for _, choice := range found {
			if !listed[choice.Path] {
				list(choice)
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"folders": paths, "details": details})
}
