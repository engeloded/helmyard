package hooks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/engeloded/sessionbay/internal/store"
)

// State is how the app's hooks of one agent are.
type State string

// The states. Unknown means that Codex could not be asked for its approval, and Broken that the
// file cannot be edited.
const (
	StateOK         State = "ok"
	StateMissing    State = "missing"
	StateUnapproved State = "unapproved"
	StateOff        State = "off"
	StateUnknown    State = "unknown"
	StateBroken     State = "broken"
)

// Status is the state of one agent's hooks, and what would be done about it.
type Status struct {
	Harness store.Harness `json:"harness"`
	Path    string        `json:"path"`
	State   State         `json:"state"`
	// Why is there when the state needs a reason.
	Why string `json:"why,omitempty"`
	// Plan is what Install does when the hooks are missing, and Approve when they are unapproved.
	Plan []string `json:"plan"`
}

// ErrPlan means that something else would be done than what the user was shown.
var ErrPlan = errors.New("hooks: the files changed since this was shown: look again")

// Setup looks after the hooks of the agents that are on this machine. It installs nothing by itself.
type Setup struct {
	Files []File
	// Program is what the hooks run.
	Program string
	// Found says whether the agent is on this machine; nil means that all are.
	Found func(store.Harness) bool
	// Codex finds the installed program.
	Codex func() (Codex, error)

	mu sync.Mutex // one writer
}

// Program is what the hooks of an install run: the installed program, or else this one.
func Program(home string) (string, error) {
	installed := filepath.Join(home, ".local", "bin", "sessionbay")
	if _, err := os.Stat(installed); err == nil {
		return installed, nil
	}
	return os.Executable()
}

func (s *Setup) found() []File {
	return slices.DeleteFunc(slices.Clone(s.Files), func(f File) bool { return s.Found != nil && !s.Found(f.Harness) })
}

// Status is the state of each agent that is on this machine. It changes no file of theirs.
func (s *Setup) Status(ctx context.Context) []Status {
	out := []Status{}
	for _, f := range s.found() {
		out = append(out, s.Of(ctx, f))
	}
	return out
}

// Missing are the agents on this machine that would not run the app's hooks: they are not in the
// agent's file, or run another program. It only reads the files. What Codex approved is not asked, which
// takes long, and a file that cannot be read says nothing.
func (s *Setup) Missing() []store.Harness {
	out := []store.Harness{}
	for _, f := range s.found() {
		if result, err := Install(f, s.Program, true); err == nil && result.Changed {
			out = append(out, f.Harness)
		}
	}
	return out
}

// Of is the state of one agent's hooks.
func (s *Setup) Of(ctx context.Context, f File) Status {
	out := Status{Harness: f.Harness, Path: f.Path, State: StateOK, Plan: []string{}}
	result, err := Install(f, s.Program, true)
	switch {
	case err != nil:
		out.State, out.Why = StateBroken, err.Error()
		return out
	case result.Changed:
		out.State, out.Plan = StateMissing, result.Changes
		return out
	case f.Harness != store.HarnessCodex:
		return out
	}
	approval, err := s.approval(ctx, f)
	switch {
	case err != nil:
		out.State, out.Why = StateUnknown, err.Error()
	case approval == Unapproved:
		out.State, out.Plan = StateUnapproved, approvals(s.Program)
	case approval == Off:
		out.State, out.Why = StateOff, "a hook of the app is turned off in Codex"
	}
	return out
}

func (s *Setup) approval(ctx context.Context, f File) (Approval, error) {
	codex, err := s.Codex()
	if err != nil {
		return "", err
	}
	return codex.Approval(ctx, f, s.Program)
}

// Install puts the missing hooks in place. plan is what the user was shown: the plans of all
// agents whose hooks are missing, in the order of Status.
func (s *Setup) Install(ctx context.Context, plan []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var now []string
	var files []File
	for _, f := range s.found() {
		if result, err := Install(f, s.Program, true); err == nil && result.Changed {
			now, files = append(now, result.Changes...), append(files, f)
		}
	}
	if !slices.Equal(plan, now) {
		return ErrPlan
	}
	var failed []error
	for _, f := range files {
		if _, err := Install(f, s.Program, false); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// Approve has Codex approve the app's hooks. plan is what the user was shown.
func (s *Setup) Approve(ctx context.Context, plan []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := slices.IndexFunc(s.found(), func(f File) bool { return f.Harness == store.HarnessCodex })
	if at < 0 {
		return errors.New("hooks: Codex is not on this machine")
	}
	f := s.found()[at]
	if result, err := Install(f, s.Program, true); err != nil {
		return err
	} else if result.Changed {
		return fmt.Errorf("%w: the hooks are not installed", ErrPlan)
	}
	if !slices.Equal(plan, approvals(s.Program)) {
		return ErrPlan
	}
	codex, err := s.Codex()
	if err != nil {
		return err
	}
	_, err = codex.Approve(ctx, f, s.Program)
	return err
}

// CodexAmong finds the Codex program itself among the names that an agent is started with.
func CodexAmong(names []string, find func(string) (string, error), env []string) (Codex, error) {
	program, err := ProgramAmong("codex", names, find)
	return Codex{Program: program, Env: env}, err
}

// ProgramAmong finds the program of that name itself among those that an agent is started with. A
// wrapper need not pass on what is asked here.
func ProgramAmong(program string, names []string, find func(string) (string, error)) (string, error) {
	for _, name := range names {
		if filepath.Base(name) != program {
			continue
		}
		if path, err := find(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("hooks: the program %s is not found", program)
}
