package api

import (
	"context"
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
	// placeWait is how long a project folder is waited for to say which folders are in it. It leaves time
	// to answer within choiceWait.
	placeWait = choiceWait / 2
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

// shared are jobs that run now, one for each key, so that the requests for a folder that hangs do not
// pile up.
type shared[T any] struct{ jobs sync.Map }

// job is one of them. result is set before done is closed.
type job[T any] struct {
	since  time.Time
	done   chan struct{}
	result T
}

func (s *shared[T]) run(key string, work func() T) *job[T] {
	one := &job[T]{since: time.Now(), done: make(chan struct{})}
	if running, ok := s.jobs.LoadOrStore(key, one); ok {
		return running.(*job[T])
	}
	go func() {
		defer close(one.done)
		defer s.jobs.Delete(key)
		one.result = work()
	}()
	return one
}

// wait gives the result, and false when there is none before ctx is done.
func (j *job[T]) wait(ctx context.Context) (T, bool) {
	select {
	case <-j.done:
	case <-ctx.Done():
	}
	select {
	case <-j.done:
		return j.result, true
	default:
		var none T
		return none, false
	}
}

// folderLooks are the looks at folders that run now.
type folderLooks struct {
	// touch is called before a folder is looked at. Only tests set it, to hang there.
	touch    func(folder string)
	there    shared[bool]
	more     shared[folderMore]
	places   shared[projectPlace]
	lists    shared[folderList]
	children shared[folderChild]
	scans    sync.Map // project folder -> *repoScan
}

func (l *folderLooks) touching(folder string) {
	if l.touch != nil {
		l.touch(folder)
	}
}

// folderLook is one look at a folder. Whether it is there is a job of its own: when only the rest
// hangs, the next look still sees that the folder was deleted.
type folderLook struct {
	there *job[bool]
	more  *job[folderMore]
}

type folderMore struct {
	project  string
	worktree bool
}

func (s *Server) lookAtFolder(folder string, places func() ([]projectPlace, bool)) folderLook {
	there := s.looks.there.run(folder, func() bool {
		s.looks.touching(folder)
		info, err := os.Stat(folder)
		return err == nil && info.IsDir()
	})
	more := s.looks.more.run(folder, func() folderMore {
		if is, _ := there.wait(context.Background()); !is {
			return folderMore{}
		}
		return folderMore{s.projectIn(folder, places), gitview.MainPlace(folder) != ""}
	})
	return folderLook{there, more}
}

// answer is what the look found until ctx is done, and false when the folder is gone.
func (l folderLook) answer(ctx context.Context, folder string) (FolderChoice, bool) {
	there, answered := l.there.wait(ctx)
	if !answered {
		return FolderChoice{Path: folder, Unanswered: true}, true
	}
	if !there {
		return FolderChoice{}, false
	}
	more, _ := l.more.wait(ctx)
	return FolderChoice{Path: folder, Project: more.project, Worktree: more.worktree}, true
}

// repoScan is one search for the repositories below a project folder. What it has found can be read
// while it runs.
type repoScan struct {
	done  chan struct{}
	mu    sync.Mutex
	found []FolderChoice
}

func (s *Server) scanRepos(root string, places func() ([]projectPlace, bool)) *repoScan {
	scan := &repoScan{done: make(chan struct{})}
	if running, ok := s.looks.scans.LoadOrStore(root, scan); ok {
		return running.(*repoScan)
	}
	go func() {
		defer close(scan.done)
		defer s.looks.scans.Delete(root)
		s.findRepos(root, places, scan, time.Now().Add(choiceWait))
	}()
	return scan
}

// findRepos walks level by level, so that the limits cut off the deepest first. It follows no links
// and does not look inside a repository that it has found.
func (s *Server) findRepos(root string, places func() ([]projectPlace, bool), scan *repoScan, deadline time.Time) {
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
				choice := FolderChoice{Path: full, Project: s.projectIn(full, places), Worktree: !git.IsDir() && gitview.MainPlace(full) != ""}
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
// in the file's order, the main ones first, then those of sessions, the latest first, then the home folder. Only folders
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

	// The main folders first, then the others.
	var projects, extras []string
	for _, project := range s.projectFolders() {
		projects, extras = append(projects, project.Folder), append(extras, project.Folders...)
	}
	projects = append(projects, extras...)
	// Once for all of them.
	places := sync.OnceValues(s.projectPlaces)
	looks := map[string]folderLook{}
	used := map[string]time.Time{}
	for _, f := range recent {
		used[f.Cwd] = f.LastUsed.UTC()
		looks[f.Cwd] = s.lookAtFolder(f.Cwd, places)
	}
	for _, folder := range append(slices.Clone(projects), s.cfg.Home) {
		if _, ok := looks[folder]; !ok {
			looks[folder] = s.lookAtFolder(folder, places)
		}
	}
	scans := make([]*repoScan, len(projects))
	for i, folder := range projects {
		scans[i] = s.scanRepos(folder, places)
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
