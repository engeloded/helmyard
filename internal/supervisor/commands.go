package supervisor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

const (
	// commandsTimeout is far more than the second the agents take.
	commandsTimeout = 15 * time.Second
	// commandsKept is how long a new skill can be missing.
	commandsKept = 5 * time.Minute
	// maxCommandsAnswer bounds what an agent's program can answer.
	maxCommandsAnswer = 8 << 20
	maxCommandText    = 200
)

// commandLists keeps what the agents answered. One question at a time is enough for people.
type commandLists struct {
	mu    sync.Mutex
	lists map[commandPlace]commandList
}

type commandPlace struct{ agent, configDir, cwd string }

type commandList struct {
	commands []harness.Command
	at       time.Time
}

// Offer is what the user can call by name in a message to a session.
type Offer struct {
	Commands []harness.Command `json:"commands"`
	// Loading says that the program's built-in ones are still being read.
	Loading bool `json:"loading"`
}

// Commands returns what is known of them at once. A program that does not tell its own leaves the
// built-in ones.
func (s *Supervisor) Commands(ctx context.Context, id string) (Offer, error) {
	row, err := s.cfg.Store.GetSession(id)
	if err != nil || row.Harness.IsShell() {
		return Offer{}, err
	}
	rules := harness.RulesOf(row.Harness)
	var builtin []harness.Command
	loading := false
	if spec, err := s.cfg.Resolve(ctx, row.Agent); err == nil {
		program, path := s.programOf(spec)
		builtin, loading = s.builtins.get(rules, program, path)
	}
	told, err := s.toldCommands(ctx, row)
	if err != nil {
		if len(builtin) == 0 && !loading {
			return Offer{}, err
		}
		log.Printf("session %s: only built-in commands are offered: %v", id, err)
	}
	commands := rules.Arrange(builtin, told)
	for i, c := range commands {
		commands[i].Description = shortText(c.Description)
		commands[i].Hint = shortText(c.Hint)
	}
	return Offer{commands, loading}, nil
}

// toldCommands are those that the agent's program tells when it is asked, such as skills.
func (s *Supervisor) toldCommands(ctx context.Context, row store.Session) ([]harness.Command, error) {
	kept := &s.commands
	kept.mu.Lock()
	defer kept.mu.Unlock()
	place := commandPlace{row.Agent, s.configDir(row), row.Cwd}
	if list, ok := kept.lists[place]; ok && time.Since(list.at) < commandsKept {
		return list.commands, nil
	}
	commands, err := askAgent(ctx, s, row, harness.Commands(row.Harness))
	if err != nil {
		return nil, fmt.Errorf("supervisor: commands of %s: %w", row.Agent, err)
	}
	lists := map[commandPlace]commandList{place: {commands, time.Now()}}
	for p, list := range kept.lists {
		if p != place && time.Since(list.at) < commandsKept {
			lists[p] = list
		}
	}
	kept.lists = lists
	return commands, nil
}

// pastStartQuestion fails while the session's agent may still ask something at its start:
// whether to trust the folder, for one. Asked for its commands, the agent's program would not
// ask that. A blank screen does not tell that nothing is asked, so it takes the input box or a
// conversation. A dialog can hide the box later, when there is a conversation.
func (s *Supervisor) pastStartQuestion(ctx context.Context, id string) error {
	row, terminal, err := s.terminalOf(ctx, id)
	if err != nil && !errors.Is(err, ErrNoTerminal) {
		return err
	}
	if pane, ok := terminal.AgentPane(); ok {
		// The pane's own screen, which is the same also while someone has scrolled it up.
		shown, err := s.input.View(ctx, pane)
		if err != nil {
			return err
		}
		start := harness.ReadStart(shown)
		if start.Wait != (harness.StartWait{}) {
			return ErrStartQuestion
		}
		if start.Box {
			return nil
		}
	}
	transcript, err := s.TranscriptPath(row)
	if err != nil {
		return err
	}
	if transcript == "" {
		return ErrStarting
	}
	return nil
}

// askingEnv is what the agent's program gets when it is asked something. It is no session then, so
// nothing it starts may speak for this one.
func (s *Supervisor) askingEnv(spec AgentSpec, row store.Session) []string {
	env, unset := s.env(spec, row, "")
	delete(env, tmux.SessionEnv)
	delete(env, tmux.RunEnv)
	return envelope.MergeEnv(s.cfg.Tmux.ClientEnv(), env, unset)
}

// askAgent runs the program of the session's agent, as configured now, for its answer and leaves
// nothing of it running.
func askAgent[T any](ctx context.Context, s *Supervisor, row store.Session, query *harness.Query[T]) (answer T, err error) {
	if err := s.pastStartQuestion(ctx, row.ID); err != nil {
		return answer, err
	}
	spec, err := s.cfg.Resolve(ctx, row.Agent)
	if err != nil {
		return answer, err
	}
	return askProgram(ctx, s, spec, row, query)
}

// askProgram is askAgent without a session that has to be past its start: row says only as which
// agent, with which folder for its files, and where.
func askProgram[T any](ctx context.Context, s *Supervisor, spec AgentSpec, row store.Session, query *harness.Query[T]) (answer T, err error) {
	ctx, cancel := context.WithTimeout(ctx, commandsTimeout)
	defer cancel()
	argv := query.Argv
	if len(spec.Command) > 0 { // a wrapper passes on what comes after its own
		argv = slices.Concat(spec.Command, query.Argv[1:])
	}
	program, err := FindProgram(argv[0], s.pathOf(spec))
	if err != nil {
		return answer, err
	}
	cmd := exec.CommandContext(ctx, program, argv[1:]...)
	cmd.Dir = row.Cwd
	cmd.Env = s.askingEnv(spec, row)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return answer, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return answer, err
	}
	if err := cmd.Start(); err != nil {
		return answer, err
	}
	// Something it started can outlive the kill and hold the output open: nobody waits for that.
	defer context.AfterFunc(ctx, func() { _ = out.Close() })()
	// Its input stays open until the answer is there: the end of it ends the program.
	answer, err = readAnswer(in, out, query)
	if err != nil {
		cancel()
	}
	// It cleans up after itself when it may end by itself. The timeout still holds.
	_ = in.Close()
	_, _ = io.Copy(io.Discard, out)
	ended := cmd.Wait()
	if ctx.Err() != nil {
		// Again, now that it starts nothing more: on macOS the first kill can miss a process that was
		// just being started.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	if err != nil && ended != nil {
		return answer, fmt.Errorf("%w (%w)", err, ended)
	}
	return answer, err
}

func readAnswer[T any](in io.Writer, out io.Reader, query *harness.Query[T]) (answer T, err error) {
	if _, err := io.WriteString(in, query.Input); err != nil {
		return answer, err
	}
	lines := bufio.NewReader(io.LimitReader(out, maxCommandsAnswer))
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return answer, errors.Join(errors.New("the program ended without its answer"), err)
		}
		if answer, found, err := query.Read(line); err != nil || found {
			return answer, err
		}
	}
}

// shortText is the text as one line that fits a list.
func shortText(text string) string {
	line := []rune(strings.Join(strings.Fields(text), " "))
	if len(line) > maxCommandText {
		return string(line[:maxCommandText-1]) + "…"
	}
	return string(line)
}
