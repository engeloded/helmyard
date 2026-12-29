package supervisor

import (
	"context"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/chat"
	"github.com/engeloded/helmyard/internal/guard"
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
func (s *Supervisor) works(ctx context.Context, to recipient) (bool, error) {
	over, err := turnsOver(to.talks)
	if err != nil {
		return false, err
	}
	if !over {
		stopped, err := s.stoppedUntold(ctx, to)
		return !stopped, err
	}
	return s.lineRuns(ctx, to)
}

// hasWork is works for a shell line, which also comes after what the agent has queued.
func (s *Supervisor) hasWork(ctx context.Context, to recipient) (bool, error) {
	if busy, err := s.works(ctx, to); err != nil || busy {
		return busy, err
	}
	return s.hasQueued(ctx, to)
}

// beganWork is hasWork for an agent that had none when the typing began. In shell mode its screen
// does not tell any more. A turn without an end was stopped untold, unless its conversation grew.
func (s *Supervisor) beganWork(ctx context.Context, to recipient, typing time.Time) (bool, error) {
	if over, err := turnsOver(to.talks); err != nil || !over && grew(to.talks) {
		return true, err
	}
	process, err := s.untoldBusy(to)
	if err != nil || process.Busy() && !time.UnixMilli(process.StatusUpdatedAt).Before(typing.Add(-rowDrawn)) {
		return true, err
	}
	return s.hasQueued(ctx, to)
}

func (s *Supervisor) hasQueued(ctx context.Context, to recipient) (bool, error) {
	queued, err := s.queueOf(ctx, to)
	if errors.Is(err, errQueueUnseen) {
		return false, nil // no message box is there: whoever types finds that out
	}
	return len(queued) > 0, err
}

// rowDrawn is how long an agent may take until its screen shows what it has just begun.
const rowDrawn = 2 * time.Second

// lineRuns reports that a shell line of the user runs after the last turn, for an agent whose
// conversation does not tell that. Its process then says that it is busy, but also while no more than
// its subagents work, so the screen decides. In doubt a line runs, since the next key could stop it.
func (s *Supervisor) lineRuns(ctx context.Context, to recipient) (bool, error) {
	process, err := s.untoldBusy(to)
	if err != nil || !process.Busy() {
		return false, err
	}
	if time.Since(time.UnixMilli(process.StatusUpdatedAt)) < rowDrawn {
		return true, nil
	}
	shown, err := s.input.View(ctx, to.pane)
	return err == nil && !shellRules(to).ShowsNothingRuns(shown), err
}

// stoppedUntold reports that the last turn was stopped before its first word. The conversation of an
// agent can have nothing of that, and its process stays busy while its subagents work. So the screen
// tells: the message is in the box again, or nothing runs once that can have been drawn.
func (s *Supervisor) stoppedUntold(ctx context.Context, to recipient) (bool, error) {
	process, err := s.untoldBusy(to)
	if err != nil || !process.Busy() || len(to.talks) != 1 {
		return false, err
	}
	path := to.talks[0].path
	if unanswered, err := harness.Unanswered(path); err != nil || !unanswered {
		return false, err
	}
	sent, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	shown, err := s.input.View(ctx, to.pane)
	if err != nil {
		return false, err
	}
	shown.Scrolled = false // what the agent shows is all there
	last := lastUnread(to.talks)
	isBack := last != "" && harness.GivenBack(shown, last, 0)
	isDrawn := time.Since(sent.ModTime()) >= rowDrawn && time.Since(time.UnixMilli(process.StatusUpdatedAt)) >= rowDrawn
	if !isBack && !(isDrawn && shellRules(to).ShowsNothingRuns(shown)) {
		return false, nil
	}
	return s.subagentWorks(ctx, to) // without one the process says itself that the turn is over
}

// subagentWorks reports that a subagent of the agent's only conversation runs.
func (s *Supervisor) subagentWorks(ctx context.Context, to recipient) (bool, error) {
	talk := to.talks[0]
	agents, err := s.Subagents(ctx, to.row.ID, chat.File{ID: talk.id, Path: talk.path, Format: harness.FormatOf(to.row.Harness)})
	return slices.ContainsFunc(agents, func(a chat.Subagent) bool { return a.State == chat.SubagentRunning }), err
}

// untoldBusy is what the agent's process says, for an agent whose conversation does not tell all,
// zero for any other.
func (s *Supervisor) untoldBusy(to recipient) (harness.ClaudeProcess, error) {
	if !shellRules(to).Untold {
		return harness.ClaudeProcess{}, nil
	}
	return harness.ClaudeUnder(s.configDir(to.row), to.pane.PID)
}

// untold is what the conversation does not say: that the agent works after its last turn, or does
// not although that has no end.
func (s *Supervisor) untold(ctx context.Context, to recipient) (works, idle bool) {
	over, err := turnsOver(to.talks)
	if err == nil && over {
		works, err = s.lineRuns(ctx, to)
	} else if err == nil {
		idle, err = s.stoppedUntold(ctx, to)
	}
	return err == nil && works, err == nil && idle
}

// submitShellLine types a shell line and runs it, but only when the whole of it can be read in the
// box right before the Enter. Otherwise nothing runs, and what was typed is taken out again, with
// the shell mode, so that nothing that follows can run by mistake. typing bounds the first part
// alone. An error without a refusal means that nobody knows whether the line ran.
func (s *Supervisor) submitShellLine(ctx, typing context.Context, room *boxRoom, to recipient, e errand) (store.MessageRefusal, error) {
	entered, why, began := false, store.RefusedShellUnread, time.Now()
	mayEnter := room.whole(typing, func() string {
		why = store.RefusedShellBusy
		if !s.unchanged(to, e) || e.wanted != nil && !e.wanted() {
			return ""
		}
		if busy, err := s.beganWork(typing, to, began); err != nil || busy {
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
	err := s.input.Submit(typing, to.pane, nil, e.text, func() (key string) {
		// After a panic nothing is entered, and the line is taken out below.
		_ = guard.Do("the look before a shell line", func() error { key = mayEnter(); return nil })
		return key
	})
	if entered {
		if err != nil {
			s.awaitShellLine(ctx, to, e) // it can still be in the box
		}
		return "", err
	}
	// Any key would be an answer to what may be there in place of the box.
	cleared := false
	clearErr := guard.Do("taking a shell line out of the box", func() error {
		shown, err := s.input.View(ctx, to.pane)
		cleared = err == nil && holdsPartOf(shown, e.text) && s.clearBox(ctx, to)
		return err
	})
	if !cleared {
		return store.RefusedShellLeft, errors.Join(err, clearErr)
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
		case err == nil && harness.BoxLabel(shown) == to.boxLabel && harness.ShellHolds(shown, e.text) && time.Since(sent) >= unknownSettle:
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

// lineCameBack reports that the line which ran is in the input box again.
func (s *Supervisor) lineCameBack(ctx context.Context, to recipient, line string) bool {
	shown, err := s.input.View(ctx, to.pane)
	return err == nil && harness.LineCameBack(shown, line)
}
