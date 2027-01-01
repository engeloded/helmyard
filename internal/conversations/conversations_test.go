package conversations

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

var start = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

func idOf(n int) string { return fmt.Sprintf("%08d-0000-4000-8000-000000000000", n) }

func write(t *testing.T, path, text string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func claude(t *testing.T, dir string, n int, text string) string {
	t.Helper()
	path := filepath.Join(dir, "projects", "-w-app", idOf(n)+".jsonl")
	write(t, path, fmt.Sprintf(`{"type":"user","cwd":"/w/app","gitBranch":"main","message":{"content":%q}}`+"\n", text), start.Add(time.Duration(n)*time.Minute))
	return path
}

func find(t *testing.T, x *Index, h store.Harness, dir, query string, limit int) (ids string, found Found) {
	t.Helper()
	found, err := x.Find(context.Background(), h, dir, query, limit)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range found.Items {
		out = append(out, strings.TrimLeft(c.ID[:8], "0"))
	}
	return strings.Join(out, " "), found
}

func TestFind(t *testing.T) {
	dir, x := t.TempDir(), New()
	if ids, _ := find(t, x, store.HarnessClaude, dir, "", 5); ids != "" {
		t.Fatalf("without a folder: %s", ids)
	}
	x = New()
	claude(t, dir, 1, "Fix the build")
	claude(t, dir, 2, "write docs")
	claude(t, dir, 3, "build the docs")
	write(t, filepath.Join(dir, "projects", "-w-app", "agent-x.jsonl"), "{}", start)
	secret := filepath.Join(t.TempDir(), "elsewhere.jsonl")
	write(t, secret, `{"type":"user","cwd":"/w","message":{"content":"build"}}`, start)
	if err := os.Symlink(secret, filepath.Join(dir, "projects", "-w-app", idOf(9)+".jsonl")); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"": "3 2 1", "BUILD": "3 1", "docs build": "3", "/w/app fix": "1", "main": "3 2 1", "nothing": "", idOf(2): "2", idOf(2)[:8]: "2",
	} {
		if ids, found := find(t, x, store.HarnessClaude, dir, query, 5); ids != want || found.More || found.Unread != 0 {
			t.Errorf("%q: %s, want %s; %+v", query, ids, want, found)
		}
	}
	if ids, found := find(t, x, store.HarnessClaude, dir, "", 2); ids != "3 2" || !found.More {
		t.Errorf("%s %v", ids, found.More)
	}
}

func TestASearchIsBoundedAndGoesOn(t *testing.T) {
	dir, x := t.TempDir(), New()
	for n := range 5 {
		claude(t, dir, n+1, "talk")
	}
	x.maxReads = 2
	for _, want := range []struct {
		ids    string
		unread int
	}{{"5 4", 3}, {"5 4 3 2", 1}, {"5 4 3 2 1", 0}} {
		if ids, found := find(t, x, store.HarnessClaude, dir, "talk", 9); ids != want.ids || found.Unread != want.unread {
			t.Fatalf("%s, %d unread; want %+v", ids, found.Unread, want)
		}
	}
	// What was read is not read again, and what changed is.
	x.maxReads = 0
	if ids, _ := find(t, x, store.HarnessClaude, dir, "talk", 9); ids != "5 4 3 2 1" {
		t.Fatal(ids)
	}
	claude(t, dir, 1, "another matter")
	if c, ok, err := x.Get(store.HarnessClaude, dir, idOf(1)); err != nil || !ok || c.First != "another matter" {
		t.Fatalf("%+v %v %v", c, ok, err)
	}
	if err := os.Remove(filepath.Join(dir, "projects", "-w-app", idOf(2)+".jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := x.Get(store.HarnessClaude, dir, idOf(2)); ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
	if ids, _ := find(t, x, store.HarnessClaude, dir, "talk", 9); ids != "5 4 3" {
		t.Fatal(ids)
	}
}

func TestFindCodex(t *testing.T) {
	dir := t.TempDir()
	put := func(day, n int, text string) {
		meta := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":"/w","source":"cli"}}`+"\n", idOf(n))
		said := fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","content":[{"type":"text","text":%q}]}}}`+"\n", text)
		write(t, filepath.Join(dir, "sessions", "2030", "01", fmt.Sprintf("%02d", day), fmt.Sprintf("rollout-2030-01-%02dT00-00-00-%s.jsonl", day, idOf(n))), meta+said, start.AddDate(0, 0, day))
	}
	put(2, 1, "begun")
	put(3, 1, "gone back in")
	whole := filepath.Join(dir, "sessions", "2030", "01", "03", "rollout-2030-01-03T00-00-00-"+idOf(1))
	if err := os.Rename(whole+".jsonl", whole+"_"+idOf(77)+".jsonl"); err != nil {
		t.Fatal(err)
	}
	put(4, 2, "other")
	write(t, filepath.Join(dir, "session_index.jsonl"), fmt.Sprintf(`{"id":%q,"thread_name":"old"}`+"\n"+`{"id":%q,"thread_name":"the name"}`+"\n", idOf(1), idOf(1)), start)
	x := New()
	if ids, _ := find(t, x, store.HarnessCodex, dir, "", 5); ids != "2 1" {
		t.Fatal(ids)
	}
	ids, found := find(t, x, store.HarnessCodex, dir, "the name", 5)
	if ids != "1" || found.Items[0].First != "gone back in" || found.Items[0].Title != "the name" {
		t.Fatalf("%s %+v", ids, found)
	}
}

func TestAFileThatCouldNotBeReadIsReadAgain(t *testing.T) {
	dir, x := t.TempDir(), New()
	path := claude(t, dir, 1, "talk")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if ids, _ := find(t, x, store.HarnessClaude, dir, "", 5); ids != "" {
		t.Skip("this user can read everything")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if ids, _ := find(t, x, store.HarnessClaude, dir, "", 5); ids != "1" {
		t.Errorf("found %q", ids)
	}
}
