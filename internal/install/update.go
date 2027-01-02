package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/update"
)

const (
	ledgerName = "ledger.db"
	// installTimeout is longer than an installer waits for its daemon.
	installTimeout = 10 * time.Minute
	stagePrefix    = "stage-"
)

// installArgs are how the program of another version is told to install itself. Each later release
// has to take them. The hooks, the service and VS Code stay as they are, and no login is printed.
var installArgs = []string{"install", "--no-vscode", "--no-login"}

// Upgrade is one update from the running version to a release.
type Upgrade struct {
	// Program is the running program, which has to be the installed one, and Version and Commit are its.
	Program, Version, Commit string
	// To is the release that the user approved, and Fetch puts its program at a path.
	To    string
	Fetch func(ctx context.Context, path string) error
}

// Updatable says why the program cannot be updated: it can when the installer put it there.
func Updatable(h *Host, program string) error {
	_, _, err := h.installed(program)
	return err
}

func (h *Host) installed(program string) (paths, *manifest, error) {
	p, err := h.resolve(h.Env)
	if err != nil {
		return p, nil, err
	}
	m, err := readManifest(p.manifest())
	if err != nil {
		return p, nil, err
	}
	is, running := os.Stat(program)
	at, there := os.Stat(p.program)
	if m == nil || running != nil || there != nil || !os.SameFile(is, at) {
		return p, nil, errors.New("this is not the program that the installer put into ~/.local/bin: run install.sh of the new release")
	}
	return p, m, nil
}

type upgrade struct {
	h *Host
	o Upgrade
	p paths
	r *update.Record
	// service says that the installer looks after the daemon.
	service  bool
	stage    string
	release  func() // ends the holding of signals, nil before it
	next, me string // the programs of the new version and of this one, in the stage
}

// Update fetches a release and has its own installer put it in place, which restarts the daemon and
// waits for its answer. When that fails, this version is put back, with the database as it was. The
// sessions live on. It goes on by itself once the installer has begun, also when ctx ends.
func Update(ctx context.Context, h *Host, o Upgrade) error {
	if err := h.OutsideEditor(); err != nil {
		return err
	}
	if !update.Newer(o.To, o.Version) {
		return fmt.Errorf("%s is not newer than %s, which is installed", o.To, o.Version)
	}
	u := &upgrade{h: h, o: o}
	var m *manifest
	var err error
	if u.p, m, err = h.installed(o.Program); err != nil {
		return err
	}
	u.service = choose(nil, m.Answers.Service, true)
	if u.r, err = update.Begin(u.p.data, o.Version, o.To); err != nil {
		return err
	}
	if editor.Switching(u.p.data) {
		cause := errors.New("VS Code has an interrupted update: retry it or repair VS Code before updating SessionBay")
		return errors.Join(cause, u.r.End(update.Failed, cause))
	}
	phase, cause := u.run(ctx)
	if u.stage != "" {
		if err := os.RemoveAll(u.stage); err != nil {
			h.say("warning: %v", err)
		}
	}
	err = errors.Join(cause, u.r.End(phase, cause))
	if u.release != nil {
		u.release()
	}
	return err
}

func (u *upgrade) run(ctx context.Context) (update.Phase, error) {
	if err := u.prepare(ctx); err != nil {
		return update.Failed, err
	}
	// Half an install is worse than either version, so from here on nothing cuts it off.
	u.release = holdSignals()
	if err := ctx.Err(); err != nil {
		return update.Failed, err
	}
	ctx = context.WithoutCancel(ctx)
	if err := u.r.Enter(update.Installing); err != nil {
		return update.Failed, err
	}
	u.h.say("Installing SessionBay %s. This cannot be interrupted ...", u.o.To)
	cause := u.install(ctx, u.next)
	if cause == nil {
		if !u.service {
			u.h.say("There is no service: end sessionbay serve and start it again.")
		}
		if err := os.RemoveAll(u.kept()); err != nil {
			u.h.say("warning: %v", err)
		}
		return update.Done, nil
	}
	if u.untouched(ctx) {
		return update.Failed, fmt.Errorf("nothing was changed: %w", cause)
	}
	u.h.say("%v\nGoing back to SessionBay %s ...", cause, u.o.Version)
	if err := u.r.Enter(update.GoingBack); err != nil {
		u.h.say("warning: %v", err)
	}
	if err := u.goBack(ctx); err != nil {
		return update.Failed, fmt.Errorf("%w. Going back to %s failed too: %w", cause, u.o.Version, err)
	}
	return update.WentBack, fmt.Errorf("SessionBay %s did not work, so %s is back: %w", u.o.To, u.o.Version, cause)
}

// prepare fetches the new program and copies this one. It changes nothing that is installed.
func (u *upgrade) prepare(ctx context.Context) error {
	folder := filepath.Join(u.p.data, update.FolderName)
	old, err := filepath.Glob(filepath.Join(folder, stagePrefix+"*")) // of one that was cut off
	if err != nil {
		return err
	}
	for _, path := range old {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	if u.stage, err = os.MkdirTemp(folder, stagePrefix); err != nil {
		return err
	}
	u.next, u.me = filepath.Join(u.stage, "next"), filepath.Join(u.stage, "previous")
	u.h.say("Downloading SessionBay %s ...", u.o.To)
	if err := u.o.Fetch(ctx, u.next); err != nil {
		return err
	}
	// It runs here, and is what it should be.
	out, err := u.h.Run(ctx, u.next, "version")
	if err != nil || !strings.HasPrefix(out, "sessionbay "+u.o.To+" ") {
		return fmt.Errorf("the downloaded program is not SessionBay %s, or does not run here: %s", u.o.To, lastLine(out, err))
	}
	return copyFile(u.p.program, u.me)
}

func copyFile(from, to string) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// install has a program install itself.
func (u *upgrade) install(ctx context.Context, program string) error {
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	out, err := u.h.Run(ctx, program, installArgs...)
	u.h.say("%s", strings.TrimRight(out, "\n"))
	if err != nil {
		return errors.New(lastLine(out, err))
	}
	return nil
}

// lastLine is what a command that failed said last.
func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), "sessionbay: "); last != "" {
		return last
	}
	return fmt.Sprint(err)
}

// untouched says that the installer gave up before it changed anything.
func (u *upgrade) untouched(ctx context.Context) bool {
	m, err := readManifest(u.p.manifest())
	if err != nil || m == nil || m.Version != u.o.Version {
		return false
	}
	now, _, err := present(u.p.program)
	before, _, other := present(u.me)
	if err != nil || other != nil || hash(now) != hash(before) {
		return false
	}
	return !u.service || u.h.runs(ctx, u.p, u.o.Version, u.o.Commit) == nil
}

// goBack puts this version back. The daemon is stopped first, since the database may have to go back
// too: this version cannot read one that a newer one has upgraded.
func (u *upgrade) goBack(ctx context.Context) error {
	if u.service {
		if err := u.stop(ctx); err != nil {
			u.h.say("warning: %v", err)
		}
		changed, err := store.GoBack(filepath.Join(u.p.data, ledgerName), u.r.StartedAt())
		if err != nil {
			// This version could not run with it, so the new one gets another chance.
			return errors.Join(err, u.start(ctx))
		}
		if changed {
			u.h.say("The database is again as it was before the update.")
		}
	}
	if err := u.install(ctx, u.me); err != nil {
		return u.recover(ctx, err)
	}
	return nil
}

// kept is where this version's program stays when it could not install itself again.
func (u *upgrade) kept() string {
	return filepath.Join(u.p.data, update.FolderName, "sessionbay-"+u.o.Version)
}

// recover starts this version without its installer, which failed with cause, and says how to
// finish by hand.
func (u *upgrade) recover(ctx context.Context, cause error) error {
	program, _, err := present(u.me)
	if err == nil {
		err = os.Rename(u.me, u.kept())
	}
	if err != nil {
		return errors.Join(cause, err)
	}
	command := "'" + strings.ReplaceAll(u.kept(), "'", `'\''`) + "' install --no-vscode"
	if u.service { // the installer may have left it either way
		if err := u.stop(ctx); err != nil {
			u.h.say("warning: %v", err)
		}
	}
	// The new version would upgrade the database again, so it is not started.
	state := "Its daemon was started again"
	if err := writeFile(u.p.program, program, 0o755); err != nil {
		state = fmt.Sprintf("Its daemon does not run (%v)", err)
	} else if !u.service {
		state = "Its program is in place"
	} else if err := u.start(ctx); err != nil {
		state = fmt.Sprintf("Its daemon could not be started (%v)", err)
	}
	return fmt.Errorf("%w. %s. To put it back in full, run: %s", cause, state, command)
}

func (u *upgrade) stop(ctx context.Context) error {
	if u.h.mac() {
		return u.h.launchd().Unload(ctx)
	}
	return u.h.manager().Stop(ctx, unitName(u.p))
}

func (u *upgrade) start(ctx context.Context) error {
	if u.h.mac() {
		return u.h.launchd().Load(ctx, u.p.unit)
	}
	return u.h.manager().Restart(ctx, unitName(u.p))
}
