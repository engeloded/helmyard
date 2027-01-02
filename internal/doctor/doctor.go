// Package doctor finds what is wrong with an installation and names the command that fixes
// it. What depends on the daemon's environment (agents, keys, tickets) the daemon is asked for.
//
// It reads no environment: folders, variables and the way to run commands are the caller's.
// No check holds a secret, the value of a variable or what an agent wrote, except the screen
// of an agent that waits for the user, which is shown to them without its keys and not kept.
package doctor

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/engeloded/sessionbay/internal/config"
)

// Level is how a check came out.
type Level string

// The levels.
const (
	OK   Level = "ok"
	Warn Level = "warning"
	Fail Level = "failure"
)

// Check is one line of the report.
type Check struct {
	Area    string `json:"area"`
	Level   Level  `json:"level"`
	Message string `json:"message"`
	// Fix is the command, or else the step, that mends it.
	Fix string `json:"fix,omitempty"`
}

// String is the check as one line.
func (c Check) String() string {
	line := fmt.Sprintf("%-7s  %s: %s", c.Level, c.Area, c.Message)
	if c.Fix != "" {
		line += " (fix: " + c.Fix + ")"
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(line, "\n", " ")), " ")
}

// API calls a running daemon.
type API interface {
	Do(ctx context.Context, method, path string, in any) (json.RawMessage, error)
}

// Options is what one run needs.
type Options struct {
	// API is nil when no daemon runs.
	API API
	// Config is nil when the file is refused; ConfigError then says why.
	Config      *config.Config
	ConfigError error
	// Host is nil to leave out what is checked on this machine.
	Host *Host
	// Environ is the calling terminal's, as os.Environ gives it. Only names are used.
	Environ []string
	// NoAgents leaves out the runs of agents, and Agent picks one.
	NoAgents bool
	Agent    string
	// FreshLogin sends a login to Jira that it refused before, which is not done otherwise.
	FreshLogin bool
	// Confirm asks whether the agents may be run, which costs tokens.
	Confirm func(context.Context) (bool, error)
	// Cwd is the folder the agents are run in.
	Cwd    string
	Timing Timing
	// Emit is told each check as soon as it is made.
	Emit func(Check)
	// Progress takes what is not a check: what is about to happen and what an agent waits for.
	Progress io.Writer
}

type run struct {
	o      Options
	checks []Check
}

func (r *run) add(checks ...Check) {
	for _, c := range checks {
		r.checks = append(r.checks, c)
		if r.o.Emit != nil {
			r.o.Emit(c)
		}
	}
}

func (r *run) say(format string, args ...any) { fmt.Fprintf(r.o.Progress, format+"\n", args...) }

// Run makes all checks.
func Run(ctx context.Context, o Options) []Check {
	if o.Progress == nil {
		o.Progress = io.Discard
	}
	r := &run{o: o}
	if o.ConfigError != nil {
		r.add(Check{"configuration", Fail, o.ConfigError.Error(), "sessionbay config check"})
	}
	if o.Config != nil && o.Config.OldTasksWarning != "" {
		r.add(Check{"tickets", Warn, o.Config.OldTasksWarning, "give each project its own tickets, then sessionbay config check"})
	}
	running, problem := r.daemon(ctx)
	if o.Host != nil {
		r.add(o.Host.Checks(ctx, running)...)
	}
	if running == nil {
		r.add(Check{"daemon", Fail, cmp.Or(problem, "no daemon is running") + "; " + r.unchecked(),
			r.o.Host.start() + ", or sessionbay serve"})
		return r.checks
	}
	var told Diagnostics
	if err := r.call(ctx, http.MethodGet, "/api/diagnostics", nil, &told); err != nil {
		r.add(Check{"daemon", Fail, err.Error() + "; " + r.unchecked(), r.o.Host.restart()})
		return r.checks
	}
	r.add(Check{Area: "daemon", Level: OK, Message: "runs, version " + running.Version})
	r.waits(told.WaitsFor)
	r.environment(told.Env)
	r.remote(ctx)
	if o.Config != nil {
		r.tasks(ctx)
	}
	r.unusedDefault(told.DefaultMissing)
	r.versions(told.Versions)
	r.agents(ctx, told.Agents)
	return r.checks
}

// waits says that the address to listen at is not there.
func (r *run) waits(address string) {
	if address != "" {
		r.add(Check{"network", Warn, "SessionBay waits for " + address + ", an address that this machine does not have now. Until then it is reached directly only from this machine",
			"bring the address up, such as by starting its VPN, or choose another: sessionbay network"})
	}
}

// hasJira says that some project has its tickets in Jira. Without, Jira is not named.
func (r *run) hasJira() bool {
	if r.o.Config == nil {
		return false
	}
	for _, p := range r.o.Config.Projects {
		if p.Tasks.Mode == config.TasksJira {
			return true
		}
	}
	return false
}

func (r *run) unchecked() string {
	if r.hasJira() {
		return "agents, keys and Jira were not checked"
	}
	return "agents and keys were not checked"
}

// daemon asks the daemon who it is. Without an answer there is why.
func (r *run) daemon(ctx context.Context) (*Running, string) {
	if r.o.API == nil {
		return nil, ""
	}
	running := &Running{}
	if err := r.call(ctx, http.MethodGet, "/api/healthz", nil, running); err != nil {
		return nil, err.Error()
	}
	return running, ""
}

func (r *run) call(ctx context.Context, method, path string, in, into any) error {
	raw, err := r.o.API.Do(ctx, method, path, in)
	if err != nil {
		return err
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(raw, into)
}
