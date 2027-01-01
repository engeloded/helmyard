package api

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/conversations"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

func TestConversations(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t)
	mine, ended := r.add("a", func(s *store.Session) { s.Label = "mine" }), r.add("b", func(s *store.Session) { s.Label, s.PermissionMode = "ended", store.PermissionYolo })
	past := func(id, cwd string, open int) supervisor.PastConversation {
		return supervisor.PastConversation{OpenIn: open, Conversation: conversations.Conversation{ID: id, UpdatedAt: r.now(),
			Outline: chat.Outline{Title: "T", First: "private words", Last: "more", Cwd: cwd, Branch: "main"}}}
	}
	live, over := past("conversation-a", r.dir, 7), past("conversation-b", r.dir, 7)
	live.Session, live.Live = &mine, true
	over.Session, over.Keeps = &ended, true
	r.sup.past = supervisor.PastConversations{More: true, Unread: 3, Items: []supervisor.PastConversation{live, over, past("other", "/nowhere/at/all", 0)}}
	const same = `"title":"T","first":"private words","last":"more","branch":"main","updated_at":"2030-01-02T03:04:05Z"`
	r.golden("GET", "/api/conversations?agent=other&q=private+words&limit=500", "", 200, `{"agent":"other","more":true,"unread":3,"items":[
		{"id":"conversation-a","cwd":"DIR","session":{"id":"a","name":"mine","live":true},`+same+`},
		{"id":"conversation-b","cwd":"DIR","session":{"id":"b","name":"ended","live":false,"keeps_mode":"yolo"},"open_elsewhere":true,`+same+`},
		{"id":"other","cwd":"/nowhere/at/all","folder_gone":true,`+same+`}]}`)
	r.call("GET", "/api/conversations", "")
	if got := strings.Join(r.sup.searches, "; "); got != `other codex "private words" 100; main claude "" 30` {
		t.Error(got)
	}
	for _, query := range []string{"agent=nobody", "limit=0", "limit=x", "q=" + strings.Repeat("x", maxQuery+1)} {
		if status, body := r.call("GET", "/api/conversations?"+query, ""); status != 400 {
			t.Errorf("%s: %d %s", query, status, body)
		}
	}
	r.sup.setErr(os.ErrPermission)
	if status, body := r.call("GET", "/api/conversations?q=private", ""); status != 500 {
		t.Errorf("%d %s", status, body)
	}
	if strings.Contains(logged.String(), "private") {
		t.Errorf("a search was logged: %s", &logged)
	}
}

func TestResumeConversation(t *testing.T) {
	r := newRig(t)
	resume := func(body string) (int, string) { return r.call("POST", "/api/conversations/x/resume", body) }
	if status, body := resume(`{}`); status != 200 || !strings.Contains(body, `"session_id":"x"`) || !strings.Contains(body, `"already_running":false`) {
		t.Fatalf("%d %s", status, body)
	}
	if got := r.sup.launches[0]; got.Agent.Name != "main" || got.Model != "big" || got.KeptModel != "" || got.PermissionMode != "" || r.sup.usual != store.PermissionAsk || got.Cwd != "" {
		t.Errorf("%+v", got)
	}
	if status, body := resume(`{"agent":"main","model":"small","permission_mode":"yolo","label":"L"}`); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if got := r.sup.launches[1]; got.Model != "small" || got.KeptModel != "small" || got.PermissionMode != store.PermissionYolo || got.Label != "L" {
		t.Errorf("%+v", got)
	}
	// The folder is the conversation's, so none is taken.
	for _, body := range []string{`{"agent":"nobody"}`, `{"model":"huge"}`, `{"cwd":"/etc"}`} {
		if status, answer := resume(body); status != 400 {
			t.Errorf("%s: %d %s", body, status, answer)
		}
	}
	r.sup.setErr(supervisor.ErrConversationOpen)
	if status, body := resume(`{}`); status != 409 || !strings.Contains(body, `"conversation_open"`) {
		t.Errorf("%d %s", status, body)
	}
	r.sup.setErr(supervisor.ErrKeepsMode)
	if status, body := resume(`{"permission_mode":"ask"}`); status != 409 || !strings.Contains(body, `"reason":"permission_mode"`) {
		t.Errorf("%d %s", status, body)
	}
}
