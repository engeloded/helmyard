package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// modelsKept is how long a new model can be missing.
const modelsKept = 5 * time.Minute

// ErrNoModel says that the session's agent does not offer that.
var ErrNoModel = errors.New("supervisor: the agent offers no such model or effort")

// modelLists is what the agents' programs offered a while ago. An agent can be
// configured anew between the runs of a session. One question at a time is enough for people.
type modelLists struct {
	mu   sync.Mutex
	kept map[string]modelList
}

type modelList struct {
	models []harness.Model
	at     time.Time
}

// get keeps a list by what it is of: a run, or an agent with the build of its program.
func (l *modelLists) get(run string, ask func() ([]harness.Model, error)) ([]harness.Model, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if list, ok := l.kept[run]; ok && time.Since(list.at) < modelsKept {
		return list.models, nil
	}
	models, err := ask()
	if err != nil {
		return nil, err
	}
	kept := map[string]modelList{run: {models, time.Now()}}
	for other, list := range l.kept {
		if other != run && time.Since(list.at) < modelsKept {
			kept[other] = list
		}
	}
	l.kept = kept
	return models, nil
}

// Models are those that the session's agent offers, none when it has no choice: the same as a new
// session of the agent has, with Restart for each that the menu of the running one is without.
func (s *Supervisor) Models(ctx context.Context, id string) ([]harness.Model, error) {
	menu, err := s.menuModels(ctx, id)
	if err != nil || menu == nil {
		return nil, err
	}
	row, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return nil, err
	}
	offered, err := s.AgentModels(ctx, row.Agent)
	if err != nil {
		log.Printf("session %s: only the models of its agent's menu are offered: %v", id, err)
		return menu, nil
	}
	return withOffered(menu, offered), nil
}

// withOffered has the models of the menu, as the menu names them, without those that the agent's
// gateway does not serve, and then what a new session is offered besides. What only the menu has
// comes from the settings of the project.
func withOffered(menu, offered []harness.Model) []harness.Model {
	inMenu, unlisted := map[string]bool{}, map[string]bool{}
	for _, m := range offered {
		unlisted[m.ID] = m.Unlisted
	}
	out := []harness.Model{}
	for _, m := range menu {
		inMenu[m.ID] = true
		if !unlisted[m.ID] {
			out = append(out, m)
		}
	}
	for _, m := range offered {
		if !inMenu[m.ID] && !m.Unlisted {
			m.Restart, m.Runs = true, harness.ModelName(m.ID) // the agent knows no other name for it
			out = append(out, m)
		}
	}
	return out
}

// menuModels are those that the menu of the session's agent has.
func (s *Supervisor) menuModels(ctx context.Context, id string) ([]harness.Model, error) {
	row, err := s.cfg.Store.GetSession(id)
	list := harness.ModelsOf(row.Harness).List
	if err != nil || list == nil {
		return nil, err
	}
	run, err := s.cfg.Store.LatestRun(id)
	if err != nil {
		return nil, err
	}
	return s.models.get(run.ID, func() ([]harness.Model, error) {
		models, err := askAgent(ctx, s, row, list())
		if err != nil {
			return nil, fmt.Errorf("supervisor: models of %s: %w", row.Agent, err)
		}
		return models, nil
	})
}

// AgentModels are those that a configured agent offers to a session that does not exist yet, none
// when it has no choice. It is asked outside of any project, whose settings would count and whose
// folder may not be trusted.
func (s *Supervisor) AgentModels(ctx context.Context, name string) ([]harness.Model, error) {
	spec, err := s.cfg.Resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	list := harness.ModelsOf(spec.Harness).List
	if list == nil {
		return nil, nil
	}
	query := list()
	program, err := s.agentBuild(spec, query.Argv[0])
	if err != nil {
		return nil, fmt.Errorf("supervisor: models of %s: %w", name, err)
	}
	row := store.Session{Agent: name, Harness: spec.Harness, Cwd: "/"}
	if row.ConfigDir, err = s.chosenConfigDir(spec); err != nil {
		return nil, err
	}
	if dir := s.configDir(row); isDir(dir) {
		row.Cwd = dir
	}
	return s.models.get("agent "+name+"\n"+program+"\n"+s.endpointMark(spec, row), func() ([]harness.Model, error) {
		models, err := s.offeredModels(ctx, spec, row, query)
		if err != nil {
			return nil, fmt.Errorf("supervisor: models of %s: %w", name, err)
		}
		return models, nil
	})
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
