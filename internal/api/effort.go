package api

import (
	"cmp"
	"context"
	"log"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// ownModel is how Claude lists the model that runs without a choice.
const ownModel = "default"

// effortsFor are the efforts that the model can have. Of a model that the agent did not list, or
// lists without any, as a gateway does, nobody knows them, so these are all that the agent has.
func effortsFor(models []harness.Model, model string) []string {
	var all []string
	for _, m := range models {
		if (m.ID == model || m.Resolved != "" && m.Resolved == model) && len(m.Efforts) > 0 {
			return m.Efforts
		}
		for _, effort := range m.Efforts {
			if !slices.Contains(all, effort) {
				all = append(all, effort)
			}
		}
	}
	return all
}

// checkEffort refuses an effort that the agent does not offer with the model, "" for one that is not
// known: Claude would ignore it, and Codex fail with the first message. When the agent does not tell
// its efforts, the agent itself has to judge.
func (s *Server) checkEffort(ctx context.Context, agent, model, effort string) error {
	if effort == "" {
		return nil
	}
	models, err := s.cfg.Supervisor.AgentModels(ctx, agent)
	if err != nil {
		log.Printf("agent %s: its efforts were not read: %v", agent, err)
		return nil
	}
	if offered := effortsFor(models, model); len(offered) > 0 && !slices.Contains(offered, effort) {
		return invalidRequest("the agent does not offer this effort with the model, only " + strings.Join(offered, ", "))
	}
	return nil
}

// checkChoice looks at what an ended session is to go on with.
func (s *Server) checkChoice(ctx context.Context, id string, choice supervisor.Choice) error {
	if choice == (supervisor.Choice{}) {
		return nil
	}
	row, err := s.cfg.Store.GetSession(id)
	if err != nil || row.Harness.IsShell() { // which the supervisor refuses
		return err
	}
	if choice.Model != "" {
		if _, _, err := s.agentToRun(ctx, row.Agent, choice.Model); err != nil {
			return err
		}
	}
	return s.checkEffort(ctx, row.Agent, cmp.Or(choice.Model, row.Model), choice.Effort)
}
