// Package api serves the app over HTTP and WebSocket, to this machine only.
//
// One guard stands in front of every route, so that none is open by mistake. No answer and
// no log line holds a secret or an agent's command line. The one exception is the configuration's
// own text, with the commands that stand in it, for its page. What an agent wrote is in the answers
// of Chat and in the list of conversations, and a line of it in the snapshot; it is never logged.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	nativebrowser "github.com/engeloded/sessionbay/internal/browser"
	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/claudemod"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/gitview"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/watcher"
)

const (
	maxBody = 1 << 20
	// actTimeout bounds a start of a session, which goes on when the caller has left.
	actTimeout = time.Minute
)

// Supervisor is what the API needs of supervisor.Supervisor.
type Supervisor interface {
	// Reports says in which format the agent of a session that runs reports what it writes.
	Reports(id string) (harness.TranscriptFormat, bool)
	// TakeReport takes what the agent of a session says that it runs with, and SetupReported has it.
	TakeReport(ctx context.Context, id string, said claudemod.Report) error
	SetupReported(id string, file chat.File) *harness.Setup
	Launch(ctx context.Context, req supervisor.LaunchRequest) (store.Session, error)
	ResumeWith(ctx context.Context, id, prompt string, choice supervisor.Choice) (supervisor.ResumeResult, error)
	Restart(ctx context.Context, id, runID string) (store.Session, error)
	FindConversations(ctx context.Context, agent supervisor.AgentSpec, query string, limit int) (supervisor.PastConversations, error)
	ResumeConversation(ctx context.Context, id string, req supervisor.LaunchRequest, usual store.PermissionMode) (supervisor.ResumeResult, error)
	Kill(ctx context.Context, id string, o supervisor.KillOptions) (supervisor.KillResult, error)
	Delete(ctx context.Context, id string) error
	SetLabel(ctx context.Context, id, label string) (store.Session, error)
	AgentEnded(id string) (bool, error)
	AgentRun(id string) (runID string, ended bool, err error)
	AttachCommand(row store.Session) string
	TranscriptPath(row store.Session) (string, error)
	Attach(ctx context.Context, id string, req supervisor.AttachRequest) (supervisor.Terminal, error)
	CheckAttach(ctx context.Context, id, viewer string) error
	CheckTerminal(ctx context.Context, id string) error
	TerminalText(ctx context.Context, id string, screenOnly bool) (TerminalText, error)
	PasteText(ctx context.Context, id, text string) error
	Chats
}

// Recovery lists the sessions that the user is offered to resume.
type Recovery interface {
	List(ctx context.Context) ([]recovery.Entry, error)
}

// Config is what a Server needs.
type Config struct {
	// DraftKey proves that a report of what an agent writes is its own; without one none is taken.
	DraftKey chat.DraftKey
	// Token is the command line's credential; an empty one admits nobody.
	Token      string
	Config     *config.Config
	Store      *store.Store
	Supervisor Supervisor
	Recovery   Recovery
	// Waits is what waits for the user now.
	Waits func() []notifier.Wait
	// Paused are the sessions that a usage limit stopped; nil knows of none.
	Paused func() map[string]harness.Limit
	// Activity says how each session stands; nil knows of none.
	Activity func() map[string]watcher.Activity
	// ActivityHeld are the sessions whose Activity is the one of before, as nothing tells it
	// now; nil holds none.
	ActivityHeld func() map[string]bool
	// SeenEnds gives the read turns still standing in idle sessions.
	SeenEnds func() map[string]SeenEnd
	Bell     *notifier.InApp
	// AlertSwitches are the kinds of alert that the user wants; nil has none to choose.
	AlertSwitches *notifier.Switches
	// Tell sends an alert that is about no session, once; nil tells nobody.
	Tell func(notifier.Event)
	// Hooks says of each agent whether the app's hooks are installed; nil says nothing.
	Hooks func() map[string]bool
	// HookSetup installs them; nil when nothing can.
	HookSetup HookSetup
	// AgentConfig is the agents' own configuration; nil when it is not looked after.
	AgentConfig AgentConfig
	// Listen is the address that the daemon serves, and ListenBy what set it over the configuration,
	// "" when nothing did. CanListen says why a restarted daemon could not take another one.
	Listen, ListenBy string
	CanListen        func(addr string) error
	// WaitsFor is Listen while this machine does not have that address, at the start or since, and only
	// the loopbacks are served, else "". It looks each time. nil waits for nothing.
	WaitsFor func() string
	// Home is what the launch dialog starts with.
	Home string
	// DataDir is where the editor's record and settings are, read anew each time, and where the results
	// of Chat are kept; empty means no editor, and results that cannot be kept.
	DataDir string
	// Version and Commit are the program's.
	Version string
	Commit  string
	// ServerID is what other SessionBays know this one by, and ServerName what they call it at first.
	ServerID, ServerName string
	// Servers are the other SessionBays that this one reaches; nil has none.
	Servers Servers
	// Remote is the record of the remote access that was there at the start, nil without one.
	Remote *remote.Record
	// Tailscale is the program of this machine, nil where that way is not offered.
	Tailscale *tailscale.Program
	// Port is the one the daemon listens on.
	Port string
	// BrowserHost is the private name of this machine where browsers log in. It is a secret.
	BrowserHost string
	// Pages serves what is not the API to everybody; nil serves nothing.
	Pages http.Handler
	// Push is nil when web push is off.
	Push Push
	// Photos keeps the pictures put into terminals.
	Photos PhotoStore
	// Tickets are the projects with what keeps the tickets of each, nil when none has any.
	Tickets *tracker.Projects
	// Pulls reads the user's pull requests; nil reads none.
	Pulls Pulls
	// Mail holds the messages between sessions.
	Mail Mail
	// Programs finds a program as a session would; nil leaves that unchecked.
	Programs func(name string) (string, error)
	// AgentVersion is the version of the program at that path, "" when it does not tell; nil
	// leaves that unasked.
	AgentVersion func(ctx context.Context, program string) string
	// ConfigPath is the configuration's file, and ConfigNamed says that a variable names it: then
	// the daemon does not start without it.
	ConfigPath  string
	ConfigNamed bool
	// Service restarts the daemon; nil when nothing can.
	Service Service
	// Editor is VS Code of this user, whose steps are written to out; nil where it cannot be installed.
	Editor         func(out io.Writer) *editor.Editor
	EditorReleases *editor.Releases
	// TaskEngine is the ticket engine of this user, whose steps are written to out; nil where it cannot be installed.
	TaskEngine func(out io.Writer) *tasks.Tasks
	// ServiceLook is the command with which the user looks at a daemon that does not come back.
	ServiceLook string
	// Updates looks for newer releases and installs one; nil for a build from the source.
	Updates Updates
	// JiraTransport is set by tests only.
	JiraTransport http.RoundTripper
	// JiraRefusals are the logins that Jira refused, which the diagnosis sends again only on request.
	JiraRefusals *jira.Refusals
	// Cloudflared is the program of this machine, nil where the way through Cloudflare is not offered. Tunnel is
	// the service that runs it, and there with it.
	Cloudflared *cloudflared.Program
	Tunnel      *cloudflared.Service
	// AccessTransport asks for the keys of Cloudflare Access; only tests set it.
	AccessTransport http.RoundTripper
}

// Server is the API.
type Server struct {
	lookAgain time.Duration // how often the line of an open connection is looked for
	cfg       Config
	handler   http.Handler
	gate      gate
	feed      feed
	limits    streamLimits
	codes     loginCodes
	chats     chatFiles
	said      said
	peers     peers
	homes     homeCache
	finder    projectCache
	git       *gitview.Viewer
	// worktreesFailed are the sessions whose failed list of worktrees is in the log already.
	worktreesFailed sync.Map
	workFolders     workFolders
	results         chatResults
	drafts          chat.Drafts
	themeMu         sync.Mutex // one writer of the editor's settings
	// editorJob is the install or removal of the editor that a page asked for last.
	editorJob editorJob
	// tasksJob is the install or removal of the ticket engine.
	tasksJob installJob
	browser  *nativebrowser.Manager
	updateMu sync.Mutex // admits installs, app update launches and restarts
	// restartAsked is when the last restart was asked for.
	restartAsked time.Time
	now          func() time.Time
	// configMu admits one writer of the configuration.
	configMu sync.Mutex
	started  time.Time
	// addressCheck is the check of an address that runs now.
	addressCheck atomic.Pointer[remote.Check]
	// remoteMu is held for the whole of a change of the remote access. Only one that has its answer is waited for.
	remoteMu sync.Mutex
	// remoteBusy says that it is held, and remoteClearing that the change has its answer already. noFunnel refuses what comes by Tailscale Funnel.
	remoteBusy, remoteClearing, noFunnel atomic.Bool
	// remoteLooks says that a look holds remoteMu, for as long as tailscale takes to answer.
	remoteLooks atomic.Bool
	// remoteWatch is what is known of the entry that leads here.
	remoteWatch remoteWatch
	addressVia  func(*http.Transport) // set by tests only
	// tunnel serves what comes through the tunnel of the record, nil without one.
	tunnel      http.Handler
	tunnelWatch tunnelWatch
	// settled is set once this is known to be no new install.
	settled atomic.Bool
}

// chatResultsFolder holds, in the data folder, what was taken back from an agent until the page
// has it. It is private, and nothing of it is in the ledger.
const chatResultsFolder = "chat-results"

// New returns the API. It serves nothing by itself.
func New(cfg Config) (*Server, error) {
	if cfg.Config == nil || cfg.Store == nil || cfg.Supervisor == nil || cfg.Recovery == nil || cfg.Waits == nil || cfg.Bell == nil || cfg.Mail == nil || cfg.BrowserHost == "" || cfg.ConfigPath == "" {
		return nil, errors.New("api: incomplete configuration")
	}
	if cfg.Config.HasTasks() != (len(cfg.Tickets.WithTickets()) > 0) {
		return nil, errors.New("api: tickets are needed exactly when a project has tasks")
	}
	s := &Server{lookAgain: lookAgainEvery, cfg: cfg, now: time.Now, git: gitview.New(), started: time.Now().UTC(), limits: streamLimits{stall: writeStall, ping: pingEvery, peerTimeout: peerTimeout}}
	s.feed.snapshot = emptySnapshot()
	s.codes.now = time.Now
	if cfg.DataDir != "" {
		s.browser = nativebrowser.New(cfg.DataDir)
		s.results.dir = filepath.Join(cfg.DataDir, chatResultsFolder)
		s.results.prune(time.Now().Add(-keepResults)) // they hold message text
	}
	if cfg.Editor != nil && cfg.DataDir != "" {
		s.restoreEditorAttempt()
	}
	s.startWatch()
	pages := cfg.Pages
	if pages == nil {
		pages = http.NotFoundHandler()
	}
	cookie := cookieCredential{name: s.cookieName(), use: cfg.Store.UseLogin, over: func(login string) bool { return !s.stillIn(login) }}
	routes, editor := s.routes(), s.editorHandler()
	guard := newGuard(cfg.Token, cookie, cfg.BrowserHost, direct(remote.Origins(cfg.Config.AllowedOrigins, cfg.Remote), cfg.Remote), routes, editor, pages)
	guard.drafts, guard.peers, guard.check, guard.shut = cfg.DraftKey, &s.peers, &s.addressCheck, s.isShut
	s.handler = guard
	s.tunnel = s.newTunnel(cfg.Remote, cookie, routes, editor, pages)
	return s, nil
}

// Handler serves the API, guard included.
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	open := peerRoutes()
	for pattern, handler := range s.table() {
		mux.HandleFunc(pattern, notForPeers(open[pattern], handler))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, apiError{Error: "there is no such route"})
	})
	return mux
}

// table is every route of the API. A test asks each without a credential.
func (s *Server) table() map[string]http.HandlerFunc {
	table := map[string]http.HandlerFunc{
		"GET /api/healthz":                        s.healthz,
		"GET /api/sessions":                       s.listSessions,
		"POST /api/sessions":                      s.launch,
		"GET /api/sessions/derived":               s.derived,
		"GET /api/home":                           s.homePage,
		"GET /api/folders":                        s.folders,
		"GET /api/folders/choices":                s.folderChoices,
		"GET /api/sessions/{id}/about":            s.about,
		"GET /api/sessions/{id}/editor-folder":    s.editorFolderOf,
		"PUT /api/sessions/{id}/editor-folder":    s.chooseEditorFolder,
		"GET /api/sessions/{id}":                  s.getSession,
		"PATCH /api/sessions/{id}":                s.patchSession,
		"DELETE /api/sessions/{id}":               s.deleteSession,
		"POST /api/sessions/{id}/resume":          s.resume,
		"POST /api/sessions/{id}/restart":         s.restartSession,
		"POST /api/sessions/{id}/seen":            s.seen,
		"POST /api/sessions/{id}/unread":          s.unread,
		"POST /api/sessions/{id}/kill":            s.kill,
		"GET /api/sessions/{id}/terminal":         s.terminal,
		"GET /api/sessions/{id}/terminal/check":   s.terminalCheck,
		"GET /api/sessions/{id}/terminal/text":    s.terminalText,
		"GET /api/ws":                             s.derivedStream,
		"GET /api/conversations":                  s.conversations,
		"POST /api/conversations/{id}/resume":     s.resumeConversation,
		"GET /api/recovery":                       s.recoveryList,
		"GET /api/agents":                         s.agents,
		"GET /api/agents/{name}/models":           s.agentModels,
		"GET /api/agents/versions":                s.versions,
		"GET /api/notifications":                  s.listBells,
		"GET /api/notifications/ws":               s.bellStream,
		"POST /api/notifications/{id}/dismiss":    s.dismissBell,
		"POST /api/notifications/clear":           s.clearBells,
		"GET /api/pulls":                          s.listPulls,
		"POST /api/pulls/refresh":                 s.refreshPulls,
		"PUT /api/pulls/connection":               s.connectPulls,
		"GET /api/login":                          s.checkLogin,
		"POST /api/login":                         s.login,
		"DELETE /api/login":                       s.logout,
		"POST /api/login/code":                    s.loginCode,
		"GET /api/logins":                         s.listLogins,
		"DELETE /api/logins":                      s.logoutAll,
		"PATCH /api/logins/{id}":                  s.renameLogin,
		"DELETE /api/logins/{id}":                 s.endLogin,
		"POST /api/sessions/{id}/terminal/photos": s.terminalPhoto,
		"GET /api/push/key":                       s.pushKey,
		"POST /api/push/subscription":             s.subscribe,
		"DELETE /api/push/subscription":           s.unsubscribe,
		"POST /api/push/test":                     s.testPush,
		"POST /api/editor/theme":                  s.editorTheme,
	}
	maps.Copy(table, s.chatTable())
	maps.Copy(table, s.preferenceTable())
	maps.Copy(table, s.sessionGitTable())
	maps.Copy(table, s.configTable())
	maps.Copy(table, s.remoteTable())
	maps.Copy(table, s.signalTable())
	maps.Copy(table, s.mailTable())
	maps.Copy(table, s.setupTable())
	maps.Copy(table, s.hookTable())
	maps.Copy(table, s.editorTable())
	maps.Copy(table, s.browserTable())
	maps.Copy(table, s.agentConfigTable())
	maps.Copy(table, s.updateTable())
	maps.Copy(table, s.peerTable())
	maps.Copy(table, s.serverTable())
	// For sessionbay doctor, and closed to browsers.
	table["GET /api/diagnostics"] = tokenOnly(s.diagnostics)
	if s.cfg.Config.Experimental.Jira {
		table["POST /api/diagnostics/jira"] = tokenOnly(s.diagnoseJira)
	}
	table["GET /api/sessions/{id}/transcript"] = tokenOnly(s.transcript)
	table["GET /api/sessions/{id}/screen"] = tokenOnly(s.screen)
	// Without tickets in any project these do not exist.
	if s.cfg.Config.HasTasks() {
		table["GET /api/actions"] = s.actions
		table["POST /api/actions/{name}/prompt"] = s.actionPrompt
		maps.Copy(table, s.tasksTable())
		maps.Copy(table, s.settingsTable())
	}
	return table
}

// Stop refuses every further change and closes the WebSockets. Call Wait after it.
func (s *Server) Stop() {
	s.gate.close()
	if s.browser != nil {
		s.browser.Close()
	}
}

// Wait returns when the changes that were under way are done and the WebSockets have ended.
func (s *Server) Wait() { s.gate.wg.Wait() }

// gate lets the server finish what it began and begin nothing new while it ends.
type gate struct {
	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
	open   map[io.Closer]string // the id of a browser's login, "" for any other's
}

// begin admits one piece of work. done must be called once when ok.
func (g *gate) begin() (done func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, false
	}
	g.wg.Add(1)
	return g.wg.Done, true
}

func (g *gate) isClosed() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.closed
}

// hold has c closed when the server stops, and when the login ends that it came with, if any. The
// returned function lets go of it.
func (g *gate) hold(c io.Closer, login string) (release func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		_ = c.Close()
	}
	if g.open == nil {
		g.open = map[io.Closer]string{}
	}
	g.open[c] = login
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		delete(g.open, c)
	}
}

func (g *gate) held() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.open)
}

// closeBrowsers closes what logged-in browsers hold open.
func (g *gate) closeBrowsers() { g.closeWhere(func(login string) bool { return login != "" }) }

// closeLogins closes what the browsers with these logins hold open, and nobody else's.
func (g *gate) closeLogins(ids ...string) {
	g.closeWhere(func(login string) bool { return login != "" && slices.Contains(ids, login) })
}

func (g *gate) closeWhere(ends func(login string) bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for c, login := range g.open {
		if ends(login) {
			_ = c.Close()
		}
	}
}

// active are the logins that hold something open now.
func (g *gate) active() map[string]bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[string]bool{}
	for _, login := range g.open {
		if login != "" {
			out[login] = true
		}
	}
	return out
}

func (g *gate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	for c := range g.open {
		_ = c.Close()
	}
}

// act admits a change, or answers that the daemon stops. The context does not end with the
// request: a start cut off halfway would leave a session nobody knows the state of.
func (s *Server) act(w http.ResponseWriter, r *http.Request) (ctx context.Context, done func(), ok bool) {
	leave, ok := s.begin(w, r)
	if !ok {
		return nil, nil, false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), actTimeout)
	return ctx, func() { cancel(); leave() }, true
}

// begin admits what goes on after the answer, or answers why not. The login is looked at once more, since
// it can have ended while the request was looked into.
func (s *Server) begin(w http.ResponseWriter, r *http.Request) (done func(), ok bool) {
	done, ok = s.gate.begin()
	if !ok {
		writeError(w, r, errDaemonStopping)
		return nil, false
	}
	if s.isShut(r) { // closed while the request was on its way
		done()
		writeJSON(w, http.StatusForbidden, apiError{Error: remote.RefusedHost})
		return nil, false
	}
	if s.hasEnded(r) {
		done()
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
		return nil, false
	}
	return done, true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		log.Printf("api: an answer cannot be written: %v", err)
		status, raw = http.StatusInternalServerError, []byte(`{"error":"internal error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	// Whoever reads it knows where it ends, also while the handler goes on.
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)+1))
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n')) // the caller has left when it fails
}

// readBody reads one JSON object with no unknown field. An absent body leaves into as it is.
func readBody(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	return readJSON(w, decoder, into)
}

func readJSON(w http.ResponseWriter, decoder *json.Decoder, into any) bool {
	err := decoder.Decode(into)
	if errors.Is(err, io.EOF) {
		return true
	}
	if err == nil {
		_, end := decoder.Token()
		switch {
		case errors.Is(end, errLoginEnded):
			err = end
		case !errors.Is(end, io.EOF):
			err = errors.New("more than one value")
		}
	}
	if err == nil {
		return true
	}
	if errors.Is(err, errLoginEnded) {
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
		return false
	}
	status := http.StatusBadRequest
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		status = http.StatusRequestEntityTooLarge
	}
	writeJSON(w, status, apiError{Error: "invalid request body: " + err.Error()})
	return false
}

// view is the arrangement of all sessions of the ledger.
func (s *Server) view() ([]store.Session, *overview.View, error) {
	rows, err := s.cfg.Store.ListSessions(store.Filter{}, 0, 0)
	if err != nil {
		return nil, nil, err
	}
	return rows, overview.New(rows, s.rules()), nil
}

func (s *Server) rules() overview.Rules {
	c := s.cfg.Config
	find := s.cfg.Tickets.Finder()
	rules := overview.Rules{GroupBy: c.GroupBy, Pattern: func(folder string) *regexp.Regexp {
		if p, ok := find(folder); ok {
			return p.Pattern
		}
		return c.TicketPattern
	}}
	// One view asks for the same key again and again, and each is used by one request only.
	known := map[[3]string]tracker.Home{}
	rules.Ticket = func(key, folder, project string) tracker.Home {
		at := [3]string{key, folder, project}
		home, ok := known[at]
		if !ok {
			if p, ok := find(folder); ok && (project == "" || project == p.Name) {
				home, _ = p.Home("", key, folder)
			}
			known[at] = home
		}
		return home
	}
	return rules
}
