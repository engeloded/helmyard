package tmux

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
)

const (
	// submitDelay lets the agent finish reading a paste: an Enter that arrives with it
	// becomes part of the text instead of sending it.
	submitDelay = time.Second
	// submitWait bounds how long a busy host may take to show the pasted text.
	submitWait = 5 * time.Second
)

// ErrNotSubmitted means Submit stopped before invoking the submit key. Some input can remain.
var ErrNotSubmitted = errors.New("tmux: the submit key was not pressed")

// View reads a pane and its cursor in one step, so both are of one moment. It has only what the
// agent itself shows, without its side pane.
func (s *Server) View(ctx context.Context, pane Pane) (harness.Screen, error) {
	if !validPane.MatchString(pane.ID) {
		return harness.Screen{}, fmt.Errorf("tmux: %q is not an exact pane", pane.ID)
	}
	out, err := s.ask(ctx, "capture-pane", "-p", "-e", "-t", pane.ID,
		";", "display-message", "-p", "-t", pane.ID, "#{cursor_x} #{cursor_y} #{pane_width} #{pane_height} #{pane_in_mode} "+isCramped+" "+isRoomy+" #{history_size} #{cursor_flag} #{alternate_on}")
	if err != nil {
		return harness.Screen{}, err
	}
	text := strings.TrimSuffix(out, "\n")
	cut := strings.LastIndexByte(text, '\n')
	if cut < 0 {
		return harness.Screen{}, errors.New("tmux: unexpected view of a pane")
	}
	view := harness.Screen{Styled: text[:cut]}
	var modes, cramped, roomy, history, cursor, alternate int
	if _, err := fmt.Sscanf(text[cut+1:], "%d %d %d %d %d %d %d %d %d %d",
		&view.CursorX, &view.CursorY, &view.Cols, &view.Height, &modes, &cramped, &roomy, &history, &cursor, &alternate); err != nil {
		return harness.Screen{}, fmt.Errorf("tmux: unexpected cursor of a pane: %w", err)
	}
	view.Scrolled, view.Cramped, view.Roomy = modes > 0, cramped > 0, roomy > 0
	view.CursorHidden, view.History, view.Alternate = cursor == 0, history > 0, alternate > 0
	return harness.WithoutIdleBox(harness.WithoutSidePane(view)), nil
}

// Paste pastes text into the exact pane as a user does, and never presses Enter. A
// scrolled-up pane returns to its prompt first.
func (s *Server) Paste(ctx context.Context, pane Pane, text string) error {
	if err := s.LeaveCopyMode(ctx, pane); err != nil {
		return err
	}
	return s.paste(ctx, pane.ID, text)
}

// PasteActive is Paste for what a user adds in the terminal: it goes to the session's active
// pane, the one they look at.
func (s *Server) PasteActive(ctx context.Context, name, text string) error {
	scroll := copyMode{server: s, session: name}
	defer scroll.close()
	if _, err := scroll.leave(); err != nil {
		return err
	}
	return s.paste(ctx, exactPane(name), text)
}

// paste hands the text over on standard input, so it is in no process list. It is bracketed
// for a program that asks for that, so its line breaks do not send it early.
func (s *Server) paste(ctx context.Context, target, text string) error {
	buffer := appName + "-paste-" + rand.Text()
	_, err := s.askWith(ctx, strings.NewReader(harness.PlainText(text)), "load-buffer", "-b", buffer, "-",
		";", "paste-buffer", "-p", "-r", "-d", "-b", buffer, "-t", target)
	return err
}

// photoPoll is how often to look whether the agent took a photo.
const photoPoll = 100 * time.Millisecond

// pastePhotos pastes one path at a time: an agent takes a path for a photo only when it comes
// alone.
func (s *Server) pastePhotos(ctx context.Context, pane Pane, photos []string) error {
	for i, path := range photos {
		if err := s.paste(ctx, pane.ID, path); err != nil {
			return err
		}
		for deadline := time.Now().Add(submitWait); ; time.Sleep(photoPoll) {
			shown, err := s.View(ctx, pane)
			if err != nil {
				return err
			}
			if harness.ComposerHolds(shown, "", i+1) {
				break
			}
			if time.Now().After(deadline) {
				return ErrNotSubmitted
			}
		}
	}
	return nil
}

// Submit pastes the photos, by their paths, and the text into the exact pane and presses Enter
// once ready says so.
func (s *Server) Submit(ctx context.Context, pane Pane, photos []string, text string, ready func() string) error {
	if !validPane.MatchString(pane.ID) {
		return fmt.Errorf("%w: %q is not an exact pane", ErrNotSubmitted, pane.ID)
	}
	if err := s.pastePhotos(ctx, pane, photos); err != nil {
		if errors.Is(err, ErrNotSubmitted) {
			return err
		}
		return errors.Join(ErrNotSubmitted, err)
	}
	if text != "" {
		if err := s.paste(ctx, pane.ID, text); err != nil {
			return errors.Join(ErrNotSubmitted, err)
		}
	}
	for deadline := time.Now().Add(submitWait); ; {
		select {
		case <-ctx.Done():
			return errors.Join(ErrNotSubmitted, ctx.Err())
		case <-time.After(submitDelay):
		}
		if key := ready(); key != "" {
			return s.Press(ctx, pane, key)
		}
		if time.Now().After(deadline) {
			return ErrNotSubmitted
		}
	}
}

// Press presses one key in the exact pane, by the name tmux has for it.
func (s *Server) Press(ctx context.Context, pane Pane, key string) error {
	if !validPane.MatchString(pane.ID) {
		return fmt.Errorf("tmux: %q is not an exact pane", pane.ID)
	}
	_, err := s.ask(ctx, "send-keys", "-t", pane.ID, "--", key)
	return err
}

// LeaveCopyMode returns the exact pane to its prompt when it was scrolled up.
func (s *Server) LeaveCopyMode(ctx context.Context, pane Pane) error {
	if !validPane.MatchString(pane.ID) {
		return fmt.Errorf("tmux: %q is not an exact pane", pane.ID)
	}
	// One command, so the mode cannot end between the look and the key.
	_, err := s.ask(ctx, "if-shell", "-F", "-t", pane.ID, "#{m/r:^(copy|view)-mode$,#{pane_mode}}",
		"send-keys -X -t "+pane.ID+" cancel")
	return err
}

// ClientEnv is the daemon's environment without what must not reach a session.
func (s *Server) ClientEnv() []string { return s.clientEnv() }
