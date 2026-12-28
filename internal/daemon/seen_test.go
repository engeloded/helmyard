package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/store"
	"github.com/engeloded/helmyard/internal/supervisor"
	"github.com/engeloded/helmyard/internal/watcher"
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
	r.check(d.store.SeeTurn(row.ID, row.ConversationID, time.Now()))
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
	r.check(d.Close())
}
