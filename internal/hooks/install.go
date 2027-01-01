// Package hooks registers the app's hooks in the hook files of Claude Code and Codex, and
// takes them out again.
//
// Those files hold other tools' hooks too, so the rules are strict. Only entries that carry
// the app's tag are touched. New ones are appended, and a stale one is replaced where it
// stands, since Codex remembers its approvals by position. Anything of an unexpected shape
// is an error and nothing is written.
//
// The package only takes paths, so that a test cannot reach the user's own files.
package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// tag ends every command of the app. It is how they are found again.
const tag = "# sessionbay-hook"

// timeoutSeconds is how long an agent waits for a hook.
const timeoutSeconds = 5

// File is one agent's hook file.
type File struct {
	Harness store.Harness
	Path    string
}

// Result says what was done, or with a dry run what would be.
type Result struct {
	Changed  bool
	Changes  []string
	Warnings []string
}

// DefaultFiles are the two hook files where the agents look for them.
func DefaultFiles(home string, getenv func(string) string) []File {
	at := func(h store.Harness, name string) File {
		dir := getenv(harness.ConfigDirEnv(h))
		if dir == "" {
			dir = harness.DefaultConfigDir(h, home)
		}
		return File{Harness: h, Path: filepath.Join(dir, name)}
	}
	return []File{at(store.HarnessClaude, "settings.json"), at(store.HarnessCodex, "hooks.json")}
}

type registration struct{ event, matcher string }

func registrations(h store.Harness) []registration {
	if h == store.HarnessCodex {
		return []registration{{"Stop", ".*"}, {"PermissionRequest", ".*"}}
	}
	return []registration{{"PreToolUse", "AskUserQuestion"}, {"Notification", ".*"}, {"Stop", ".*"}}
}

// command is what the agent runs. Codex takes exit code 2 of a Stop hook as "go on
// working", so its command never fails and never prints, also when the program is gone.
func command(h store.Harness, program string) string {
	quoted := harness.QuoteProgram(program)
	if h == store.HarnessCodex {
		return quoted + " hook codex >/dev/null 2>&1 || true " + tag
	}
	return quoted + " hook claude " + tag
}

// Install puts the app's hooks into the file, running program.
func Install(f File, program string, dryRun bool) (Result, error) {
	if !filepath.IsAbs(program) {
		return Result{}, errors.New("hooks: the program needs an absolute path")
	}
	return edit(f, dryRun, func(events map[string]any, result *Result) error {
		for _, reg := range registrations(f.Harness) {
			if err := install(events, reg, command(f.Harness, program), result); err != nil {
				return err
			}
		}
		if result.Changed && f.Harness == store.HarnessCodex {
			result.Warnings = append(result.Warnings, "Codex runs new hooks only after you approve them: each new Codex session "+
				`stops until you do. Run "sessionbay hooks approve", or start "codex" and type /hooks.`)
		}
		return nil
	})
}

// Uninstall takes the app's hooks out of the file.
func Uninstall(f File, dryRun bool) (Result, error) { return UninstallTagged(f, tag, dryRun) }

// UninstallTagged takes out the hooks whose command ends in this tag, as those of an earlier name of
// the app do.
func UninstallTagged(f File, tag string, dryRun bool) (Result, error) {
	ours := tagged(tag)
	return edit(f, dryRun, func(events map[string]any, result *Result) error {
		for _, reg := range registrations(f.Harness) {
			list, err := entries(events, reg.event)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(list, func(entry any) bool { return slices.ContainsFunc(handlers(entry), ours) }) {
				continue // an empty list is not ours to tidy away
			}
			kept, moved := without(list, 0, ours)
			result.Changed = true
			result.Changes = append(result.Changes, "remove the "+reg.event+" hook")
			if moved && f.Harness == store.HarnessCodex {
				result.Warnings = append(result.Warnings,
					"another tool's "+reg.event+" hook moves up: Codex asks you to approve it again")
			}
			if len(kept) == 0 {
				delete(events, reg.event)
			} else {
				events[reg.event] = kept
			}
		}
		return nil
	})
}

// Installed reports whether every hook of the app is in the file.
func Installed(f File) (bool, error) {
	_, _, doc, err := load(f.Path)
	if err != nil {
		return false, err
	}
	events, err := eventsOf(doc)
	if err != nil {
		return false, err
	}
	all := true
	for _, reg := range registrations(f.Harness) {
		list, err := entries(events, reg.event)
		if err != nil {
			return false, err
		}
		all = all && slices.ContainsFunc(list, func(entry any) bool { return slices.ContainsFunc(handlers(entry), ours) })
	}
	return all, nil
}

// Mentioned reports whether the file holds the app's tag, also one that cannot be edited.
func Mentioned(path string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && bytes.Contains(raw, []byte(tag))
}

var ours = tagged(tag)

func tagged(tag string) func(any) bool {
	return func(handler any) bool {
		m, _ := handler.(map[string]any)
		command, _ := m["command"].(string)
		return strings.HasSuffix(command, tag)
	}
}

func handlers(entry any) []any {
	m, _ := entry.(map[string]any)
	list, _ := m["hooks"].([]any)
	return list
}

// install puts the hook for one event in place. The first of the app's stays where it is.
func install(events map[string]any, reg registration, run string, result *Result) error {
	list, err := entries(events, reg.event)
	if err != nil {
		return err
	}
	handler := map[string]any{"type": "command", "command": run, "timeout": json.Number(fmt.Sprint(timeoutSeconds))}
	at := slices.IndexFunc(list, func(entry any) bool { return slices.ContainsFunc(handlers(entry), ours) })
	out := slices.Clone(list)
	if at < 0 {
		out = append(out, map[string]any{"matcher": reg.matcher, "hooks": []any{handler}})
	} else {
		entry := cloneMap(out[at].(map[string]any))
		inner := slices.Clone(handlers(entry))
		first := slices.IndexFunc(inner, ours)
		inner[first] = handler
		for i := len(inner) - 1; i > first; i-- {
			if ours(inner[i]) {
				inner = slices.Delete(inner, i, i+1)
			}
		}
		// The matcher is the entry's, so it is set only while the entry is the app's alone.
		if len(inner) == 1 {
			entry["matcher"] = reg.matcher
		}
		entry["hooks"] = inner
		out[at] = entry
		rest, _ := without(out, at+1, ours)
		out = rest
	}
	if reflect.DeepEqual(out, list) {
		return nil
	}
	events[reg.event] = out
	result.Changed = true
	result.Changes = append(result.Changes, "set the "+reg.event+" hook: "+run)
	return nil
}

// without removes the app's handlers from the entries from the given one on, and the entries
// that are then empty. moved reports that another tool's entry changes its position.
func without(list []any, from int, ours func(any) bool) (out []any, moved bool) {
	removed := false
	for i, entry := range list {
		inner := handlers(entry)
		if i < from || !slices.ContainsFunc(inner, ours) {
			out = append(out, entry)
			moved = moved || removed
			continue
		}
		rest := slices.DeleteFunc(slices.Clone(inner), ours)
		if len(rest) == 0 {
			removed = true
			continue
		}
		moved = moved || slices.IndexFunc(inner, ours) < len(rest)
		changed := cloneMap(entry.(map[string]any))
		changed["hooks"] = rest
		out = append(out, changed)
	}
	return out, moved
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func eventsOf(doc map[string]any) (map[string]any, error) {
	raw, ok := doc["hooks"]
	if !ok {
		return map[string]any{}, nil
	}
	events, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New(`hooks: "hooks" is not an object`)
	}
	return events, nil
}

// entries returns the event's list after checking its shape.
func entries(events map[string]any, event string) ([]any, error) {
	raw, ok := events[event]
	if !ok {
		return nil, nil
	}
	bad := fmt.Errorf("hooks: the %s hooks have an unexpected shape", event)
	list, ok := raw.([]any)
	if !ok {
		return nil, bad
	}
	for _, entry := range list {
		m, ok := entry.(map[string]any)
		if !ok {
			return nil, bad
		}
		if inner, has := m["hooks"]; has {
			items, ok := inner.([]any)
			if !ok || slices.ContainsFunc(items, func(h any) bool { _, is := h.(map[string]any); return !is }) {
				return nil, bad
			}
		}
	}
	return list, nil
}

// load reads the file. A missing one is an empty document.
func load(path string) (raw []byte, mode fs.FileMode, doc map[string]any, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0o600, map[string]any{}, nil
	}
	if err != nil {
		return nil, 0, nil, fmt.Errorf("hooks: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, nil, fmt.Errorf("hooks: %s is not a regular file, such as a symlink: name the file itself", path)
	}
	if raw, err = os.ReadFile(path); err != nil {
		return nil, 0, nil, fmt.Errorf("hooks: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return raw, info.Mode().Perm(), map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber() // as in decode
	if err := decoder.Decode(&doc); err != nil || doc == nil {
		return nil, 0, nil, fmt.Errorf("hooks: %s does not hold a JSON object", path)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, 0, nil, fmt.Errorf("hooks: %s holds more than one JSON object", path)
	}
	return raw, info.Mode().Perm(), doc, nil
}

func edit(f File, dryRun bool, change func(events map[string]any, result *Result) error) (Result, error) {
	var result Result
	raw, mode, doc, err := load(f.Path)
	if err != nil {
		return Result{}, err
	}
	events, err := eventsOf(doc)
	if err != nil {
		return Result{}, err
	}
	if err := change(events, &result); err != nil {
		return Result{}, err
	}
	if !result.Changed || dryRun {
		return result, nil
	}
	if len(events) == 0 {
		delete(doc, "hooks")
	} else {
		doc["hooks"] = events
	}
	out, err := write(raw, doc)
	if err != nil {
		return Result{}, fmt.Errorf("hooks: %w", err)
	}
	return result, replace(f.Path, raw, out, mode)
}

// write is the text of the file to come, which keeps all that did not change as it stands.
func write(raw []byte, doc map[string]any) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		out, err := encode(doc, "", true)
		return append(out, '\n'), err
	}
	before, err := decode(raw)
	if err != nil {
		return nil, err
	}
	return patch(raw, before, doc)
}

func backupName(path string) string {
	return path + ".bak." + time.Now().UTC().Format("20060102T150405.000000000Z")
}

// replace writes the file in one step, after a backup, and only while it still holds old.
func replace(path string, old, content []byte, mode fs.FileMode) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("hooks: %w", err)
	}
	if old != nil {
		if err := os.WriteFile(backupName(path), old, 0o600); err != nil {
			return fmt.Errorf("hooks: backup: %w", err)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("hooks: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	_, err = tmp.Write(content)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return fmt.Errorf("hooks: %w", err)
	}
	now, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("hooks: %w", err)
	}
	if !bytes.Equal(now, old) {
		return fmt.Errorf("hooks: %s changed meanwhile, nothing written: try again", path)
	}
	return os.Rename(tmp.Name(), path)
}
