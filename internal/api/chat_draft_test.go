package api

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
)

var (
	draftPath    = chat.DraftPath("s1")
	testDraftKey = chat.DraftKey("a key for tests")
)

func batch(conversation string, index int, text string) string {
	return fmt.Sprintf(`{"hook_event_name":"MessageDisplay","session_id":%q,"message_id":"m1","index":%d,"delta":%q}`, conversation, index, text)
}

// notTheAgent are requests that do not come from the agent of a session.
func notTheAgent(header, ofAnother string) map[string]func(*http.Request) {
	return map[string]func(*http.Request){
		"another computer": func(r *http.Request) { r.RemoteAddr = "192.0.2.1:40000" },
		"a web page":       func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:7070") },
		"a tunnel":         func(r *http.Request) { r.Header.Set("X-Forwarded-For", "192.0.2.1") },
		// A tunnel's requests come from the loopback, and not every tunnel says that it is one.
		"a silent tunnel":   func(r *http.Request) { r.Header.Del(header) },
		"a guess":           func(r *http.Request) { r.Header.Set(header, strings.Repeat("0", 64)) },
		"another session":   func(r *http.Request) { r.Header.Set(header, ofAnother) },
		"the private name":  func(r *http.Request) { r.Host = testHost },
		"an allowed origin": func(r *http.Request) { r.Host = "tunnel.example" },
		"a rebound name":    func(r *http.Request) { r.Host = "example.com" },
	}
}

func TestChatHasWhatIsWrittenNow(t *testing.T) {
	r, _, _ := newChat(t)
	post := func(target, body string, change func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7070"+target, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:40000"
		session := strings.Split(target, "/")[3]
		req.Header.Set(chat.DraftHeader, testDraftKey.Secret(session))
		if change != nil {
			change(req)
		}
		res := httptest.NewRecorder()
		r.server.Handler().ServeHTTP(res, req)
		return res
	}
	get := func(query string) string {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7070/api/sessions/s1/chat"+query, nil)
		req.Header.Set(tokenHeader, testToken)
		res := httptest.NewRecorder()
		r.server.Handler().ServeHTTP(res, req)
		return res.Body.String()
	}
	for name, change := range notTheAgent(chat.DraftHeader, testDraftKey.Secret("s2")) {
		// Who is not the hook needs a credential, and is refused with one too.
		if res := post(draftPath, batch("a", 0, "forged"), change); res.Code != http.StatusUnauthorized && res.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, res.Code)
		}
		withToken := func(r *http.Request) { change(r); r.Header.Set(tokenHeader, testToken) }
		if res := post(draftPath, batch("a", 0, "forged"), withToken); res.Code != http.StatusForbidden {
			t.Errorf("%s with the token: %d", name, res.Code)
		}
	}
	for name, res := range map[string]*httptest.ResponseRecorder{
		"no batch":     post(draftPath, `{}`, nil),
		"far too long": post(draftPath, batch("a", 0, strings.Repeat("x", maxBatch)), nil),
	} {
		if res.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, res.Code)
		}
	}
	if res := post(chat.DraftPath("s2"), batch("a", 0, "forged"), nil); res.Code != http.StatusNotFound {
		t.Errorf("a session that does not run: %d", res.Code)
	}
	if body := get(""); strings.Contains(body, "draft") {
		t.Fatalf("a draft that nobody writes: %s", body)
	}
	for i, text := range []string{"One\n", "Two\n"} {
		// Claude Code would show an answer in the place of the text.
		if res := post(draftPath, batch("a", i, text), nil); res.Code != http.StatusNoContent || res.Body.Len() > 0 {
			t.Fatalf("batch %d: %d %s", i, res.Code, res.Body)
		}
	}
	body := get("")
	if !strings.Contains(body, `"draft":{"id":"m1","text":"One\nTwo"`) || strings.Contains(body, "elsewhere") {
		t.Errorf("page: %s", body)
	}
	// An older page is not where it is written.
	_, rest, _ := strings.Cut(body, `"newer":"`)
	newer, _, _ := strings.Cut(rest, `"`)
	if older := get("?before=" + newer); strings.Contains(older, "draft") || !strings.Contains(older, "hello") {
		t.Errorf("older page: %s", older)
	}
	// A conversation that the session is not in any more.
	post(draftPath, batch("another", 0, "elsewhere"), nil)
	if body := get(""); strings.Contains(body, "draft") {
		t.Errorf("of another conversation: %s", body)
	}
}

func TestChatFollowsALiveLog(t *testing.T) {
	dir := t.TempDir()
	path, live := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "x.1.log")
	r, _, get := newChat(t)
	now := r.now().UTC().Format("2006-01-02T15:04:05.000000Z")
	writeFile(t, path, `{"timestamp":"`+now+`","type":"event_msg","payload":{"type":"task_started"}}`+"\n")
	writeFile(t, live, now+` DEBUG prompt: "secret"`+"\n"+now+` TRACE push_delta: "One\nTw"`+"\n")
	info, err := os.Stat(live)
	if err != nil {
		t.Fatal(err)
	}
	r.sup.files = map[string]chat.File{"s1": {ID: "a", Path: path, Format: harness.TranscriptFormatCodex,
		Live: &chat.LiveLog{Name: "x.1.log", Path: live, Inode: info.Sys().(*syscall.Stat_t).Ino}}}
	if _, body := get("s1/chat", nil); !strings.Contains(body, `"text":"One"`) || strings.Contains(body, "Tw") || strings.Contains(body, "secret") {
		t.Errorf("page: %s", body)
	}
}

// Chat goes on when the live log cannot be read, and the daemon's log says so once.
func TestChatGoesOnWithoutItsLiveLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.jsonl")
	writeFile(t, path, `{"timestamp":"2026-01-01T12:00:00Z","type":"event_msg","payload":{"type":"task_started"}}`+"\n")
	var said bytes.Buffer
	log.SetOutput(&said)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for name, file := range map[string]chat.File{
		"not found": {LiveProblem: errors.New("too many processes")},
		"not there": {Live: &chat.LiveLog{Name: "a.1.log", Path: path + ".gone"}},
	} {
		said.Reset()
		file.ID, file.Path, file.Format = "a", path, harness.TranscriptFormatCodex
		r, _, get := newChat(t)
		r.sup.files = map[string]chat.File{"s1": file}
		for range 3 {
			if res, body := get("s1/chat", nil); res.StatusCode != http.StatusOK {
				t.Errorf("%s: %d %s", name, res.StatusCode, body)
			}
		}
		if n := strings.Count(said.String(), "complete messages only"); n != 1 {
			t.Errorf("%s: said %d times: %s", name, n, said.String())
		}
	}
}
