package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/service"
	"github.com/engeloded/sessionbay/internal/update"
)

// updating is an installed 1.0.0 whose installers are played by the installer of this program.
type updating struct {
	*rig
	o Upgrade
	// broken has the new version not answer, and early has its installer give up at once.
	broken, early bool
	// stuck has the installer of this version fail on the way back.
	stuck  bool
	during func() // what happens while the new version installs itself
	says   string // what the new program says it is
}

func newUpdating(t *testing.T, r *rig) *updating {
	t.Helper()
	r.check(r.install())
	r.active = true
	u := &updating{rig: r, says: "sessionbay 1.1.0 (commit new)\n"}
	u.o = Upgrade{Program: r.paths().program, Version: "1.0.0", Commit: "abc", To: "1.1.0",
		Fetch: func(_ context.Context, path string) error { return os.WriteFile(path, []byte("program two"), 0o700) }}
	base := r.host.Run
	r.host.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		program := filepath.Base(name)
		if program != "next" && program != "previous" {
			return base(ctx, name, args...)
		}
		r.calls = append(r.calls, program+" "+strings.Join(args, " "))
		if args[0] == "version" {
			return u.says, nil
		}
		if program == "next" && u.during != nil {
			u.during()
		}
		if program == "previous" && u.stuck {
			return "sessionbay: the disk is full\n", errors.New("exit status 1")
		}
		if program == "next" && u.early {
			return "sessionbay: no room\n", errors.New("exit status 1")
		}
		inner := *r.host
		inner.Run = base
		o := Options{Source: name, Version: "1.0.0", Commit: "abc", Timeout: r.options.Timeout}
		r.health = "1.0.0"
		if program == "next" {
			o.Version = "1.1.0"
			if !u.broken {
				r.health = "1.1.0"
			}
		}
		if err := Install(ctx, &inner, o); err != nil {
			return "journal\nsessionbay: " + err.Error() + "\n", err
		}
		return "installed\n", nil
	}
	r.calls = nil
	return u
}

func (u *updating) update() (update.Job, error) {
	u.t.Helper()
	err := Update(context.Background(), u.host, u.o)
	job, bad := update.Last(u.paths().data)
	u.check(bad)
	if job == nil {
		job = &update.Job{}
	}
	return *job, err
}

func TestUpdateRunsTheNewInstaller(t *testing.T) {
	u := newUpdating(t, newRig(t))
	job, err := u.update()
	p := u.paths()
	if err != nil || job.Phase != update.Done || u.read(p.program) != "program two" || u.read(p.previous) != "program one" {
		t.Fatalf("%v %+v", err, job)
	}
	if !slices.Contains(u.calls, "next install --no-vscode --no-login") {
		t.Errorf("%q", u.calls)
	}
	if left, _ := filepath.Glob(filepath.Join(p.data, "update", stagePrefix+"*")); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

func TestAnUpdateThatDoesNotWorkGoesBack(t *testing.T) {
	for name, c := range map[string]struct {
		r    func(*testing.T) *rig
		stop string
	}{
		"linux": {newRig, "systemctl --user stop sessionbay.service"},
		"mac":   {newMac, "launchctl bootout gui/1000/" + service.Label},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpdating(t, c.r(t))
			u.broken = true
			job, err := u.update()
			if err == nil || job.Phase != update.WentBack || !strings.Contains(job.Error, "no answer of the new version") {
				t.Fatalf("%v %+v", err, job)
			}
			p := u.paths()
			if u.read(p.program) != "program one" || !strings.Contains(u.read(p.manifest()), `"version": "1.0.0"`) {
				t.Error("the old version is not back")
			}
			last := -1
			for i, call := range u.calls {
				if call == c.stop {
					last = i
				}
			}
			if last < 0 || last > slices.Index(u.calls, "previous install --no-vscode --no-login") || last < slices.Index(u.calls, "next install --no-vscode --no-login") {
				t.Errorf("the daemon is not stopped before the way back: %q", u.calls)
			}
		})
	}
}

// A signal that got through would end this test too.
func TestAnInstallUnderWayIsNotInterrupted(t *testing.T) {
	u := newUpdating(t, newRig(t))
	u.during = func() {
		for range 2 {
			for _, s := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGPIPE, syscall.SIGHUP} {
				u.check(syscall.Kill(os.Getpid(), s))
				time.Sleep(20 * time.Millisecond)
			}
		}
		if _, err := update.Begin(u.paths().data, "1.0.0", "1.1.0"); !errors.Is(err, update.ErrBusy) {
			t.Errorf("the lock is not held: %v", err)
		}
	}
	job, err := u.update()
	if err != nil || job.Phase != update.Done {
		t.Fatalf("%v %+v", err, job)
	}
	if !strings.Contains(u.out.String(), "cannot be interrupted") {
		t.Errorf("not said: %s", u.out.String())
	}
}

func TestAWayBackThatFailsStillStartsTheDaemon(t *testing.T) {
	for name, c := range map[string]struct {
		r     func(*testing.T) *rig
		start string
	}{
		"linux": {newRig, "systemctl --user restart sessionbay.service"},
		"mac":   {newMac, "launchctl bootstrap gui/1000"},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpdating(t, c.r(t))
			u.broken, u.stuck = true, true
			job, err := u.update()
			if err == nil || job.Phase != update.Failed || !strings.Contains(job.Error, "the disk is full") {
				t.Fatalf("%v %+v", err, job)
			}
			back := slices.Index(u.calls, "previous install --no-vscode --no-login")
			if back < 0 || !slices.ContainsFunc(u.calls[back:], func(call string) bool { return strings.HasPrefix(call, c.start) }) {
				t.Errorf("the daemon was not started again: %q", u.calls)
			}
			kept := filepath.Join(u.paths().data, "update", "sessionbay-1.0.0")
			if !strings.Contains(job.Error, "'"+kept+"' install --no-vscode") || u.read(kept) != "program one" {
				t.Errorf("no command that puts it back: %s", job.Error)
			}
			// The next update that works needs it no more.
			u.broken, u.stuck = false, false
			u.o.Program = u.paths().program
			if job, err := u.update(); err != nil || job.Phase != update.Done {
				t.Fatalf("%v %+v", err, job)
			}
			if _, err := os.Stat(kept); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("still kept: %v", err)
			}
		})
	}
}

func TestAnUpdateThatIsRefusedChangesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(u *updating)
		says  string
		phase update.Phase // "" where none was begun
	}{
		"no download":        {func(u *updating) { u.o.Fetch = func(context.Context, string) error { return errors.New("offline") } }, "offline", update.Failed},
		"another program":    {func(u *updating) { u.says = "sessionbay 0.9.0 (commit x)\n" }, "is not SessionBay 1.1.0", update.Failed},
		"the installer":      {func(u *updating) { u.early, u.health = true, "1.0.0" }, "nothing was changed: no room", update.Failed},
		"an older version":   {func(u *updating) { u.o.To = "0.9.0" }, "is not newer", ""},
		"the same version":   {func(u *updating) { u.o.To = "1.0.0" }, "is not newer", ""},
		"a program not ours": {func(u *updating) { u.o.Program = u.source }, "install.sh", ""},
		"in the editor":      {func(u *updating) { u.host.InEditor = true }, "another terminal", ""},
	} {
		t.Run(name, func(t *testing.T) {
			u := newUpdating(t, newRig(t))
			c.spoil(u)
			before := u.tree()
			job, err := u.update()
			if err == nil || !strings.Contains(err.Error(), c.says) || job.Phase != c.phase {
				t.Fatalf("%v %+v", err, job)
			}
			after := u.tree()
			for path := range after {
				if strings.Contains(path, "/sessionbay/update") {
					delete(after, path)
				}
			}
			for path, content := range before {
				if after[path] != content {
					t.Errorf("%s changed", path)
				}
			}
			if len(after) != len(before) || u.called("systemctl --user stop") != 0 {
				t.Errorf("%q", u.calls)
			}
		})
	}
}
