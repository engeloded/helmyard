package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/install"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// maxPromptFile bounds a prompt that is read from a file; the API takes no more.
const maxPromptFile = 1 << 20

var (
	errUsage     = errors.New("wrong usage")
	errNoSession = errors.New("not in a session: name one with --session")
	errTimeout   = errors.New("it did not happen in time")
)

// call is one of the commands that talk to the daemon.
type call struct {
	flags  *flag.FlagSet
	json   *bool
	stdout io.Writer
	args   []string // what is no flag
	tail   []string // what follows --
}

// sessionCommand parses the flags, which may stand before and after the other arguments,
// and turns what the command returns into an exit code.
func sessionCommand(name string, setup func(*flag.FlagSet), do func(c *call) error) func([]string, io.Writer, io.Writer) int {
	return func(args []string, stdout, stderr io.Writer) int {
		c := &call{flags: flag.NewFlagSet(name, flag.ContinueOnError), stdout: stdout}
		var mistake bytes.Buffer // the flags are explained after a mistake, and help says them in its own way
		c.flags.SetOutput(&mistake)
		c.json = c.flags.Bool("json", false, "print the answer as JSON")
		if setup != nil {
			setup(c.flags)
		}
		if help := helpOf[name]; help != nil {
			c.flags.Usage = func() {} // the usage follows a mistake, and help is asked for
		}
		if i := slices.Index(args, "--"); i >= 0 {
			args, c.tail = args[:i], args[i+1:]
		}
		for {
			err := c.flags.Parse(args)
			if errors.Is(err, flag.ErrHelp) {
				helpOn(name, stdout, c.flags)
				return exitOK
			}
			if err != nil {
				fmt.Fprint(stderr, mistake.String(), usageText)
				return exitUsage
			}
			if c.flags.NArg() == 0 {
				break
			}
			c.args, args = append(c.args, c.flags.Arg(0)), c.flags.Args()[1:]
		}
		err := do(c)
		switch {
		case err == nil:
			return exitOK
		case errors.Is(err, errUsage):
			fmt.Fprint(stderr, usageText)
			return exitUsage
		case errors.Is(err, errNoSession):
			fmt.Fprintln(stderr, "sessionbay:", err)
			return exitUsage
		case errors.Is(err, client.ErrNoDaemon):
			fmt.Fprintln(stderr, "sessionbay:", withStart(err))
			return exitNoDaemon
		case errors.Is(err, errTimeout):
			fmt.Fprintln(stderr, "sessionbay:", err)
			return exitTimeout
		}
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
}

// withStart names the service's own command in an error of a daemon that does not run, where there is a
// service.
func withStart(err error) string {
	home, _ := os.UserHomeDir() // without one there is no service
	if start := install.StartCommand(goos, home); start != "" && errors.Is(err, client.ErrNoDaemon) {
		return strings.ReplaceAll(err.Error(), client.ErrNoDaemon.Error(), "no daemon is running. To start it:\n  "+start)
	}
	return err.Error()
}

// ask calls the daemon and returns its answer.
func ask(method, path string, in any) (json.RawMessage, error) {
	daemon, err := toDaemon()
	if err != nil {
		return nil, err
	}
	return daemon.Do(context.Background(), method, path, in)
}

// do calls the daemon. into takes the answer; with --json it is printed as it came.
func (c *call) do(method, path string, in, into any) error {
	raw, err := c.ask(method, path, in, into)
	if err != nil {
		return err
	}
	return c.printJSON(raw)
}

// ask is do without printing.
func (c *call) ask(method, path string, in, into any) (json.RawMessage, error) {
	raw, err := ask(method, path, in)
	if err != nil {
		return nil, err
	}
	return raw, json.Unmarshal(raw, into)
}

// printJSON prints the answer when --json asks for it, and then nothing else.
func (c *call) printJSON(raw json.RawMessage) error {
	if !*c.json {
		return nil
	}
	_, err := c.stdout.Write(withoutTicketTitles(raw))
	c.stdout = io.Discard
	return err
}

// withoutTicketTitles gives each group of a ticket or epic its key for a title. Other
// people write the titles, and agents call this program.
func withoutTicketTitles(raw []byte) []byte {
	var answer map[string]json.RawMessage
	var groups map[string]map[string]any
	if json.Unmarshal(raw, &answer) != nil || json.Unmarshal(answer["groups"], &groups) != nil {
		return raw
	}
	for _, group := range groups {
		if key, ok := group["ticket_key"]; ok {
			group["title"] = key
		}
	}
	cleaned, err := json.Marshal(groups)
	if err != nil {
		return raw
	}
	answer["groups"] = cleaned
	out, err := json.Marshal(answer)
	if err != nil {
		return raw
	}
	return append(out, '\n')
}

// answer is what the calls about one session get.
type answer struct {
	Session        api.Session `json:"session"`
	AttachCommand  string      `json:"attach_command"`
	AlreadyRunning bool        `json:"already_running"`
	Outcome        string      `json:"outcome"`
	Reason         string      `json:"reason"`
}

func sessionPath(id string, more ...string) string {
	return "/api/sessions/" + url.PathEscape(id) + strings.Join(more, "")
}

func own() (string, error) {
	if id := os.Getenv(tmux.SessionEnv); id != "" {
		return id, nil
	}
	return "", errNoSession
}

func (c *call) one() (string, error) {
	if len(c.args) != 1 || len(c.tail) > 0 || c.args[0] == "" {
		return "", errUsage
	}
	return c.args[0], nil
}

func listCommand() func([]string, io.Writer, io.Writer) int {
	var all *bool
	return sessionCommand("list", func(f *flag.FlagSet) { all = f.Bool("all", false, "also the ended ones") }, func(c *call) error {
		if len(c.args)+len(c.tail) > 0 {
			return errUsage
		}
		var got struct {
			Items []api.Session `json:"items"`
			Total int           `json:"total"`
		}
		path := "/api/sessions?limit=500"
		if *all {
			path += "&include_dead=true"
		}
		if err := c.do("GET", path, nil, &got); err != nil {
			return err
		}
		table := tabwriter.NewWriter(c.stdout, 0, 8, 2, ' ', 0)
		fmt.Fprintln(table, "ID\tSTATE\tAGENT\tGROUP\tNAME")
		for _, s := range got.Items {
			fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", s.ID, stateOf(s), s.Agent, s.GroupKey, s.Name)
		}
		if got.Total > len(got.Items) {
			fmt.Fprintf(table, "and %d older ones\n", got.Total-len(got.Items))
		}
		return table.Flush()
	})
}

func stateOf(s api.Session) string {
	if s.AgentExited {
		return "exited"
	}
	return string(s.State)
}

func showCommand() func([]string, io.Writer, io.Writer) int {
	return sessionCommand("show", nil, func(c *call) error {
		id, err := c.one()
		if len(c.args)+len(c.tail) == 0 {
			id, err = own()
		}
		if err != nil {
			return err
		}
		var got answer
		if err := c.do("GET", sessionPath(id), nil, &got); err != nil {
			return err
		}
		s := got.Session
		table := tabwriter.NewWriter(c.stdout, 0, 8, 2, ' ', 0)
		for _, line := range [][2]string{
			{"id", s.ID}, {"name", s.Name}, {"state", stateOf(s)}, {"agent", s.Agent}, {"model", s.Model}, {"effort", s.Effort},
			{"permissions", string(s.PermissionMode)}, {"folder", s.Cwd}, {"ticket", s.TicketKey}, {"group", s.GroupKey},
			{"parent", s.ParentID}, {"recovery", string(s.Recovery)}, {"temporary", yes(s.Temporary)}, {"conversation", s.SessionID}, {"attach", s.AttachCommand},
		} {
			if line[1] != "" {
				fmt.Fprintf(table, "%s:\t%s\n", line[0], line[1])
			}
		}
		return table.Flush()
	})
}

// yes says that a thing holds, and nothing where it does not.
func yes(on bool) string {
	if on {
		return "yes"
	}
	return ""
}

func stopCommand() func([]string, io.Writer, io.Writer) int {
	return sessionCommand("stop", nil, func(c *call) error {
		id, err := c.one()
		if err != nil {
			return err
		}
		var got answer
		if err := c.do("POST", sessionPath(id, "/kill"), nil, &got); err != nil {
			return err
		}
		if got.Outcome != "completed" {
			fmt.Fprintf(c.stdout, "stopping, not done yet: %s\n", got.Reason)
			return nil
		}
		fmt.Fprintln(c.stdout, "stopped")
		return nil
	})
}

func launchCommand() func([]string, io.Writer, io.Writer) int {
	var agent, model, effort, permissions, cwd, label, ticket, action, group, recovery, promptFile *string
	var noParent, shell, temporary *bool
	return sessionCommand("launch", func(f *flag.FlagSet) {
		shell = f.Bool("shell", false, "only a shell, without an agent")
		agent = f.String("agent", "", "`NAME` of a configured agent, listed below; by default that of the configuration")
		model = f.String("model", "", "`MODEL` of the agent, listed below; by default the agent's own")
		effort = f.String("effort", "", effortHelp)
		permissions = f.String("permissions", "", "permission `MODE`: "+permissionHelp+"; by default that of the parent session or of the configuration")
		cwd = f.String("cwd", "", "`DIR` to run in; by default the current one")
		label = f.String("label", "", "`NAME` of the session")
		ticket = f.String("ticket", "", "`KEY` of the ticket it is for")
		action = f.String("action", "", "`NAME` of a configured action, for its agent and what a reboot does; its prompt is not sent")
		group = f.String("group", "", "`GROUP` to put it in")
		recovery = f.String("recovery", "", "`HOW` it comes back after a reboot: resume, continue, ask or off; by default that of the configuration")
		promptFile = f.String("prompt-file", "", "read the prompt from `FILE`, instead of after --")
		temporary = f.Bool("temporary", false, "stop it once its work is finished and it was idle for 10 minutes; it stays in the history and can be resumed")
		noParent = f.Bool("no-parent", false, "do not make it a helper of this session")
	}, func(c *call) error {
		if len(c.args) > 0 || *promptFile != "" && len(c.tail) > 0 {
			return errUsage
		}
		if *shell && (*agent != "" || *model != "" || *effort != "" || *action != "" || *permissions != "" || *promptFile != "" || *temporary || len(c.tail) > 0) {
			return errUsage
		}
		prompt := strings.Join(c.tail, " ")
		if *promptFile != "" {
			var err error
			if prompt, err = readPrompt(*promptFile); err != nil {
				return err
			}
		}
		folder := *cwd
		if folder == "" {
			folder = "."
		}
		folder, err := filepath.Abs(folder)
		if err != nil {
			return err
		}
		body := map[string]any{
			"agent": *agent, "model": *model, "permission_mode": *permissions, "cwd": folder, "label": *label,
			"ticket_key": *ticket, "recovery": *recovery, "prompt": prompt,
		}
		for key, value := range map[string]any{"effort": *effort, "action": *action, "group": *group, "shell": *shell, "temporary": *temporary} {
			if value != "" && value != false {
				body[key] = value
			}
		}
		if id := os.Getenv(tmux.SessionEnv); id != "" && !*noParent {
			body["parent_id"] = id
		}
		var got answer
		if err := c.do("POST", "/api/sessions", body, &got); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "%s\n%s\n", got.Session.ID, got.AttachCommand)
		return nil
	})
}

func readPrompt(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxPromptFile+1))
	if err == nil && len(raw) > maxPromptFile {
		err = fmt.Errorf("%s is larger than %d bytes", path, maxPromptFile)
	}
	return string(raw), err
}

// setCommand changes one thing of the calling session, or of the one --session names.
func setCommand(name string, values []string, body func(value string) map[string]string, say func(api.Session) string) func([]string, io.Writer, io.Writer) int {
	var session *string
	return sessionCommand(name, func(f *flag.FlagSet) { session = f.String("session", "", "another session's id") }, func(c *call) error {
		if len(c.args) != 1 || len(c.tail) > 0 || values != nil && !slices.Contains(values, c.args[0]) {
			return errUsage
		}
		id := *session
		if id == "" {
			var err error
			if id, err = own(); err != nil {
				return err
			}
		}
		var got answer
		if err := c.do("PATCH", sessionPath(id), body(c.args[0]), &got); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, say(got.Session))
		return nil
	})
}

func groupCommand() func([]string, io.Writer, io.Writer) int {
	// The group that results is said: a session that has a ticket stays with it.
	return setCommand("group", nil, func(v string) map[string]string { return map[string]string{"group": v} },
		func(s api.Session) string { return "group: " + s.GroupKey })
}

func labelCommand() func([]string, io.Writer, io.Writer) int {
	return setCommand("label", nil, func(v string) map[string]string { return map[string]string{"label": v} },
		func(s api.Session) string { return "name: " + s.Name })
}

func recoveryCommand() func([]string, io.Writer, io.Writer) int {
	return setCommand("recovery", []string{"resume", "continue", "ask", "off", "default"}, func(v string) map[string]string {
		if v == "default" {
			v = ""
		}
		return map[string]string{"recovery": v}
	}, func(s api.Session) string {
		if s.Recovery == "" {
			return "recovery: default"
		}
		return "recovery: " + string(s.Recovery)
	})
}

// keepCommand makes a temporary session a normal one: the calling one, or the one --session names.
func keepCommand() func([]string, io.Writer, io.Writer) int {
	var session *string
	return sessionCommand("keep", func(f *flag.FlagSet) { session = f.String("session", "", "another session's id") }, func(c *call) error {
		if len(c.args)+len(c.tail) > 0 {
			return errUsage
		}
		id := *session
		if id == "" {
			var err error
			if id, err = own(); err != nil {
				return err
			}
		}
		var got answer
		if err := c.do("PATCH", sessionPath(id), map[string]bool{"temporary": false}, &got); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "kept: it is not stopped by itself")
		return nil
	})
}
