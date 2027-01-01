package api

import (
	"encoding/json"
	"fmt"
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
