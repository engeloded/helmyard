package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	browserruntime "github.com/engeloded/sessionbay/internal/browser/runtime"
)

// Removal is one uninstall.
type Removal struct {
	StopSessions, Purge bool
	// OtherHome allows the data folder of a SessionBay in another home.
	OtherHome bool
	// After is for tests: an error cuts the uninstall off after the named step.
	After func(step string) error
}

// removal is one run of Uninstall, with the answers to what it asked.
type removal struct {
	h             *Host
	p             paths
	m             *manifest
	installed     bool   // there is a manifest
	other         string // the program in another home that uses this data too
	sessions      []string
	lingerOff     bool
	purge         *purge // nil without --purge
	remote        remoteSetup
	peers         peerKeys
	editorRemoval func(context.Context, bool) error
}

// Uninstall takes out what the manifest lists, and the app's hooks wherever they are. It works
// with a dead daemon, after an install or uninstall that was cut off, and twice. The
// configuration and the data stay unless purged, and the agents' own conversations are never
// touched. Everything is asked before the first change, and the program goes last, so that an
// uninstall that fails can be run again.
func Uninstall(ctx context.Context, h *Host, r Removal) error {
	if h.Env[sessionEnv] != "" {
		return errors.New("this runs inside a SessionBay session, which the uninstall would end halfway: run it in another terminal")
	}
	if err := h.OutsideEditor(); err != nil {
		return err
	}
	u := &removal{h: h}
	if err := u.prepare(ctx, r); err != nil {
		return err
	}
	if h.Editor != nil {
		remove, release, err := h.Editor.BeginUninstall(ctx)
		if err != nil {
			return fmt.Errorf("remove VS Code: %w", err)
		}
		defer release()
		u.editorRemoval = remove
	}
	for _, s := range []struct {
		name string
		do   func(context.Context) error
	}{
		{"sessions", u.stopSessions}, {"unit", u.removeUnit}, {"remote", u.undoRemote}, {"hooks", func(ctx context.Context) error { return h.removeHooks(ctx, u.m, u.p) }},
		{"tmux", func(ctx context.Context) error { return h.endTmux(ctx, u.p) }}, {"editor", u.removeEditor},
		{"browser", func(context.Context) error { return browserruntime.New(u.p.data).Remove() }},
		{"tasks", u.removeTasks},
		{"linger", u.undoLinger}, {"peers", func(context.Context) error { u.removePeers(); return nil }}, {"data", u.deleteData}, {"program", u.removeProgram},
	} {
		if err := s.do(ctx); err != nil {
			return err
		}
		if err := step(r.After, s.name); err != nil {
			return err
		}
	}
	return u.finish()
}

// prepare reads, checks and asks. It changes nothing.
func (u *removal) prepare(ctx context.Context, r Removal) error {
	var err error
	if u.p, err = u.h.resolve(u.h.Env); err != nil {
		return err
	}
	if u.m, err = readManifest(u.p.manifest()); err != nil {
		return err
	}
	if u.other = u.h.foreign(u.m, u.p); u.other != "" {
		if !r.OtherHome {
			return u.h.notYours("uninstall", u.other, u.p)
		}
		u.h.say("warning: the data in %s belongs to the SessionBay at %s too. The sessions, the remote access, "+
			"VS Code, Chromium and the ticket engine go for both, and its service can be stopped: sessionbay install there starts it again", u.p.data, u.other)
		if r.Purge {
			u.h.say("warning: --purge also deletes the record of that install, so its program, service and hooks can then only be removed by hand")
		}
	}
	if u.installed = u.m != nil; !u.installed {
		u.m = &manifest{}
		u.h.say("SessionBay is not installed here: there is no %s.", u.p.manifest())
	}
	u.remote = readRemote(u.p.data)
	u.peers = readPeerKeys(u.h.Home, u.p.program)
	if info, alive := daemon(u.p); alive && !u.ownsUnit() {
		return stillRuns(info.PID)
	}
	if u.sessions, err = u.h.openSessions(ctx, u.p); err != nil {
		return err
	}
	if err := u.h.confirmStop(len(u.sessions), r.StopSessions); err != nil {
		return err
	}
	u.askLinger(ctx)
	u.sayUnread(r.Purge)
	if r.Purge {
		u.purge, err = u.h.confirmPurge(u.p, u.peers)
	}
	return err
}

// ownsUnit says that the daemon can be stopped by its unit, which the installer wrote.
func (u *removal) ownsUnit() bool {
	_, listed := u.m.Files[u.p.unit]
	_, err := os.Lstat(u.p.unit)
	return listed && err == nil
}

// deleteData deletes what is purged. What is kept has to be found again without the unit.
func (u *removal) deleteData(context.Context) error {
	if u.purge == nil {
		if !u.installed {
			return nil
		}
		return u.p.places.Remember(u.h.Home)
	}
	if info, alive := daemon(u.p); alive {
		return stillRuns(info.PID)
	}
	if u.remote.stuck != "" {
		return fmt.Errorf("the service of the tunnel may still run, so --purge keeps the data: stop it with %q and run this again",
			u.remote.stuck)
	}
	return u.purge.delete()
}

func (u *removal) finish() error {
	if u.other != "" && u.purge == nil {
		u.m.leaveTo(u.other, u.p)
		if err := u.m.save(u.p.manifest()); err != nil {
			return err
		}
	} else if err := removeFile(u.p.manifest()); err != nil {
		return err
	}
	if u.purge != nil {
		if err := u.purge.finish(u.h); err != nil {
			return err
		}
	}
	u.sayRemote()
	u.sayPeers()
	for _, dir := range slices.Backward(u.m.Dirs) {
		_ = os.Remove(dir) // only an empty folder goes
	}
	if _, err := os.Stat(u.p.data); u.purge == nil && err == nil {
		u.h.say("Kept: the configuration in %s and the data in %s. --purge removes them.", filepath.Dir(u.p.config), u.p.data)
	}
	if u.installed {
		u.h.say("SessionBay is uninstalled.")
	}
	return nil
}

// openSessions asks the daemon, else tmux.
func (h *Host) openSessions(ctx context.Context, p paths) ([]string, error) {
	if _, alive := daemon(p); alive {
		api, err := h.Open(p.data)
		if err != nil {
			return nil, err
		}
		raw, err := api.Do(ctx, http.MethodGet, "/api/sessions?limit=500", nil)
		if err != nil {
			return nil, err
		}
		var got struct{ Items []struct{ ID string } }
		if err := json.Unmarshal(raw, &got); err != nil {
			return nil, err
		}
		ids := make([]string, len(got.Items))
		for i, item := range got.Items {
			ids[i] = item.ID
		}
		return ids, nil
	}
	out, err := h.tmux(ctx, p, "list-sessions", "-F", "#{session_name}")
	return strings.Fields(out), err
}

// tmux runs a command of the app's own server. Without a server it prints nothing.
func (h *Host) tmux(ctx context.Context, p paths, args ...string) (string, error) {
	if p.socket == "" {
		return "", nil
	}
	if _, err := os.Stat(p.socket); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	out, err := h.Run(ctx, "tmux", append([]string{"-S", p.socket}, args...)...)
	if err != nil {
		if strings.Contains(out, "no server running") || strings.Contains(out, "error connecting") {
			return "", nil
		}
		return "", fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(out))
	}
	return out, nil
}

// confirmStop asks whether the open sessions may be stopped.
func (h *Host) confirmStop(open int, yes bool) error {
	if open == 0 || yes {
		return nil
	}
	if !h.Terminal {
		return fmt.Errorf("%d sessions are open: give --stop-sessions to stop them", open)
	}
	stop, err := h.ask(fmt.Sprintf("%d sessions are open. Stop them? No cancels.", open), false)
	if err == nil && !stop {
		err = errors.New("cancelled, nothing was changed")
	}
	return err
}

// stopSessions stops them through the daemon, which notes that the user did. Without one
// they end with the tmux server.
func (u *removal) stopSessions(ctx context.Context) error {
	if _, alive := daemon(u.p); !alive || len(u.sessions) == 0 {
		return nil
	}
	api, err := u.h.Open(u.p.data)
	if err != nil {
		return err
	}
	for _, id := range u.sessions {
		if _, err := api.Do(ctx, http.MethodPost, "/api/sessions/"+url.PathEscape(id)+"/kill", nil); err != nil {
			return fmt.Errorf("stop session %s: %w", id, err)
		}
	}
	return nil
}

// remove deletes a file that the installer wrote and nobody changed since.
func (h *Host) remove(m *manifest, path string) error {
	content, exists, err := present(path)
	switch {
	case err != nil:
		h.say("kept: %v", err)
		return nil
	case !exists:
		return nil
	case !m.owns(path, hash(content)):
		h.say("kept: %s was changed since the install", path)
		return nil
	}
	return os.Remove(path)
}

// unlisted says that a file stays which no manifest lists.
func (h *Host) unlisted(path string) {
	if _, err := os.Lstat(path); err == nil {
		h.say("kept: %s, which no install.json lists", path)
	}
}

// removeUnit stops the daemon. What follows needs that it has ended.
func (u *removal) removeUnit(ctx context.Context) error {
	h, p := u.h, u.p
	if _, listed := u.m.Files[p.unit]; !listed {
		h.unlisted(p.unit)
		return nil
	}
	stop := func() error { return h.manager().DisableNow(ctx, unitName(p)) }
	if h.mac() {
		stop = func() error { return h.launchd().Unload(ctx) }
	}
	if _, exists, _ := present(p.unit); exists {
		if err := stop(); err != nil {
			if _, alive := daemon(p); alive {
				return fmt.Errorf("the service cannot be stopped: %w", err)
			}
			h.say("warning: %v", err)
		}
	}
	// Before the unit goes, which can be all that names the folders.
	if err := p.places.Remember(h.Home); err != nil {
		return err
	}
	if err := h.remove(u.m, p.unit); err != nil {
		return err
	}
	if !h.mac() {
		if err := h.manager().DaemonReload(ctx); err != nil {
			h.say("warning: %v", err)
		}
	}
	if info, alive := daemon(p); alive {
		return stillRuns(info.PID)
	}
	return nil
}

func (h *Host) endTmux(ctx context.Context, p paths) error {
	if _, err := h.tmux(ctx, p, "kill-server"); err != nil {
		return err
	}
	if p.socket != "" {
		dir := filepath.Dir(p.socket)
		_ = os.Remove(p.socket)
		_ = os.RemoveAll(filepath.Join(dir, "launch")) // the daemon's, for starts of agents
		_ = os.Remove(dir)                             // only an empty folder goes
	}
	return nil
}

func stillRuns(pid int) error {
	return fmt.Errorf("a daemon still runs (pid %d): stop it and run this again", pid)
}

func (u *removal) removeEditor(ctx context.Context) error {
	if u.editorRemoval == nil {
		return nil
	}
	if err := u.editorRemoval(ctx, u.purge != nil); err != nil {
		return fmt.Errorf("remove VS Code: %w", err)
	}
	return nil
}

func (u *removal) removeTasks(ctx context.Context) error {
	if u.h.Tasks == nil {
		return nil
	}
	return u.h.Tasks.Uninstall(ctx)
}

func (u *removal) removeProgram(context.Context) error {
	if info, alive := daemon(u.p); alive {
		return stillRuns(info.PID)
	}
	if !u.installed {
		u.h.unlisted(u.p.program)
		return nil
	}
	if err := u.h.remove(u.m, u.p.previous); err != nil {
		return err
	}
	return u.h.remove(u.m, u.p.program)
}

// askLinger asks whether to turn off what the install turned on. Without an answer it stays.
func (u *removal) askLinger(ctx context.Context) {
	if u.other != "" || !u.m.Linger || !u.h.Terminal || !u.h.manager().Linger(ctx, u.h.UID) {
		return
	}
	off, err := u.h.ask("The install turned linger on; other services may rely on it by now. Turn it off?", false)
	if err != nil {
		u.h.say("\nwarning: linger: %v", err)
	}
	u.lingerOff = off && err == nil
}

// undoLinger never fails the uninstall.
func (u *removal) undoLinger(ctx context.Context) error {
	if !u.m.Linger || !u.h.manager().Linger(ctx, u.h.UID) {
		return nil
	}
	if u.lingerOff {
		err := u.h.manager().SetLinger(ctx, false)
		if err == nil {
			return nil
		}
		u.h.say("warning: %v", err)
	}
	u.h.say("linger stays on; to turn it off: loginctl disable-linger")
	return nil
}
