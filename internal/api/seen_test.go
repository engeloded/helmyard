package api

import (
	"strings"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/watcher"
)

func TestSeenKeepsTheTurnThatThePageShowed(t *testing.T) {
	r := newRig(t)
	r.add("a")
	r.add("b")
	ended := time.Date(2030, 1, 2, 3, 0, 0, 0, time.UTC)
	r.waits = []notifier.Wait{
		{Key: "end", LedgerID: "a", SessionID: "conversation-a", Asks: marker.Message, TurnEnd: ended},
		{Key: "ask", LedgerID: "a", SessionID: "conversation-a", Asks: marker.Question},
	}
	nothing := func(why, path, body string, want int) {
		t.Helper()
		status, raw := r.call("POST", path, body)
		if status != want {
			t.Errorf("%s: %d %s", why, status, raw)
		}
		if seen, err := r.store.SeenTurns(); err != nil || len(seen) != 0 {
			t.Errorf("%s: written %+v %v", why, seen, err)
		}
	}
	nothing("a question", "/api/sessions/a/seen", `{"key":"ask"}`, 204)
	nothing("an old key", "/api/sessions/a/seen", `{"key":"before"}`, 204)
	nothing("the key of another session", "/api/sessions/b/seen", `{"key":"end"}`, 204)
	nothing("no key", "/api/sessions/a/seen", ``, 400)
	nothing("a long key", "/api/sessions/a/seen", `{"key":"`+string(make301())+`"}`, 400)
	nothing("an unknown field", "/api/sessions/a/seen", `{"key":"end","at":"now"}`, 400)
	nothing("no such session", "/api/sessions/nobody/seen", `{"key":"end"}`, 404)

	if status, raw := r.call("POST", "/api/sessions/a/seen", `{"key":"end"}`); status != 204 || raw != "" {
		t.Fatalf("%d %s", status, raw)
	}
	seen, err := r.store.SeenTurns()
	r.check(err)
	if got := seen["a"]; got.ConversationID != "conversation-a" || !got.TurnEndedAt.Equal(ended) {
		t.Fatalf("seen: %+v", seen)
	}
}

func make301() []byte {
	out := make([]byte, 301)
	for i := range out {
		out[i] = 'k'
	}
	return out
}

func TestTheListSaysHowEachStandsAndCountsQuestions(t *testing.T) {
	r := newRig(t)
	r.add("a")
	r.activity = map[string]watcher.Activity{"a": watcher.Finished}
	r.waits = []notifier.Wait{
		{Key: "end", LedgerID: "a", Asks: marker.Message, TurnEnd: time.Now()},
		{Key: "ask", LedgerID: "a", Asks: marker.Question},
		{Key: "end2", LedgerID: "a", Asks: marker.Message},
	}
	r.check(r.server.Refresh(0))
	got := r.server.feed.current()
	if len(got.Sessions) != 1 || got.Sessions[0].Activity != watcher.Finished || len(got.NeedsYou) != 3 {
		t.Fatalf("%+v", got)
	}
	if len(got.Groups) != 1 || got.Groups[0].NeedsYou != 1 {
		t.Fatalf("groups: %+v", got.Groups)
	}
	_, raw := r.call("GET", "/api/sessions/derived", "")
	if !strings.Contains(raw, `"activity":"finished"`) || strings.Contains(raw, "turn_end") {
		t.Fatal(raw)
	}
}
