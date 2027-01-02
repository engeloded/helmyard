package supervisor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	"github.com/engeloded/sessionbay/internal/harness"
)

// contextLimits keeps how long a conversation can be, also when the daemon starts again. That
// depends on the agent's program, the model and a few settings, so each such combination is asked
// about once. Only an ask that failed is made again, after a while.
type contextLimits struct {
	path string // "" keeps them in memory only

	mu     sync.Mutex
	known  map[string]keptLimit
	failed map[string]time.Time
	// asking has a channel for each ask that runs, closed with its answer.
	asking map[string]chan struct{}
}

// limitAskedAgain is how long a failed ask stands.
const limitAskedAgain = time.Hour

type keptLimit struct {
	Agent string `json:"agent"`
	// Program is the build that said it.
	Program string `json:"program"`
	harness.ContextLimit
}

// WithContextLimits selects the file that keeps the limits.
func (s *Supervisor) WithContextLimits(path string) *Supervisor {
	s.limits.path = path
	return s
}

// ContextLimit is how long a conversation of the session can be with that model in that window,
// zero when nobody knows. Without the window it is not known of a model that has two.
func (s *Supervisor) ContextLimit(ctx context.Context, id, modelID string, window harness.Window) (harness.ContextLimit, error) {
	row, err := s.cfg.Store.GetSession(id)
	models := harness.ModelsOf(row.Harness)
	if err != nil || models.Limit == nil {
		return harness.ContextLimit{}, err
	}
	spec, err := s.cfg.Resolve(ctx, row.Agent)
	if err != nil {
		return harness.ContextLimit{}, err
	}
	// Asking it would fail, and that would be remembered for a while.
	if err := s.pastStartQuestion(ctx, id); err != nil {
		return harness.ContextLimit{}, err
	}
	modelID = models.InWindow(modelID, window)
	query := models.Limit(modelID)
	program, err := s.agentBuild(spec, query.Argv[0])
	if err != nil {
		return harness.ContextLimit{}, fmt.Errorf("supervisor: context limit of %s: %w", row.Agent, err)
	}
	env := s.askingEnv(spec, row)
	settings := models.LimitSettings(row.Cwd, func(name string) string {
		for _, entry := range slices.Backward(env) {
			if value, ok := strings.CutPrefix(entry, name+"="); ok {
				return value
			}
		}
		return ""
	})
	limit := s.limits.get(row.Agent, program, modelID, settings, func() (harness.ContextLimit, error) {
		// The answer is for everybody, so it does not end with the page that wanted it.
		return askAgent(context.WithoutCancel(ctx), s, row, query)
	})
	if limit.HasLarger && window == "" {
		return harness.ContextLimit{}, nil
	}
	limit.HasLarger = false // it is settled now
	return limit, nil
}

// agentBuild tells one build of a configured agent from another: of its program and, below a
// wrapper, of the usual one too, if there is any.
func (s *Supervisor) agentBuild(spec AgentSpec, usual string) (string, error) {
	path := s.pathOf(spec)
	if len(spec.Command) == 0 {
		return programBuild(usual, path)
	}
	own, err := programBuild(spec.Command[0], path)
	if below, belowErr := programBuild(usual, path); belowErr == nil && below != own {
		own += "\n" + below
	}
	return own, err
}

// programBuild tells one build of a program from another.
func programBuild(name, path string) (string, error) {
	file, err := FindProgram(name, path)
	if err != nil {
		return "", err
	}
	if file, err = filepath.EvalSymlinks(file); err != nil {
		return "", err
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %d %d", file, info.Size(), info.ModTime().UnixNano()), nil
}

func (l *contextLimits) get(agent, program, model, settings string, ask func() (harness.ContextLimit, error)) harness.ContextLimit {
	sum := sha256.Sum256([]byte(agent + "\x00" + program + "\x00" + model + "\x00" + settings))
	key := hex.EncodeToString(sum[:])
	for {
		l.mu.Lock()
		if l.known == nil {
			l.known, l.failed, l.asking = l.load(), map[string]time.Time{}, map[string]chan struct{}{}
		}
		if kept, ok := l.known[key]; ok {
			l.mu.Unlock()
			return kept.ContextLimit
		}
		if at, ok := l.failed[key]; ok && time.Since(at) < limitAskedAgain {
			l.mu.Unlock()
			return harness.ContextLimit{}
		}
		answered, others := l.asking[key]
		if !others {
			answered = make(chan struct{})
			l.asking[key] = answered
		}
		l.mu.Unlock()
		if !others {
			var limit harness.ContextLimit
			err := guard.Do("asking for a context limit", func() (err error) { limit, err = ask(); return err })
			l.answer(key, model, keptLimit{Agent: agent, Program: program, ContextLimit: limit}, err)
			close(answered)
			continue
		}
		<-answered
	}
}

// answer notes what came of an ask. A failure is only for this daemon, and for a while.
func (l *contextLimits) answer(key, model string, said keptLimit, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.asking, key)
	if err != nil {
		log.Printf("context limit of %s with %s is unknown for now: %v", said.Agent, model, err)
		l.failed[key] = time.Now()
		return
	}
	delete(l.failed, key)
	next := map[string]keptLimit{key: said}
	for other, kept := range l.known {
		if kept.Agent != said.Agent || kept.Program == said.Program { // not of a build that is gone
			next[other] = kept
		}
	}
	l.known = next
	if err := l.store(); err != nil {
		log.Printf("context limits are not kept: %v", err)
	}
}

func (l *contextLimits) load() map[string]keptLimit {
	known := map[string]keptLimit{}
	if l.path == "" {
		return known
	}
	raw, err := os.ReadFile(l.path)
	if err == nil {
		err = json.Unmarshal(raw, &known)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("context limits are not read: %v", err)
		return map[string]keptLimit{}
	}
	return known
}

func (l *contextLimits) store() error {
	if l.path == "" {
		return nil
	}
	raw, err := json.Marshal(l.known)
	if err != nil {
		return err
	}
	return replaceFile(l.path, raw)
}
