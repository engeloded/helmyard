package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/store"
)

func (r *rig) readInto(path string, into any) {
	r.t.Helper()
	status, body := r.call("GET", path, "")
	if status != 200 {
		r.t.Fatalf("%s: %d %s", path, status, body)
	}
	r.check(json.Unmarshal([]byte(body), into))
}

// crash ends a session with status 1.
func (r *rig) crash(id string) {
	r.t.Helper()
	code := 1
	r.check(r.store.RecordEvent(store.Event{SessionID: id, RunID: "run-" + id, Kind: store.EventAgentExit, ExitCode: &code}))
	_, err := r.store.MarkMissing(id, "run-"+id, store.StateRunning)
	r.check(err)
}

// The tests can run in a git hook, whose variables would send every git command here to the real
// repository.
func TestMain(m *testing.M) {
	for _, variable := range os.Environ() {
		if name, _, _ := strings.Cut(variable, "="); strings.HasPrefix(name, "GIT_") {
			_ = os.Unsetenv(name)
		}
	}
	os.Exit(m.Run())
}

func (r *rig) says(text string) {
	r.t.Helper()
	if r.sup.file == "" {
		r.sup.file = filepath.Join(r.t.TempDir(), "talk.jsonl")
	}
	writeFile(r.t, r.sup.file, fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":%q}]}}`, text)+"\n")
}

func TestHome(t *testing.T) {
	r := newRig(t)
	other := t.TempDir()
	r.says("All done.\n\nShall I open a **pull request**?")
	r.add("a", func(s *store.Session) { s.Label = "first" })
	r.later.Add(int64(time.Minute))
	r.add("b", func(s *store.Session) { s.Cwd, s.ParentSessionID = other, "a" })
	r.add("gone", func(s *store.Session) { s.Cwd = "/none/such" })
	r.later.Add(int64(time.Minute))
	r.crash("b")
	r.check(r.bell.Send(context.Background(), notifier.Event{LedgerID: "a", Cwd: r.dir, Asks: marker.Question, Prompt: "May I?", Message: "Question: May I?"}))
	r.check(r.bell.Send(context.Background(), notifier.Event{LedgerID: "deleted", Cwd: r.dir, Asks: marker.Question}))
	r.check(r.bell.Send(context.Background(), notifier.Event{LedgerID: "a", SessionID: "conversation", Cwd: r.dir, Asks: marker.Message, Message: "Done."}))
	r.check(r.bell.Send(context.Background(), notifier.Event{LedgerID: "a", Asks: marker.Message, Message: "The message from b: it ended."}))
	r.check(r.bell.Send(context.Background(), notifier.Event{LedgerID: "a", SessionID: "conversation", Cwd: r.dir, Asks: notifier.Limited}))

	var home Home
	r.readInto("/api/home", &home)
	if len(home.Recent) != 1 || home.Recent[0].ID != "b" || home.Recent[0].End.Outcome != store.OutcomeCrashed || *home.Recent[0].End.ExitCode != 1 ||
		home.Recent[0].LastMessage != "All done. Shall I open a pull request?" {
		t.Errorf("recent: %+v", home.Recent)
	}
	if len(home.Projects) != 2 || home.Projects[0].Folder != other || home.Projects[1].Folder != r.dir || home.Projects[1].Key != "AB" || home.Projects[1].Live != 1 {
		t.Errorf("projects: %+v", home.Projects)
	}
	var what []string
	for _, h := range home.Activity {
		what = append(what, h.SessionID+" "+h.What)
	}
	// The bell has the real clock, which is before the test's. A helper's start is not told.
	if got := strings.Join(what, ", "); got != "b crashed, gone started, a started, a paused, a undelivered, a turn_ended, a asked" {
		t.Errorf("activity: %s", got)
	}
	if len(home.Days) != homeDays || home.Days[homeDays-1].Started != 3 || home.Sessions != 3 {
		t.Errorf("days: %+v of %d", home.Days, home.Sessions)
	}

	// The answer stands for a moment, unless a session changes meanwhile.
	r.check(os.RemoveAll(other))
	if r.readInto("/api/home", &home); len(home.Projects) != 2 {
		t.Error("read again at once")
	}
	r.later.Add(int64(homeFresh))
	if r.readInto("/api/home", &home); len(home.Projects) != 1 {
		t.Error("not read again later")
	}
	r.add("c")
	if r.readInto("/api/home", &home); home.Sessions != 4 {
		t.Error("a new session is missing")
	}
}

func TestHomeOfANewInstall(t *testing.T) {
	r := newRig(t)
	status, body := r.call("GET", "/api/home", "")
	if status != 200 || !strings.Contains(body, `"recent":[]`) || !strings.Contains(body, `"activity":[]`) || !strings.Contains(body, `"key":"AB"`) {
		t.Errorf("%d %s", status, body)
	}
}

func TestAMissingConversationIsNotLookedForAgainAtOnce(t *testing.T) {
	r := newRig(t)
	r.add("a")
	read := func() string {
		var list struct {
			Items []Past `json:"items"`
		}
		r.readInto("/api/sessions?history=true&include_dead=true", &list)
		return list.Items[0].LastMessage
	}
	read()
	read()
	if n := r.sup.looked.Load(); n != 1 {
		t.Errorf("looked for %d times", n)
	}
	r.says("here now")
	r.later.Add(int64(missingFor))
	if got := read(); got != "here now" {
		t.Errorf("%q", got)
	}
	// One that is deleted is missing too.
	r.check(os.Remove(r.sup.file))
	read()
	read()
	if n := r.sup.looked.Load(); n != 2 {
		t.Errorf("looked for %d times", n)
	}
}

func TestHistory(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t)
	r.says("planted-one")
	r.add("a")
	r.add("b", func(s *store.Session) { s.Agent = "other" })
	r.crash("a")
	var list struct {
		Items []Past `json:"items"`
		Limit int    `json:"limit"`
		Total int    `json:"total"`
	}
	r.readInto("/api/sessions?history=true&include_dead=true&limit=500&order=changed", &list)
	if list.Total != 2 || list.Limit != maxHistory || list.Items[0].LastMessage != "planted-one" {
		t.Errorf("%+v", list)
	}
	r.says("planted-two, longer")
	r.readInto("/api/sessions?history=true&state=dead", &list)
	if len(list.Items) != 1 || list.Items[0].LastMessage != "planted-two, longer" || list.Items[0].End.Outcome != store.OutcomeCrashed {
		t.Errorf("ended: %+v", list)
	}
	r.readInto("/api/sessions?agent=other", &list)
	if len(list.Items) != 1 || list.Items[0].ID != "b" {
		t.Errorf("of an agent: %+v", list)
	}
	if r.readInto("/api/sessions?include_dead=true&cwd="+url.QueryEscape("/none"), &list); list.Total != 0 {
		t.Errorf("of a folder: %+v", list)
	}
	if status, _ := r.call("GET", "/api/sessions?order=random", ""); status != 400 {
		t.Errorf("unknown order: %d", status)
	}
	if strings.Contains(logged.String(), "planted") {
		t.Errorf("logged: %s", logged.String())
	}
}

func TestAbout(t *testing.T) {
	r := newRig(t)
	r.add("lead", func(s *store.Session) { s.Label = "AB-1 lead" })
	r.add("a", func(s *store.Session) { s.ParentSessionID = "lead"; s.TicketKey = "AB-1" })
	r.add("help", func(s *store.Session) { s.ParentSessionID = "a" })
	r.add("near")
	r.add("far", func(s *store.Session) { s.Cwd = "/elsewhere" })
	r.crash("near")
	r.crash("a")
	var about About
	r.readInto("/api/sessions/a/about", &about)
	if about.Parent == nil || about.Parent.Name != "AB-1 lead" || len(about.Helpers) != 1 || about.Helpers[0].ID != "help" ||
		len(about.Nearby) != 1 || about.Nearby[0].ID != "near" || about.Nearby[0].End.Outcome != store.OutcomeCrashed {
		t.Errorf("%+v", about)
	}
	if len(about.Timeline) != 2 || about.Timeline[0].What != "crashed" || about.Timeline[1].What != "started" {
		t.Errorf("timeline: %+v", about.Timeline)
	}
	if about.Ticket == nil || about.Ticket.URL != "https://tracker.example/browse/AB-1" {
		t.Errorf("ticket: %+v", about.Ticket)
	}
	if len(about.SameWork) != 0 {
		t.Errorf("the parent twice: %+v", about.SameWork)
	}
	for _, path := range []string{"about", "git", "git/diff?path=x"} {
		if status, _ := r.call("GET", "/api/sessions/none/"+path, ""); status != 404 {
			t.Errorf("%s of no session: %d", path, status)
		}
	}
}

func TestAboutNamesAllThatStartedASession(t *testing.T) {
	r := newRig(t)
	started := func(by string) func(*store.Session) { return func(s *store.Session) { s.ParentSessionID = by } }
	r.add("orphan")
	r.add("top", started("orphan"))
	r.add("mid", started("top"))
	r.add("low", started("mid"))
	r.crash("mid")
	of := func(id string) (about About, chain []string) {
		r.readInto("/api/sessions/"+id+"/about", &about)
		for _, one := range about.StartedBy {
			chain = append(chain, one.ID)
		}
		return about, chain
	}
	about, chain := of("low")
	if !slices.Equal(chain, []string{"orphan", "top", "mid"}) || about.Parent == nil || about.Parent.ID != "mid" || about.StartedBy[2].End == nil {
		t.Errorf("%v %+v", chain, about)
	}
	if len(about.Nearby) != 0 {
		t.Errorf("one of the chain twice: %+v", about.Nearby)
	}
	by := "s0"
	r.add(by)
	for i := 1; i <= maxStarters+2; i++ {
		id := fmt.Sprintf("s%d", i)
		r.add(id, started(by))
		by = id
	}
	if _, chain := of(by); len(chain) != maxStarters || chain[0] != "s2" || chain[maxStarters-1] != fmt.Sprintf("s%d", maxStarters+1) {
		t.Errorf("the nearest %d: %v", maxStarters, chain)
	}
}

func TestRepositoryOfASession(t *testing.T) {
	r := newRig(t)
	folder := t.TempDir()
	r.add("a", func(s *store.Session) { s.Cwd = folder })
	r.golden("GET", "/api/sessions/a/git", "", 200, `{"folders":[]}`)
	work := t.TempDir()
	r.add("b", func(s *store.Session) { s.Cwd = work })
	cmd := exec.Command("git", "init", "-q", "-b", "topic", work)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + work} // no GIT_DIR of a hook that runs the tests
	r.check(cmd.Run())
	writeFile(t, filepath.Join(work, "new & odd.txt"), "hello\n")
	var got struct {
		Repository struct {
			Branch string
			Files  []struct{ Path, Change string }
		}
	}
	r.readInto("/api/sessions/b/git", &got)
	if got.Repository.Branch != "topic" || len(got.Repository.Files) != 1 || got.Repository.Files[0].Change != "untracked" {
		t.Errorf("%+v", got)
	}
	r.golden("GET", "/api/sessions/b/git/diff?path="+url.QueryEscape("new & odd.txt"), "", 200, `{"path":"new & odd.txt","text":"@@ -0,0 +1,1 @@\n+hello"}`)
	r.golden("GET", "/api/sessions/b/git/diff?path=..%2Fx", "", 404, `{"error":"this file has no change now","reason":"not_changed"}`)
	r.golden("GET", "/api/sessions/b/git?folder="+url.QueryEscape(folder), "", 404, `{"error":"the folder is no longer there","reason":"no_folder"}`)
	r.golden("GET", "/api/sessions/b/git/diff?path=x&folder=%2Fetc", "", 404, `{"error":"the folder is no longer there","reason":"no_folder"}`)
	if status, _ := r.call("GET", "/api/sessions/b/git?since=yesterday", ""); status != 400 {
		t.Errorf("an unknown comparison: %d", status)
	}
}

// An agent can work elsewhere than where it was started. Those folders are offered, and no other.
func TestRepositoriesOfAConversation(t *testing.T) {
	r := newRig(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	r.check(err)
	r.add("s1", func(s *store.Session) { s.Cwd = home })
	tree := filepath.Join(home, "tree")
	cmd := exec.Command("git", "init", "-q", "-b", "main", tree)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
	r.check(cmd.Run())
	writeFile(t, filepath.Join(tree, ".env"), "TOKEN=hidden\n")
	path := filepath.Join(home, "a.jsonl")
	writeFile(t, path, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"cd `+tree+` && ls"}}]}}`+"\n")
	r.sup.files = map[string]chat.File{"s1": {ID: "a", Path: path, Format: harness.TranscriptFormatClaude}}
	var got struct {
		Folder     string
		Folders    []string
		Repository struct {
			Branch string
			Files  []struct {
				Path   string
				Secret bool
			}
		}
	}
	r.readInto("/api/sessions/s1/git", &got)
	if got.Folder != tree || len(got.Folders) != 1 || got.Repository.Branch != "main" || len(got.Repository.Files) != 1 || !got.Repository.Files[0].Secret {
		t.Errorf("%+v", got)
	}
	r.golden("GET", "/api/sessions/s1/git/diff?path=.env&folder="+url.QueryEscape(tree), "", 200, `{"path":".env","text":"","secret":true}`)
}

// The panel opens where the agent changed a file, not only where it was started.
func TestTheRepositoryThatTheAgentEditedComesFirst(t *testing.T) {
	r := newRig(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	r.check(err)
	own, tree := filepath.Join(home, "own"), filepath.Join(home, "tree")
	for _, dir := range []string{own, tree} {
		cmd := exec.Command("git", "init", "-q", "-b", filepath.Base(dir), dir)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
		r.check(cmd.Run())
		writeFile(t, filepath.Join(dir, "a.go"), "package a\n")
	}
	r.add("s1", func(s *store.Session) { s.Cwd = own })
	path := filepath.Join(home, "a.jsonl")
	writeFile(t, path, `{"type":"user","cwd":"`+own+`","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":""}]},"toolUseResult":{"filePath":"`+tree+`/a.go","structuredPatch":[{"oldStart":1,"oldLines":0,"newStart":1,"newLines":1,"lines":["+a"]}]}}`+"\n")
	r.sup.files = map[string]chat.File{"s1": {ID: "a", Path: path, Format: harness.TranscriptFormatClaude}}
	var got struct {
		Folder     string
		Folders    []string
		Repository *struct {
			Branch string
			Files  []struct{ Path string }
		}
	}
	read := func(query string) {
		t.Helper()
		got.Repository = nil
		r.readInto("/api/sessions/s1/git"+query, &got)
	}
	if read(""); got.Folder != tree || got.Repository.Branch != "tree" || strings.Join(got.Folders, " ") != tree+" "+own {
		t.Errorf("%+v", got)
	}
	if read("?folder=" + url.QueryEscape(own)); got.Folder != own || got.Repository.Branch != "own" {
		t.Errorf("its own: %+v", got)
	}
	// Refresh does not wait for the answer to get old.
	writeFile(t, filepath.Join(tree, "b.go"), "package a\n")
	if read(""); len(got.Repository.Files) != 1 {
		t.Errorf("read again at once: %+v", got)
	}
	if read("?fresh=true"); len(got.Repository.Files) != 2 {
		t.Errorf("not refreshed: %+v", got)
	}
	r.check(os.RemoveAll(tree))
	r.golden("GET", "/api/sessions/s1/git?fresh=true&folder="+url.QueryEscape(tree), "", 404, `{"error":"the folder is no longer there","reason":"no_folder"}`)
	if read("?fresh=true"); got.Folder != own {
		t.Errorf("after it is gone: %+v", got)
	}
}

// One damaged repository does not hide the others, and the user can still choose when all are.
func TestARepositoryThatCannotBeReadIsPassedOver(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	r.check(err)
	own, tree := filepath.Join(home, "own"), filepath.Join(home, "tree")
	for _, dir := range []string{own, tree} {
		cmd := exec.Command("git", "init", "-q", dir)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
		r.check(cmd.Run())
	}
	r.add("s1", func(s *store.Session) { s.Cwd = own })
	path := filepath.Join(home, "a.jsonl")
	writeFile(t, path, `{"type":"user","cwd":"`+own+`","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":""}]},"toolUseResult":{"filePath":"`+tree+`/a.go","structuredPatch":[{"oldStart":1,"oldLines":0,"newStart":1,"newLines":1,"lines":["+a"]}]}}`+"\n")
	r.sup.files = map[string]chat.File{"s1": {ID: "a", Path: path, Format: harness.TranscriptFormatClaude}}
	writeFile(t, filepath.Join(tree, ".git", "index"), "damaged")
	var got struct {
		Folder  string
		Folders []string
	}
	if r.readInto("/api/sessions/s1/git", &got); got.Folder != own || len(got.Folders) != 2 {
		t.Errorf("%+v", got)
	}
	writeFile(t, filepath.Join(own, ".git", "index"), "damaged")
	for _, query := range []string{"", "&folder=" + url.QueryEscape(tree)} {
		r.golden("GET", "/api/sessions/s1/git?fresh=true"+query, "", 500, fmt.Sprintf(`{"error":"internal error: see the daemon's log","folders":[%q,%q]}`, tree, own))
	}
}

// Every open panel asks again and again, and a conversation can be long.
func TestAConversationIsReadAgainOnlyWhenItGrew(t *testing.T) {
	var folders workFolders
	reads, size := 0, int64(1)
	find := func(last foundFolders) foundFolders {
		if last.size == size {
			return last
		}
		reads++
		return foundFolders{size: size}
	}
	now := time.Now()
	for _, step := range []struct {
		later time.Duration
		size  int64
		reads int
	}{{0, 1, 1}, {time.Second, 2, 1}, {2 * foldersStand, 2, 2}, {4 * foldersStand, 2, 2}} {
		size = step.size
		folders.of("a", now.Add(step.later), find)
		if reads != step.reads {
			t.Errorf("after %v: read %d times, not %d", step.later, reads, step.reads)
		}
	}
}

func TestFoldersThatAreGoneAreNotOffered(t *testing.T) {
	r := newRig(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	r.check(err)
	r.add("s1", func(s *store.Session) { s.Cwd = home })
	tree := filepath.Join(home, "tree")
	r.check(os.MkdirAll(filepath.Join(tree, ".git"), 0o700))
	path := filepath.Join(home, "a.jsonl")
	writeFile(t, path, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"1","name":"Bash","input":{"command":"cd `+tree+` && ls"}}]}}`+"\n")
	r.sup.files = map[string]chat.File{"s1": {ID: "a", Path: path, Format: harness.TranscriptFormatClaude}}
	row, err := r.store.GetSession("s1")
	r.check(err)
	if got := r.server.foldersOf(t.Context(), row); len(got.folders) != 1 || got.size == 0 {
		t.Fatalf("%+v", got)
	}
	r.check(os.RemoveAll(tree))
	known := r.server.workFolders.kept["s1"]
	known.at = known.at.Add(-2 * foldersStand)
	r.server.workFolders.kept["s1"] = known
	if got := r.server.foldersOf(t.Context(), row); len(got.folders) != 0 {
		t.Errorf("%+v", got)
	}
}
