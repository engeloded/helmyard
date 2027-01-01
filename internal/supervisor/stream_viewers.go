package supervisor

import (
	"context"
	"errors"
	"fmt"

	"github.com/engeloded/sessionbay/internal/tmux"
)

// streamClient is one viewer's stream of a pane's output. *tmux.Stream is one.
type streamClient interface {
	Next() (tmux.Frame, error)
	Write(p []byte) (int, error)
	Paste(ctx context.Context, text string, submit bool) error
	Confirm(ctx context.Context) error
	SetSize(cols, rows uint16) error
	Claim() error
	LoadHistory() error
	Refresh() error
	PID() int
	Close() error
}

// streamer starts streams of tmux sessions. Tests put fakes in its place.
type streamer interface {
	CheckStream(ctx context.Context) error
	Stream(ctx context.Context, name string, o tmux.StreamOptions) (streamClient, error)
	YieldStreams(ctx context.Context, name string)
}

type tmuxStreams struct{ *tmux.Server }

func (t tmuxStreams) Stream(ctx context.Context, name string, o tmux.StreamOptions) (streamClient, error) {
	stream, err := t.Server.Stream(ctx, name, o)
	if err != nil {
		return nil, err // not stream: a nil pointer in an interface is not nil
	}
	return stream, nil
}

// StreamTerminal is one viewer of a session's terminal that gets the pane's own output: see
// tmux.Stream. Next is for one goroutine. Close ends this viewer's client only.
type StreamTerminal interface {
	Next() (tmux.Frame, error)
	// Write sends one message of input. A terminal's answers to a program are dropped.
	Write(p []byte) (int, error)
	Paste(ctx context.Context, text string, submit bool) error
	// Confirm waits until the input so far is in the terminal, and fails where it is not.
	Confirm(ctx context.Context) error
	// SetSize gives the viewer's size. With claim, the window takes it from now on.
	SetSize(cols, rows uint16, claim bool) error
	LoadHistory() error
	Refresh() error
	Close() error
}

// CheckStream is ErrNoStream where no stream can be given.
func (s *Supervisor) CheckStream(ctx context.Context) error {
	err := s.streams.CheckStream(ctx)
	if errors.Is(err, tmux.ErrTooOld) {
		return fmt.Errorf("%w: %w", ErrNoStream, err)
	}
	return err
}

// Stream is Attach for a viewer that draws the terminal itself. The viewers of both kinds
// share the places of a session and the window: the one used last has it.
func (s *Supervisor) Stream(ctx context.Context, sessionRowID string, req AttachRequest) (StreamTerminal, error) {
	v, tmuxSession, err := s.admit(ctx, sessionRowID, req, true)
	if err != nil {
		return nil, err
	}
	client, yields, err := s.startStream(ctx, sessionRowID, tmuxSession, v, req)
	if err != nil {
		// A viewer whose attach fails goes again, and its predecessor with it.
		_ = v.Close()
		switch {
		case errors.Is(err, tmux.ErrGone):
			return nil, ErrNoTerminal
		case errors.Is(err, tmux.ErrTooOld):
			return nil, fmt.Errorf("%w: %w", ErrNoStream, err)
		}
		return nil, fmt.Errorf("supervisor: start tmux stream: %w", err)
	}
	v.bind(client, yields)
	return v, nil
}

// startStream holds the window while the stream starts, which claims it unless it yields.
// Also one that then fails may have claimed it: the others are noted without it, so that the
// one used last takes it back as this one leaves.
func (s *Supervisor) startStream(ctx context.Context, sessionRowID, tmuxSession string, v *viewer, req AttachRequest) (streamClient, bool, error) {
	s.viewers.window.Lock()
	defer s.viewers.window.Unlock()
	yields := s.otherUsedLater(ctx, sessionRowID, tmuxSession, v)
	client, err := s.streams.Stream(ctx, tmuxSession, tmux.StreamOptions{Cols: req.Cols, Rows: req.Rows, Yield: yields})
	if !yields {
		s.viewers.takeFrom(v)
	}
	return client, yields, err
}

func (v *viewer) Next() (tmux.Frame, error) { return v.client.(streamClient).Next() }

// Paste pastes into the shown pane, and with submit presses Enter, as input of this viewer.
func (v *viewer) Paste(ctx context.Context, text string, submit bool) error {
	v.input.Lock()
	defer v.input.Unlock()
	if v.muted {
		return errReplaced
	}
	v.use()
	return v.client.(streamClient).Paste(ctx, text, submit)
}

// Confirm holds nothing up: it only asks about what was sent.
func (v *viewer) Confirm(ctx context.Context) error { return v.client.(streamClient).Confirm(ctx) }

func (v *viewer) LoadHistory() error {
	v.input.Lock()
	defer v.input.Unlock()
	if v.muted {
		return errReplaced
	}
	return v.client.(streamClient).LoadHistory()
}

func (v *viewer) Refresh() error {
	v.input.Lock()
	defer v.input.Unlock()
	if v.muted {
		return errReplaced
	}
	return v.client.(streamClient).Refresh()
}
