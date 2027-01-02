package api

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

type eventAnswer struct {
	Items []Event `json:"items"`
	Last  uint64  `json:"last"`
}

func (r *rig) events(query string) eventAnswer {
	r.t.Helper()
	status, raw := r.call("GET", "/api/events"+query, "")
	var got eventAnswer
	if status != 200 {
		r.t.Fatalf("%s: %d %s", query, status, raw)
	}
	r.check(json.Unmarshal([]byte(raw), &got))
	return got
}

func TestEventsAreReadOnAndFiltered(t *testing.T) {
	r := newRig(t)
	r.add("a", func(s *store.Session) { s.Label, s.GroupName = "mine", "x" })
	r.add("b", func(s *store.Session) { s.GroupName = "y" })
	r.check(r.store.NoteWaiting([]store.Waiting{{SessionID: "a", Key: "k", Kind: store.SignalNeedsYou, Reason: "question"}}))
	want := Event{ID: 3, At: r.now(), Kind: "needs_you", Reason: "question", Session: "a", Name: "mine", GroupKey: "name:x", Stands: true}
	got := r.events("?after=1&group=name:x")
	if len(got.Items) != 1 || got.Items[0] != want || got.Last != 3 {
		t.Fatalf("%+v", got)
	}
	for query, n := range map[string]int{"": 3, "?after=3": 0, "?session=b": 1, "?kind=started": 2, "?kind=started,needs_you&session=a": 2,
		"?group=name:none": 0, "?limit=1": 1, "?standing=true": 3, "?session=a&group=name:y": 0} {
		if got := r.events(query); len(got.Items) != n {
			t.Errorf("%s: %+v", query, got)
		}
	}
	for query, want := range map[string]int{"?session=none": 404, "?kind=x": 400, "?after=x": 400, "?wait=61": 400, "?after=-1": 400} {
		if status, raw := r.call("GET", "/api/events"+query, ""); status != want {
			t.Errorf("%s: %d %s", query, status, raw)
		}
	}
}

func TestEventsAreWaitedForAndStreamed(t *testing.T) {
	r := newRig(t)
	r.add("a")
	conn := r.dial("/api/events/ws", feedProtocol)
	missed := r.dial("/api/events/ws?after=0&kind=started", feedProtocol)
	if _, raw := r.read(missed); !strings.Contains(raw, `"type":"event"`) || !strings.Contains(raw, `"kind":"started"`) {
		t.Fatal(raw)
	}
	answer := make(chan eventAnswer, 1)
	go func() {
		_, raw := r.call("GET", "/api/events?after=1&wait=30", "")
		var got eventAnswer
		_ = json.Unmarshal([]byte(raw), &got)
		answer <- got
	}()
	eventually(t, "the request waits", func() bool { return r.server.gate.held() == 3 })
	r.check(r.store.NoteWaiting([]store.Waiting{{SessionID: "a", Key: "k", Kind: store.SignalFinished}}))
	if got := <-answer; len(got.Items) != 1 || got.Items[0].Kind != store.SignalFinished {
		t.Fatalf("%+v", got)
	}
	if _, raw := r.read(conn); !strings.Contains(raw, `"kind":"finished"`) {
		t.Fatal(raw)
	}
	if got := r.events("?after=2&wait=1"); len(got.Items) != 0 || got.Last != 2 {
		t.Fatalf("%+v", got)
	}

	// The end of the server ends a wait at once.
	status := make(chan int, 1)
	go func() {
		code, _ := r.call("GET", "/api/events?after=2&wait=30", "")
		status <- code
	}()
	eventually(t, "the request waits", func() bool { return r.server.gate.held() == 3 })
	r.server.Stop()
	select {
	case code := <-status:
		if code != 503 {
			t.Fatal(code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it still waits")
	}
}

func TestProgressIsShownOnItsGroup(t *testing.T) {
	r := newRig(t)
	r.add("a", func(s *store.Session) { s.GroupName = "x" })
	status, raw := r.call("PATCH", "/api/progress", `{"session":"a","title":" Build\nit ","steps":["plan","code"],"current":1,"links":[{"label":"","url":"https://h.example/1"}]}`)
	want := `{"progress":{"session":"a","group_key":"name:x","title":"Build it","steps":["plan","code"],"current":1,"links":[{"label":"h.example","url":"https://h.example/1"}],"updated_at":"2030-01-02T03:04:05Z"}}`
	if status != 200 || raw != want {
		t.Fatalf("%d %s", status, raw)
	}
	// What is not given stays.
	if _, raw = r.call("PATCH", "/api/progress", `{"session":"a","current":2,"blocker":"CI"}`); !strings.Contains(raw, `"title":"Build it"`) || !strings.Contains(raw, `"current":2,"blocker":"CI"`) {
		t.Fatal(raw)
	}
	for _, body := range []string{
		`{}`, `{"session":"a","group":"g","title":"x"}`, `{"session":"a","current":3}`, `{"session":"a","steps":[""]}`, `{"group":"g"}`,
		`{"session":"a","links":[{"label":"x","url":"javascript:alert(1)"}]}`, `{"session":"a","links":[{"url":"https://"}]}`,
		`{"session":"a","title":"` + strings.Repeat("x", maxLine+1) + `"}`, `{"session":"a","title":"\u001b[2J"}`,
	} {
		if status, raw := r.call("PATCH", "/api/progress", body); status != 400 {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	if status, _ := r.call("PATCH", "/api/progress", `{"session":"none","title":"x"}`); status != 404 {
		t.Error(status)
	}
	for _, body := range []string{`{"group":"name:x","title":"from a tool"}`, `{"group":"name:nobody","title":"nowhere"}`} {
		if status, raw := r.call("PATCH", "/api/progress", body); status != 200 {
			t.Error(status, raw)
		}
	}
	// It goes with its session to another group; the tool's stays.
	_, err := r.store.SetGroup("a", "y")
	r.check(err)
	shown := func() string {
		r.check(r.server.Refresh(0))
		var out []string
		for _, p := range r.server.feed.current().Progress {
			out = append(out, p.GroupKey+"="+p.Title)
		}
		return strings.Join(out, " ")
	}
	if got := shown(); got != "name:y=Build it" {
		t.Error(got)
	}
	r.add("b", func(s *store.Session) { s.GroupName = "x" })
	if got := shown(); got != "name:x=from a tool name:y=Build it" {
		t.Error(got)
	}
	// Of sessions that have ended only the last few stay in sight.
	for _, id := range []string{"e1", "e2", "e3", "e4", "e5"} {
		r.add(id, func(s *store.Session) { s.GroupName = "x" })
		if status, raw := r.call("PATCH", "/api/progress", `{"session":"`+id+`","title":"`+id+`"}`); status != 200 {
			t.Error(status, raw)
		}
		_, err := r.store.MarkMissing(id, "run-"+id, store.StateRunning)
		r.check(err)
	}
	if got := shown(); got != "name:x=e5 name:x=e4 name:x=e3 name:x=from a tool name:y=Build it" {
		t.Error(got)
	}
	if status, raw := r.call("GET", "/api/progress?group=name:y", ""); status != 200 || strings.Count(raw, "group_key") != 1 {
		t.Error(status, raw)
	}
	for _, want := range []int{200, 404} {
		if status, _ := r.call("DELETE", "/api/progress?session=a", ""); status != want {
			t.Error(status)
		}
	}
}

func TestAPausedSessionSaysSo(t *testing.T) {
	r := newRig(t)
	r.add("a")
	r.add("b")
	until := r.now().Add(time.Hour)
	r.server.cfg.Paused = func() map[string]harness.Limit {
		return map[string]harness.Limit{"a": {Window: harness.LimitFiveHour, Until: &until, Since: r.now()}}
	}
	r.check(r.server.Refresh(0))
	_, raw := r.call("GET", "/api/sessions/derived", "")
	if strings.Count(raw, `"paused":{"window":"five_hour","until":"2030-01-02T04:04:05Z","since":"2030-01-02T03:04:05Z"}`) != 1 || strings.Count(raw, `"paused"`) != 1 {
		t.Error(raw)
	}
}

func TestACodexSessionSaysHowMuchOfItsQuotaIsUsed(t *testing.T) {
	r := newRig(t)
	r.add("a", func(s *store.Session) { s.Harness = store.HarnessCodex })
	r.add("b")
	r.sup.file = filepath.Join(r.dir, "rollout.jsonl")
	writeFile(t, r.sup.file, `{"type":"event_msg","timestamp":"2030-01-02T03:00:00Z","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"used_percent":42,"window_minutes":300,"resets_at":1893560000}}}}`+"\n")
	shown := func() string {
		r.check(r.server.Refresh(0))
		_, raw := r.call("GET", "/api/sessions/derived", "")
		return raw
	}
	raw := shown()
	if strings.Count(raw, `"quota":[{"window":"five_hour","used_percent":42,"until":"2030-01-02T04:53:20Z"}]`) != 1 || strings.Count(raw, `"quota"`) != 1 {
		t.Error(raw)
	}
	// An agent that ended uses no more of it, and what it last heard grows old.
	r.sup.exited["a"] = true
	if raw := shown(); strings.Contains(raw, `"quota"`) {
		t.Error(raw)
	}
}
