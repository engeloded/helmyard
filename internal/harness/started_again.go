package harness

import (
	"errors"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
)

// StartedAgain is the agent that the user started after that time in the shell, and that gets what
// is typed in its terminal now. A suspended one does not, nor one in a terminal within it.
func StartedAgain(h store.Harness, dir string, shell int, after time.Time) (agent procfs.Process, found bool, err error) {
	at, err := procfs.ReadStat(shell)
	if procfs.Exited(err) {
		return procfs.Process{}, false, nil
	}
	if err != nil {
		return procfs.Process{}, false, err
	}
	if at.Terminal == 0 || at.InFront {
		return procfs.Process{}, false, nil // the shell itself reads the keys
	}
	tree, err := procfs.Tree(shell)
	if err != nil {
		return procfs.Process{}, false, err
	}
	if len(tree) > maxAgentTree {
		return procfs.Process{}, false, errors.New("harness: process tree too large")
	}
	for _, p := range tree {
		stat, err := procfs.ReadStat(p.PID)
		if procfs.Exited(err) {
			continue
		}
		if err != nil {
			return procfs.Process{}, false, err
		}
		if stat.Process != p || stat.Ended || !stat.InFront || stat.Terminal != at.Terminal {
			continue
		}
		since, err := p.StartedAt()
		if err != nil {
			return procfs.Process{}, false, err
		}
		if since.After(after) && isAgent(h, dir, p) {
			return p, true, nil
		}
	}
	return procfs.Process{}, false, nil
}

// codexTasks are the commands of Codex that show no message box, though another program can wait for
// what they do in the same terminal.
var codexTasks = []string{"agents", "exec", "e", "review", "login", "logout", "mcp", "mcp-server", "plugin", "app-server", "remote-control",
	"completion", "update", "doctor", "sandbox", "debug", "apply", "a", "queue", "archive", "unarchive", "delete", "migrate-rollouts",
	"migrate-nfs-db", "exec-server", "features", "cloud", "help"}

// takesMessages reports that a Codex with these arguments is one to talk to. A prompt of just such
// a word makes it none, which is on the safe side.
func takesMessages(args []string) bool {
	return !slices.ContainsFunc(args[min(1, len(args)):], func(arg string) bool { return slices.Contains(codexTasks, arg) })
}

// isAgent reports that the process is surely that agent. One that cannot be looked at, as while it
// writes its file, is not.
func isAgent(h store.Harness, dir string, p procfs.Process) bool {
	switch h {
	case store.HarnessClaude:
		claude, err := ReadClaudeProcess(dir, p.PID)
		return err == nil && claude.Conversation != ""
	case store.HarnessCodex:
		if args, err := procfs.Args(p.PID); err != nil || !takesMessages(args) {
			return false
		}
		// It has no conversation open before its first turn.
		if program, err := procfs.Program(p.PID); err == nil && program == "codex" {
			return true
		}
		open, err := transcriptsBelow([]procfs.Process{p}, codexSessions(dir))
		return err == nil && len(open) > 0
	}
	return false
}
