package supervisor

import (
	"context"
	"errors"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// MaxViewers bounds the browsers at one session: enough for several pages, and too few for
// a broken client to fill the host with attach processes.
const MaxViewers = 4

// attachClient is one viewer's tmux client. It ends with Close, and the session goes on.
type attachClient interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	SetSize(cols, rows uint16) error
	StopYielding() error
	PID() int
	Close() error
}

// terminals starts and lists the clients of tmux sessions. Tests put fakes in its place.
type terminals interface {
	Attach(name string, cols, rows uint16, yields bool) (attachClient, error)
	Clients(ctx context.Context, name string) ([]tmux.ClientInfo, error)
}

type tmuxTerminals struct{ *tmux.Server }

func (t tmuxTerminals) Attach(name string, cols, rows uint16, yields bool) (attachClient, error) {
	client, err := t.Server.Attach(name, cols, rows, yields)
	if err != nil {
		return nil, err // not client: a nil pointer in an interface is not nil
	}
	return client, nil
}

// CheckTerminal returns the error Attach would for a session without a live terminal.
func (s *Supervisor) CheckTerminal(ctx context.Context, id string) error {
	_, _, err := s.terminalOf(ctx, id)
	return err
}

// TerminalText returns what the session's terminal shows, with its scrollback
// unless only the screen is asked for.
func (s *Supervisor) TerminalText(ctx context.Context, id string, screenOnly bool) (tmux.Text, error) {
	row, _, err := s.terminalOf(ctx, id)
	if err != nil {
		return tmux.Text{}, err
	}
	text, err := s.cfg.Tmux.ReadText(ctx, row.TmuxSession, screenOnly)
	if errors.Is(err, tmux.ErrGone) {
		return tmux.Text{}, ErrNoTerminal
	}
	return text, err
}

// PasteText pastes text into the session's terminal and does not press Enter.
func (s *Supervisor) PasteText(ctx context.Context, id, text string) error {
	// Keep API-driven terminal pastes out of another send's pane observations.
	release, err := s.sending.acquire(ctx, id)
	if err != nil {
		return err
	}
	defer release()
	row, _, err := s.terminalOf(ctx, id)
	if err != nil {
		return err
	}
	return s.cfg.Tmux.PasteActive(ctx, row.TmuxSession, text)
}

// StartScreen reads what a session's agent shows while it starts. known is false when there is
// nothing to go by now: the agent has ended, or someone scrolled its terminal up.
func (s *Supervisor) StartScreen(ctx context.Context, id string) (screen harness.StartScreen, known bool, err error) {
	_, terminal, err := s.terminalOf(ctx, id)
	if errors.Is(err, ErrNoTerminal) || errors.Is(err, ErrStopping) {
		return harness.StartScreen{}, false, nil
	}
	if err != nil {
		return harness.StartScreen{}, false, err
	}
	pane, ok := terminal.AgentPane()
	if !ok {
		return harness.StartScreen{}, false, nil
	}
	shown, err := s.input.View(ctx, pane)
	if err != nil || shown.Scrolled {
		return harness.StartScreen{}, false, err
	}
	screen = harness.ReadStart(shown)
	if screen.Wait.Kind == harness.StartupChoiceKind {
		_, options, framed, _ := harness.ReadScreenChoice(shown)
		if pid, ready := s.boxSeen.Load(id); !framed && ready && pid == pane.PID {
			return harness.StartScreen{Box: true}, true, nil
		}
		if options.StartupOnly {
			to, refusal, err := s.recipientOf(ctx, id)
			if err == nil && refusal == "" && len(to.talks) > 0 {
				if _, ok := s.withResumeStartup(to).readScreenChoice(shown); !ok {
					screen.Wait = harness.TerminalStartupWait()
				}
			}
		}
	}
	return screen, true, nil
}
