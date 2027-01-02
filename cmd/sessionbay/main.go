// Command sessionbay starts, watches and recovers AI coding sessions on this machine.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/loginshell"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/servers"
)

// Exit codes. Scripts tell them apart. "serve" has its own for what a restart does not mend: see
// service.ExitRefused.
const (
	exitOK       = 0
	exitFailed   = 1
	exitUsage    = 2 // wrong usage, or a configuration that is refused
	exitNoDaemon = 3 // no daemon to talk to
	exitTimeout  = 4 // what was waited for did not happen in time
	exitNotOpen  = 5 // it is installed, but not at the address of --listen: install.sh knows it too
	exitNoExec   = 126
)

// remoteUsage is also the help of "sessionbay remote".
const remoteUsage = `  sessionbay remote                          set up an https address for your other devices, through
                                             Tailscale, Cloudflare or your own proxy; asks, in a terminal
  sessionbay remote status                   what is set up, and whether it is in force
  sessionbay remote qr [ADDRESS]             a QR code and a code that log one more device in
  sessionbay remote off [--yes]              remove the address that was set up, after asking
  sessionbay remote devices [remove ID]      the logged-in browsers; remove logs one out, and ends its alerts
`

const usageText = `usage:
  sessionbay install                         install for this user, or upgrade
      [--hooks|--no-hooks] [--vscode|--no-vscode] [--accept-vscode-license] [--browser|--no-browser]
      [--no-service|--service] [--no-login] [--dry-run] [--other-home]
      [--listen ADDRESS [--public]]          open it to the network at once, over plain HTTP: whoever can read
                                             the traffic can run programs as you
  sessionbay update [--check] [--yes]        to the newest release, after asking; --check only looks
  sessionbay uninstall [--stop-sessions] [--purge] [--other-home]
                                             --other-home, here and for install: also when the data folder
                                             belongs to a SessionBay in another home
  sessionbay version
  sessionbay help                            this text; --help after a command for sessions shows that one
  sessionbay doctor [--yes|--no-agents] [--agent NAME] [--json]   what is wrong, and the fix
  sessionbay serve [--addr 127.0.0.1:7171]   run the daemon; listen in the configuration sets the address too
  sessionbay config check                    check the configuration file
  sessionbay hooks install|approve|uninstall|status   the agents' hooks; --dry-run shows the changes.
                                             approve has Codex approve these hooks, and no others
      [--claude-settings FILE] [--codex-hooks FILE]
  sessionbay skill install|uninstall|status [claude] [codex] [--dry-run]
                                             an optional skill that tells the agents how to use this command.
                                             It takes some tokens of every session of theirs
  sessionbay editor install|uninstall|status VS Code in the browser [--accept-vscode-license]
  sessionbay browser setup                   install Chromium and offer optional GPU setup
  sessionbay login                           a code and links that log a browser in
  sessionbay network                         how to open SessionBay from another computer: directly at one address
                                             of this machine, over plain HTTP, or through SSH
      [--listen ADDRESS [--public]]          does it without asking; --public is for an address that may be
                                             reached from the internet, and 127.0.0.1 closes the network again
  sessionbay network tunnel                  a script for your own computer that keeps an SSH tunnel open;
                                             sessionbay network shows how to run it
  sessionbay logout                          log every browser out
` + remoteUsage + `  sessionbay notify test                     send a test message through ntfy
  sessionbay list [--all]                    the sessions
  sessionbay show [ID]                       one session, by default the calling one
  sessionbay launch [--agent NAME] [--model M] [--effort E] [--permissions ask|accept_edits|plan|auto|yolo]
      [--cwd DIR] [--label L] [--ticket KEY] [--action NAME] [--group G] [--recovery R] [--no-parent]
      [--temporary] [--prompt-file F] [-- PROMPT]
                                             launch --help lists the agents' models and efforts;
                                             --temporary stops it once its work is finished
  sessionbay launch --shell [--cwd DIR] [--label L] [--ticket KEY] [--group G] [--recovery R] [--no-parent]
                                             a session that is only a shell
  sessionbay stop ID
  sessionbay resume ID [--model M] [--effort E]
                                             a session goes on with what it had, or with these
  sessionbay resume [--agent NAME] [--search WORDS] [--model M] [--effort E] [--permissions P]
                                             choose one of an agent's past conversations on this machine,
                                             also one that SessionBay never started; without a terminal it
                                             only lists them
  sessionbay resume --agent NAME ID [--model M] [--effort E] [--permissions P]
                                             goes on with the conversation of that id
  sessionbay group NAME | label NAME | recovery resume|continue|ask|off|default
      [--session ID]                         of the calling session, or of that one
  sessionbay keep [--session ID]               do not stop a --temporary session by itself
  sessionbay events [--after ID] [--session ID] [--group KEY] [--kind K,...] [--follow]
                                             what happened: started, finished (its turn), needs_you,
                                             crashed, stopped, recovered; a line each, the id first
  sessionbay wait ID | --group KEY [--for K,...] [--after ID] [--timeout 30m]
                                             until a session finished, needs you, crashed or stopped;
                                             exit code 4 when that did not happen in time
  sessionbay progress [--session ID | --group KEY] [--title T] [--step S]... [--current N]
      [--status S] [--blocker B] [--link LABEL=URL]... [--clear]
                                             report how far the work is; what is not given stays, and
                                             alone it shows the report
  sessionbay send ID FILE [--wait 30m | --async] [--expires 24h] [--id ID]
                                             a message to a session; FILE can be -. It is typed once the
                                             session is idle. Prints its id, or waits for the result.
  sessionbay message status ID | wait ID [--timeout 10m] | cancel ID | list [--session ID]
                                             "delivered" means that the session started a turn on it, not
                                             that the work is done. After "unclear", look before you resend.
  sessionbay servers [list]                  the other SessionBays that this one reaches
  sessionbay servers add ADDRESS [--name N] [--use-my-ssh]
                                             ADDRESS is what you give to ssh: my-server, me@my-server, or
                                             ssh://me@my-server:2222 for another port. It shows what it
                                             would change there and asks first; --use-my-ssh changes nothing
                                             there, and needs an SSH setup that works without typing
  sessionbay servers remove NAME
  sessionbay peers [list] | remove NAME      the other SessionBays that may use this one
  sessionbay bridge [--peer NAME]            what another SessionBay starts here over SSH; not for typing
  login, logout, remote and the session commands take --json.
`

// tasksUsage is shown before tasksUsageBefore, and only while the ticket board is on.
const (
	tasksUsage = `  sessionbay tasks install|uninstall|status  the ticket engine (experimental); --mcp adds its MCP server,
                                           from the network
  sessionbay taskctl ...                     tickets (experimental): taskctl --help
`
	tasksUsageBefore = "  sessionbay login "
)

func usage() string {
	if tasksOn() != nil {
		return usageText
	}
	return strings.Replace(usageText, tasksUsageBefore, tasksUsage+tasksUsageBefore, 1)
}

var commands = map[string]func(args []string, stdout, stderr io.Writer) int{
	"install":   installCommand,
	"uninstall": uninstallCommand,
	"update":    updateCommand,
	"doctor":    doctorCommand,
	"version":   versionCommand,

	"serve":            serve,
	"bridge":           bridgeCommand,
	"servers":          serversCommand(),
	"peers":            peersCommand(),
	"config":           configCommand,
	"hooks":            hooksCommand,
	"skill":            skillCommand,
	"editor":           editorCommand,
	"browser":          browserCommand,
	"tasks":            tasksCommand,
	"login":            loginCommand(),
	networkCommandName: networkCommand,
	"logout":           logoutCommand(),
	"remote":           remoteCommand(),
	"notify":           notifyCommand(),
	"list":             listCommand(),
	"show":             showCommand(),
	"launch":           launchCommand(),
	"send":             sendCommand(),
	"stop":             stopCommand(),
	"resume":           resumeCommand(),
	"group":            groupCommand(),
	"label":            labelCommand(),

	"recovery": recoveryCommand(),
	"keep":     keepCommand(),
	"events":   eventsCommand(),
	"wait":     waitCommand(),
	"progress": progressCommand(),
	"message":  messageCommand(),
	"taskctl":  taskctlCommand,
}

// hookCommand is what the agents' hooks run.
const hookCommand = "hook"

func main() {
	if code, handled := servers.SSHAskpass(os.Args[1:], os.Stdout); handled {
		os.Exit(code)
	}
	// Before all else: this is the start of an agent in its pane, which must not depend on
	// flags, the configuration or the ledger.
	if len(os.Args) > 1 && os.Args[1] == envelope.ExecCommand {
		fmt.Fprintln(os.Stderr, "sessionbay:", envelope.Exec(os.Args[2:]))
		os.Exit(exitNoExec)
	}
	// What a login shell runs when it is asked for its environment.
	if len(os.Args) > 1 && os.Args[1] == loginshell.ReportCommand {
		if err := loginshell.Report(os.Stdout); err != nil {
			os.Exit(exitFailed)
		}
		return
	}
	// The start of VS Code, by its service.
	if len(os.Args) > 1 && os.Args[1] == editor.ExecCommand {
		fmt.Fprintln(os.Stderr, "sessionbay:", editor.Exec(os.Args[2:]))
		os.Exit(exitNoExec)
	}
	// Also before all else: an agent waits for its hook, which must say nothing and not fail.
	if len(os.Args) > 1 && os.Args[1] == hookCommand {
		marker.Hook(os.Args[2:], os.Stdin)
		return
	}
	// The hook that names Claude's conversation, which waits for it too.
	if len(os.Args) > 1 && os.Args[1] == harness.NameHookCommand {
		agentname.Hook(os.Stdin, os.Stdout)
		return
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "help" || slices.Contains(helpFlags, args[0])) {
		fmt.Fprint(stdout, usage())
		return exitOK
	}
	if len(args) > 0 {
		if command, ok := commands[args[0]]; ok {
			return command(args[1:], stdout, stderr)
		}
	}
	fmt.Fprint(stderr, usage())
	return exitUsage
}
