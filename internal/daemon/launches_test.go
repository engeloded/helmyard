package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/helmyard/internal/envelope"
	"github.com/engeloded/helmyard/internal/procfs"
	"github.com/engeloded/helmyard/internal/supervisor"
)

func TestLaunchesOfAnEarlierBootAreRemoved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	launches := supervisor.LaunchDir(dir)
	if _, err := envelope.Write(launches, envelope.Launch{RunID: "a", Argv: []string{"/bin/true"}, Cwd: "/"}); err != nil {
		t.Fatal(err)
	}
	excluded := ""
	exclude := func(dir string) error { excluded = dir; return errors.New("only logged") }
	for _, one := range []struct {
		booted time.Time
		left   int
	}{{time.Now().Add(-time.Minute), 1}, {time.Now().Add(time.Minute), 0}} {
		if err := guardLaunches(dir, procfs.Boot{ID: "b", StartedAt: one.booted}, exclude); err != nil {
			t.Fatal(err)
		}
		if left, err := envelope.Leftovers(launches); err != nil || len(left) != one.left || excluded != dir {
			t.Errorf("%v, %v, %q", left, err, excluded)
		}
	}
	other := filepath.Join(t.TempDir(), "run")
	if err := guardLaunches(other, procfs.Boot{}, exclude); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(other); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("%v, %v", info, err)
	}
}
