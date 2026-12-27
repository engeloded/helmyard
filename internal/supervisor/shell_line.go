package supervisor

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/store"
)

// isShellLine reports that the message can go to a shell: a "!" with a command, and nothing else.
func isShellLine(m UserMessage) bool {
	command, ok := strings.CutPrefix(m.Text, harness.ShellMark)
	return ok && harness.Bare(command) != "" && len(m.Photos) == 0 && m.Start == ""
}

func shellRules(to recipient) harness.ShellRules {
	if rules := harness.RulesOf(to.row.Harness).Shell; rules != nil {
		return *rules
	}
	return harness.ShellRules{}
}

// works reports that a turn of the agent runs, or a shell line of the user.
func (s *Supervisor) works(to recipient) (bool, error) {
	if over, err := turnsOver(to.talks); err != nil || !over {
		return !over, err
	}
	return s.saysBusy(to)
}

// hasWork is works for a shell line, which also comes after what the agent has queued.
func (s *Supervisor) hasWork(ctx context.Context, to recipient) (bool, error) {
	if busy, err := s.works(to); err != nil || busy {
		return busy, err
	}
	queued, err := s.queueOf(ctx, to)
	if errors.Is(err, errQueueUnseen) {
		return false, nil // no message box is there: whoever types finds that out
	}
	return len(queued) > 0, err
}

// saysBusy reports that the agent's process says that it works, for an agent whose conversation does
// not tell that of a shell line.
func (s *Supervisor) saysBusy(to recipient) (bool, error) {
	if !shellRules(to).Untold {
		return false, nil
	}
	process, err := harness.ClaudeUnder(s.configDir(to.row), to.pane.PID)
	return process.Busy(), err
}

// worksUntold reports that the agent works, but that its conversation does not say so.
func (s *Supervisor) worksUntold(to recipient) bool {
	over, err := turnsOver(to.talks)
	if err != nil || !over {
		return false
	}
	busy, err := s.saysBusy(to)
	return err == nil && busy
}

// submitShellLine types a shell line and runs it, but only when the whole of it can be read in the
// box right before the Enter. Otherwise nothing runs, and what was typed is taken out again, with
// the shell mode, so that nothing that follows can run by mistake. typing bounds the first part
// alone. An error without a refusal means that nobody knows whether the line ran.
func (s *Supervisor) submitShellLine(ctx, typing context.Context, to recipient, e errand) (store.MessageRefusal, error) {
	entered, why := false, store.RefusedShellUnread
	err := s.input.Submit(typing, to.pane, nil, e.text, func() string {
		why = store.RefusedShellBusy
		if !s.unchanged(to, e) || e.wanted != nil && !e.wanted() {
			return ""
		}
		if busy, err := s.hasWork(typing, to); err != nil || busy {
			return ""
		}
		why = store.RefusedShellUnread
		// The look at the screen comes last: the key follows it at once.
		shown, err := s.input.View(typing, to.pane)
		if err != nil || harness.BoxLabel(shown) != to.boxLabel || !harness.ShellHolds(shown, e.text) {
			return ""
		}
		entered = true
		return "Enter"
	})
	if entered {
		if err != nil {
			s.awaitShellLine(ctx, to, e) // it can still be in the box
		}
		return "", err
	}
	// Any key would be an answer to what may be there in place of the box.
	shown, viewErr := s.input.View(ctx, to.pane)
	if viewErr != nil || !holdsPartOf(shown, e.text) || !s.clearBox(ctx, to) {
		return store.RefusedShellLeft, errors.Join(err, viewErr)
	}
	return why, err
}

// holdsPartOf reports that what is in the input box came from that line, whole or in part, also when
// somebody typed more to it. Anything else there is the user's own.
func holdsPartOf(v harness.Screen, line string) bool {
	text, ok := harness.BoxText(v)
	text, line = harness.Bare(text), harness.Bare(line)
	return ok && (strings.Contains(line, text) || strings.Contains(harness.ShellMark+text, line) || pastes.MatchString(text))
}

// awaitShellLine waits until the line left the input box, which is when it runs. The conversation
// may have it only once it ended. A line that stays there is taken out: nobody knows whether it ran,
// so it must not wait there for another Enter.
func (s *Supervisor) awaitShellLine(ctx context.Context, to recipient, e errand) delivery {
	sent, taken := time.Now(), false
	for deadline := time.Now().Add(turnStartWait); ; time.Sleep(turnStartPoll) {
		if s.agentLeft(ctx, to) { // as after "!kill $PPID"
			return delivery{outcome: store.MessageDelivered}
		}
		shown, err := s.input.View(ctx, to.pane)
		isEmpty := err == nil && harness.ReadComposer(shown) == harness.ComposerEmpty
		switch {
		case isEmpty && taken: // seen twice, since the agent can be drawing
			return delivery{outcome: store.MessageDelivered}
		case err == nil && harness.ShellHolds(shown, e.text) && time.Since(sent) >= unknownSettle:
			if !s.clearBox(ctx, to) {
				log.Printf("shell line: session=%s: still in the input box", to.row.ID)
			}
			return delivery{outcome: store.MessageUnconfirmed}
		}
		taken = isEmpty
		if time.Now().After(deadline) {
			return delivery{outcome: store.MessageUnconfirmed}
		}
	}
}

// dropShellLine takes a line that the user stopped out of the input box, where the agent puts it
// again. The box was empty before, so nothing in it is the user's. It reports that the box is empty.
func (s *Supervisor) dropShellLine(ctx context.Context, to recipient) bool {
	for deadline := time.Now().Add(returnWait); ; time.Sleep(stopPoll) {
		shown, err := s.input.View(ctx, to.pane)
		if err == nil && harness.InShellMode(shown) {
			return s.clearBox(ctx, to)
		}
		if time.Now().After(deadline) {
			return err == nil && harness.ReadComposer(shown) == harness.ComposerEmpty
		}
	}
}
