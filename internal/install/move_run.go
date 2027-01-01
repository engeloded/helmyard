package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/legacy"
	"github.com/engeloded/sessionbay/internal/service"
)

// job is a service of the old name or of the new one.
type job struct{ unit, label, path string }

func (v *move) oldJobs() []job {
	var out []job
	for _, j := range []struct {
		has bool
		job job
	}{
		{v.old.hasUnit, job{legacy.Unit, legacy.Label, v.old.unit}},
		{v.old.hasEditor, job{legacy.EditorUnit, legacy.EditorLabel, v.old.editorUnit}},
		{v.old.hasTunnel, job{legacy.TunnelUnit, legacy.TunnelLabel, v.old.tunnelUnit}},
	} {
		if j.has {
			out = append(out, j.job)
		}
	}
	return out
}

func (h *Host) stopJob(ctx context.Context, j job) error {
	if h.mac() {
		l := h.launchd()
		l.Label = j.label
		return l.Unload(ctx)
	}
	return h.manager().DisableNow(ctx, j.unit)
}

func (h *Host) startJob(ctx context.Context, j job) error {
	if h.mac() {
		l := h.launchd()
		l.Label = j.label
		return l.Load(ctx, j.path)
	}
	systemd := h.manager()
	if err := systemd.Enable(ctx, j.unit); err != nil {
		return err
	}
	return systemd.Restart(ctx, j.unit)
}

// warn says what of going back or of tidying up did not work.
func (v *move) warn(what string, err error) {
	if err != nil {
		v.h.say("warning: %s: %v", what, err)
	}
}

// back adds a step of going back. The steps run in the reverse order.
func (v *move) back(undo func(context.Context)) { v.undo = append(v.undo, undo) }

// run does the move up to the point from which there is no going back.
func (v *move) run(ctx context.Context) (*installation, error) {
	h := v.h
	if err := v.dropCutOff(ctx); err != nil {
		return nil, err
	}
	jobs := v.oldJobs()
	v.back(func(ctx context.Context) {
		h.say("%s runs again, and its data is as it was.", legacy.Title)
		for _, j := range jobs {
			v.warn("start "+j.unit, h.startJob(ctx, j))
		}
	})
	for _, j := range jobs {
		if err := h.stopJob(ctx, j); err != nil {
			return nil, fmt.Errorf("stop %s: %w", j.unit, err)
		}
	}
	if err := step(v.o.After, "stopped"); err != nil {
		return nil, err
	}
	in, err := v.trial(ctx)
	if err != nil {
		return nil, err
	}
	return in, v.cutOver(ctx, in)
}

// dropCutOff takes away what a move that was cut off had made.
func (v *move) dropCutOff(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(v.p.data, moveMark)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(v.p.unit); err == nil {
		v.warn("stop the new service", v.h.stopJob(ctx, job{unitName(v.p), service.Label, v.p.unit}))
	}
	return errors.Join(os.RemoveAll(v.p.configDir), os.RemoveAll(v.p.data))
}

// trial installs the new one beside the old, on a copy of the data without its ledger, and sees that it
// answers. No session is closed for it.
func (v *move) trial(ctx context.Context) (*installation, error) {
	h, old := v.h, v.old
	v.back(func(ctx context.Context) {
		if _, err := os.Stat(v.p.unit); err == nil {
			v.warn("stop the new service", h.stopJob(ctx, job{unitName(v.p), service.Label, v.p.unit}))
		}
		for _, path := range []string{v.p.unit, v.p.program, v.p.configDir, v.p.data} {
			v.warn("remove "+path, os.RemoveAll(path))
		}
		if !h.mac() {
			v.warn("reload systemd", h.manager().DaemonReload(ctx))
		}
	})
	if err := os.MkdirAll(v.p.data, 0o700); err != nil {
		return nil, err
	}
	if err := writeFile(filepath.Join(v.p.data, moveMark), []byte("{}\n"), 0o600); err != nil {
		return nil, err
	}
	if err := v.copy(); err != nil {
		return nil, fmt.Errorf("copy the data: %w", err)
	}
	m := &manifest{Files: map[string]string{}, Before: map[string]string{}, Linger: old.m.Linger, Answers: old.m.Answers}
	m.Hooks = append(m.Hooks, old.m.Hooks...)
	for _, dir := range old.m.Dirs {
		if !strings.Contains(dir, legacy.Name) {
			m.Dirs = append(m.Dirs, dir)
		}
	}
	if err := m.save(v.p.manifest()); err != nil {
		return nil, err
	}
	o := v.o
	no, withService := false, old.hasUnit
	o.Hooks, o.VSCode, o.Service = &no, nil, &withService
	o.After = v.o.After
	in := &installation{h: h, o: o}
	if err := in.prepare(ctx); err != nil {
		return nil, err
	}
	if err := in.apply(ctx); err != nil {
		return nil, err
	}
	return in, nil
}

// cutOver closes the old terminals, takes the ledger over and replaces what points at the old program.
func (v *move) cutOver(ctx context.Context, in *installation) error {
	h, old := v.h, v.old
	fresh := job{unitName(v.p), service.Label, v.p.unit}
	if old.hasUnit {
		if err := h.stopJob(ctx, fresh); err != nil {
			return fmt.Errorf("stop the new service: %w", err)
		}
	}
	if err := v.copyLedger(ctx); err != nil {
		return fmt.Errorf("take over the sessions: %w", err)
	}
	if err := step(v.o.After, "ledger"); err != nil {
		return err
	}
	if _, err := h.tmux(ctx, paths{socket: old.socket}, "kill-server"); err != nil {
		return err
	}
	v.closed = true
	if err := v.replaceHooks(in); err != nil {
		return err
	}
	if old.peers {
		path := authkeys.Path(h.Home)
		if err := v.keep(path); err != nil {
			return err
		}
		if err := authkeys.Adopt(path, legacy.PeerMark, old.program, v.p.program); err != nil {
			return err
		}
	}
	if old.hasUnit {
		if err := h.startJob(ctx, fresh); err != nil {
			return fmt.Errorf("start the new service: %w", err)
		}
		if err := in.healthy(ctx); err != nil {
			return fmt.Errorf("the new service did not answer: %w", err)
		}
	}
	if err := step(v.o.After, "health"); err != nil {
		return err
	}
	if old.hasTunnel {
		if err := v.moveTunnel(ctx); err != nil {
			return fmt.Errorf("the tunnel: %w", err)
		}
	}
	return os.Remove(filepath.Join(v.p.data, moveMark))
}

// keep notes a file of the user's as it is, so that going back puts it back.
func (v *move) keep(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	v.back(func(context.Context) { v.warn("restore "+path, writeFile(path, raw, info.Mode().Perm())) })
	return nil
}

func (v *move) replaceHooks(in *installation) error {
	for _, file := range v.old.hookFiles {
		if err := v.keep(file.Path); err != nil {
			return err
		}
		if _, err := hooks.UninstallTagged(file, legacy.HookTag, false); err != nil {
			return err
		}
		result, err := hooks.Install(file, v.p.program, false)
		if err != nil {
			return err
		}
		for _, warning := range result.Warnings {
			v.h.say("%s: warning: %s", file.Path, strings.ReplaceAll(warning, `"sessionbay `, `"`+in.command()+" "))
		}
	}
	return nil
}

// moveTunnel writes the tunnel's service anew for the copied files. The tunnel at Cloudflare stays as it is.
func (v *move) moveTunnel(ctx context.Context) error {
	raw, err := os.ReadFile(v.old.tunnelUnit)
	if err != nil {
		return err
	}
	text := v.paths().replace(string(raw))
	for _, name := range [][2]string{{legacy.TunnelLabel, service.Label + ".tunnel"}, {"Written by " + legacy.Name + " ", "Written by " + appName + " "},
		{"edit " + legacy.Name + "-tunnel", "edit " + appName + "-tunnel"}} {
		text = strings.ReplaceAll(text, name[0], name[1])
	}
	unit := appName + "-tunnel.service"
	path := filepath.Join(filepath.Dir(v.old.tunnelUnit), unit)
	if v.h.mac() {
		path = filepath.Join(filepath.Dir(v.old.tunnelUnit), service.Label+".tunnel.plist")
	}
	j := job{unit, service.Label + ".tunnel", path}
	if err := writeFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	v.back(func(ctx context.Context) {
		v.warn("stop "+unit, v.h.stopJob(ctx, j))
		v.warn("remove "+path, os.Remove(path))
	})
	if !v.h.mac() {
		if err := v.h.manager().DaemonReload(ctx); err != nil {
			return err
		}
	}
	return v.h.startJob(ctx, j)
}

// clean removes the old program and services, which the new one has replaced. The data stays.
func (v *move) clean(ctx context.Context) {
	h, old := v.h, v.old
	for _, path := range []string{old.program, old.program + ".previous", old.unit, old.editorUnit, old.tunnelUnit} {
		if path == old.editorUnit || path == old.tunnelUnit {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				v.warn("remove "+path, err)
			}
			continue
		}
		v.warn("remove "+path, h.remove(old.m, path))
	}
	if !h.mac() {
		v.warn("reload systemd", h.manager().DaemonReload(ctx))
	}
}

// after says what is left to the user, once all is done.
func (v *move) after() {
	h, old := v.h, v.old
	if old.peers || old.servers {
		h.say("Now update SessionBay on the connected servers too, with the one-line installer: until then they are not connected.")
	}
	if old.hadMCP {
		h.say("For the MCP server of the tasks, run: %s tasks install --mcp", Command(h.Home, h.Env["PATH"]))
	}
	h.say("An MCP server or a script of your own that runs %s has to run %s now.", legacy.Name, appName)
	h.say("The old configuration and data stay in %s and %s. Delete them when all is well.", old.configDir, old.data)
}
