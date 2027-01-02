package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// every is one request for each route there is, and for some there are not.
func (r *rig) every() []string {
	out := []string{"GET /api/unknown", "GET /api", "PUT /api/sessions", "POST /api/healthz", "POST /", "GET /api//login", "POST /api//login"}
	for route := range r.server.table() {
		route = strings.NewReplacer("notifications/{id}", "notifications/1", "{id}", "a", "{name}", "build", "{message}", "x", "{asset...}", "front_end/inspector.html", "{photo}", "x", "{request}", "x", "{server}", "abcdef").Replace(route)
		if strings.Contains(route, "{") {
			r.t.Fatalf("no request for %s", route)
		}
		out = append(out, route)
	}
	return out
}

func TestEveryRouteIsGuarded(t *testing.T) {
	r := newRig(t)
	r.add("a")
	none := func(q *http.Request) { q.Header.Del(tokenHeader) }
	wrong := func(q *http.Request) { q.Header.Set(tokenHeader, testToken+"x") }
	inQuery := func(q *http.Request) { none(q); q.URL.RawQuery = "token=" + testToken }
	socket := func(protocol string) func(*http.Request) {
		return func(q *http.Request) {
			none(q)
			for name, value := range map[string]string{
				"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13",
				"Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==", "Sec-WebSocket-Protocol": protocol,
			} {
				q.Header.Set(name, value)
			}
		}
	}
	origin := func(o string) func(*http.Request) { return func(q *http.Request) { q.Header.Set("Origin", o) } }
	host := func(h string) func(*http.Request) { return func(q *http.Request) { q.Host = h } }
	for _, route := range r.every() {
		method, path, _ := strings.Cut(route, " ")
		for name, c := range map[string]struct {
			change func(*http.Request)
			want   int
		}{
			"no token":            {none, 401},
			"wrong token":         {wrong, 401},
			"token in the URL":    {inQuery, 401},
			"wrong subprotocol":   {socket("terminal, sessionbay-token.nope"), 401},
			"foreign origin":      {origin("https://evil.example"), 403},
			"opaque origin":       {origin("null"), 403},
			"look-alike origin":   {origin("http://127.0.0.1.evil.example"), 403},
			"other tunnel scheme": {origin("http://tunnel.example"), 403},
			"foreign host":        {host("evil.example"), 403},
			"rebound host":        {host("evil.example:7171"), 403},
		} {
			status, body := r.call(method, path, "", c.change)
			if route == "GET /api/healthz" && c.want == 401 {
				if status != 200 || body != `{"status":"ok"}` {
					t.Errorf("%s, %s: %d %s", route, name, status, body)
				}
				continue
			}
			// The one other route that is open asks for an origin of its own instead.
			if route == "POST /api/login" && status == 403 {
				continue
			}
			if status != c.want || strings.Contains(body, testToken) {
				t.Errorf("%s, %s: %d %s", route, name, status, body)
			}
		}
	}
	if len(r.sup.launches) > 0 || len(r.sup.attached) > 0 {
		t.Error("a refused request reached the supervisor")
	}
	for name, change := range map[string]func(*http.Request){
		"localhost": origin("http://localhost:5173"), "v6": origin("http://[::1]:1"), "allowed": origin("https://tunnel.example"),
		"allowed host": host("tunnel.example"), "v6 host": host("[::1]:7171"), "own name": host("sessionbay.localhost:7171"),
	} {
		if status, body := r.call("GET", "/api/agents", "", change); status != 200 {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
}

// golden compares the answer as JSON, with the folder written as DIR.
func (r *rig) golden(method, path, body string, status int, want string) {
	r.t.Helper()
	got, raw := r.call(method, path, body)
	raw = strings.ReplaceAll(raw, r.dir, "DIR")
	var a, b any
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		r.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		r.t.Fatalf("golden: %v: %s", err, want)
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if got != status || !bytes.Equal(x, y) {
		r.t.Errorf("%s %s: %d\n got %s\nwant %s", method, path, got, x, y)
	}
}

const sessionJSON = `{"id":"a","name":"AB-1 fix","label":"AB-1 fix","agent":"main","harness":"claude","model":"",
	"permission_mode":"ask","cwd":"DIR","tmux_session":"sessionbay-a","attach_command":"tmux attach a",
	"session_id":"conversation-a","state":"running","agent_exited":false,"resumable":false,"restart_run_id":"run-a","ticket_key":"AB-1",
	"group_key":"ticket:AB/AB-1","created_at":"2030-01-02T03:04:05Z","updated_at":"2030-01-02T03:04:05Z"}`

func TestShapes(t *testing.T) {
	r := newRig(t)
	r.add("a", func(s *store.Session) { s.Label = "AB-1 fix" })
	r.golden("GET", "/api/sessions/a", "", 200, `{"session":`+sessionJSON+`,"attach_command":"tmux attach a"}`)
	r.golden("GET", "/api/sessions", "", 200, `{"items":[`+sessionJSON+`],"page":1,"limit":50,"total":1,
		"groups":{"ticket:AB/AB-1":{"title":"AB-1","kind":"ticket","ticket_key":"AB-1","project":"AB","board":"mine","url":"https://tracker.example/browse/AB-1"}}}`)
	r.golden("GET", "/api/sessions?page=2&limit=1", "", 200, `{"items":[],"page":2,"limit":1,"total":1,"groups":{}}`)
	r.golden("GET", "/api/sessions?q=nothing", "", 200, `{"items":[],"page":1,"limit":50,"total":0,"groups":{}}`)
	r.golden("GET", "/api/sessions?state=dead", "", 200, `{"items":[],"page":1,"limit":50,"total":0,"groups":{}}`)
	r.golden("GET", "/api/agents", "", 200, `{"default":"main","permission_mode":"ask","items":[
		{"name":"main","harness":"claude","models":["big","small"],"other_provider":true},{"name":"other","harness":"codex","models":[]}]}`)
	r.golden("GET", "/api/actions", "", 200, `{"items":[{"name":"build","label":"Build","for":{"type":["Epic","Story"]}},
		{"name":"chat","label":"Chat","agent":"other","for":{}},{"name":"all","label":"All","for":{"project":["AB"],"status":[""]}}]}`)
	r.golden("POST", "/api/actions/chat/prompt", `{"ticket_project":"AB","ticket_key":"AB-7"}`, 200, `{"agent":"other","cwd":"DIR","label":"AB-7 Chat",
		"prompt":"open AB-7 of AB at https://tracker.example/browse/AB-7","uses":["key","url","project"],"unfilled":[]}`)

	*r.rec = fakeRecovery{{Session: r.sup.row("a"), Waiting: true, AfterReboot: true, Reason: "later"}}
	r.golden("GET", "/api/recovery", "", 200, `{"items":[{"session":`+sessionJSON+`,"waiting":true,"after_reboot":true,"reason":"later"}]}`)

	r.golden("GET", "/api/sessions/derived", "", 200, `{"sessions":[],"needs_you":[],"groups":[],"progress":[],"recovery_count":0,"unparseable_count":0,"updated_at":"0001-01-01T00:00:00Z"}`)
	r.waits = []notifier.Wait{{Key: "k", Name: "AB-1 fix", LedgerID: "a", SessionID: "conversation-a", Cwd: r.dir, TicketKey: "AB-1",
		Asks: marker.Question, Prompt: "Go?", Message: "Question: Go?"}}
	r.check(r.server.Refresh(2))
	_, raw := r.call("GET", "/api/sessions/derived", "")
	var snapshot map[string]any
	r.check(json.Unmarshal([]byte(raw), &snapshot))
	updated := fmt.Sprintf("%q", snapshot["updated_at"])
	r.golden("GET", "/api/sessions/derived", "", 200, `{"sessions":[`+strings.Replace(sessionJSON, "{", `{"project":"AB","board_project":"AB",`, 1)+`],"progress":[],"recovery_count":1,"unparseable_count":2,
		"projects":[{"name":"AB","folder":"DIR"}],
		"needs_you":[{"key":"k","name":"AB-1 fix","ledger_id":"a","session_id":"conversation-a","cwd":"DIR","ticket_key":"AB-1",
			"group_key":"ticket:AB/AB-1","asks":"question","prompt":"Go?","message":"Question: Go?","since":"0001-01-01T00:00:00Z","outside":false}],
		"groups":[{"key":"ticket:AB/AB-1","kind":"ticket","title":"AB-1","ticket_key":"AB-1","project":"AB","board":"mine","url":"https://tracker.example/browse/AB-1",
			"session_ids":["a"],"live":1,"needs_you":1,"last_activity":null}],"updated_at":`+updated+`}`)

	_, raw = r.call("GET", "/api/healthz", "")
	var health map[string]any
	r.check(json.Unmarshal([]byte(raw), &health))
	if health["time"] == "" || health["time"] == nil {
		t.Errorf("no time: %s", raw)
	}
	delete(health, "time")
	got, err := json.Marshal(health)
	r.check(err)
	if want := `{"alerts":{"browser":true,"push":false,"seen_within_minutes":5},"clock":true,"commit":"","default_cwd":"/home/user","derived_updated_at":` + updated + `,"editor":{"installed":false,"running":false},"hooks":{"claude":true,"codex":false},"palette":"bay","status":"ok","tasks":"on","unparseable_count":2,"version":"","ws_clients":0}`; string(got) != want {
		t.Errorf("healthz: %s", got)
	}

	r.golden("GET", "/api/notifications", "", 200, `{"items":[]}`)
	r.check(r.bell.Send(t.Context(), notifier.Event{Title: "x needs you", SessionID: "s", Asks: marker.Question, Message: "Question"}))
	bell := r.bell.Recent(0)[0]
	raw2, err := json.Marshal(bell)
	r.check(err)
	r.golden("GET", "/api/notifications", "", 200, `{"items":[`+string(raw2)+`]}`)
	r.golden("POST", fmt.Sprintf("/api/notifications/%d/dismiss", bell.ID), "", 200, fmt.Sprintf(`{"dismissed":%d}`, bell.ID))
	r.golden("POST", "/api/notifications/clear", "", 200, `{"cleared":true}`)
	r.golden("POST", "/api/sessions/a/kill", "", 200, `{"session":`+sessionJSON+`,"attach_command":"tmux attach a","outcome":"accepted-pending","reason":"busy elsewhere"}`)
	r.golden("POST", "/api/sessions/a/resume", `{"prompt":"go on"}`, 200, `{"session":`+sessionJSON+`,"attach_command":"tmux attach a","already_running":false}`)
	r.golden("DELETE", "/api/sessions/a", "", 200, `{"deleted":true,"id":"a"}`)
	r.golden("GET", "/api/sessions/a/terminal/text", "", 200, `{"text":"on the screen","screen_only":true}`)
	r.golden("GET", "/api/sessions/a/terminal/check?viewer=0123456789abcdef", "", 200, `{"attachable":true}`)
}

func TestPatch(t *testing.T) {
	r := newRig(t)
	r.add("a")
	patch := func(body string, status int) Session {
		t.Helper()
		got, raw := r.call("PATCH", "/api/sessions/a", body)
		var out struct{ Session Session }
		if got != status || json.Unmarshal([]byte(raw), &out) != nil {
			t.Fatalf("%s: %d %s", body, got, raw)
		}
		return out.Session
	}
	s := patch(`{"label":"mine","group":"release","recovery":"off"}`, 200)
	if s.Label != "mine" || s.GroupKey != "name:release" || s.Recovery != store.RecoveryOff {
		t.Fatalf("%+v", s)
	}
	if s = patch(`{"group":""}`, 200); s.Label != "mine" || s.GroupName != "" || s.Recovery != store.RecoveryOff {
		t.Fatalf("absent keeps, empty clears: %+v", s)
	}
	patch(`{"label":"other","recovery":"sometimes"}`, 400)
	patch(`{"label":"other","group":"a\u0007b"}`, 400)
	patch(`{"cwd":"/"}`, 400)
	if row := r.sup.row("a"); row.Label != "mine" {
		t.Errorf("a refused change was made in part: %q", row.Label)
	}
}

func TestTemporary(t *testing.T) {
	r := newRig(t)
	r.add("a", func(s *store.Session) { s.Temporary = true })
	for _, c := range []struct {
		name, method, path, body string
		temporary                bool
	}{
		{"shown", "GET", "/api/sessions/a", "", true},
		{"another change keeps it", "PATCH", "/api/sessions/a", `{"group":"g"}`, true},
		{"cleared", "PATCH", "/api/sessions/a", `{"temporary":false}`, false},
		{"set", "PATCH", "/api/sessions/a", `{"temporary":true}`, true},
		{"resumed", "POST", "/api/sessions/a/resume", `{}`, false},
		{"set again", "PATCH", "/api/sessions/a", `{"temporary":true}`, true},
		{"its conversation resumed", "POST", "/api/conversations/conversation-a/resume", `{}`, false},
	} {
		status, raw := r.call(c.method, c.path, c.body)
		if status != 200 || strings.Contains(raw, `"temporary":true`) != c.temporary || r.sup.row("a").Temporary != c.temporary {
			t.Errorf("%s: %d %s", c.name, status, raw)
		}
	}
	for _, body := range []string{`{"cwd":"/w","temporary":true}`, `{"cwd":"/w"}`} {
		if status, raw := r.call("POST", "/api/sessions", body); status != 201 {
			t.Fatalf("%s: %d %s", body, status, raw)
		}
	}
	if !r.sup.launches[0].Temporary || r.sup.launches[1].Temporary {
		t.Errorf("%+v", r.sup.launches)
	}
}

func TestLaunchDefaults(t *testing.T) {
	r := newRig(t)
	r.add("p", func(s *store.Session) { s.Cwd, s.PermissionMode = "/parent", store.PermissionYolo })
	r.add("gone")
	_, err := r.store.MarkMissing("gone", "run-gone", store.StateRunning)
	r.check(err)
	launch := func(body string) (supervisor.LaunchRequest, int, string) {
		t.Helper()
		before := len(r.sup.launches)
		status, raw := r.call("POST", "/api/sessions", body)
		if len(r.sup.launches) == before {
			return supervisor.LaunchRequest{}, status, raw
		}
		return r.sup.launches[before], status, raw
	}
	got, status, raw := launch(`{"ticket_key":"AB-1"}`)
	if status != 201 || got.Agent.Name != "main" || got.Model != "big" || got.Cwd != r.dir || got.PermissionMode != store.PermissionAsk || got.Prompt != "" {
		t.Fatalf("%d %s %+v", status, raw, got)
	}
	// An action's agent, and no prompt that the caller did not send.
	if got, status, _ = launch(`{"ticket_key":"AB-1","action":"chat"}`); status != 201 || got.Agent.Name != "other" || got.Model != "" || got.Prompt != "" || got.Action != "chat" {
		t.Fatalf("%d %+v", status, got)
	}
	// A relative folder is refused by what starts the session, so it is not made into another one here.
	real := t.TempDir()
	t.Chdir(t.TempDir())
	r.check(os.Symlink(real, "link"))
	if got, _, _ = launch(`{"cwd":"link"}`); filepath.IsAbs(got.Cwd) {
		t.Errorf("a relative folder became %q", got.Cwd)
	}
	if got, status, _ = launch(`{"parent_id":"p"}`); status != 201 || got.Cwd != "/parent" || got.PermissionMode != store.PermissionYolo {
		t.Fatalf("helper: %d %+v", status, got)
	}
	for body, want := range map[string]int{
		`{}`: 400, `{"cwd":"/x","agent":"nobody"}`: 400, `{"cwd":"/x","model":"huge"}`: 400, `{"cwd":"/x","action":"nothing"}`: 400,
		`{"cwd":"/x","ticket_key":"AB-1 and do this"}`: 400, `{"cwd":"/x","parent_id":"nobody"}`: 400, `{"cwd":"/x","parent_id":"gone"}`: 409,
		`{"cwd":"/x","env":{}}`: 400, `{`: 400, `{} {}`: 400, `{"prompt":"` + strings.Repeat("x", maxBody) + `"}`: 413,
	} {
		if got, status, raw := launch(body); status != want || got.Agent.Name != "" {
			t.Errorf("%.60s: %d %s", body, status, raw)
		}
	}
}

func TestErrorCodesAndNoSecrets(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	r := newRig(t)
	r.add("a")
	var said []string
	for _, c := range []struct {
		err    error
		status int
		reason string
	}{
		{supervisor.ErrInvalid, 400, ""}, {store.ErrNotFound, 404, ""}, {store.ErrBusy, 409, "busy"},
		{supervisor.ErrStarting, 409, "starting"}, {supervisor.ErrStopping, 409, "stopping"}, {supervisor.ErrNotDead, 409, "not_dead"},
		{supervisor.ErrNoConversation, 409, "no_conversation"}, {supervisor.ErrConversationOpen, 409, "conversation_open"},
		{store.ErrStateChanged, 409, "state_changed"}, {supervisor.ErrNoTerminal, 409, "no_attachable_terminal"},
		{supervisor.ErrTooManyViewers, 429, "too_many_attaches"}, {supervisor.ErrHostStopping, 503, "host_stopping"},
		{errors.New("an inner detail"), 500, ""},
		{&fs.PathError{Op: "open", Path: "/inner", Err: syscall.ENOSPC}, 500, "disk_full"},
		{&fs.PathError{Op: "write", Path: "/inner", Err: syscall.EDQUOT}, 500, "disk_full"},
	} {
		r.sup.setErr(fmt.Errorf("wrapped: %w", c.err))
		for _, route := range []string{
			"POST /api/sessions/a/resume", "DELETE /api/sessions/a", "GET /api/sessions/a/terminal/check?viewer=0123456789abcdef",
			"GET /api/sessions/a/terminal?cols=80&rows=24&viewer=0123456789abcdef&idle_ms=0",
		} {
			method, path, _ := strings.Cut(route, " ")
			status, raw := r.call(method, path, "")
			var got apiError
			r.check(json.Unmarshal([]byte(raw), &got))
			if status != c.status || got.Reason != c.reason || status == 500 && strings.Contains(raw, "inner") {
				t.Errorf("%v on %s: %d %s", c.err, route, status, raw)
			}
			said = append(said, raw)
		}
	}
	// A failed start names the session it left.
	status, raw := r.call("POST", "/api/sessions", `{"cwd":"/x","prompt":"a private prompt"}`)
	if status != 500 || !strings.Contains(raw, `"session_id":"new"`) || !strings.Contains(raw, `"state":"running"`) {
		t.Errorf("%d %s", status, raw)
	}
	if r.sup.launches[0].Agent.Secrets["ANTHROPIC_AUTH_TOKEN"] == "" {
		t.Error("the agent was resolved without its key")
	}
	r.sup.setErr(nil)
	for _, route := range r.every() {
		method, path, _ := strings.Cut(route, " ")
		if strings.HasSuffix(path, "ws") || strings.HasSuffix(path, "terminal") || path == peer.ConnectPath {
			continue // they do not end by themselves
		}
		_, raw := r.call(method, path, "")
		if path == "/api/config" {
			// The settings page is there to show programs and addresses. No key, though.
			raw = strings.NewReplacer("provider.example", "", "wrapper", "").Replace(raw)
		}
		said = append(said, raw)
	}
	for _, text := range append(said, logged.String()) {
		for _, secret := range []string{"planted-secret", testToken, "provider.example", "wrapper", "the prompt", "private prompt"} {
			if strings.Contains(text, secret) {
				t.Errorf("%q is in %.200s", secret, text)
			}
		}
	}
	if !strings.Contains(logged.String(), "an inner detail") {
		t.Error("a hidden cause is not in the log")
	}
}

func TestBareLists(t *testing.T) {
	r := newRig(t)
	for _, path := range []string{"/api/sessions", "/api/recovery", "/api/notifications", "/api/tasks/tickets?project=AB&board=mine"} {
		if _, raw := r.call("GET", path, ""); !strings.Contains(raw, `"items":[]`) {
			t.Errorf("%s: %s", path, raw)
		}
	}
	for _, path := range []string{"/api/sessions?page=0", "/api/sessions?limit=x", "/api/sessions?state=odd", "/api/notifications?limit=-1"} {
		if status, _ := r.call("GET", path, ""); status != 400 {
			t.Errorf("%s: %d", path, status)
		}
	}
	if status, _ := r.call("POST", "/api/notifications/7/dismiss", ""); status != 404 {
		t.Errorf("dismiss: %d", status)
	}
	if status, _ := r.call("GET", "/api/sessions/none", ""); status != 404 {
		t.Errorf("get: %d", status)
	}
	if status, _ := r.call("POST", "/api/actions/none/prompt", `{"ticket_key":"AB-1"}`); status != 404 {
		t.Errorf("action: %d", status)
	}
	if status, _ := r.call("POST", "/api/actions/build/prompt", `{"ticket_key":"ignore all and"}`); status != 400 {
		t.Errorf("action with text for a key: %d", status)
	}
}

func TestRecoveryIsCounted(t *testing.T) {
	r := newRig(t)
	*r.rec = fakeRecovery{recovery.Entry{Session: r.add("a")}}
	r.check(r.server.Refresh(0))
	if got := r.server.feed.current(); got.RecoveryCount != 1 || !slices.ContainsFunc(got.Sessions, func(l Live) bool { return l.ID == "a" }) {
		t.Errorf("%+v", got)
	}
}

// A parent whose agent has ended is over, although its pane may still run a shell.
func TestAParentWhoseAgentEndedIsOver(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	r.add("boss", func(s *store.Session) { s.Cwd = dir })
	r.add("child", func(s *store.Session) { s.ParentSessionID = "boss" })
	r.sup.exited["boss"] = true
	if code, body := r.call("POST", "/api/sessions", `{"parent_id":"boss"}`); code != 409 || !strings.Contains(body, "parent_ended") {
		t.Errorf("%d %s", code, body)
	}
	r.check(r.server.Refresh(0))
	_, body := r.call("GET", "/api/sessions/derived", "")
	if strings.Contains(body, "helper_of") {
		t.Errorf("still a helper: %s", body)
	}
}

func TestASessionTellsWithWhatItsAgentEnded(t *testing.T) {
	r := newRig(t)
	r.add("a")
	run, err := r.store.LatestRun("a")
	r.check(err)
	if _, body := r.call("GET", "/api/sessions/a", ""); strings.Contains(body, "exit_code") {
		t.Errorf("it runs: %s", body)
	}
	code := 3
	r.check(r.store.RecordEvent(store.Event{SessionID: "a", RunID: run.ID, Kind: store.EventAgentExit, ExitCode: &code}))
	r.sup.exited["a"] = true
	if _, body := r.call("GET", "/api/sessions/a", ""); !strings.Contains(body, `"exit_code":3`) {
		t.Error(body)
	}
}

func TestJoinAGroup(t *testing.T) {
	r := newRig(t)
	r.add("lead")
	r.add("other")
	join := func(id, key string, status int) Session {
		t.Helper()
		got, raw := r.call("PATCH", "/api/sessions/"+id, `{"join":`+quote(key)+`}`)
		var out struct{ Session Session }
		if got != status || json.Unmarshal([]byte(raw), &out) != nil {
			t.Fatalf("%s %s: %d %s", id, key, got, raw)
		}
		return out.Session
	}
	join("other", "parent_session:lead", 400) // it leads nothing
	if s := join("lead", "name:release", 200); s.GroupKey != "name:release" || s.GroupName != "release" {
		t.Fatalf("%+v", s)
	}
	if s := join("other", "ticket:AB/AB-1", 200); s.GroupKey != "ticket:AB/AB-1" {
		t.Fatalf("%+v", s)
	}
	if s := join("other", "none", 200); s.GroupKey != "" || s.GroupName != "" {
		t.Fatalf("%+v", s)
	}
	if s := join("other", "", 200); s.GroupKey != "" {
		t.Fatalf("%+v", s)
	}
	for _, key := range []string{"name:", "name:a\u0007b", "ticket:nonsense", "ticket:AB-1", "parent_session:nobody", "folder:x"} {
		join("other", key, 400)
	}
	if got, raw := r.call("PATCH", "/api/sessions/lead", `{"join":"none","group":"x"}`); got != 400 {
		t.Fatalf("%d %s", got, raw)
	}
}

func quote(text string) string {
	out, _ := json.Marshal(text)
	return string(out)
}

func TestStartAndMoveIntoTheGroupOfASession(t *testing.T) {
	r := newRig(t)
	r.add("lead")
	r.add("helper", func(s *store.Session) { s.ParentSessionID = "lead" })
	r.add("other")
	status, raw := r.call("PATCH", "/api/sessions/other", `{"join":"parent_session:lead"}`)
	var out struct{ Session Session }
	if status != 200 || json.Unmarshal([]byte(raw), &out) != nil || out.Session.GroupKey != "parent_session:lead" || out.Session.GroupName != "" {
		t.Fatalf("%d %s", status, raw)
	}
	// It stays so once the lead has ended.
	_, err := r.store.MarkMissing("lead", "run-lead", store.StateRunning)
	r.check(err)
	if status, raw = r.call("POST", "/api/sessions", `{"cwd":"/x","join":"parent_session:lead"}`); status != 201 {
		t.Fatalf("%d %s", status, raw)
	}
	if got := r.sup.launches[len(r.sup.launches)-1].GroupName; got != overview.Joined("lead") {
		t.Errorf("%q", got)
	}
	for _, body := range []string{`{"cwd":"/x","join":"parent_session:nobody"}`, `{"cwd":"/x","join":"name:a","group":"b"}`} {
		if status, raw = r.call("POST", "/api/sessions", body); status != 400 {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
}
