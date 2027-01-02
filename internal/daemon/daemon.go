// Package daemon puts the parts together and runs them.
//
// The order of a start matters. The ledger comes first, since its lock is what makes the
// daemon the only one. What a reboot closed is saved before anything is reconciled, or it
// would be lost. And at the end the loops stop before all else, so that none of them judges
// agents that a shutdown of the host is ending. The daemon never stops tmux or a session.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/engeloded/sessionbay/internal/agentconf"
	"github.com/engeloded/sessionbay/internal/agentskill"
	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/github"
	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/jira"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/mail"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/photos"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/recovery"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/servers"
	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tailscale"
	"github.com/engeloded/sessionbay/internal/tasks"
	"github.com/engeloded/sessionbay/internal/tmux"
	"github.com/engeloded/sessionbay/internal/tracker"
	"github.com/engeloded/sessionbay/internal/update"
	"github.com/engeloded/sessionbay/internal/watcher"
	"github.com/engeloded/sessionbay/internal/webui"
)

// DefaultAddr is where the daemon listens unless told otherwise.
const DefaultAddr = config.DefaultListen

// ErrAddress refuses an address that is none, or a name.
var ErrAddress = errors.New("daemon: the address needs an IP address and a port, such as " + DefaultAddr)

// Options is what a daemon is made of.
type Options struct {
	Config  *config.Config
	DataDir string
	// Addr is where it listens, and AddrBy what named it, "" for the configuration.
	Addr, AddrBy string
	TmuxDir      string
	// Version and Commit are what healthz says of the program.
	Version string
	Commit  string
	// ConfigPath is the file Config was read from, and ConfigNamed says that a variable names it.
	ConfigPath  string
	ConfigNamed bool
	// Service runs systemctl or launchctl, with which the daemon restarts itself to apply a configuration. Without
	// it the user is told to.
	Service service.Runner
	// Login is supervisor.Config.Login.
	Login *loginshell.Shell
	// Tailscale is the program of this machine. Without it that way of the remote access is not offered.
	Tailscale *tailscale.Program
	// Cloudflared is the program of this machine, and Tunnel makes the service that runs it for the files in a
	// folder. Without them that way is not offered.
	Cloudflared *cloudflared.Program
	Tunnel      func(folder string) *cloudflared.Service
	// Updates looks for newer releases; nil for a build from the source.
	Updates *update.Watcher
	// Tasks is the ticket engine, whose boards are published on a cycle once it is installed; nil for
	// none of it.
	Tasks *tasks.Tasks

	// The rest is set by tests only; the zero values are the host's own.
	Executable    string
	SessionPath   string
	Boot          procfs.Boot
	HostStopping  func(context.Context) (bool, error)
	NoSystemd     bool
	JiraTransport http.RoundTripper
	Listen        func(network, address string) (net.Listener, error)
	HasAddress    func(net.IP) bool
}

// Daemon is a started daemon that does not serve yet.
type Daemon struct {
	dataDir    string
	store      *store.Store
	supervisor *supervisor.Supervisor
	recovery   *recovery.Recovery
	watcher    *watcher.Watcher
	notifier   *notifier.Notifier
	bell       *notifier.InApp
	switches   *notifier.Switches
	mail       *mail.Room
	groupBy    []string
	pattern    *regexp.Regexp    // finds the keys of tickets where no project with tickets says how
	tickets    *tracker.Projects // nil while no project has any
	jira       []*jira.Cache     // one for each project with its tickets in Jira
	pulls      *github.Cache
	api        *api.Server
	servers    *servers.Hub
	updates    *update.Watcher  // nil for a build from the source
	publisher  *tasks.Publisher // nil without the ticket engine
	pruned     time.Time

	editorReleases *editor.Releases
	// seen is what was last read of the turns that the user has seen.
	seen        map[string]store.SeenTurn
	asked       asked
	temporaries temporaries
	startups    startups
	pauses      pauses
	signals     signals
	background  *background
	activity    *activities
	claudes     *claudes
	wake        *waker
	lookAgain   time.Duration // how soon observe wants to look again, zero for no such need
	open        opener
	has         func(net.IP) bool // whether this machine has the address now
	missing     string            // the address asked for, when this machine did not have it at the start
	came        atomic.Bool       // the missing address is served since
	listeners   []net.Listener    // the address asked for, then the other loopback
}

// Waits is what waits for the user now.
func (d *Daemon) Waits() []notifier.Wait { return d.notifier.Waits() }

// Bell is the history of alerts in the app.
func (d *Daemon) Bell() *notifier.InApp { return d.bell }

// Store is the daemon's ledger.
func (d *Daemon) Store() *store.Store { return d.store }

// Supervisor acts on the daemon's sessions.
func (d *Daemon) Supervisor() *supervisor.Supervisor { return d.supervisor }

// Addr is the address the daemon was asked to listen on, with its real port. WaitsFor says whether it
// is served.
func (d *Daemon) Addr() string {
	if d.missing != "" {
		return d.missing
	}
	return d.listeners[0].Addr().String()
}

// WaitsFor is Addr while this machine does not have that address and the daemon answers at the
// loopbacks alone, else "". An address that went away under its listener is served again once it is back.
func (d *Daemon) WaitsFor() string {
	if d.missing != "" && !d.came.Load() {
		return d.missing
	}
	host, _, _ := net.SplitHostPort(d.Addr())
	if ip := net.ParseIP(host); ip == nil || ip.IsLoopback() || ip.IsUnspecified() || d.has(ip) {
		return ""
	}
	return d.Addr()
}

// Start opens the ledger, takes the address and catches up with what happened while no
// daemon ran. It returns store.ErrInUse when one runs already. Follow it with Run or Close.
func Start(ctx context.Context, opts Options) (*Daemon, error) {
	if err := checkAddr(opts.Addr); err != nil {
		return nil, err
	}
	if err := appdir.Prepare(opts.DataDir); err != nil {
		return nil, err
	}
	ledger, err := store.Open(filepath.Join(opts.DataDir, "ledger.db"))
	if err != nil {
		return nil, err
	}
	d := &Daemon{dataDir: opts.DataDir, store: ledger, updates: opts.Updates}
	if opts.Tasks != nil {
		d.publisher = &tasks.Publisher{Tasks: opts.Tasks, Skips: leftBoards(opts.Config),
			Env: func() []string { return d.supervisor.ProgramEnv() }} // there is no supervisor yet
	}
	if err := d.start(ctx, opts); err != nil {
		return nil, errors.Join(err, d.Close())
	}
	return d, nil
}

func (d *Daemon) start(ctx context.Context, opts Options) error {
	if runtime.GOOS == "darwin" { // first of all: what follows can fail
		if err := guardLaunches(opts.TmuxDir, opts.Boot, tmutil); err != nil {
			return err
		}
	}
	// The token is there before the address is, so an early client finds it and just waits.
	token, err := appdir.NewToken(d.dataDir)
	if err != nil {
		return err
	}
	d.open = net.Listen
	if opts.Listen != nil {
		d.open = opts.Listen
	}
	d.has = hasAddress
	if opts.HasAddress != nil {
		d.has = opts.HasAddress
	}
	if d.listeners, d.missing, err = listenOrWait(opts.Addr, d.open); err != nil {
		return err
	}
	if d.missing != "" {
		log.Printf("daemon: warning: this machine does not have the address of %s now, so only the machine itself is served; it is tried again until it is there", d.missing)
	}
	if err := d.assemble(opts, token); err != nil {
		return err
	}
	if err := catchUp(ctx, d.recovery, d.supervisor); err != nil {
		return err
	}
	if err := appdir.WriteHookFolders(d.dataDir, opts.Config.HookFolders); err != nil {
		return err
	}
	info, err := appdir.OwnInfo(localAddr(d.listeners))
	if err != nil {
		return err
	}
	if err := appdir.WriteInfo(d.dataDir, info); err != nil {
		return err
	}
	// What waits is known before the first request is served.
	if err := guard.Do("watcher", func() error { return d.observe(ctx) }); err != nil {
		log.Printf("watcher: %v", err)
	}
	return nil
}

func (d *Daemon) assemble(opts Options, token string) error {
	server, err := tmux.New(tmux.Options{Dir: opts.TmuxDir, NoSystemd: opts.NoSystemd, Without: opts.Config.Withheld(),
		HistoryLimit: opts.Config.Terminal.HistoryLimit})
	if err != nil {
		return err
	}
	executable := opts.Executable
	if executable == "" {
		if executable, err = os.Executable(); err != nil {
			return fmt.Errorf("daemon: %w", err)
		}
	}
	draftKey, err := appdir.DraftKey(d.dataDir)
	if err != nil {
		return err
	}
	d.supervisor, err = supervisor.New(supervisor.Config{
		Store: d.store, Tmux: server, DataDir: d.dataDir, Resolve: opts.Config.Resolve, Shell: opts.Config.ShellSpec,
		NormalScreen: opts.Config.Terminal.AgentScreen == config.AgentScreenNormal,
		Executable:   executable, SessionPath: opts.SessionPath, HostStopping: opts.HostStopping,
		// Agents report on this computer, whatever address of the network the daemon serves too.
		Addr: localAddr(d.listeners), DraftKey: draftKey,
		// What an agent's own calls of this program need to find the daemon. No token.
		Env:       map[string]string{appdir.DataEnv: d.dataDir, "SESSIONBAY_BIN": executable},
		Questions: d.asked.waits,
		Login:     opts.Login,
	})
	if err != nil {
		return err
	}
	d.supervisor.WithBuiltinCommands(filepath.Join(d.dataDir, "builtin-commands.json")).
		WithContextLimits(filepath.Join(d.dataDir, "context-limits.json"))
	d.recovery, err = recovery.New(recovery.Config{
		Store: d.store, Supervisor: d.supervisor, Boot: opts.Boot,
		Default: opts.Config.Recovery.Default, Helpers: opts.Config.Recovery.Helpers,
		Prompt:        opts.Config.Recovery.Prompt,
		ActionDefault: opts.Config.ActionDefault,
	})
	if err != nil {
		return err
	}
	if d.bell, err = notifier.NewInApp(0, d.store); err != nil {
		return err
	}
	if d.switches, err = notifier.NewSwitches(d.store); err != nil {
		return err
	}
	d.mail = mail.New(mail.Config{
		Store: d.store, Deliver: d.supervisor.Deliver, Ended: d.supervisor.AgentEnded, Alert: d.undelivered(opts.Config.Alerts.Browser),
	})
	d.claudes = &claudes{configDir: d.supervisor.ConfigDir, read: harness.ClaudeNow}
	d.background = newBackground(d.supervisor.LeftRunning, d.claudes.of)
	d.watcher = watcher.New(watcher.Config{Markers: marker.Dir(d.dataDir), Screen: d.screenBehind, Process: d.claudes.of, Background: d.background.of})
	d.activity = newActivities(d.supervisor.ConfigDir, d.supervisor.TranscriptPath)
	d.activity.claudeNow = d.claudes.in
	d.wake = newWaker(marker.Dir(d.dataDir), d.supervisor.ExitFolder())
	record, err := remote.Load(d.dataDir)
	if err != nil {
		log.Printf("daemon: %v: its address is not used", err)
	}
	transports, push, err := d.alerts(opts.Config, record)
	if err != nil {
		return err
	}
	d.notifier = notifier.New(notifier.Config{
		Transports: transports, StatePath: filepath.Join(d.dataDir, "attention.json"), Switches: d.switches,
	})
	if d.pulls, err = d.pullRequests(); err != nil {
		return err
	}
	d.groupBy, d.pattern = opts.Config.GroupBy, opts.Config.TicketPattern
	tickets, err := d.tasks(opts)
	if err != nil {
		return err
	}
	// Before any of the caches runs: a login that one of them found refused is not sent by the next.
	refused := jira.Share(d.jira)
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("daemon: %w", err)
	}
	_, port, err := net.SplitHostPort(d.Addr())
	if err != nil {
		return fmt.Errorf("daemon: %w", err)
	}
	browserHost, err := appdir.BrowserHost(d.dataDir)
	if err != nil {
		return err
	}
	serverID, err := appdir.ServerID(d.dataDir)
	if err != nil {
		return err
	}
	alerts := &servers.Alerts{Notify: d.notifier.ObserveServer, Mark: d.store.MarkBell, Wants: d.switches.Wants}
	if opts.Config.Alerts.Browser {
		alerts.Bell = d.bell
	}
	d.servers, err = servers.New(servers.Config{Ledger: d.store, SelfID: serverID, DataDir: d.dataDir, Transport: d.toServer, Alerts: alerts})
	if err != nil {
		return err
	}
	self, look := ownService(runtime.GOOS, opts.Service, d.dataDir)
	setup, err := d.hookSetup(home, opts.Config, opts.Config.Withheld())
	if err != nil {
		return err
	}
	agents := d.agentConfig(home, opts.Config, setup, opts.Config.Withheld())
	var tunnel *cloudflared.Service
	if opts.Cloudflared != nil {
		tunnel = opts.Tunnel(remote.TunnelDir(d.dataDir))
	}
	var updates api.Updates
	if d.updates != nil {
		updates = d.updates
	}
	editorFactory := editorSetup(runtime.GOOS, runtime.GOARCH, os.Getuid(), opts.Service, home, d.dataDir)
	if editorFactory != nil {
		if recovered, err := editorFactory(io.Discard).Recover(context.Background()); err != nil {
			log.Printf("editor update recovery: %v", err)
		} else if recovered {
			log.Print("editor update was interrupted: restored the previous version")
		}
		d.editorReleases = editor.NewReleases(editorFactory(io.Discard), opts.Config.Updates.Check)
	}
	d.api, err = api.New(api.Config{
		Token: token, DraftKey: draftKey, Config: opts.Config, Store: d.store, Supervisor: api.FromSupervisor(d.supervisor), Recovery: d.recovery,
		Waits: d.notifier.Waits, Paused: d.notifier.Paused, Activity: d.activity.now, ActivityHeld: d.activity.heldNow, LeftRunning: d.activity.leftNow, Bell: d.bell, AlertSwitches: d.switches, Tell: d.tell(opts.Config.Alerts.Browser), Home: home, Hooks: hookStatus(setup.Files),
		HookSetup: setup, AgentConfig: agents, Listen: d.Addr(), WaitsFor: d.WaitsFor, ListenBy: opts.AddrBy, CanListen: func(addr string) error { return canListen(d.Addr(), addr) },
		AgentSkill: &agentskill.Setup{Files: agentskill.DefaultFiles(home, d.supervisor.Getenv), Found: setup.Found},
		Version:    opts.Version, Commit: opts.Commit, Port: port, BrowserHost: browserHost, Remote: record, Tailscale: opts.Tailscale, Cloudflared: opts.Cloudflared, Tunnel: tunnel, DataDir: d.dataDir, Pages: webui.Handler(),
		Push: push, Photos: photos.New(d.photoDir()), Tickets: tickets, Pulls: d.pulls,
		ConfigPath: opts.ConfigPath, ConfigNamed: opts.ConfigNamed, Service: self, ServiceLook: look,
		Editor: editorFactory, EditorReleases: d.editorReleases, TaskEngine: taskEngine(opts.Tasks, os.Getuid(), d.supervisor.Program),
		ServerID: serverID, ServerName: hostName(), Servers: d.servers,
		Mail: d.mail, Programs: d.supervisor.Program, AgentVersion: d.supervisor.ProgramVersion, JiraTransport: opts.JiraTransport, JiraRefusals: refused, Updates: updates,
	})
	return err
}

// toServer is the way to another SessionBay.
func (d *Daemon) toServer(row store.Server) (servers.Transport, error) {
	program, err := exec.LookPath("ssh")
	if err != nil {
		return nil, errors.New("the program ssh is not found")
	}
	out := servers.SSH{Program: program, Address: row.Address}
	if row.Credential == store.CredentialOwnKey {
		out.KeyFile = servers.KeyFile(d.dataDir, row.Key)
	}
	return out, nil
}

// hostName is this machine's, without its domain.
func hostName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	name, _, _ = strings.Cut(name, ".")
	return name
}

// ownService is what restarts the daemon, nil without a way to run commands, and the command with which
// the user looks at one that does not come back.
func ownService(goos string, run service.Runner, dataDir string) (api.Service, string) {
	self, look := service.Self{Manager: service.Manager{Run: run}, PID: os.Getpid()}, "systemctl --user status sessionbay"
	if goos == "darwin" {
		self.Launchd = &service.Launchd{Run: run, UID: os.Getuid()}
		look = "tail -n 50 '" + filepath.Join(dataDir, appdir.LogFile) + "'"
	}
	if run == nil {
		return nil, look
	}
	return self, look
}

// The publisher is fixed for production builds. Browser fixtures build against a local TLS origin.
var editorPublisher = editor.Downloads

// editorSetup is VS Code of this user, nil where it cannot be installed.
func editorSetup(goos, arch string, uid int, run service.Runner, home, dataDir string) func(io.Writer) *editor.Editor {
	if !editor.Supported(goos, arch) || run == nil || uid == 0 {
		return nil
	}
	return func(out io.Writer) *editor.Editor {
		return &editor.Editor{
			Home: home, DataDir: dataDir, RuntimeDir: os.Getenv("XDG_RUNTIME_DIR"), OS: goos, Arch: arch, UID: uid,
			Env: service.UserEnv(home, os.Getenv), Run: run, Out: out,
			Pin: editor.Pinned, Downloads: editorPublisher, Client: http.DefaultClient,
		}
	}
}

// screenTimeout bounds one look at a screen, which the whole view waits for.
const screenTimeout = 2 * time.Second

// screenBehind is what holds the agent of a session that is said to wait at a dialog.
func (d *Daemon) screenBehind(sessionID, conversation string) harness.Held {
	ctx, cancel := context.WithTimeout(context.Background(), screenTimeout)
	defer cancel()
	held, err := d.supervisor.DialogScreen(ctx, sessionID, conversation)
	if err != nil {
		return harness.HeldUnknown
	}
	return held
}

// hookSetup installs the agents' hooks when the user asks for it on a page. It looks for the
// agents as a session does.
func (d *Daemon) hookSetup(home string, c *config.Config, without []string) (*hooks.Setup, error) {
	program, err := hooks.Program(home)
	if err != nil {
		return nil, fmt.Errorf("daemon: %w", err)
	}
	env := environWithout(without)
	return &hooks.Setup{
		Files: hooks.DefaultFiles(home, d.supervisor.Getenv), Program: program,
		Found: func(h store.Harness) bool {
			return slices.ContainsFunc(c.Programs(h), func(name string) bool { _, err := d.supervisor.Program(name); return err == nil })
		},
		Codex: func() (hooks.Codex, error) {
			return hooks.CodexAmong(c.Programs(store.HarnessCodex), d.supervisor.Program, env)
		},
	}, nil
}

func environWithout(names []string) []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

// agentConfig looks after the agents' own configuration, of the agents that the hooks are for.
func (d *Daemon) agentConfig(home string, c *config.Config, setup *hooks.Setup, without []string) *agentconf.Service {
	return &agentconf.Service{
		Files: setup.Files, ClaudeState: agentconf.ClaudeStatePath(home, d.supervisor.Getenv), Found: setup.Found, Codex: setup.Codex,
		Claude: func() (agentconf.Claude, error) {
			program, err := hooks.ProgramAmong("claude", c.Programs(store.HarnessClaude), d.supervisor.Program)
			return agentconf.Claude{Program: program, Env: environWithout(without)}, err
		},
		Models: d.catalogOf(c),
	}
}

// catalogOf has the models of an agent's global settings: those of the first configured agent of
// that kind that runs with its maker's own provider.
func (d *Daemon) catalogOf(c *config.Config) agentconf.Catalog {
	return func(ctx context.Context, h store.Harness) ([]harness.Model, error) {
		i := slices.IndexFunc(c.Agents, func(a config.Agent) bool { return a.Harness == h && a.BaseURL == "" })
		if i < 0 {
			return nil, errors.New("daemon: no such agent is configured")
		}
		return d.supervisor.AgentModels(ctx, c.Agents[i].Name)
	}
}

// hookStatus says of each agent whether the app's hooks are installed. It only reads.
func hookStatus(files []hooks.File) func() map[string]bool {
	return func() map[string]bool {
		out := map[string]bool{}
		for _, file := range files {
			installed, err := hooks.Installed(file)
			out[string(file.Harness)] = installed && err == nil
		}
		return out
	}
}

type noter interface{ Note(context.Context) error }

type reconciler interface{ Reconcile(context.Context) error }

// catchUp saves what a reboot closed and then brings the ledger up to date. In the other
// order the sessions would already be marked as ended when recovery looks for them.
func catchUp(ctx context.Context, note noter, sessions reconciler) error {
	if err := note.Note(ctx); err != nil {
		return fmt.Errorf("daemon: the list of what the reboot closed would be lost: %w", err)
	}
	if err := guard.Do("reconcile", func() error { return sessions.Reconcile(ctx) }); err != nil {
		log.Printf("reconcile: %v", err)
	}
	return nil
}

// checkAddr refuses a name, which can come to stand for anything, and an address without a host.
func checkAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host != "localhost" && net.ParseIP(host) == nil {
		return ErrAddress
	}
	return nil
}

// Close gives back the addresses and the ledger.
func (d *Daemon) Close() error {
	var errs []error
	for _, listener := range d.listeners {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, err)
		}
	}
	if d.wake != nil {
		errs = append(errs, d.wake.close())
	}
	return errors.Join(append(errs, d.store.Close())...)
}
