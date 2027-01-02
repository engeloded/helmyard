package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/engeloded/sessionbay/internal/appdir"
)

// fakeDaemon answers as the API does and records what it was asked.
type fakeDaemon struct {
	t      *testing.T
	mu     sync.Mutex // help asks for several things at a time
	asked  []string
	refuse string
	events []string // the answers to GET /api/events, one after the other
	// messages are the states of a message, each said once.
	messages []string
	// conversations is the answer to a search for them.
	conversations string
}

const session = `{"id":"abc","name":"mine","agent":"claude","state":"running","agent_exited":false,"cwd":"/w","group_key":"ticket:AB-1","ticket_key":"AB-1"}`

const loginJSON = `{"code":"ABCDEFGH1234","expires_at":"2030-01-02T03:04:05Z","links":["http://app.example/login#code=ABCDEFGH1234"]}`

func (d *fakeDaemon) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.Header.Get("X-SessionBay-Token") != strings.Repeat("ab", 32) {
		d.t.Error("no token")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked = append(d.asked, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+string(body)))
	switch {
	case d.refuse != "":
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, d.refuse)
	case r.URL.Path == "/api/events":
		if len(d.events) == 0 {
			d.t.Fatal("asked for events too often")
		}
		_, _ = io.WriteString(w, d.events[0])
		d.events = d.events[1:]
	case r.URL.Path == "/api/progress" && r.Method == "GET":
		_, _ = io.WriteString(w, `{"items":[{"group_key":"ticket:AB-1","title":"Build","steps":["plan","code"],"current":2,"blocker":"CI"}]}`)
	case r.URL.Path == "/api/progress":
		_, _ = io.WriteString(w, `{"progress":{"group_key":"ticket:AB-1"}}`)
	case r.URL.Path == "/api/sessions" && r.Method == "GET":
		_, _ = io.WriteString(w, `{"items":[`+session+`],"total":3}`)
	case r.URL.Path == "/api/agents":
		_, _ = io.WriteString(w, `{"default":"claude","items":[{"name":"claude"},{"name":"codex"}]}`)
	case r.URL.Path == "/api/agents/claude/models":
		_, _ = io.WriteString(w, `{"models":[{"id":"opus","efforts":["low","max"]},{"id":"old"}]}`)
	case r.URL.Path == "/api/agents/codex/models":
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":"the agent did not tell its models"}`)
	case r.URL.Path == "/api/conversations":
		_, _ = io.WriteString(w, cmp.Or(d.conversations, `{"agent":"codex","items":[]}`))
	case strings.HasPrefix(r.URL.Path, "/api/messages"):
		d.answerMessage(w, r)
	case r.URL.Path == "/api/login/code":
		_, _ = io.WriteString(w, loginJSON)
	case r.URL.Path == "/api/logins":
		_, _ = io.WriteString(w, `{"ended":2}`)
	default:
		_, _ = io.WriteString(w, `{"session":`+session+`,"attach_command":"tmux attach","outcome":"completed"}`)
	}
}

// daemonIn records a daemon in a fresh data folder, as serve would.
func daemonIn(t *testing.T) *fakeDaemon {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("SESSIONBAY_DATA_DIR", dir)
	t.Setenv("SESSIONBAY_SESSION_ID", "")
	d := &fakeDaemon{t: t}
	server := httptest.NewServer(d)
	t.Cleanup(server.Close)
	address := strings.TrimPrefix(server.URL, "http://")
	info, err := appdir.OwnInfo(address)
	if err != nil {
		t.Fatal(err)
	}
	if err := appdir.WriteInfo(dir, info); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte(strings.Repeat("ab", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

func command(args ...string) (int, string) {
	var out bytes.Buffer
	code := run(args, &out, &out)
	return code, out.String()
}

func TestSessionCommands(t *testing.T) {
	d := daemonIn(t)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(t.TempDir(), "prompt")
	if err := os.WriteFile(prompt, []byte("from a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	launch := func(more map[string]string) string {
		body := map[string]string{"agent": "", "model": "", "permission_mode": "", "cwd": cwd, "label": "", "ticket_key": "", "recovery": "", "prompt": ""}
		for k, v := range more {
			body[k] = v
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return "POST /api/sessions " + string(raw)
	}
	for _, c := range []struct {
		inside       string
		args         []string
		asked, shown string
	}{
		{"", []string{"list"}, "GET /api/sessions?limit=500", "and 2 older ones"},
		{"", []string{"list", "--all"}, "GET /api/sessions?limit=500&include_dead=true", "ticket:AB-1"},
		{"", []string{"show", "abc"}, "GET /api/sessions/abc", "ticket:  AB-1"},
		{"me", []string{"show"}, "GET /api/sessions/me", "mine"},
		{"", []string{"stop", "abc"}, "POST /api/sessions/abc/kill", "stopped"},
		{"", []string{"resume", "a/b"}, "POST /api/sessions/a%2Fb/resume", "tmux attach"},
		{"", []string{"launch"}, launch(nil), "abc"},
		{"me", []string{"launch", "--label", "x", "--", "do", "it"}, launch(map[string]string{"label": "x", "prompt": "do it", "parent_id": "me"}), "abc"},
		{"me", []string{"launch", "--no-parent", "--prompt-file", prompt, "--agent=a", "--model", "m", "--permissions", "yolo", "--ticket", "AB-1", "--recovery", "ask", "--cwd", "/w"},
			launch(map[string]string{"agent": "a", "model": "m", "permission_mode": "yolo", "ticket_key": "AB-1", "recovery": "ask", "cwd": "/w", "prompt": "from a file"}), "tmux attach"},
		{"", []string{"launch", "--effort", "high", "--action", "start", "--group", "g", "--ticket", "AB-1", "--", "go"},
			launch(map[string]string{"effort": "high", "action": "start", "group": "g", "ticket_key": "AB-1", "prompt": "go"}), "tmux attach"},
		{"", []string{"resume", "abc", "--model", "m", "--effort", "low"}, `POST /api/sessions/abc/resume {"effort":"low","model":"m"}`, "tmux attach"},
		{"", []string{"launch", "--shell", "--cwd", "/w", "--label", "x"},
			strings.Replace(launch(map[string]string{"cwd": "/w", "label": "x"}), `"ticket_key"`, `"shell":true,"ticket_key"`, 1), "tmux attach"},
		{"me", []string{"group", "release"}, `PATCH /api/sessions/me {"group":"release"}`, "group: ticket:AB-1"},
		{"me", []string{"label", "new name", "--session", "abc"}, `PATCH /api/sessions/abc {"label":"new name"}`, "name: mine"},
		{"", []string{"recovery", "default", "--session", "abc"}, `PATCH /api/sessions/abc {"recovery":""}`, "recovery: default"},
		{"me", []string{"recovery", "off"}, `PATCH /api/sessions/me {"recovery":"off"}`, "recovery:"},
		{"", []string{"launch", "--temporary"}, strings.Replace(launch(nil), `"ticket_key":""`, `"temporary":true,"ticket_key":""`, 1), "abc"},
		{"me", []string{"keep"}, `PATCH /api/sessions/me {"temporary":false}`, "kept"},
		{"me", []string{"keep", "--session", "abc"}, `PATCH /api/sessions/abc {"temporary":false}`, "kept"},
		{"me", []string{"progress"}, "GET /api/progress?session=me", "> 2. code"},
		{"me", []string{"progress", "--clear"}, "DELETE /api/progress?session=me", "removed"},
		{"me", []string{"progress", "--title", "Build", "--step", "plan", "--step", "code", "--current", "1", "--link", "PR=https://h.example/?a=b", "--link", "https://i.example/?a=b"},
			`PATCH /api/progress {"current":1,"links":[{"label":"PR","url":"https://h.example/?a=b"},{"label":"","url":"https://i.example/?a=b"}],"session":"me","steps":["plan","code"],"title":"Build"}`, "shown on ticket:AB-1"},
		{"me", []string{"progress", "--group", "name:x", "--blocker", "", "--step", ""}, `PATCH /api/progress {"blocker":"","group":"name:x","steps":[]}`, "shown on"},
		{"me", []string{"group", "--json", ""}, `PATCH /api/sessions/me {"group":""}`, `"attach_command"`},
	} {
		t.Setenv("SESSIONBAY_SESSION_ID", c.inside)
		d.asked = nil
		code, out := command(c.args...)
		if code != exitOK || len(d.asked) != 1 || d.asked[0] != c.asked || !strings.Contains(out, c.shown) {
			t.Errorf("%v: %d asked %q, shown %q", c.args, code, d.asked, out)
		}
	}
}

func TestSessionCommandRefusals(t *testing.T) {
	d := daemonIn(t)
	for _, args := range [][]string{
		{"list", "x"}, {"show", "a", "b"}, {"show"}, {"stop"}, {"stop", ""}, {"group"}, {"group", "x"}, {"label", "x"},
		{"recovery", "continue"}, {"recovery", "sometimes", "--session", "a"}, {"launch", "words"}, {"launch", "--nope"},
		{"launch", "--prompt-file", "f", "--", "and words"},
		{"wait"}, {"wait", "a", "b"}, {"wait", "a", "--group", "g"}, {"events", "a"}, {"events", "--after", "x"},
		{"progress"}, {"progress", "x"}, {"progress", "--session", "a", "--group", "g"}, {"progress", "--session", "a", "--clear", "--title", "x"},
		{"launch", "--shell", "--", "ls"}, {"launch", "--shell", "--agent", "a"}, {"launch", "--shell", "--effort", "low"}, {"launch", "--shell", "--permissions", "ask"},
		{"launch", "--shell", "--temporary"}, {"keep"}, {"keep", "abc"},
	} {
		if code, out := command(args...); code != exitUsage || out == "" {
			t.Errorf("%v: %d %q", args, code, out)
		}
	}
	if len(d.asked) > 0 {
		t.Errorf("asked %q", d.asked)
	}
	d.refuse = `{"error":"the session has not ended","session_id":"abc"}`
	if code, out := command("resume", "abc"); code != exitFailed || !strings.Contains(out, "has not ended (look at session abc") {
		t.Errorf("%d %q", code, out)
	}
}

func TestNoDaemon(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SESSIONBAY_DATA_DIR", dir)
	want := func() {
		t.Helper()
		if code, out := command("list"); code != exitNoDaemon || !strings.Contains(out, "no daemon") {
			t.Errorf("%d %q", code, out)
		}
	}
	want()
	// An address left behind by a daemon that was killed.
	if err := appdir.WriteInfo(dir, appdir.Info{Address: "127.0.0.1:1", PID: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	want()
	info, err := appdir.OwnInfo("192.0.2.1:1")
	if err != nil {
		t.Fatal(err)
	}
	if err := appdir.WriteInfo(dir, info); err != nil {
		t.Fatal(err)
	}
	if code, out := command("list"); code != exitFailed || !strings.Contains(out, "loopback") {
		t.Errorf("%d %q", code, out)
	}
}

// The number of a killed daemon can go to another process, and its port to another program.
func TestAReusedPidGetsNoToken(t *testing.T) {
	d := daemonIn(t)
	dir := os.Getenv("SESSIONBAY_DATA_DIR")
	own, err := appdir.ReadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	later, rebooted := own, own
	later.Start++
	rebooted.Boot = "another-boot"
	for name, info := range map[string]appdir.Info{"another start": later, "another boot": rebooted} {
		if err := appdir.WriteInfo(dir, info); err != nil {
			t.Fatal(err)
		}
		if code, out := command("list"); code != exitNoDaemon || len(d.asked) != 0 {
			t.Errorf("%s: %d %q, asked %q", name, code, out, d.asked)
		}
	}
}

// Other people write a ticket's title, and agents call the command line.
func TestListGivesNoTicketTitles(t *testing.T) {
	raw := `{"items":[],"total":0,"groups":{"epic:AB-1":{"title":"marker-title","kind":"epic","ticket_key":"AB-1"},` +
		`"ticket:AB-2":{"title":"marker-title","kind":"ticket","ticket_key":"AB-2"},"name:x":{"title":"mine","kind":"name"}}}`
	got := string(withoutTicketTitles([]byte(raw)))
	if strings.Contains(got, "marker") || !strings.Contains(got, `"title":"AB-2"`) || !strings.Contains(got, `"title":"mine"`) || !strings.Contains(got, `"total":0`) {
		t.Error(got)
	}
	if same := `{"session":{}}`; string(withoutTicketTitles([]byte(same))) != same {
		t.Error("changed")
	}
}
