package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// What cannot be found out about one session keeps nothing from the others.
func TestObserveGoesOnPastASessionThatCannotBeRead(t *testing.T) {
	r := newRig(t)
	d, err := Start(context.Background(), r.opts)
	r.check(err)
	launch := func() store.Session {
		row, err := d.supervisor.Launch(context.Background(), supervisor.LaunchRequest{
			Agent: supervisor.AgentSpec{Name: "claude", Harness: store.HarnessClaude}, Cwd: filepath.Join(r.dir, "work"), Prompt: "begin"})
		r.check(err)
		return row
	}
	broken, fine := launch(), launch()
	run, err := d.store.LatestRun(broken.ID)
	r.check(err)
	records, err := filepath.Glob(filepath.Join(r.opts.DataDir, "*exit*"))
	if err != nil || len(records) != 1 {
		t.Fatalf("the folder of exit records: %v, %v", records, err)
	}
	r.check(os.Mkdir(filepath.Join(records[0], run.ID+".json"), 0o700)) // a folder cannot be read as a record
	if _, err := d.supervisor.AgentEnded(broken.ID); err == nil {
		t.Fatal("it can be read")
	}
	before := d.asked.last.At
	r.check(d.observe(context.Background()))
	if !d.asked.last.At.After(before) {
		t.Fatal("nothing was looked at")
	}
	if ended, err := d.supervisor.AgentEnded(fine.ID); err != nil || ended {
		t.Fatalf("the other: %v, %v", ended, err)
	}
	r.check(os.Remove(filepath.Join(records[0], run.ID+".json")))
}
