package hooks

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// Codex runs a hook only after its user approved it. It keeps an approval in its config.toml, as
// a hash of the hook under the hook's file, event and position. How that hash is made is its own
// affair, so nothing here computes one or writes that file: "codex app-server", the interface
// for programs, tells the hash and the state of each hook and writes the approval.

const (
	codexTimeout  = 20 * time.Second
	maxCodexReply = 16 << 20
)

// Approval is how Codex stands to the app's hooks.
type Approval string

// The approvals. Off means that the user turned one off in Codex.
const (
	Approved   Approval = "approved"
	Unapproved Approval = "unapproved"
	Off        Approval = "off"
)

// codexEvents are Codex's own names of the events.
var codexEvents = map[string]string{"Stop": "stop", "PermissionRequest": "permissionRequest"}

// Codex is the installed program. It runs with Env, but always for the folder of the hook file.
type Codex struct {
	Program string
	Env     []string
}

type codexHook struct {
	Key         string `json:"key"`
	EventName   string `json:"eventName"`
	HandlerType string `json:"handlerType"`
	Command     string `json:"command"`
	SourcePath  string `json:"sourcePath"`
	Source      string `json:"source"`
	Enabled     bool   `json:"enabled"`
	IsManaged   bool   `json:"isManaged"`
	CurrentHash string `json:"currentHash"`
	TrustStatus string `json:"trustStatus"`
}

func (h codexHook) trusted() bool { return h.TrustStatus == "trusted" }

// Approval asks Codex how it stands to the app's hooks in the file, and writes nothing there.
func (c Codex) Approval(ctx context.Context, f File, program string) (Approval, error) {
	var out Approval
	err := c.talk(ctx, f, func(s *codexTalk) error {
		mine, _, err := s.hooks(f, program)
		if err != nil {
			return err
		}
		out = approvalOf(mine)
		return nil
	})
	return out, err
}

func approvalOf(mine []codexHook) Approval {
	switch {
	case !all(mine, codexHook.trusted):
		return Unapproved
	case !all(mine, func(h codexHook) bool { return h.Enabled }):
		return Off
	}
	return Approved
}

func all(hooks []codexHook, is func(codexHook) bool) bool {
	return !slices.ContainsFunc(hooks, func(h codexHook) bool { return !is(h) })
}

// approvals says what Approve does, as lines for the user.
func approvals(program string) []string {
	var out []string
	for _, reg := range registrations(store.HarnessCodex) {
		out = append(out, "approve the "+reg.event+" hook: "+command(store.HarnessCodex, program))
	}
	return out
}

// Approve has Codex approve the app's hooks in the file, and no other hook: only one whose
// command is, to the letter, what Install writes for this program. It returns the copy that it
// made of Codex's configuration, "" when there was none or nothing to do.
func (c Codex) Approve(ctx context.Context, f File, program string) (backup string, err error) {
	err = c.talk(ctx, f, func(s *codexTalk) error {
		mine, others, err := s.hooks(f, program)
		if err != nil || all(mine, codexHook.trusted) {
			return err
		}
		version, path, err := s.config(f)
		if err != nil {
			return err
		}
		if backup, err = keep(path); err != nil {
			return err
		}
		// The hash is of the hook that was just compared, so one that changes now is not approved.
		state := map[string]any{}
		for _, h := range mine {
			state[h.Key] = map[string]string{"trusted_hash": h.CurrentHash}
		}
		write := map[string]any{
			"edits":           []any{map[string]any{"keyPath": "hooks.state", "value": state, "mergeStrategy": "upsert"}},
			"expectedVersion": version,
		}
		if err := s.call("config/batchWrite", write, nil); err != nil {
			return err
		}
		mine, now, err := s.hooks(f, program)
		switch {
		case err != nil:
			return err
		case !all(mine, codexHook.trusted):
			return errors.New("hooks: Codex wrote the approval and still asks for it")
		case !maps.Equal(others, now):
			return errors.New("hooks: the approval of another hook changed meanwhile: look at /hooks in Codex")
		}
		return nil
	})
	return backup, err
}

// keep copies the file beside it.
func keep(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("hooks: %w", err)
	}
	backup := backupName(path)
	if err := os.WriteFile(backup, raw, 0o600); err != nil {
		return "", fmt.Errorf("hooks: backup: %w", err)
	}
	return backup, nil
}

// codexTalk is one run of the app-server: a request a line, and an answer a line.
type codexTalk struct {
	in   io.Writer
	out  *bufio.Reader
	dir  string
	last int
}

// talk runs Codex's app-server for the folder of the file while do asks it.
func (c Codex) talk(ctx context.Context, f File, do func(*codexTalk) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, codexTimeout)
	defer cancel()
	dir := filepath.Dir(f.Path)
	cmd := exec.CommandContext(ctx, c.Program, "app-server")
	cmd.Dir = dir
	cmd.Env = c.env(dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("hooks: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("hooks: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("hooks: Codex does not start: %w", err)
	}
	defer func() {
		_ = in.Close() // the end of its input ends it
		if err != nil {
			cancel()
		}
		_ = cmd.Wait() // what counts was answered
	}()
	s := &codexTalk{in: in, out: bufio.NewReader(io.LimitReader(out, maxCodexReply)), dir: dir}
	if err := s.begin(); err != nil {
		return err
	}
	return do(s)
}

// env has the folder of the hook file.
func (c Codex) env(dir string) []string {
	out := slices.DeleteFunc(slices.Clone(c.Env), func(kv string) bool { return strings.HasPrefix(kv, "CODEX_HOME=") })
	return append(pathFirst(c.Program, out), "CODEX_HOME="+dir)
}

// pathFirst puts the program's own folder in front of the PATH: an agent can be a script whose
// interpreter is beside it.
func pathFirst(program string, env []string) []string {
	path := ""
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, value, _ := strings.Cut(kv, "=")
		if name == "PATH" {
			path = value
		}
		return name == "PATH"
	})
	return append(out, "PATH="+filepath.Dir(program)+string(filepath.ListSeparator)+path)
}

func (s *codexTalk) begin() error {
	var got struct {
		CodexHome string `json:"codexHome"`
	}
	info := map[string]any{"clientInfo": map[string]string{"name": "sessionbay", "version": "1"}}
	if err := s.call("initialize", info, &got); err != nil {
		return err
	}
	if !sameFile(got.CodexHome, s.dir) {
		return errors.New("hooks: Codex works with another folder than the one of the hook file")
	}
	return s.send(map[string]any{"method": "initialized"})
}

func (s *codexTalk) send(message map[string]any) error {
	raw, err := json.Marshal(message)
	if err == nil {
		_, err = s.in.Write(append(raw, '\n'))
	}
	if err != nil {
		return fmt.Errorf("hooks: Codex: %w", err)
	}
	return nil
}

func (s *codexTalk) call(method string, params, into any) error {
	s.last++
	if err := s.send(map[string]any{"id": s.last, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		line, err := s.out.ReadBytes('\n')
		if err != nil {
			return errors.New("hooks: Codex gave no answer: this version may lack what is needed")
		}
		var got struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(line, &got) != nil || got.Method != "" || string(got.ID) != fmt.Sprint(s.last) {
			continue // a notification
		}
		if got.Error != nil {
			return fmt.Errorf("hooks: Codex refused %s: %s", method, firstLine(got.Error.Message))
		}
		if into == nil {
			return nil
		}
		if err := json.Unmarshal(got.Result, into); err != nil {
			return fmt.Errorf("hooks: Codex's answer to %s is not understood", method)
		}
		return nil
	}
}

func firstLine(text string) string {
	text, _, _ = strings.Cut(text, "\n")
	const most = 200
	if len(text) > most {
		text = text[:most] + "…"
	}
	return text
}

// hooks are the app's hooks as Codex sees them, exactly one for each event, and the state of all
// the others by their key.
func (s *codexTalk) hooks(f File, program string) (mine []codexHook, others map[string]string, err error) {
	var got struct {
		Data []struct {
			Hooks  []codexHook `json:"hooks"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		} `json:"data"`
	}
	if err := s.call("hooks/list", map[string]any{"cwds": []string{s.dir}}, &got); err != nil {
		return nil, nil, err
	}
	want := command(store.HarnessCodex, program)
	others = map[string]string{}
	found := map[string]int{}
	for _, folder := range got.Data {
		for _, e := range folder.Errors {
			return nil, nil, fmt.Errorf("hooks: Codex cannot read its hooks: %s", firstLine(e.Message))
		}
		for _, h := range folder.Hooks {
			if h.Source == "user" && !h.IsManaged && h.HandlerType == "command" && h.Command == want && sameFile(h.SourcePath, f.Path) {
				mine = append(mine, h)
				found[h.EventName]++
				continue
			}
			others[h.Key] = fmt.Sprint(h.TrustStatus, h.Enabled)
		}
	}
	for _, reg := range registrations(store.HarnessCodex) {
		if found[codexEvents[reg.event]] != 1 {
			return nil, nil, fmt.Errorf("hooks: Codex does not list the app's %s hook once: hooks may be turned off in its configuration", reg.event)
		}
	}
	if len(mine) != len(registrations(store.HarnessCodex)) {
		return nil, nil, errors.New("hooks: Codex lists the app's hooks under events that they are not for")
	}
	return mine, others, nil
}

// config is the version and the path of the user's configuration, which need not exist.
func (s *codexTalk) config(f File) (version, path string, err error) {
	var got struct {
		Layers []struct {
			Name struct {
				Type    string  `json:"type"`
				File    string  `json:"file"`
				Profile *string `json:"profile"`
			} `json:"name"`
			Version string `json:"version"`
		} `json:"layers"`
	}
	if err := s.call("config/read", map[string]any{"includeLayers": true}, &got); err != nil {
		return "", "", err
	}
	for _, layer := range got.Layers {
		if layer.Name.Type == "user" && layer.Name.Profile == nil && layer.Version != "" && sameFile(filepath.Dir(layer.Name.File), filepath.Dir(f.Path)) {
			return layer.Version, layer.Name.File, nil
		}
	}
	return "", "", errors.New("hooks: Codex does not say where its configuration is")
}

func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

func decode(raw []byte) (doc map[string]any, err error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	err = decoder.Decode(&doc)
	return doc, err
}
