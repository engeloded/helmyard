package agentconf

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

// ErrChanged means that a file is not what the user was shown.
var ErrChanged = errors.New("the agent's file changed since this was shown: look at the changes again")

// Invalid is a change that cannot be made as it was asked for.
type Invalid struct{ Why string }

func (e *Invalid) Error() string { return e.Why }

func invalid(format string, args ...any) error { return &Invalid{fmt.Sprintf(format, args...)} }

// Model is one that the installed agent offers.
type Model struct {
	Value string `json:"value"`
	Label string `json:"label"`
	// Runs is the readable name of the model that answers then.
	Runs  string `json:"runs,omitempty"`
	About string `json:"about,omitempty"`
	// Efforts are the levels that it has, and Effort is the one that is set for it, where the agent
	// keeps one for each model.
	Efforts []string `json:"efforts"`
	Effort  string   `json:"effort,omitempty"`
	// Unlisted says that it is not offered, but can be what is set.
	Unlisted bool `json:"unlisted,omitempty"`
	// NoEffort says that no effort can be set for it, since its full name is not known.
	NoEffort bool `json:"no_effort,omitempty"`

	resolved string
}

// Agent is the global configuration of one agent, as far as it is shown.
type Agent struct {
	Harness store.Harness `json:"harness"`
	Path    string        `json:"path"`
	// Problem says why the settings cannot be shown or changed.
	Problem string `json:"problem,omitempty"`
	// Values has the settings that are set, by the ID of the field.
	Values map[string]any `json:"values"`
	// ByHand says of a setting why it is only changed in the file.
	ByHand map[string]string `json:"by_hand"`
	Notes  []string          `json:"notes"`
	Models []Model           `json:"models"`
	// MCP are the servers of all projects, in MCPPath.
	MCP          []Server     `json:"mcp"`
	MCPPath      string       `json:"mcp_path"`
	Instructions Instructions `json:"instructions"`
}

func newAgent(h store.Harness, path string) Agent {
	return Agent{Harness: h, Path: path, Values: map[string]any{}, ByHand: map[string]string{}, Notes: []string{}, Models: []Model{}, MCP: []Server{}, MCPPath: path}
}

// Change is what is to be different for one agent. A null value takes the setting out.
type Change struct {
	Set          map[string]any `json:"set"`
	MCP          []ServerChange `json:"mcp"`
	Instructions *NewText       `json:"instructions"`
}

// Changes are those of each agent.
type Changes map[store.Harness]Change

// FilePlan is what happens to one file.
type FilePlan struct {
	Harness store.Harness `json:"harness"`
	Path    string        `json:"path"`
	Lines   []string      `json:"lines"`
	Risks   []string      `json:"risks,omitempty"`
	Notes   []string      `json:"notes,omitempty"`
}

// Plan is what Save would do. ID stands for it and for the files as they are now.
type Plan struct {
	ID    string     `json:"id"`
	Files []FilePlan `json:"files"`
}

// step is one file's part of a plan.
type step struct {
	FilePlan
	// revision is of the file that the plan was made for.
	revision string
	// content is all that will be written, also what no line shows.
	content string
	apply   func(ctx context.Context) error
}

// Catalog tells the models that an agent offers.
type Catalog func(ctx context.Context, h store.Harness) ([]harness.Model, error)

// modelsOf is the catalog as the settings show it. Without an answer it is empty, since a model can
// be typed all the same.
func modelsOf(ctx context.Context, catalog Catalog, h store.Harness) []Model {
	out := []Model{}
	if catalog == nil {
		return out
	}
	offered, err := catalog(ctx, h)
	if err != nil {
		log.Printf("the settings show no models of %s: %v", h, err)
		return out
	}
	for _, m := range offered {
		out = append(out, Model{Value: m.ID, Label: m.Name, Runs: m.Runs, About: m.Description, Efforts: append([]string{}, m.Efforts...), Unlisted: m.Unlisted, resolved: m.Resolved})
	}
	return out
}

// Service reads and writes the configuration of the agents that are on this machine.
type Service struct {
	// Files are the agents' hook files, which say where each keeps its configuration.
	Files []hooks.File
	// ClaudeState is Claude Code's .claude.json, which holds its MCP servers.
	ClaudeState string
	// Found says whether the agent is on this machine; nil means that all are.
	Found func(store.Harness) bool
	// Claude and Codex find the installed programs.
	Claude func() (Claude, error)
	Codex  func() (hooks.Codex, error)
	// Models is the catalog of what an agent offers, the same one that a session is started from.
	Models Catalog

	mu sync.Mutex // one writer
}

type backend interface {
	read(ctx context.Context) Agent
	plan(ctx context.Context, change Change) ([]step, error)
}

func (s *Service) dir(h store.Harness) string {
	for _, f := range s.Files {
		if f.Harness == h {
			return filepath.Dir(f.Path)
		}
	}
	return ""
}

func (s *Service) backend(h store.Harness) backend {
	if h == store.HarnessCodex {
		return codexFiles{dir: s.dir(h), program: s.Codex, catalog: s.Models}
	}
	return claudeFiles{dir: s.dir(h), state: s.ClaudeState, program: s.Claude, catalog: s.Models}
}

// Agents are those on this machine.
func (s *Service) Agents() []store.Harness {
	out := []store.Harness{}
	for _, f := range s.Files {
		if s.Found == nil || s.Found(f.Harness) {
			out = append(out, f.Harness)
		}
	}
	return out
}

// Read shows the configuration of each agent on this machine. It changes no file of theirs.
func (s *Service) Read(ctx context.Context) []Agent {
	names := s.Agents()
	out := make([]Agent, len(names))
	var wg sync.WaitGroup
	for i, h := range names {
		wg.Go(func() {
			out[i] = s.backend(h).read(ctx)
			out[i].Instructions = readInstructions(h, s.dir(h))
		})
	}
	wg.Wait()
	return out
}

// Preview says what Save would do, and changes nothing.
func (s *Service) Preview(ctx context.Context, changes Changes) (Plan, error) {
	steps, err := s.steps(ctx, changes)
	if err != nil {
		return Plan{}, err
	}
	return planOf(steps)
}

func planOf(steps []step) (Plan, error) {
	plan := Plan{Files: []FilePlan{}}
	sum := sha256.New()
	for _, one := range steps {
		plan.Files = append(plan.Files, one.FilePlan)
		if err := json.NewEncoder(sum).Encode([]any{one.FilePlan, one.revision, one.content}); err != nil {
			return Plan{}, err
		}
	}
	plan.ID = hex.EncodeToString(sum.Sum(nil))
	return plan, nil
}

func (s *Service) steps(ctx context.Context, changes Changes) ([]step, error) {
	agents := s.Agents()
	for h := range changes {
		if !slices.Contains(agents, h) {
			return nil, invalid("the agent %q is not on this machine", h)
		}
	}
	var out []step
	texts := map[string]string{}
	for _, h := range agents {
		change, ok := changes[h]
		if !ok {
			continue
		}
		steps, err := s.backend(h).plan(ctx, change)
		if err != nil {
			return nil, err
		}
		out = append(out, steps...)
		if change.Instructions == nil {
			continue
		}
		one, err := planInstructions(h, s.dir(h), *change.Instructions)
		if err != nil {
			return nil, err
		}
		if one == nil {
			continue
		}
		// A link can make one file of both agents' instructions.
		if text, twice := texts[one.Path]; twice {
			if text != change.Instructions.Text {
				return nil, invalid("%s holds the instructions of both agents, and cannot have two texts", one.Path)
			}
			continue
		}
		texts[one.Path] = change.Instructions.Text
		out = append(out, *one)
	}
	return out, nil
}

// Save makes the changes, if they are still what the plan of that ID says.
func (s *Service) Save(ctx context.Context, changes Changes, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	steps, err := s.steps(ctx, changes)
	if err != nil {
		return err
	}
	plan, err := planOf(steps)
	if err != nil {
		return err
	}
	if plan.ID != id {
		return ErrChanged
	}
	var saved []string
	for _, one := range steps {
		if err := one.apply(ctx); err != nil {
			if len(saved) > 0 {
				return fmt.Errorf("%w (already saved: %s)", err, strings.Join(saved, ", "))
			}
			return err
		}
		prune(one.Path)
		saved = append(saved, one.Path)
	}
	return nil
}
