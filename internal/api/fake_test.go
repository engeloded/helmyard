package api

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/mail"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/tracker/jiracloud"
	"github.com/engeloded/sessionbay/internal/watcher"
)

const (
	testToken = "test-token-0123456789"
	testPort  = "7171"
)

// fakeSupervisor keeps the ledger as the real one would and records what it was asked.
type fakeSupervisor struct {
	looked atomic.Int32 // for a transcript
	store  *store.Store

	mu       sync.Mutex
	err      error
	launches []supervisor.LaunchRequest
	choices  []supervisor.Choice // of each resume
	attached []supervisor.AttachRequest
	terminal *fakeTerminal
	exited   map[string]bool
	block    chan struct{} // holds Launch until closed
	started  chan struct{}
	pasted   []string
	screen   string
	file     string // the transcript of every session
	searches []string
	usual    store.PermissionMode
	past     supervisor.PastConversations
	fakeChats
	fakeWriter
}

func (f *fakeSupervisor) fail() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakeSupervisor) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeSupervisor) Launch(ctx context.Context, req supervisor.LaunchRequest) (store.Session, error) {
	f.mu.Lock()
	f.launches = append(f.launches, req)
	block, started := f.block, f.started
	f.mu.Unlock()
	if block != nil {
		close(started)
		<-block
	}
	if err := ctx.Err(); err != nil {
		return store.Session{}, err
	}
	err := f.fail()
	row := store.Session{ID: "new", Agent: req.Agent.Name, Harness: req.Agent.Harness, Cwd: req.Cwd, State: store.StateRunning,
		Model: req.Model, PermissionMode: req.PermissionMode, ParentSessionID: req.ParentSessionID, TicketKey: req.TicketKey}
	return row, err
}

func (f *fakeSupervisor) row(id string) store.Session {
	row, _ := f.store.GetSession(id)
	return row
}

func (f *fakeSupervisor) ResumeWith(_ context.Context, id, _ string, choice supervisor.Choice) (supervisor.ResumeResult, error) {
	f.mu.Lock()
	f.choices = append(f.choices, choice)
	f.mu.Unlock()
	return supervisor.ResumeResult{Session: f.row(id)}, f.fail()
}

func (f *fakeSupervisor) FindConversations(_ context.Context, agent supervisor.AgentSpec, query string, limit int) (supervisor.PastConversations, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches = append(f.searches, fmt.Sprintf("%s %s %q %d", agent.Name, agent.Harness, query, limit))
	return f.past, f.err
}

func (f *fakeSupervisor) ResumeConversation(ctx context.Context, id string, req supervisor.LaunchRequest, usual store.PermissionMode) (supervisor.ResumeResult, error) {
	f.mu.Lock()
	f.usual = usual
	f.mu.Unlock()
	if had, err := f.store.FindByConversation(id); err == nil {
		return supervisor.ResumeResult{Session: had}, f.fail()
	}
	row, err := f.Launch(ctx, req)
	row.ConversationID = id
	return supervisor.ResumeResult{Session: row}, err
}

func (f *fakeSupervisor) Kill(_ context.Context, id string, _ supervisor.KillOptions) (supervisor.KillResult, error) {
	return supervisor.KillResult{Session: f.row(id), Reason: "busy elsewhere"}, f.fail()
}

func (f *fakeSupervisor) Restart(_ context.Context, id, runID string) (store.Session, error) {
	run, err := f.store.LatestRun(id)
	if err != nil {
		return store.Session{}, err
	}
	if runID != run.ID {
		return store.Session{}, store.ErrRunChanged
	}
	return f.row(id), f.fail()
}

func (f *fakeSupervisor) Delete(context.Context, string) error { return f.fail() }

func (f *fakeSupervisor) SetLabel(_ context.Context, id, label string) (store.Session, error) {
	if err := f.fail(); err != nil {
		return store.Session{}, err
	}
	return f.store.Rename(id, label, nil)
}

func (f *fakeSupervisor) AgentEnded(id string) (bool, error) { return f.exited[id], nil }
func (f *fakeSupervisor) AgentRun(id string) (string, bool, error) {
	if f.exited[id] {
		return "", true, nil
	}
	run, err := f.store.LatestRun(id)
	return run.ID, false, err
}
func (f *fakeSupervisor) AttachCommand(row store.Session) string { return "tmux attach " + row.ID }
func (f *fakeSupervisor) TranscriptPath(store.Session) (string, error) {
	f.looked.Add(1)
	return f.file, nil
}
func (f *fakeSupervisor) CheckAttach(context.Context, string, string) error { return f.fail() }
func (f *fakeSupervisor) CheckTerminal(context.Context, string) error       { return f.fail() }

func (f *fakeSupervisor) TerminalText(_ context.Context, _ string, screenOnly bool) (TerminalText, error) {
	if screenOnly {
		return TerminalText{Text: "only the screen", ScreenOnly: true}, f.fail()
	}
	return TerminalText{Text: cmp.Or(f.screen, "on the screen"), ScreenOnly: true}, f.fail()
}

func (f *fakeSupervisor) PasteText(_ context.Context, id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pasted = append(f.pasted, id+":"+text)
	return f.err
}

func (f *fakeSupervisor) Attach(_ context.Context, _ string, req supervisor.AttachRequest) (supervisor.Terminal, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attached = append(f.attached, req)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	f.terminal = &fakeTerminal{inR: inR, inW: inW, outR: outR, outW: outW}
	return f.terminal, nil
}

func (f *fakeSupervisor) current() *fakeTerminal {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.terminal
}

// fakeTerminal has a pipe each way: the test reads what was typed and writes what is shown.
type fakeTerminal struct {
	inR, outR *io.PipeReader
	inW, outW *io.PipeWriter

	mu     sync.Mutex
	sizes  [][3]int
	closed bool
}

func (t *fakeTerminal) Read(p []byte) (int, error)  { return t.outR.Read(p) }
func (t *fakeTerminal) Write(p []byte) (int, error) { return t.inW.Write(p) }

func (t *fakeTerminal) SetSize(cols, rows uint16, claim bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := 0
	if claim {
		c = 1
	}
	t.sizes = append(t.sizes, [3]int{int(cols), int(rows), c})
	return nil
}

func (t *fakeTerminal) Close() error {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	_, _ = t.inR.Close(), t.inW.Close()
	_, _ = t.outR.Close(), t.outW.Close()
	return nil
}

func (t *fakeTerminal) isClosed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

type fakeRecovery []recovery.Entry

func (f *fakeRecovery) List(context.Context) ([]recovery.Entry, error) { return *f, nil }

// testHost is the private name that browsers use.
const testHost = "0123456789abcdef0123456789abcdef.sessionbay.localhost"

type rig struct {
	t        *testing.T
	dir      string
	store    *store.Store
	sup      *fakeSupervisor
	rec      *fakeRecovery
	waits    []notifier.Wait
	activity map[string]watcher.Activity
	held     map[string]bool
	bell     *notifier.InApp
	mail     *mail.Room
	server   *Server
	http     *httptest.Server
	page     string       // the origin of the app's own page
	later    atomic.Int64 // how far the clock was moved
	jira     *fakeJira
	service  *fakeService
	tickets  tracker.Source            // instead of that Jira
	sources  map[string]tracker.Source // by the project
}

// fakeService stands in for systemd.
type fakeService struct {
	absent    error
	restarted int
	asked     func()                      // runs while a change asks for the service
	broken    error                       // of a restart
	during    func(context.Context) error // runs in a restart
}

func (f *fakeService) Supervised(context.Context) error {
	if f.asked != nil {
		f.asked()
	}
	return f.absent
}
func (f *fakeService) Restart(ctx context.Context) error {
	f.restarted++
	if f.during != nil {
		return f.during(ctx)
	}
	return f.broken
}

func (r *rig) now() time.Time {
	return time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC).Add(time.Duration(r.later.Load()))
}

const testConfig = `agents:
  main:
    harness: claude
    command: [wrapper, claude]
    models: [big, small]
    base_url: https://provider.example/anthropic
    api_key: {env: HY_TEST_KEY}
  other: {harness: codex}
projects:
  AB:
    folder: %FOLDER%
    tasks: {mode: jira, site: "https://tracker.example", email: me@example.com, token: {env: HY_TEST_KEY}}
actions:
  build:
    label: Build
    for: {type: [Epic, Story]}
    prompt: "/build {key}"
  chat:
    label: Chat
    agent: other
    prompt: {claude: "read {key}", codex: "open {key} of {project} at {url}"}
  all:
    label: All
    for: {project: [AB], status: [""]}
    prompt: "{key} {title} {type} {project} {url}"
allowed_origins: ["https://Tunnel.example"]
`

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigWith(t, func(c string) string { return c })
}

func newRigWith(t *testing.T, change func(string) string) *rig {
	t.Helper()
	return newRigOf(t, change, nil)
}

// newRigOf is a rig with another source of tickets than its Jira.
func newRigOf(t *testing.T, change func(string) string, other tracker.Source) *rig {
	t.Helper()
	return newRigFrom(t, change, other, nil)
}

func newRigFrom(t *testing.T, change func(string) string, other tracker.Source, sources map[string]tracker.Source) *rig {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HY_TEST_KEY", "planted-secret-0123456789")
	path := filepath.Join(dir, "config.yaml")
	r := &rig{t: t, dir: dir, service: &fakeService{}, rec: &fakeRecovery{}, tickets: other, sources: sources}
	writeFile(t, path, change(strings.ReplaceAll(testConfig, "%FOLDER%", dir)))
	cfg, err := config.Load(path, dir)
	r.check(err)
	r.store, err = store.OpenWithClock(filepath.Join(dir, "ledger.db"), r.now)
	r.check(err)
	t.Cleanup(func() { r.check(r.store.Close()) })
	r.bell, err = notifier.NewInApp(0, r.store)
	r.check(err)
	switches, err := notifier.NewSwitches(r.store)
	r.check(err)
	r.sup = &fakeSupervisor{store: r.store, exited: map[string]bool{}}
	r.mail = mail.New(mail.Config{Store: r.store, Ended: r.sup.AgentEnded, Alert: func(mail.Failure) {}, Now: r.now})
	r.jira = newTracker(t, r)
	var projects []tracker.Project
	for _, name := range cfg.ProjectOrder {
		p := cfg.Projects[name]
		one := tracker.Project{Name: name, Folder: p.Folder, Pattern: p.Tasks.Pattern}
		switch {
		case p.Tasks.Mode == config.TasksOff:
		case r.sources[name] != nil:
			one.Source = r.sources[name]
		case r.tickets != nil:
			one.Source = r.tickets
		case p.Tasks.Mode == config.TasksJira:
			one.Source = &jiracloud.Source{Cache: r.jira.cache, Site: "https://tracker.example", Projects: p.Tasks.Boards, Only: p.Tasks.OnlyBoards, Write: p.Tasks.Write}
		}
		projects = append(projects, one)
	}
	r.server, err = New(Config{
		Tickets: tracker.NewProjects(projects),
		Token:   testToken, DraftKey: testDraftKey, Config: cfg, Store: r.store, Supervisor: r.sup, Recovery: r.rec,
		Activity:     func() map[string]watcher.Activity { return r.activity },
		ActivityHeld: func() map[string]bool { return r.held },
		Waits:        func() []notifier.Wait { return r.waits }, Bell: r.bell, AlertSwitches: switches, Mail: r.mail, Home: "/home/user",
		Hooks:      func() map[string]bool { return map[string]bool{"claude": true, "codex": false} },
		ConfigPath: path, Service: r.service,
		Port: testPort, BrowserHost: testHost, DataDir: dir,
		Pages: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "a page") }),
	})
	r.check(err)
	r.server.codes.now, r.server.now = r.now, r.now
	r.http = httptest.NewServer(r.server.Handler())
	r.page = strings.Replace(r.http.URL, "127.0.0.1", testHost, 1)
	t.Cleanup(r.http.Close)
	t.Cleanup(func() { r.server.Stop(); r.server.Wait() })
	return r
}

func (r *rig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

// add puts a session in the ledger.
func (r *rig) add(id string, change ...func(*store.Session)) store.Session {
	r.t.Helper()
	in := store.Session{ID: id, Agent: "main", Harness: store.HarnessClaude, PermissionMode: store.PermissionAsk, Cwd: r.dir,
		TmuxSession: "sessionbay-" + id, ConversationID: "conversation-" + id}
	for _, c := range change {
		c(&in)
	}
	run := store.Run{ID: "run-" + id, SessionID: id, Kind: store.RunLaunch, Argv: []string{"claude", "the prompt"}, ConversationID: in.ConversationID}
	_, err := r.store.CreateLaunch(in, run, nil)
	r.check(err)
	row, err := r.store.FinishStart(id, run.ID)
	r.check(err)
	return row
}

// call does a request with the token, changed as asked, and returns status and body.
func (r *rig) call(method, path, body string, change ...func(*http.Request)) (int, string) {
	r.t.Helper()
	req, err := http.NewRequest(method, r.http.URL+path, strings.NewReader(r.asAPage(method, path, body)))
	r.check(err)
	req.Header.Set(tokenHeader, testToken)
	for _, c := range change {
		c(req)
	}
	res, err := http.DefaultClient.Do(req)
	r.check(err)
	defer res.Body.Close()
	if res.StatusCode == http.StatusSwitchingProtocols {
		return res.StatusCode, "" // reading would wait for ever
	}
	raw, err := io.ReadAll(res.Body)
	r.check(err)
	return res.StatusCode, strings.TrimSpace(string(raw))
}

// asAPage gives a write of a ticket what a page sends with it: where the tickets of the project came from. A body
// that names an origin stays as it is.
func (r *rig) asAPage(method, path, body string) string {
	ofTicket := strings.HasPrefix(path, "/api/tasks/") || strings.Contains(body, `"ticket":{`)
	if method == "GET" || !ofTicket || strings.Contains(body, `"origin"`) {
		return body
	}
	for _, p := range r.server.cfg.Tickets.WithTickets() {
		field := `"project":"` + p.Name + `"`
		origin, _ := r.server.originOf(context.Background(), p)
		body = strings.ReplaceAll(body, field, field+`,"origin":"`+origin+`"`)
	}
	return body
}
