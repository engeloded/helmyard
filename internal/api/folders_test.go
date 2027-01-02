package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestFolders(t *testing.T) {
	r := newRig(t)
	root := t.TempDir()
	for _, dir := range []string{"b/.git", "a", ".hidden", "locked"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"link": "a", "gone": "nowhere", "to-file": "file"} {
		if err := os.Symlink(filepath.Join(root, to), filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path, more string) (int, string) {
		return r.call("GET", "/api/folders?path="+url.QueryEscape(path)+more, "")
	}

	status, raw := get(root+"/", "")
	want := fmt.Sprintf(`{"folders":[{"name":"a"},{"name":"b","git":true},{"name":"link"},{"name":"locked"}],"path":%q,"truncated":false}`, root)
	if status != 200 || strings.TrimSpace(raw) != want {
		t.Error(status, raw)
	}
	if _, raw := get(root, "&hidden=1"); !json.Valid([]byte(raw)) || !strings.Contains(raw, `".hidden"`) {
		t.Error(raw)
	}
	for path, code := range map[string]int{"relative": 400, root + "/file": 400, root + "/none": 404} {
		if status, raw := get(path, ""); status != code {
			t.Error(path, status, raw)
		}
	}
	if os.Geteuid() != 0 {
		locked := filepath.Join(root, "locked")
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(locked, 0o755) //nolint:errcheck
		if status, raw := get(locked, ""); status != 403 {
			t.Error(status, raw)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if status, raw := get("~", ""); status != 200 || !strings.Contains(raw, home) {
		t.Error(status, raw)
	}

	many := t.TempDir()
	for i := range maxFolders + 1 {
		if err := os.Mkdir(filepath.Join(many, fmt.Sprintf("d%04d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, raw := get(many, ""); !strings.Contains(raw, `"truncated":true`) || strings.Contains(raw, fmt.Sprintf("d%04d", maxFolders)) {
		t.Error("not capped")
	}
}

func TestFolderChoices(t *testing.T) {
	r := newRig(t)
	first, second, recent, older := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	r.server.cfg.Home = t.TempDir()
	r.server.cfg.Config.Projects = map[string]config.Project{"ZZ": {Folder: first}, "AA": {Folder: second}, "GO": {Folder: "/none/such"}}
	r.server.cfg.Config.ProjectOrder = []string{"ZZ", "GO", "AA"}
	r.add("old", func(s *store.Session) { s.Cwd = older })
	r.later.Add(int64(time.Minute))
	r.add("new", func(s *store.Session) { s.Cwd = recent })
	r.add("same", func(s *store.Session) { s.Cwd = second })
	r.add("gone", func(s *store.Session) { s.Cwd = "/none/such" })

	var got struct {
		Folders []string `json:"folders"`
	}
	r.readInto("/api/folders/choices", &got)
	if want := []string{first, second, recent, older, r.server.cfg.Home}; !slices.Equal(got.Folders, want) {
		t.Errorf("choices: %q, want %q", got.Folders, want)
	}
}

type choiceAnswer struct {
	Folders []string       `json:"folders"`
	Details []FolderChoice `json:"details"`
}

func (c choiceAnswer) of(path string) *FolderChoice {
	for i := range c.Details {
		if c.Details[i].Path == path {
			return &c.Details[i]
		}
	}
	return nil
}

func mkdirs(t *testing.T, root string, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// Folders that were deleted must not take the places of older ones that are there.
func TestFolderChoicesDropGoneBeforeTheLimit(t *testing.T) {
	r := newRig(t)
	r.server.cfg.Config.ProjectOrder = nil
	r.server.cfg.Home = t.TempDir()
	kept := t.TempDir()
	r.add("kept", func(s *store.Session) { s.Cwd = kept })
	for i := range maxRecentFolders + 1 {
		r.later.Add(int64(time.Minute))
		r.add(fmt.Sprintf("gone%d", i), func(s *store.Session) { s.Cwd = fmt.Sprintf("/none/such/%d", i) })
	}
	var got choiceAnswer
	r.readInto("/api/folders/choices", &got)
	if want := []string{kept, r.server.cfg.Home}; !slices.Equal(got.Folders, want) {
		t.Errorf("choices: %q, want %q", got.Folders, want)
	}
}

func TestFolderChoicesDoNotWaitForAHungMount(t *testing.T) {
	r := newRig(t)
	r.server.cfg.Config.ProjectOrder = nil
	r.server.cfg.Home = t.TempDir()
	hung, release := t.TempDir(), make(chan struct{})
	r.server.looks.stat = func(path string) (fs.FileInfo, error) {
		if path == hung {
			<-release
		}
		return os.Stat(path)
	}
	r.add("hung", func(s *store.Session) { s.Cwd = hung })
	var got choiceAnswer
	for range 2 {
		start := time.Now()
		r.readInto("/api/folders/choices", &got)
		if took := time.Since(start); took > 10*choiceWait {
			t.Error("waited", took)
		}
		if one := got.of(hung); one == nil || !one.Unanswered || !slices.Contains(got.Folders, hung) {
			t.Errorf("%+v", got)
		}
	}
	look, _ := r.server.looks.folders.Load(hung)
	close(release)
	<-look.(*folderLook).done
}

func TestFolderChoiceDetails(t *testing.T) {
	r := newRig(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mkdirs(t, root, "used/.git/worktrees/wt", "new/.git", "deep/er/repo/.git", "too/far/down/repo/.git", ".hidden/repo/.git", "node_modules/repo/.git", "new/inner/.git", "wt")
	for file, text := range map[string]string{
		"wt/.git":                          "gitdir: " + root + "/used/.git/worktrees/wt\n",
		"used/.git/worktrees/wt/commondir": "../..\n",
		"used/.git/worktrees/wt/gitdir":    root + "/wt/.git\n",
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.server.cfg.Home = t.TempDir()
	r.server.cfg.Config.Projects = map[string]config.Project{"AB": {Folder: root}}
	r.server.cfg.Config.ProjectOrder = []string{"AB"}
	used := filepath.Join(root, "used")
	r.add("one", func(s *store.Session) { s.Cwd = used })

	var got choiceAnswer
	r.readInto("/api/folders/choices", &got)
	if want := []string{root, used, r.server.cfg.Home}; !slices.Equal(got.Folders, want) {
		t.Errorf("folders: %q, want %q", got.Folders, want)
	}
	var paths []string
	for _, one := range got.Details {
		paths = append(paths, one.Path)
	}
	want := []string{root, used, r.server.cfg.Home, filepath.Join(root, "new"), filepath.Join(root, "wt"), filepath.Join(root, "deep/er/repo")}
	if !slices.Equal(paths, want) {
		t.Fatalf("details: %q, want %q", paths, want)
	}
	if one := got.of(used); one.LastUsed == nil || one.Project != "AB" || one.Worktree {
		t.Errorf("used: %+v", one)
	}
	if one := got.of(filepath.Join(root, "wt")); one.LastUsed != nil || one.Project != "AB" || !one.Worktree {
		t.Errorf("worktree: %+v", one)
	}
	if !got.of(r.server.cfg.Home).Home {
		t.Error("home is not marked")
	}
}

func TestLaunchInAFolderUnderHome(t *testing.T) {
	r := newRig(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for typed, want := range map[string]string{"~": home, "~/x": home + "/x", "/w/~": "/w/~"} {
		req, err := r.server.launchRequest(context.Background(), launchBody{Shell: true, Cwd: typed})
		if err != nil || req.Cwd != want {
			t.Error(typed, req.Cwd, err)
		}
	}
}
