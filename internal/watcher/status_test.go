package watcher

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
)

// statusRig is a rig whose Claude writes down its status.
type statusRig struct {
	*rig
	at      time.Time
	process harness.ClaudeProcess
}

func newStatusRig(t *testing.T) *statusRig {
	r := &statusRig{rig: newRig(t), at: t0}
	r.sessions[0].Cwd, r.sessions[0].ConfigDir = "/work", filepath.Join(r.dir, "cfg")
	r.w.cfg.Now = func() time.Time { return r.at }
	r.w.cfg.Process = func(id, conversation string) harness.ClaudeProcess {
		if id != "row" || conversation != "conv" {
			return harness.ClaudeProcess{}
		}
		return r.process
	}
	r.w.cfg.Screen = func(string, string) harness.Held {
		t.Error("the status tells, so the screen is not read")
		return harness.HeldUnknown
	}
	return r
}

func (r *statusRig) says(status, waitingFor string, since time.Duration) {
	r.process = harness.ClaudeProcess{PID: 1, Conversation: "conv", Status: status, WaitingFor: waitingFor, StatusUpdatedAt: t0.Add(since).UnixMilli()}
}

// look is a look at that time after t0.
func (r *statusRig) look(at time.Duration) Snapshot {
	r.at = t0.Add(at)
	return r.w.Refresh(r.sessions)
}

func (r *statusRig) oneAt(at time.Duration) Ask {
	r.t.Helper()
	snap := r.look(at)
	if len(snap.Asks) != 1 {
		r.t.Fatalf("after %s: %+v", at, snap.Asks)
	}
	return snap.Asks[0]
}

func (r *statusRig) noneAt(at time.Duration, why string) Snapshot {
	r.t.Helper()
	snap := r.look(at)
	if len(snap.Asks) != 0 {
		r.t.Fatalf("%s: %+v", why, snap.Asks)
	}
	return snap
}

func stop(path string, at time.Duration) marker.Marker {
	return marker.Marker{Transcript: path, Asks: marker.Message, SessionID: "row", WrittenAt: t0.Add(at), Ended: t0.Add(at)}
}

func TestTheNoticeAfterTheEndOfATurnIsTheSameWait(t *testing.T) {
	r := newStatusRig(t)
	path := r.file("t.jsonl", said(-time.Second, "done"))
	r.mark(stop(path, 0))
	r.says("idle", "", 20*time.Millisecond)
	first := r.oneAt(time.Second)
	if first.Asks != marker.Message || first.Prompt != "done" || !first.TurnEnd.Equal(t0) || !first.Since.Equal(t0) {
		t.Fatalf("at the end: %+v", first)
	}
	m := stop(path, 0)
	m.WrittenAt = t0.Add(time.Minute)
	r.mark(m)
	if later := r.oneAt(61 * time.Second); later != first {
		t.Fatalf("after the notice: %+v, before %+v", later, first)
	}
	// What the user does without a turn, such as /model, ends the wait until the next notice. It is the
	// end of the same turn.
	command := `{"type":"user","timestamp":"` + at(2*time.Minute) + `","message":{"content":"<command-name>/model</command-name>"}}`
	r.file("t.jsonl", said(-time.Second, "done"), command)
	r.noneAt(121*time.Second, "after a command")
	m.WrittenAt = t0.Add(3 * time.Minute)
	r.mark(m)
	if later := r.oneAt(181 * time.Second); !later.TurnEnd.Equal(first.TurnEnd) || later.Stopped {
		t.Fatalf("the next notice: %+v", later)
	}
}

// The last answer reaches the conversation a moment after the hook has run.
func TestAnEndedTurnIsNotToldWithWhatWasSaidBefore(t *testing.T) {
	r := newStatusRig(t)
	lines := []string{said(-time.Hour, "the turn before"), interrupted(-30 * time.Minute), result(-time.Second, "b1")}
	r.mark(stop(r.file("t.jsonl", lines...), 0))
	r.says("idle", "", 0)
	if got := r.oneAt(time.Millisecond); got.Prompt != "" || got.Stopped || !got.TurnEnd.Equal(t0) {
		t.Fatalf("without the answer: %+v", got)
	}
	r.file("t.jsonl", append(lines, said(-time.Millisecond, "done"))...)
	if got := r.oneAt(time.Second); got.Prompt != "done" || !got.TurnEnd.Equal(t0) {
		t.Fatalf("with the answer: %+v", got)
	}
}

func TestATurnHasNotEndedWhileClaudeIsBusy(t *testing.T) {
	r := newStatusRig(t)
	path := r.file("t.jsonl", said(-time.Second, "done"))
	r.mark(stop(path, 0))
	r.says("busy", "", -time.Minute) // another Stop hook runs
	r.noneAt(time.Second, "while hooks run")
	// What Claude says of itself goes before its notice that it waits.
	m := stop(path, 0)
	m.WrittenAt = t0.Add(time.Minute)
	r.mark(m)
	r.noneAt(61*time.Second, "after the notice")
	r.says("idle", "", 90*time.Second)
	r.oneAt(91 * time.Second)
	// The next turn shows in the status before it is in the conversation.
	r.says("busy", "", 2*time.Minute)
	r.noneAt(121*time.Second, "the next turn")
}

func TestTheEndOfATurnOutsideTheAppNeedsTheNotice(t *testing.T) {
	r := newRig(t)
	r.open["outside"] = 1
	m := stop(r.file("t.jsonl", said(-time.Second, "done")), 0)
	m.Conversation, m.SessionID = "outside", ""
	r.mark(m)
	r.none("it can be a run without a terminal")
	m.WrittenAt = t0.Add(time.Minute)
	r.mark(m)
	r.one()
}

func TestADialogShowsByTheStatus(t *testing.T) {
	r := newStatusRig(t)
	path := r.file("t.jsonl", said(-time.Minute, "before"))
	r.says("waiting", "permission prompt", 0)
	snap := r.noneAt(100*time.Millisecond, "a hook can still tell")
	if !snap.PendingDialogs["conv"] || snap.LookAgain != 400*time.Millisecond {
		t.Fatalf("meanwhile: %+v", snap)
	}
	first := r.oneAt(500 * time.Millisecond)
	if first.Asks != marker.Dialog || first.SessionID != "row" || first.Cwd != "/work" || !first.Since.Equal(t0) || !first.Unexplained || first.Prompt != "" {
		t.Fatalf("dialog = %+v", first)
	}
	// Claude's notice comes seconds later. It has the words for the same dialog, whatever was written since.
	r.file("t.jsonl", said(-time.Minute, "before"), said(7*time.Second, "a helper's"))
	notice := marker.Marker{Transcript: path, SessionID: "row", Asks: marker.Dialog, Prompt: "Claude needs your permission", WrittenAt: t0.Add(6 * time.Second)}
	r.mark(notice)
	got := r.oneAt(8 * time.Second)
	if got.ID != first.ID || got.Asks != first.Asks || !got.Since.Equal(first.Since) || got.Prompt != notice.Prompt || got.Unexplained {
		t.Fatalf("with the notice: %+v", got)
	}
	// Answered: also when the conversation does not tell, and another one is a new wait.
	r.file("t.jsonl", said(-time.Minute, "before"))
	r.says("busy", "", 10*time.Second)
	r.noneAt(10*time.Second, "answered")
	r.says("waiting", "permission prompt", 12*time.Second)
	r.noneAt(12100*time.Millisecond, "the notice is of the one before")
	if next := r.oneAt(13 * time.Second); next.ID == first.ID || next.Prompt != "" {
		t.Fatalf("the second dialog: %+v", next)
	}
	r.says("idle", "", 20*time.Second)
	r.noneAt(20*time.Second, "interrupted")
}

func TestADialogIsToldAtOnceAfterARestart(t *testing.T) {
	r := newStatusRig(t)
	r.says("waiting", "permission prompt", 0)
	first := r.oneAt(time.Minute)
	r.w = New(r.w.cfg)
	if again := r.oneAt(61 * time.Second); again != first {
		t.Fatalf("after a restart: %+v, before %+v", again, first)
	}
}

func TestWhatIsNoDialogOfClaude(t *testing.T) {
	r := newStatusRig(t)
	r.says("waiting", "dialog open", 0)
	r.noneAt(time.Minute, "the user opened a menu")
	r.says("waiting", "permission prompt", 0)
	r.sessions[0].Ended = true
	r.noneAt(time.Minute, "its agent has ended")
	r.sessions[0].Ended = false
	r.process.StatusUpdatedAt = 0
	r.noneAt(time.Minute, "a Claude that does not say since when")
}

func TestAQuestionIsNoSecondDialog(t *testing.T) {
	r := newStatusRig(t)
	r.w.cfg.Screen = nil
	path := r.file("t.jsonl", asked(-time.Millisecond, "q1"))
	r.says("waiting", "input needed", 0)
	r.mark(question(path, "q1"))
	if got := r.oneAt(time.Minute); got.Asks != marker.Question {
		t.Fatalf("the question: %+v", got)
	}
	// The answer can be there before the status changes.
	r.file("t.jsonl", asked(-time.Millisecond, "q1"), result(time.Minute, "q1"))
	if snap := r.noneAt(61*time.Second, "answered"); snap.LookAgain != statusSettle {
		t.Fatalf("look again in %s", snap.LookAgain)
	}
	if got := r.oneAt(62 * time.Second); got.Asks != marker.Dialog {
		t.Fatalf("it asks something else: %+v", got)
	}
}

func TestADialogAboutThePlanStaysOne(t *testing.T) {
	r := newStatusRig(t)
	cfg := r.sessions[0].ConfigDir
	for _, folder := range []string{"projects/p", "plans"} {
		if err := os.MkdirAll(filepath.Join(cfg, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	name := filepath.Join(cfg, "plans", "a-plan.md")
	r.file("cfg/plans/a-plan.md", "# Add a cart")
	mode := `{"type":"attachment","timestamp":"` + at(-time.Minute) + `","attachment":{"type":"plan_mode","planFilePath":"` + name + `","planExists":true}}`
	path := r.file("cfg/projects/p/conv.jsonl", mode, said(-time.Second, "here it is"))

	r.says("waiting", "permission prompt", 0)
	first := r.oneAt(time.Second)
	if first.Asks != marker.Plan || first.PlanPreview != "Add a cart" || first.Prompt != "" {
		t.Fatalf("plan = %+v", first)
	}
	r.file("cfg/plans/a-plan.md", "")
	r.mark(marker.Marker{Transcript: path, SessionID: "row", Asks: marker.Dialog, Prompt: "Claude Code needs your approval for the plan", WrittenAt: t0.Add(6 * time.Second)})
	if got := r.oneAt(7 * time.Second); got.ID != first.ID || got.Asks != marker.Plan || got.PlanPreview != first.PlanPreview {
		t.Fatalf("with the notice: %+v", got)
	}
	// While the plan is made, it asks about its calls too.
	r.file("cfg/plans/a-plan.md", "# Add a cart")
	r.file("cfg/projects/p/conv.jsonl", mode, `{"type":"assistant","timestamp":"`+at(time.Minute)+`","message":{"content":[{"type":"tool_use","id":"b1","name":"Bash"}]}}`)
	r.says("waiting", "permission prompt", time.Minute)
	if got := r.oneAt(61 * time.Second); got.Asks != marker.Dialog {
		t.Fatalf("a call = %+v", got)
	}
}

func dialogNotice(path, prompt string, at time.Duration) marker.Marker {
	return marker.Marker{Transcript: path, SessionID: "row", Asks: marker.Dialog, Prompt: prompt, WrittenAt: t0.Add(at)}
}

func (r *statusRig) same(got, first Ask, why string) {
	r.t.Helper()
	if got.ID != first.ID || !got.Since.Equal(first.Since) || !got.Request || !first.Request {
		r.t.Fatalf("%s: %+v, before %+v", why, got, first)
	}
}

// Claude writes its file in place, and takes it away before its end is known.
func TestADialogStaysOneWhileTheStatusCannotBeRead(t *testing.T) {
	r := newStatusRig(t)
	r.w.cfg.Screen = nil
	path := r.file("t.jsonl", said(-time.Minute, "before"))
	r.says("waiting", "permission prompt", 0)
	first := r.oneAt(time.Second)
	there := r.process
	r.process = harness.ClaudeProcess{}
	r.same(r.oneAt(2*time.Second), first, "without a notice")
	r.process = there
	r.mark(dialogNotice(path, "Claude needs your permission", 6*time.Second))
	r.oneAt(7 * time.Second)
	r.process = harness.ClaudeProcess{}
	r.same(r.oneAt(8*time.Second), first, "for a moment")
	r.same(r.oneAt(time.Minute), first, "for long")
	r.same(r.oneAt(2*time.Minute), first, "and longer")
	r.process = there
	r.same(r.oneAt(3*time.Minute), first, "once it is back")
	r.process = harness.ClaudeProcess{}
	r.sessions[0].Ended = true
	r.noneAt(4*time.Minute, "its agent has ended")
}

func TestATurnThatRunsHasNotEndedWhileTheStatusCannotBeRead(t *testing.T) {
	r := newStatusRig(t)
	r.mark(stop(r.file("t.jsonl", said(-time.Second, "done")), 0))
	r.says("busy", "", -time.Minute)
	r.noneAt(time.Second, "while hooks run")
	r.process = harness.ClaudeProcess{}
	r.noneAt(2*time.Second, "for a moment")
	r.oneAt(time.Minute)
}

func TestALateNoticeIsOfTheSameDialog(t *testing.T) {
	r := newStatusRig(t)
	path := r.file("t.jsonl", said(-time.Minute, "before"))
	r.says("waiting", "permission prompt", 0)
	first := r.oneAt(time.Second)
	r.mark(dialogNotice(path, "Claude needs your permission", 5*time.Minute))
	got := r.oneAt(5*time.Minute + time.Second)
	r.same(got, first, "after minutes")
	if got.Prompt != "Claude needs your permission" || got.Unexplained {
		t.Fatalf("notice = %+v", got)
	}
}

// planRig has a plan that waits to be approved in the conversation.
func planRig(t *testing.T, plan string) (r *statusRig, path, mode string) {
	r = newStatusRig(t)
	cfg := r.sessions[0].ConfigDir
	for _, folder := range []string{"projects/p", "plans"} {
		if err := os.MkdirAll(filepath.Join(cfg, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	name := r.file("cfg/plans/a-plan.md", plan)
	mode = `{"type":"attachment","timestamp":"` + at(-time.Minute) + `","attachment":{"type":"plan_mode","planFilePath":"` + name + `","planExists":true}}`
	return r, r.file("cfg/projects/p/conv.jsonl", mode), mode
}

func called(offset time.Duration, id, name string) string {
	return `{"type":"assistant","timestamp":"` + at(offset) + `","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `"}]}}`
}

// Claude asks about the first of two calls while the second, which needs no permission, is done.
func TestACallThatIsStillOpenIsNoPlan(t *testing.T) {
	r, _, mode := planRig(t, "# Add a cart")
	r.file("cfg/projects/p/conv.jsonl", mode, called(-3*time.Second, "b1", "Bash"), called(-2*time.Second, "r1", "Read"), result(-time.Second, "r1"))
	r.says("waiting", "permission prompt", 0)
	if got := r.oneAt(time.Second); got.Asks != marker.Dialog {
		t.Fatalf("a call = %+v", got)
	}
	// A turn that was given up leaves its calls without a result. They say nothing of the next one.
	prompt := `{"type":"user","timestamp":"` + at(time.Minute) + `","message":{"content":"go on"}}`
	r.file("cfg/projects/p/conv.jsonl", mode, called(-3*time.Second, "b1", "Bash"), prompt)
	r.says("waiting", "permission prompt", 2*time.Minute)
	if got := r.oneAt(2*time.Minute + time.Second); got.Asks != marker.Plan {
		t.Fatalf("the next turn = %+v", got)
	}
}

func TestTheNoticeSaysWhetherItIsAPlan(t *testing.T) {
	r, path, _ := planRig(t, "# Add a cart")
	r.says("waiting", "permission prompt", 0)
	first := r.oneAt(time.Second)
	if first.Asks != marker.Plan {
		t.Fatalf("the guess = %+v", first)
	}
	r.mark(dialogNotice(path, "Claude needs your permission", 6*time.Second))
	got := r.oneAt(7 * time.Second)
	if r.same(got, first, "no plan"); got.Asks != marker.Dialog || got.PlanPreview != "" || got.Prompt != "Claude needs your permission" {
		t.Fatalf("no plan: %+v", got)
	}

	r, path, _ = planRig(t, "")
	r.says("waiting", "permission prompt", 0)
	if first = r.oneAt(time.Second); first.Asks != marker.Dialog {
		t.Fatalf("without a plan to read: %+v", first)
	}
	r.mark(dialogNotice(path, "Claude Code needs your approval for the plan", 6*time.Second))
	got = r.oneAt(7 * time.Second)
	if r.same(got, first, "a plan"); got.Asks != marker.Plan || got.Prompt != "" {
		t.Fatalf("a plan: %+v", got)
	}
	r.file("cfg/plans/a-plan.md", "# Add a cart")
	if got = r.oneAt(20 * time.Second); got.PlanPreview != "Add a cart" {
		t.Fatalf("once it can be read: %+v", got)
	}
	r.w = New(r.w.cfg)
	again := r.oneAt(21 * time.Second)
	if r.same(again, first, "after a restart"); again != got {
		t.Fatalf("after a restart: %+v, before %+v", again, got)
	}
}
