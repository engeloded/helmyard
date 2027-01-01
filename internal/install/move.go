package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/editor"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/legacy"
	"github.com/engeloded/sessionbay/internal/service"
)

// An install under the earlier name is moved in one run (package legacy has the names). Its sessions
// stay open, and everything can go back, until the new daemon has answered with a copy of the data
// that holds no sessions yet. Only then are they closed, and recovery reopens them from the ledger.
// The old configuration and data are never changed: they are the backup.

// moveMark is in the new data folder while a move is under way. One that is found at the start is of a
// move that was cut off, whose copies are made anew.
const moveMark = "move.json"

// earlier is the install under the old name.
type earlier struct {
	m                                *manifest
	program, data, configDir, socket string
	unit, editorUnit, tunnelUnit     string
	hasUnit, hasEditor, hasTunnel    bool
	sessions                         int
	busy                             []string
	hookFiles                        []hooks.File
	peers, servers, editorOn, hadMCP bool
}

// move is one run of moving an install.
type move struct {
	h    *Host
	o    Options
	old  *earlier
	p    paths // of the new one
	undo []func(context.Context)
	// closed says that the old terminals are gone, which going back cannot change.
	closed bool
}

// findEarlier returns nil where there is nothing to move.
func (h *Host) findEarlier(p paths) (*earlier, error) {
	base := func(name string, fallback ...string) string {
		if dir := h.Env[name]; filepath.IsAbs(dir) {
			return dir
		}
		return filepath.Join(append([]string{h.Home}, fallback...)...)
	}
	old := &earlier{
		program:   filepath.Join(h.Home, ".local", "bin", legacy.Name),
		data:      filepath.Join(base("XDG_DATA_HOME", ".local", "share"), legacy.Name),
		configDir: filepath.Join(base("XDG_CONFIG_HOME", ".config"), legacy.Name),
	}
	units := filepath.Join(h.Home, ".config", "systemd", "user")
	old.unit, old.editorUnit, old.tunnelUnit = filepath.Join(units, legacy.Unit), filepath.Join(units, legacy.EditorUnit), filepath.Join(units, legacy.TunnelUnit)
	if h.mac() {
		agents := filepath.Join(h.Home, "Library", "LaunchAgents")
		old.unit = filepath.Join(agents, legacy.Label+".plist")
		old.editorUnit = filepath.Join(agents, legacy.EditorLabel+".plist")
		old.tunnelUnit = filepath.Join(agents, legacy.TunnelLabel+".plist")
		old.socket = filepath.Join(old.data, "run", "tmux.sock")
	} else if dir := h.Env["XDG_RUNTIME_DIR"]; dir != "" {
		old.socket = filepath.Join(dir, legacy.Name, "tmux.sock")
	}
	there := func(path string) bool { _, err := os.Lstat(path); return err == nil }
	old.hasUnit, old.hasEditor, old.hasTunnel = there(old.unit), there(old.editorUnit), there(old.tunnelUnit)
	if !old.hasUnit && !there(old.program) {
		return nil, nil
	}
	if !there(filepath.Join(p.data, moveMark)) && there(p.manifest()) {
		return nil, nil // moved already, or installed beside it
	}
	var err error
	if old.m, err = readManifest(filepath.Join(old.data, manifestName)); err != nil {
		return nil, err
	}
	if old.m == nil && !old.hasUnit {
		return nil, nil // not of the installer
	}
	if old.m == nil {
		old.m = &manifest{}
	}
	return old, nil
}

var earlierVariable = regexp.MustCompile(legacy.EnvPrefix + `[A-Z0-9_]+`)

// customised refuses settings of the old name that a move cannot take along. It names variables and
// never says their values.
func (h *Host) customised(old *earlier) error {
	names := slices.Clone(h.LegacyEnv)
	var elsewhere []string
	set := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(h.Home, ".local", "share", legacy.Name, "elsewhere.json")); err == nil {
		_ = json.Unmarshal(raw, &set)
	}
	if raw, err := os.ReadFile(old.unit); err == nil {
		maps.Copy(set, service.Environment(raw))
	}
	for name, value := range set {
		if strings.HasPrefix(name, legacy.EnvPrefix) {
			names = append(names, name)
		} else if (name == "XDG_DATA_HOME" || name == "XDG_CONFIG_HOME") && h.Env[name] != value {
			elsewhere = append(elsewhere, name)
		}
	}
	dropIns, _ := filepath.Glob(filepath.Join(h.Home, ".config", "systemd", "user", legacy.Name+"*.service.d", "*.conf"))
	for _, path := range dropIns {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		found := earlierVariable.FindAllString(string(raw), -1)
		names = append(names, found...)
		if len(found) == 0 {
			h.say("warning: %s is not moved: add what it does to the new unit with systemctl --user edit", path)
		}
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == legacy.SessionEnv })
	slices.Sort(names)
	if names = slices.Compact(names); len(names) > 0 {
		return fmt.Errorf("these variables of %s are set, which a move cannot take along: %s. Remove them from your shell, "+
			"the service and its drop-ins (rename what you still need to SESSIONBAY_ afterwards), then run this again. "+
			"Nothing was changed", legacy.Title, strings.Join(names, ", "))
	}
	if len(elsewhere) > 0 {
		slices.Sort(elsewhere)
		return fmt.Errorf("the earlier install was made with another %s than this shell has: set it as it was, "+
			"then run this again. Nothing was changed", strings.Join(elsewhere, " and "))
	}
	return nil
}

// Move is the whole of Install where an earlier install is there.
func (h *Host) move(ctx context.Context, o Options, old *earlier, p paths) error {
	if h.Env[legacy.SessionEnv] != "" || h.Env[sessionEnv] != "" {
		return fmt.Errorf("this runs inside a %s session, which the move would close halfway: run it in another terminal", legacy.Title)
	}
	v := &move{h: h, o: o, old: old, p: p}
	if err := v.check(ctx); err != nil {
		return err
	}
	v.plan()
	if o.DryRun {
		return nil
	}
	if err := v.confirm(); err != nil {
		return err
	}
	// A Ctrl-C between the steps would leave neither of the two running.
	release := holdSignals()
	defer release()
	lock, err := lockAppInstall(old.data)
	if err != nil {
		return err
	}
	defer lock.Close()
	in, err := v.run(ctx)
	if err != nil {
		h.say("The move did not work: %v\nGoing back to %s.", err, legacy.Title)
		for _, undo := range slices.Backward(v.undo) {
			undo(context.WithoutCancel(ctx))
		}
		if v.closed {
			h.say("The open sessions were closed already: resume them from History.")
		}
		return fmt.Errorf("nothing was moved: %w", err)
	}
	v.clean(ctx)
	release()
	if in.vscode = old.editorOn && h.Editor != nil; in.vscode {
		in.o.AcceptLicense = true // it was accepted for the install that is moved
	}
	err = in.finish(ctx)
	v.after()
	return err
}

// check looks at everything that can stop a move. It changes nothing.
func (v *move) check(ctx context.Context) error {
	h, old := v.h, v.old
	if err := h.customised(old); err != nil {
		return err
	}
	if editor.Switching(old.data) {
		return errors.New("VS Code has an interrupted update: repair it first. Nothing was changed")
	}
	if err := h.needTmux(ctx, v.o.DryRun); err != nil {
		return err
	}
	if old.hasUnit {
		if err := h.check(ctx, paths{addr: "127.0.0.1:0", data: v.p.data, config: v.p.config}, true); err != nil {
			return err
		}
	} else if _, alive := daemon(paths{data: old.data}); alive {
		return fmt.Errorf("%s runs without a service: stop it first, then run this again. Nothing was changed", legacy.Title)
	}
	if _, err := os.Stat(filepath.Join(v.p.data, moveMark)); err != nil {
		for _, dir := range []string{v.p.data, v.p.configDir} {
			if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
				return fmt.Errorf("%s holds files already: move it away, then run this again. Nothing was changed", dir)
			}
		}
	}
	for _, file := range hooks.DefaultFiles(h.Home, func(name string) string { return h.Env[name] }) {
		result, err := hooks.UninstallTagged(file, legacy.HookTag, true)
		if err != nil {
			return fmt.Errorf("%w. Repair the file, then run this again. Nothing was changed", err)
		}
		if result.Changed {
			old.hookFiles = append(old.hookFiles, file)
		}
	}
	keys, err := os.ReadFile(authkeys.Path(h.Home))
	if old.peers = err == nil && strings.Contains(string(keys), " "+legacy.PeerMark+" "); old.peers {
		if _, err := authkeys.Check(authkeys.Path(h.Home)); err != nil {
			return fmt.Errorf("%w. Nothing was changed", err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(old.data, "servers"))
	old.servers = len(entries) > 0
	_, err = os.Stat(filepath.Join(old.data, "editor", "installed.json"))
	old.editorOn = err == nil && old.hasEditor
	_, err = os.Stat(filepath.Join(old.data, "tasks", "mcp"))
	old.hadMCP = err == nil
	return v.look(ctx)
}

// look counts the open sessions, and finds the agents that are in the middle of a turn.
func (v *move) look(ctx context.Context) error {
	h, old := v.h, v.old
	at := paths{data: old.data, socket: old.socket}
	if _, alive := daemon(at); !alive {
		out, err := h.tmux(ctx, at, "list-sessions", "-F", "#{session_name}")
		old.sessions = len(strings.Fields(out))
		return err
	}
	var got struct {
		Sessions []struct{ ID, Label, Activity string } `json:"sessions"`
	}
	api, err := h.OpenEarlier(old.data)
	var raw json.RawMessage
	if err == nil {
		raw, err = api.Do(ctx, http.MethodGet, "/api/sessions/derived", nil)
	}
	if err == nil {
		err = json.Unmarshal(raw, &got)
	}
	if err != nil {
		if v.o.Force {
			return nil
		}
		return fmt.Errorf("%s does not say what its agents do (%w): --force moves it anyway. Nothing was changed", legacy.Title, err)
	}
	old.sessions = len(got.Sessions)
	for _, s := range got.Sessions {
		if s.Activity == "working" || s.Activity == "needs_you" {
			name := s.Label
			if name == "" {
				name = s.ID
			}
			old.busy = append(old.busy, name)
		}
	}
	if len(old.busy) > 0 && !v.o.Force && !v.o.DryRun {
		who, done := "1 agent is in the middle of a turn or waits", "it is"
		if len(old.busy) > 1 {
			who, done = fmt.Sprintf("%d agents are in the middle of a turn or wait", len(old.busy)), "they are"
		}
		return fmt.Errorf("%s for an answer (%s): run this again when %s done, or with --force, which cuts the work off. "+
			"Nothing was changed", who, strings.Join(old.busy, ", "), done)
	}
	return nil
}

func (v *move) plan() {
	h, old := v.h, v.old
	h.say("%s, the earlier name of SessionBay, is installed here. This moves it in one run:", legacy.Title)
	h.say("  - its service, VS Code, tunnel and terminals are stopped")
	h.say("  - %s and %s are copied to %s and %s, and stay as they are, as the backup", old.configDir, old.data, v.p.configDir, v.p.data)
	h.say("  - the service, the agents' hooks and the SSH key lines of connected servers are replaced")
	h.say("  - the old program is removed once the new one answers")
	h.say("Open sessions: %d. They close, and come back in the same conversation through recovery, as your recovery setting says.", old.sessions)
	if len(old.busy) > 0 {
		h.say("In the middle of a turn: %s. It is cut off there.", strings.Join(old.busy, ", "))
	}
	if old.peers || old.servers {
		h.say("Update SessionBay on the connected servers too: the old and the new version do not talk to each other.")
	}
	h.say("Browsers may have to log in once more.")
}

func (v *move) confirm() error {
	if v.o.Move {
		return nil
	}
	if !v.h.Terminal {
		return errors.New("nothing was changed: nobody can be asked here, so give --move to move it")
	}
	yes, err := v.h.ask("Move it now?", false)
	if err == nil && !yes {
		err = errors.New("cancelled, nothing was changed")
	}
	return err
}
