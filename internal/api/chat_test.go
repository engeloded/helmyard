package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/claudemod"
	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

type fakeChats struct {
	told      map[string]claudemod.Report
	reportErr error
	files     map[string]chat.File
	findErr   error
	asked     int

	idleSince time.Time
	beside    chat.SideFiles
	subagents chat.Subagents
	running   []chat.RunningCommand
}

func (f *fakeChats) Beside(file chat.File) (chat.SideFile, error) {
	return f.beside.Read(file)
}

func (f *fakeChats) Subagents(_ context.Context, _ string, file chat.File) ([]chat.Subagent, error) {
	return f.subagents.List(file, time.Unix(1, 0))
}

func (f *fakeChats) Running(_ context.Context, _ string, _ chat.File, withOutput bool) ([]chat.RunningCommand, error) {
	commands := slices.Clone(f.running)
	for i := range commands {
		if !withOutput {
			commands[i].Output = ""
		}
	}
	return commands, nil
}

func (f *fakeChats) Reports(id string) (harness.TranscriptFormat, bool) {
	return f.files[id].Format, id == "s1"
}

func (f *fakeChats) TakeReport(_ context.Context, id string, said claudemod.Report) error {
	if f.reportErr == nil {
		f.told = map[string]claudemod.Report{id: said}
	}
	return f.reportErr
}

func (f *fakeChats) SetupReported(id string, _ chat.File) *harness.Setup {
	said, ok := f.told[id]
	if !ok {
		return nil
	}
	set := harness.ClaudeReported(said.Model, said.Mode, said.Effort)
	return &set
}

func (f *fakeChats) Conversation(_ context.Context, id string) (chat.File, error) {
	f.asked++
	file, ok := f.files[id]
	file.IdleSince = f.idleSince
	if f.findErr != nil || ok {
		return file, f.findErr
	}
	return chat.File{}, store.ErrNotFound
}

// newChat is an API whose session s1 has a conversation of one message with a photo.
func newChat(t *testing.T) (*rig, *fakeChats, func(path string, query url.Values) (*http.Response, string)) {
	t.Helper()
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "a.jsonl")
	const lines = `{"type":"user","message":{"content":[{"type":"text","text":"hello"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="}}]}}` + "\n"
	writeFile(t, path, lines)
	r.sup.files = map[string]chat.File{"s1": {ID: "a", Path: path, Format: harness.TranscriptFormatClaude}}
	return r, &r.sup.fakeChats, func(path string, query url.Values) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, r.http.URL+"/api/sessions/"+path+"?"+query.Encode(), nil)
		r.check(err)
		req.Header.Set(tokenHeader, testToken)
		res, err := http.DefaultClient.Do(req)
		r.check(err)
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		r.check(err)
		return res, string(body)
	}
}

// A conversation is as private as the terminal it is held in. TestEveryRouteIsGuarded asks each
// route without a credential too; this one sees that nothing was even looked for.
func TestChatNeedsACredential(t *testing.T) {
	r, chats, _ := newChat(t)
	for route := range r.server.chatTable() {
		method, path, _ := strings.Cut(strings.NewReplacer("{id}", "s1", "{message}", chatID, "{photo}", "x").Replace(route), " ")
		if path == draftPath {
			continue // an agent's hook has no token
		}
		for _, token := range []string{"", "wrong"} {
			status, body := r.call(method, path, "{}", func(q *http.Request) { q.Header.Set(tokenHeader, token) })
			if status != http.StatusUnauthorized || strings.Contains(body, "hello") {
				t.Errorf("%s with token %q: %d", route, token, status)
			}
		}
	}
	if w := &r.sup.fakeWriter; chats.asked != 0 || len(w.sent)+len(w.answered) != 0 {
		t.Error("something was done without the token")
	}
}

func TestChat(t *testing.T) {
	_, chats, get := newChat(t)
	res, body := get("s1/chat", nil)
	var page chat.Page
	if err := json.Unmarshal([]byte(body), &page); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%d %v", res.StatusCode, err)
	}
	if len(page.Entries) != 1 || page.Entries[0].Text != "hello" || page.Entries[0].Photos != 1 || page.Older != "" {
		t.Fatalf("page: %+v", page)
	}
	for range 5 {
		if res, body := get("s1/chat", url.Values{"after": {page.Newer}}); res.StatusCode != http.StatusOK || !strings.Contains(body, `"entries":[]`) {
			t.Fatalf("nothing new: %d %s", res.StatusCode, body)
		}
	}
	if chats.asked != 1 {
		t.Errorf("looked for the conversation %d times", chats.asked)
	}
	at := url.Values{"conversation": {page.Conversation}, "entry": {page.Entries[0].ID}, "n": {"0"}}
	if res, body := get("s1/chat/entry", at); res.StatusCode != http.StatusOK || !strings.Contains(body, "hello") {
		t.Errorf("entry: %d %s", res.StatusCode, body)
	}
	if res, body := get("s1/chat/photo", at); res.StatusCode != http.StatusOK || body != "hi" ||
		res.Header.Get("Content-Type") != "image/png" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("photo: %d %s %v", res.StatusCode, body, res.Header)
	}
}

func TestChatSaysSinceWhenTheAgentWaits(t *testing.T) {
	_, chats, get := newChat(t)
	chats.idleSince = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if _, body := get("s1/chat", nil); !strings.Contains(body, `"idle_since":"2026-01-02T03:04:05Z"`) {
		t.Errorf("page: %s", body)
	}
}

func TestChatSaysWhyNot(t *testing.T) {
	_, chats, get := newChat(t)
	check := func(what, path string, query url.Values, status int, want string) {
		t.Helper()
		if res, body := get(path, query); res.StatusCode != status || !strings.Contains(body, want) || strings.Contains(body, ".jsonl") {
			t.Errorf("%s: %d %s", what, res.StatusCode, body)
		}
	}
	check("a cursor of another conversation", "s1/chat", url.Values{"after": {"b~1~0"}}, http.StatusConflict, `"start_again"`)
	check("no such session", "s2/chat", nil, http.StatusNotFound, "error")
	check("no such photo", "s1/chat/photo", url.Values{"n": {"x"}}, http.StatusNotFound, "error")
	chats.findErr = chat.NoConversation("Not started yet.")
	check("no conversation", "s1/chat", nil, http.StatusConflict, `{"error":"Not started yet.","reason":"no_conversation"}`)
}

// The daemon's log may say that a conversation could not be read, and nothing of what it holds.
func TestChatIsNotLogged(t *testing.T) {
	var logged strings.Builder
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r, chats, get := newChat(t)
	r.sup.fakeWriter.writeErr = errors.New("a fault")
	get("s1/chat", nil)
	r.call("POST", "/api/sessions/s1/chat/messages", `{"id":"`+chatID+`","text":"private words"}`)
	r.call("POST", "/api/sessions/s1/chat/messages", `{"id":"private words"}`)
	r.call("POST", "/api/sessions/s1/chat/answers", `{"id":"`+chatID+`","entry":"1.0","conversation":"a","answers":[{"own":"private words"}]}`)
	r.call("POST", "/api/sessions/s1/chat/keys", `{"key":"1","seen":"private words"}`)
	chats.findErr = errors.New("another fault")
	get("s1/chat", nil)
	if text := logged.String(); !strings.Contains(text, "a fault") || !strings.Contains(text, "another fault") || strings.Contains(text, "private") || strings.Contains(text, "hello") {
		t.Errorf("log: %s", text)
	}
}

func TestChatSubagents(t *testing.T) {
	r, chats, get := newChat(t)
	if res, body := get("s1/chat/agents", nil); res.StatusCode != http.StatusOK || body != `{"items":[]}`+"\n" {
		t.Errorf("none: %d %s", res.StatusCode, body)
	}
	path := filepath.Join(t.TempDir(), "b.jsonl")
	agents := filepath.Join(filepath.Dir(path), "b", "subagents")
	const (
		call = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"call1","name":"Agent","input":{"description":"Read the docs"}}]}}` + "\n"
		task = `{"type":"user","isSidechain":true,"message":{"content":"Find it"}}` + "\n"
	)
	if err := errors.Join(os.WriteFile(path, []byte(call), 0o600), os.MkdirAll(agents, 0o700),
		os.WriteFile(filepath.Join(agents, "agent-a1.jsonl"), []byte(task), 0o600), os.WriteFile(filepath.Join(agents, "agent-a1.meta.json"), []byte(`{"toolUseId":"call1"}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	chats.files["s2"] = chat.File{ID: "b", Path: path, Format: harness.TranscriptFormatClaude}
	r.sup.queued = []harness.Queued{{Text: "later"}}
	if _, body := get("s2/chat/agents", nil); body != `{"items":[{"id":"a1","call":"call1","title":"Read the docs","state":"running"}]}`+"\n" {
		t.Errorf("one: %s", body)
	}
	_, body := get("s2/chat", url.Values{"agent": {"a1"}, "queue": {"1"}})
	var page chat.Page
	if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Entries) != 1 || page.Entries[0].Text != "Find it" || page.Queued != nil {
		t.Fatalf("its conversation: %s, %v", body, err)
	}
	if _, body := get("s2/chat/entry", url.Values{"agent": {"a1"}, "conversation": {page.Conversation}, "entry": {page.Entries[0].ID}}); !strings.Contains(body, "Find it") {
		t.Errorf("an entry of it: %s", body)
	}
	for _, id := range []string{"a2", "../b", "../../b"} {
		if res, _ := get("s2/chat", url.Values{"agent": {id}}); res.StatusCode != http.StatusNotFound {
			t.Errorf("%q: %d", id, res.StatusCode)
		}
	}
}

func TestChatRunning(t *testing.T) {
	_, chats, get := newChat(t)
	if res, body := get("s1/chat/running", nil); res.StatusCode != http.StatusOK || body != `{"items":[]}`+"\n" || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("none: %d %s", res.StatusCode, body)
	}
	chats.running = []chat.RunningCommand{{ID: "b1", Command: "npm run dev", StartedAt: time.Unix(0, 0).UTC(), Output: "ready"}}
	const item = `{"id":"b1","command":"npm run dev","started_at":"1970-01-01T00:00:00Z"`
	if _, body := get("s1/chat/running", nil); body != `{"items":[`+item+`}]}`+"\n" {
		t.Errorf("without output: %s", body)
	}
	if _, body := get("s1/chat/running", url.Values{"output": {"1"}}); body != `{"items":[`+item+`,"output":"ready"}]}`+"\n" {
		t.Errorf("with output: %s", body)
	}
}

func TestChatBeside(t *testing.T) {
	_, chats, get := newChat(t)
	if res, body := get("s1/chat/beside", nil); res.StatusCode != http.StatusOK || body != `{"version":""}`+"\n" {
		t.Errorf("none: %d %s", res.StatusCode, body)
	}
	home := t.TempDir()
	path, drafts := filepath.Join(home, "projects", "p", "a.jsonl"), filepath.Join(home, "plans", "a-drafts")
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, nil, 0o600), os.MkdirAll(drafts, 0o700), os.WriteFile(filepath.Join(drafts, "plan-for-review.md"), []byte("# A plan"), 0o600)); err != nil {
		t.Fatal(err)
	}
	chats.files["s2"] = chat.File{ID: "a", Path: path, Format: harness.TranscriptFormatClaude}
	res, body := get("s2/chat/beside", nil)
	var first chat.SideFile
	if err := json.Unmarshal([]byte(body), &first); err != nil || first.Text != "# A plan" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("a plan: %s, %v", body, err)
	}
	if _, body := get("s2/chat/beside", url.Values{"has": {first.Version}}); strings.Contains(body, `"text"`) || !strings.Contains(body, first.Version) {
		t.Errorf("the page has it: %s", body)
	}
	if res, _ := get("s3/chat/beside", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("no session: %d", res.StatusCode)
	}
}
