package api

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// launchRequest fills in what the caller left out. The prompt is only ever the caller's:
// no action's template starts an agent unseen.
func (s *Server) launchRequest(ctx context.Context, body launchBody) (supervisor.LaunchRequest, error) {
	req := supervisor.LaunchRequest{
		Effort: body.Effort, PermissionMode: body.PermissionMode, Cwd: body.Cwd, Prompt: cleanPrompt(body.Prompt), Label: body.Label, TicketKey: body.TicketKey,
		ParentSessionID: body.ParentID, Action: body.Action, Recovery: body.Recovery, ByUser: body.ByUser,
		Temporary: body.Temporary,
	}
	cfg := s.cfg.Config
	var action config.Action
	if body.Action != "" {
		i := slices.IndexFunc(cfg.Actions, func(a config.Action) bool { return a.Name == body.Action })
		if i < 0 {
			return req, invalidRequest("there is no such action")
		}
		action = cfg.Actions[i]
	}
	parent, err := s.liveParent(body.ParentID)
	if err != nil {
		return req, err
	}
	if parent.Harness.IsShell() {
		// A person typed it there. As a helper it would not come back after a reboot, since a shell
		// starts nothing again.
		req.ParentSessionID = ""
	}
	if req.Cwd, err = expandHome(req.Cwd); err != nil {
		return req, err
	}
	if req.Cwd == "" {
		folder, err := s.launchFolder(ctx, body)
		if err != nil {
			return req, err
		}
		req.Cwd = cmp.Or(folder, parent.Cwd)
	}
	if req.Cwd == "" {
		return req, invalidRequest("cwd is required")
	}
	// What is checked is the very folder that the agent opens in. One that cannot be resolved is refused there.
	if real, err := filepath.EvalSymlinks(req.Cwd); err == nil && filepath.IsAbs(req.Cwd) {
		req.Cwd = real
	}
	if req.TicketProject, err = s.projectOfTicket(ctx, body, req.Cwd); err != nil {
		return req, err
	}
	if req.GroupName, err = s.launchGroup(body, req.Cwd); err != nil {
		return req, err
	}
	if body.Shell {
		if body.Agent != "" || body.Model != "" || body.Effort != "" || body.PermissionMode != "" || body.Prompt != "" || body.Action != "" || body.Temporary {
			return req, invalidRequest("a shell takes no agent, model, effort, permission_mode, prompt, action or temporary")
		}
		req.Agent = cfg.ShellSpec()
		return req, nil
	}
	// A helper has the mode of its parent.
	req.PermissionMode = cmp.Or(req.PermissionMode, parent.PermissionMode, cfg.Permissions)
	if body.Agent == "" && action.Agent == "" {
		if err := s.refuseMissingDefault(); err != nil {
			return req, err
		}
	}
	req.Agent, req.Model, err = s.agentToRun(ctx, cmp.Or(body.Agent, s.usualAgent(action.Agent)), body.Model)
	if err == nil {
		err = s.checkEffort(ctx, req.Agent.Name, cmp.Or(req.Model, ownModel), req.Effort)
	}
	return req, err
}

// launchGroup is the group_name of a new session in the folder.
func (s *Server) launchGroup(body launchBody, folder string) (string, error) {
	group, err := cleanGroup(body.Group)
	if err != nil || body.Join == nil {
		return group, err
	}
	if body.Group != "" {
		return "", invalidRequest("give group or join, not both")
	}
	_, view, err := s.view()
	if err != nil {
		return "", err
	}
	return joinGroup(view, "", folder, *body.Join)
}

// agentToRun is the configured agent, with the model it is to use: "" for the agent's own.
func (s *Server) agentToRun(ctx context.Context, name, model string) (supervisor.AgentSpec, string, error) {
	agent, ok := s.cfg.Config.Agent(name)
	if !ok {
		return supervisor.AgentSpec{}, "", invalidRequest("there is no such agent")
	}
	if len(agent.Models) > 0 {
		if model == "" {
			model = agent.Models[0]
		}
		if !slices.Contains(agent.Models, model) {
			return supervisor.AgentSpec{}, "", invalidRequest("the agent does not list this model")
		}
	}
	spec, err := s.cfg.Config.Resolve(ctx, name)
	return spec, model, err
}
