package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/watcher"
)

// A finished turn that the user has seen waits for nobody, also after a restart, while the signals
// that scripts read still say that it stands.
func TestASeenTurnWaitsNoMore(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	d, err := Start(ctx, r.opts)
	r.check(err)
	row, err := d.supervisor.Launch(ctx, supervisor.LaunchRequest{
		Agent: supervisor.AgentSpec{Name: "claude", Harness: store.HarnessClaude}, Cwd: filepath.Join(r.dir, "work"), Prompt: "begin"})
	r.check(err)
	r.check(d.observe(ctx))
	row, err = d.store.GetSession(row.ID)
	r.check(err)
	if row.ConversationID == "" {
		t.Fatalf("no conversation: %+v", row)
	}
	raw, err := json.Marshal(marker.Marker{Conversation: row.ConversationID, Harness: store.HarnessClaude, Cwd: row.Cwd, SessionID: row.ID,
		Asks: marker.Message, WrittenAt: time.Now()})
	r.check(err)
	r.check(os.MkdirAll(marker.Dir(r.opts.DataDir), 0o700))
	r.check(os.WriteFile(filepath.Join(marker.Dir(r.opts.DataDir), row.ConversationID+".json"), raw, 0o600))

	r.check(d.observe(ctx))
	waits := d.Waits()
	if len(waits) != 1 || d.activity.now()[row.ID] != watcher.Finished {
		t.Fatalf("before: %+v, %q", waits, d.activity.now()[row.ID])
	}
	r.check(d.store.SeeTurn(row.ID, row.ConversationID, waits[0].TurnEnd))
	stands := func(d *Daemon) {
		t.Helper()
		r.check(d.observe(ctx))
		if waits := d.Waits(); len(waits) != 0 || d.activity.now()[row.ID] != watcher.Idle {
			t.Fatalf("after: %+v, %q", waits, d.activity.now()[row.ID])
		}
		signals, _, err := d.store.Signals(ctx, store.SignalFilter{Limit: 100})
		r.check(err)
		for _, one := range signals {
			if one.SessionID == row.ID && one.Kind == store.SignalFinished {
				if !one.Stands {
					t.Fatalf("the signal no longer stands: %+v", one)
				}
				return
			}
		}
		t.Fatalf("no signal says that it finished: %+v", signals)
	}
	stands(d)
	r.check(d.Close())
	d, err = Start(ctx, r.opts)
	r.check(err)
	stands(d)
	r.check(d.store.MarkUnread(row.ID, row.ConversationID, time.Now()))
	r.check(d.Close())
	d, err = Start(ctx, r.opts)
	r.check(err)
	r.check(d.observe(ctx))
	if restored := d.Waits(); len(restored) != 1 || restored[0].TurnKey != notifier.UnreadKey(row.ConversationID) || d.activity.now()[row.ID] != watcher.Finished {
		t.Fatalf("reopened: %+v, %q", restored, d.activity.now()[row.ID])
	}
	r.check(d.store.SeeTurn(row.ID, row.ConversationID, d.Waits()[0].TurnEnd))
	stands(d)
	r.check(d.Close())
}

// A ledger that cannot say what has been seen must not keep a question from being told.
func TestAQuestionIsToldWithoutWhatWasSeen(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	d, err := Start(ctx, r.opts)
	r.check(err)
	defer func() { r.check(d.Close()) }()
	row, err := d.supervisor.Launch(ctx, supervisor.LaunchRequest{
		Agent: supervisor.AgentSpec{Name: "claude", Harness: store.HarnessClaude}, Cwd: filepath.Join(r.dir, "work"), Prompt: "begin"})
	r.check(err)
	r.check(d.observe(ctx))
	row, err = d.store.GetSession(row.ID)
	r.check(err)
	raw, err := json.Marshal(marker.Marker{Conversation: row.ConversationID, Harness: store.HarnessClaude, Cwd: row.Cwd, SessionID: row.ID,
		Asks: marker.Dialog, Prompt: "May I?", WrittenAt: time.Now()})
	r.check(err)
	r.check(os.MkdirAll(marker.Dir(r.opts.DataDir), 0o700))
	r.check(os.WriteFile(filepath.Join(marker.Dir(r.opts.DataDir), row.ConversationID+".json"), raw, 0o600))

	// The ledger of this test alone.
	found, err := filepath.Glob(filepath.Join(r.opts.DataDir, "*.db"))
	r.check(err)
	if len(found) != 1 {
		t.Fatalf("ledger: %v", found)
	}
	db, err := sql.Open("sqlite", found[0])
	r.check(err)
	defer db.Close()
	_, err = db.Exec(`DROP TABLE seen_turns`)
	r.check(err)

	if err := d.observe(ctx); err == nil {
		t.Fatal("the failure is not told")
	}
	if waits := d.Waits(); len(waits) != 1 {
		t.Fatalf("waits: %+v", waits)
	}
}

// A turn that ended before the session was restarted is nowhere on record, and the session can still be
// marked unread: the mark is the user's own.
func TestAnIdleSessionCanBeMarkedUnreadAfterARestartOfItsAgent(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	d, err := Start(ctx, r.opts)
	r.check(err)
	defer func() { r.check(d.Close()) }()
	row, err := d.supervisor.Launch(ctx, supervisor.LaunchRequest{
		Agent: supervisor.AgentSpec{Name: "claude", Harness: store.HarnessClaude}, Cwd: filepath.Join(r.dir, "work"), Prompt: "begin"})
	r.check(err)
	r.check(d.observe(ctx))
	row, err = d.store.GetSession(row.ID)
	r.check(err)
	raw, err := json.Marshal(marker.Marker{Conversation: row.ConversationID, Harness: store.HarnessClaude, Cwd: row.Cwd, SessionID: row.ID,
		Asks: marker.Message, WrittenAt: time.Now().Add(-time.Hour)}) // of the run before
	r.check(err)
	r.check(os.MkdirAll(marker.Dir(r.opts.DataDir), 0o700))
	r.check(os.WriteFile(filepath.Join(marker.Dir(r.opts.DataDir), row.ConversationID+".json"), raw, 0o600))
	r.check(d.observe(ctx))
	if waits := d.Waits(); len(waits) != 0 {
		t.Fatalf("before: %+v", waits)
	}

	r.check(d.store.MarkUnread(row.ID, row.ConversationID, time.Now()))
	// The agent of this rig says nothing of itself, so the session is given what an idle one says.
	d.activity.claudeNow = func(string) map[string]harness.ClaudeProcess {
		return map[string]harness.ClaudeProcess{row.ConversationID: {Status: "idle"}}
	}
	r.check(d.observe(ctx))
	waits := d.Waits()
	if len(waits) != 1 || waits[0].TurnKey != notifier.UnreadKey(row.ConversationID) || waits[0].Message != "Marked unread" ||
		d.activity.now()[row.ID] != watcher.Finished {
		t.Fatalf("marked: %+v, %q", waits, d.activity.now()[row.ID])
	}
	// After a restart of the daemon nothing tells for a moment how it stands, and it is taken to work: the
	// mark stays.
	r.check(d.Close())
	d, err = Start(ctx, r.opts)
	r.check(err)
	says := func(status string) {
		t.Helper()
		d.claudes.read = func(string) map[string]harness.ClaudeProcess {
			return map[string]harness.ClaudeProcess{row.ConversationID: {Status: status}}
		}
		d.activity.claudeNow = d.claudes.read
		r.check(d.observe(ctx))
	}
	says("later")
	if !d.activity.heldNow()[row.ID] || d.activity.now()[row.ID] != watcher.Working {
		t.Fatalf("not held: %q", d.activity.now()[row.ID])
	}
	says("idle")
	if waits := d.Waits(); len(waits) != 1 || d.activity.now()[row.ID] != watcher.Finished {
		t.Fatalf("after a held standing: %+v, %q", waits, d.activity.now()[row.ID])
	}
	// A command that was left running is no use of the session by the user.
	says("shell")
	if !d.activity.leftNow()[row.ID] || d.activity.now()[row.ID] != watcher.Working {
		t.Fatalf("with a command: %q", d.activity.now()[row.ID])
	}
	says("idle")
	if waits := d.Waits(); len(waits) != 1 {
		t.Fatalf("after a command: %+v", waits)
	}
	// Work takes it away for good, also when no hook tells how the work ended.
	says("busy")
	says("idle")
	if waits := d.Waits(); len(waits) != 0 || d.activity.now()[row.ID] != watcher.Idle {
		t.Fatalf("after work: %+v, %q", waits, d.activity.now()[row.ID])
	}
}
