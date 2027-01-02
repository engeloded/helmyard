package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/supervisor"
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

func TestAFolderThatTimeMachineAlreadyLeavesOutIsNotExcludedAgain(t *testing.T) {
	for _, one := range []struct {
		answer string
		added  bool
	}{{"[Excluded]    /run", false}, {"[Included]    /run", true}} {
		var verbs []string
		run := func(_ context.Context, args ...string) ([]byte, error) {
			verbs = append(verbs, args[0])
			return []byte(one.answer), nil
		}
		if err := excludeFromBackup(run, "/run"); err != nil || slices.Contains(verbs, "addexclusion") != one.added {
			t.Errorf("%q: %v, %v", one.answer, verbs, err)
		}
	}
}
