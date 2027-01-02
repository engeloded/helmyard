package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	// The prefix counts before the limit, in any case.
	last := fmt.Sprintf("d%04d", maxFolders)
	if _, raw := get(many, "&prefix="+strings.ToUpper(last)); !strings.Contains(raw, `"truncated":false`) || !strings.Contains(raw, last) || strings.Contains(raw, "d0000") {
		t.Error(raw)
	}
}

// Names may have dots in them, and links may lead out of the folder.
func TestFoldersWithDotsAndLinksOut(t *testing.T) {
	r := newRig(t)
	root, outside := t.TempDir(), t.TempDir()
	mkdirs(t, root, "a..b/.git", "c..")
	mkdirs(t, outside, "repo/.git")
	up, err := filepath.Rel(root, outside)
	if err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"far": filepath.Join(outside, "repo"), "up": filepath.Join(up, "repo"), "x..y": outside} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	status, raw := r.call("GET", "/api/folders?path="+url.QueryEscape(root), "")
	want := `"folders":[{"name":"a..b","git":true},{"name":"c.."},{"name":"far","git":true},{"name":"up","git":true},{"name":"x..y"}]`
	if status != 200 || !strings.Contains(raw, want) {
		t.Error(status, raw)
	}
	// The path is cleaned before it is used and answered.
	status, raw = r.call("GET", "/api/folders?path="+url.QueryEscape("/../"+root+"//c../../a..b/./"), "")
	if want := fmt.Sprintf(`"path":%q`, filepath.Join(root, "a..b")); status != 200 || !strings.Contains(raw, want) {
		t.Error(status, raw)
	}
}

// touched counts the looks at each folder, and lets those at the hung ones wait until the test ends.
func touched(t *testing.T, r *rig, hung ...string) func(folder string) int {
	t.Helper()
	release := make(chan struct{})
	var mu sync.Mutex
	counts := map[string]int{}
	r.server.looks.touch = func(folder string) {
		mu.Lock()
		counts[folder]++
		mu.Unlock()
		if slices.Contains(hung, folder) {
			<-release
		}
	}
	t.Cleanup(func() { close(release) })
	return func(folder string) int {
		mu.Lock()
		defer mu.Unlock()
		return counts[folder]
	}
}

func TestFoldersOfAHungMount(t *testing.T) {
	r := newRig(t)
	hung := t.TempDir()
	looks := touched(t, r, hung)
	for _, prefix := range []string{"a", "ab"} {
		start := time.Now()
		status, raw := r.call("GET", "/api/folders?path="+url.QueryEscape(hung)+"&prefix="+prefix, "")
		if status != 503 || !strings.Contains(raw, "does not answer") || time.Since(start) > 5*listWait {
			t.Error(status, raw, time.Since(start))
		}
	}
	if n := looks(hung); n != 1 {
		t.Error("looked", n, "times")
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
	hung := t.TempDir()
	looks := touched(t, r, hung)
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
	if n := looks(hung); n != 1 {
		t.Error("looked", n, "times")
	}
}

// What hangs in a folder hides nothing else in it, and leaves one reader however much is typed.
func TestFoldersBesideAHungOne(t *testing.T) {
	r := newRig(t)
	root := t.TempDir()
	mkdirs(t, root, "nas", "new/.git")
	if err := os.Symlink("/none/such", filepath.Join(root, "net")); err != nil {
		t.Fatal(err)
	}
	nas, net := filepath.Join(root, "nas"), filepath.Join(root, "net")
	looks := touched(t, r, nas, net)
	for _, prefix := range []string{"", "n", "ne"} {
		status, raw := r.call("GET", "/api/folders?path="+url.QueryEscape(root)+"&prefix="+prefix, "")
		want := `{"name":"net"},{"name":"new","git":true}]`
		if prefix != "ne" {
			want = `{"name":"nas"},` + want
		}
		if status != 200 || !strings.Contains(raw, `"folders":[`+want) {
			t.Error(prefix, status, raw)
		}
	}
	if looks(nas) != 1 || looks(net) != 1 {
		t.Error("looked", looks(nas), looks(net), "times")
	}
}

// A project whose mount hangs says nothing about the folders of the others.
func TestAHungProjectLeavesTheOthers(t *testing.T) {
	r := newRig(t)
	r.server.cfg.Home = t.TempDir()
	hung, well := t.TempDir(), t.TempDir()
	mkdirs(t, well, "app", "web")
	r.server.cfg.Config.Projects = map[string]config.Project{"HU": {Folder: hung}, "OK": {Folder: well}}
	r.server.cfg.Config.ProjectOrder = []string{"HU", "OK"}
	looks := touched(t, r, hung)
	app, web := filepath.Join(well, "app"), filepath.Join(well, "web")
	r.add("app", func(s *store.Session) { s.Cwd = app })
	r.add("web", func(s *store.Session) { s.Cwd = web })
	var got choiceAnswer
	for range 2 {
		r.readInto("/api/folders/choices", &got)
		for _, folder := range []string{app, web} {
			if one := got.of(folder); one == nil || one.Project != "OK" || one.Unanswered {
				t.Errorf("%s: %+v", folder, one)
			}
		}
	}
	// One look for whether it is there, and one for where it is.
	if n := looks(hung); n != 2 {
		t.Error("looked", n, "times")
	}
	// Its own sessions stay with it, by the path of the configuration.
	inside := filepath.Join(hung, "app")
	if name := r.server.projectOf(inside); name != "HU" {
		t.Errorf("project %q", name)
	}
	if _, kept := r.server.finder.byFolder.Load(inside); kept {
		t.Error("kept what the hung project did not confirm")
	}
	if _, kept := r.server.finder.byFolder.Load(app); kept {
		t.Error("kept an answer that the hung project had no part in")
	}
}

// While the rest about a folder hangs, whether it is there is looked at again.
func TestFolderChoicesDropOneThatGoesWhileItsLookHangs(t *testing.T) {
	r := newRig(t)
	r.server.cfg.Config.ProjectOrder = nil
	r.server.cfg.Home = t.TempDir()
	folder, release := filepath.Join(t.TempDir(), "gone"), make(chan struct{})
	defer close(release)
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	r.server.looks.more.run(folder, func() folderMore {
		<-release
		return folderMore{}
	})
	r.add("one", func(s *store.Session) { s.Cwd = folder })
	var got choiceAnswer
	r.readInto("/api/folders/choices", &got)
	if one := got.of(folder); one == nil || one.Unanswered {
		t.Errorf("%+v", got)
	}
	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	got = choiceAnswer{}
	r.readInto("/api/folders/choices", &got)
	if got.of(folder) != nil {
		t.Errorf("%+v", got)
	}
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
