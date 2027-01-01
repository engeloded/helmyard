package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tracker"
)

const (
	pageSize    = 50
	maxPageSize = 500
	maxGroup    = 200
	// maxHistory is smaller: for each session the end of its conversation is read.
	maxHistory = 50
)

var states = []store.State{store.StatePending, store.StateRunning, store.StateStopping, store.StateDead}

// listSessions answers with one page of the ledger. With history=true each session also has how it
// ended and what its agent said last.
func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	number := func(name string, otherwise int) (int, error) {
		if !query.Has(name) {
			return otherwise, nil
		}
		n, err := strconv.Atoi(query.Get(name))
		if err != nil || n < 1 || n > 1<<30 {
			return 0, invalidRequest(name + " must be a positive number")
		}
		return n, nil
	}
	page, err := number("page", 1)
	if err != nil {
		writeError(w, r, err)
		return
	}
	limit, err := number("limit", pageSize)
	if err != nil {
		writeError(w, r, err)
		return
	}
	limit = min(limit, maxPageSize)
	filter := store.Filter{Search: query.Get("q"), Agent: query.Get("agent"), Cwd: query.Get("cwd")}
	switch query.Get("order") {
	case "", "started":
	case "changed":
		filter.LastChanged = true
	default:
		writeError(w, r, invalidRequest("order must be started or changed"))
		return
	}
	history := query.Get("history") == "true"
	if history {
		limit = min(limit, maxHistory)
	}
	switch state := store.State(query.Get("state")); {
	case state != "" && !slices.Contains(states, state):
		writeError(w, r, invalidRequest("unknown state"))
		return
	case state != "":
		filter.States = []store.State{state}
	case query.Get("include_dead") != "true" && query.Get("include_dead") != "1":
		filter.States = states[:3]
	}
	total, err := s.cfg.Store.CountSessions(filter)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rows, err := s.cfg.Store.ListSessions(filter, limit, int(min(int64(page-1)*int64(limit), int64(total))))
	if err != nil {
		writeError(w, r, err)
		return
	}
	_, view, err := s.view()
	if err != nil {
		writeError(w, r, err)
		return
	}
	items := make([]Session, 0, len(rows))
	groups := map[string]groupHead{}
	for _, row := range rows {
		items = append(items, s.toSession(row, view))
		if group := view.GroupOf(row.ID); group.Key != "" {
			groups[group.Key] = groupHead{group.Title, group.Kind, group.TicketKey, group.Board, group.URL}
		}
	}
	body := map[string]any{"items": items, "page": page, "limit": limit, "total": total, "groups": groups}
	if history {
		if body["items"], err = s.past(rows, view); err != nil {
			writeError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// groupHead names a group of the page: the snapshot knows only those with a live session.
type groupHead struct {
	Title     string        `json:"title"`
	Kind      overview.Kind `json:"kind"`
	TicketKey string        `json:"ticket_key,omitempty"`
	Board     string        `json:"board,omitempty"`
	URL       string        `json:"url,omitempty"`
}

type launchBody struct {
	// Shell asks for a session that is only a shell. It takes a folder, a label, a ticket, a group,
	// a parent and a recovery setting, and nothing of an agent.
	Shell          bool                 `json:"shell"`
	Agent          string               `json:"agent"`
	Model          string               `json:"model"`
	Effort         string               `json:"effort"`
	PermissionMode store.PermissionMode `json:"permission_mode"`
	Cwd            string               `json:"cwd"`
	Prompt         string               `json:"prompt"`
	Label          string               `json:"label"`
	TicketKey      string               `json:"ticket_key"`
	// TicketBoard is where the ticket is, which decides the folder if none is given.
	TicketBoard string         `json:"ticket_board"`
	Group       string         `json:"group"`
	Action      string         `json:"action"`
	Recovery    store.Recovery `json:"recovery"`
	ParentID    string         `json:"parent_id"`
	// ByUser is what the app says when a person starts the session there.
	ByUser bool `json:"by_user"`
}

func (s *Server) launch(w http.ResponseWriter, r *http.Request) {
	var body launchBody
	if !readBody(w, r, &body) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	request, err := s.launchRequest(ctx, body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	row, err := s.cfg.Supervisor.Launch(ctx, request)
	if err != nil {
		writeSessionError(w, r, row, err)
		return
	}
	s.answerSession(w, r, http.StatusCreated, row, nil)
}

// answerSession sends the session with its attach command, and what more holds.
func (s *Server) answerSession(w http.ResponseWriter, r *http.Request, status int, row store.Session, more map[string]any) {
	session, err := s.session(row)
	if err != nil {
		writeSessionError(w, r, row, err)
		return
	}
	body := map[string]any{"session": session, "attach_command": session.AttachCommand}
	for key, value := range more {
		body[key] = value
	}
	writeJSON(w, status, body)
}

// cleanPrompt is what a session is given to begin or go on with: it can come from a paste.
func cleanPrompt(prompt string) string {
	return harness.AsCleaned(prompt, harness.PlainText(prompt))
}

// launchRequest fills in what the caller left out. The prompt is only ever the caller's:
// no action's template starts an agent unseen.
func (s *Server) launchRequest(ctx context.Context, body launchBody) (supervisor.LaunchRequest, error) {
	req := supervisor.LaunchRequest{
		Effort: body.Effort, PermissionMode: body.PermissionMode, Cwd: body.Cwd, Prompt: cleanPrompt(body.Prompt), Label: body.Label, TicketKey: body.TicketKey,
		ParentSessionID: body.ParentID, Action: body.Action, Recovery: body.Recovery, ByUser: body.ByUser,
	}
	var err error
	if req.GroupName, err = cleanGroup(body.Group); err != nil {
		return req, err
	}
	cfg := s.cfg.Config
	_, view, err := s.view()
	if err != nil {
		return req, err
	}
	if body.TicketKey != "" && !view.IsTicket(body.TicketKey) {
		return req, invalidRequest("ticket_key is not a ticket's key")
	}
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
	if req.Cwd == "" {
		req.Cwd = cmp.Or(s.ticketFolder(ctx, body.TicketBoard, body.TicketKey), parent.Cwd)
	}
	if req.Cwd == "" {
		return req, invalidRequest("cwd is required")
	}
	if body.Shell {
		if body.Agent != "" || body.Model != "" || body.Effort != "" || body.PermissionMode != "" || body.Prompt != "" || body.Action != "" {
			return req, invalidRequest("a shell takes no agent, model, effort, permission_mode, prompt or action")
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

// liveParent is the session that starts another one, the zero one without an id.
func (s *Server) liveParent(id string) (store.Session, error) {
	if id == "" {
		return store.Session{}, nil
	}
	parent, err := s.cfg.Store.GetSession(id)
	if err != nil {
		return store.Session{}, invalidRequest("there is no such parent session")
	}
	ended := parent.State == store.StateDead
	if parent.State == store.StateRunning {
		if ended, err = s.cfg.Supervisor.AgentEnded(parent.ID); err != nil {
			return store.Session{}, err
		}
	}
	if ended {
		return store.Session{}, errParentEnded
	}
	return parent, nil
}

// project is the part of a ticket's key before its number, as in AB-12 and owner/repo#12.
func project(key string) string {
	if i := strings.LastIndexAny(key, "-#"); i >= 0 {
		return key[:i]
	}
	return ""
}

// ticketFolder is where a session about the ticket opens, "" when nothing says it.
func (s *Server) ticketFolder(ctx context.Context, board, key string) string {
	if s.cfg.Tickets != nil && board != "" {
		home, _ := s.cfg.Tickets.Home(board, key, "")
		if home.Board == "" {
			// Right after a start the source may not know its boards yet.
			if _, err := s.cfg.Tickets.Boards(ctx); err == nil {
				home, _ = s.cfg.Tickets.Home(board, key, "")
			}
		}
		// The key's letters can be those of another board, whose folder would be the wrong one.
		if home.Folder != "" || home.Board == "" {
			return home.Folder
		}
	}
	return s.cfg.Config.Projects[project(key)].Folder
}

func cleanGroup(name string) (string, error) {
	name = strings.TrimSpace(name)
	if len([]rune(name)) > maxGroup || strings.ContainsFunc(name, unicode.IsControl) {
		return "", invalidRequest("a group name has at most 200 characters and no control characters")
	}
	return name, nil
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.answerSession(w, r, http.StatusOK, row, nil)
}

// ticketLink names a ticket. Two boards can have the same key. A request without a key is a mistake,
// and not the wish to unlink: that is an empty one.
type ticketLink struct {
	Board string  `json:"board"`
	Key   *string `json:"key"`
}

// linkable refuses a link that would not hold: where keys are unique only in a project, the folder
// of the session says which project is meant.
func (s *Server) linkable(ctx context.Context, row store.Session, to ticketLink) error {
	switch {
	case to.Key == nil:
		return invalidRequest("ticket needs a key; an empty one links the session to none")
	case *to.Key == "":
		return nil
	case s.cfg.Tickets == nil:
		return invalidRequest("there are no tickets here")
	}
	// Asked first, so that the source knows its boards and can say where a key belongs.
	boards, err := s.cfg.Tickets.Boards(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(boards, func(b tracker.Board) bool { return b.ID == to.Board }) {
		return invalidRequest("there is no such board")
	}
	rules := s.rules()
	// A source can have keys that nobody would find in the name of a session. Then it has to know this one.
	if !overview.New(nil, rules).IsTicket(*to.Key) {
		if _, err := s.cfg.Tickets.Read(ctx, to.Board, *to.Key); err != nil {
			return err
		}
	}
	on, _ := s.cfg.Tickets.Home(to.Board, *to.Key, "")
	if on.Board == "" || on.Missing {
		return invalidRequest("there is no such ticket on that board")
	}
	if on.Space != rules.Ticket(*to.Key, row.Cwd).Space {
		return invalidRequest("the session works in the folder of another project, so this ticket is not one of its own")
	}
	return nil
}

// patchSession changes what is given; an empty text clears it.
func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label    *string         `json:"label"`
		Group    *string         `json:"group"`
		Recovery *store.Recovery `json:"recovery"`
		// Ticket links the session to one; an empty key says that it is about none.
		Ticket *ticketLink `json:"ticket"`
	}
	if !readBody(w, r, &body) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	id := r.PathValue("id")
	row, err := s.cfg.Store.GetSession(id)
	// All that can be refused is looked at before anything is changed.
	var group string
	if err == nil && body.Group != nil {
		group, err = cleanGroup(*body.Group)
	}
	if err == nil && body.Recovery != nil && !body.Recovery.Valid() {
		err = invalidRequest("unknown recovery setting")
	}
	if err == nil && body.Ticket != nil {
		if err = s.linkable(ctx, row, *body.Ticket); errors.As(err, new(*tracker.Error)) {
			writeTrackerError(w, r, err)
			return
		}
	}
	if err == nil && body.Label != nil {
		row, err = s.cfg.Supervisor.SetLabel(ctx, id, *body.Label)
	}
	if err == nil && body.Group != nil {
		row, err = s.cfg.Store.SetGroup(id, group)
	}
	if err == nil && body.Recovery != nil {
		row, err = s.cfg.Store.SetRecovery(id, *body.Recovery)
	}
	if err == nil && body.Ticket != nil {
		row, err = s.cfg.Store.SetTicket(id, *body.Ticket.Key)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	s.answerSession(w, r, http.StatusOK, row, nil)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	id := r.PathValue("id")
	if err := s.cfg.Supervisor.Delete(ctx, id); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Prompt string `json:"prompt"`
		Model  string `json:"model"`
		Effort string `json:"effort"`
	}
	if !readBody(w, r, &body) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	choice := supervisor.Choice{Model: body.Model, Effort: body.Effort}
	if err := s.checkChoice(ctx, r.PathValue("id"), choice); err != nil {
		writeError(w, r, err)
		return
	}
	result, err := s.cfg.Supervisor.ResumeWith(ctx, r.PathValue("id"), cleanPrompt(body.Prompt), choice)
	if err != nil {
		writeSessionError(w, r, result.Session, err)
		return
	}
	s.answerSession(w, r, http.StatusOK, result.Session, map[string]any{"already_running": result.AlreadyRunning})
}

func (s *Server) kill(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	result, err := s.cfg.Supervisor.Kill(ctx, r.PathValue("id"), supervisor.KillOptions{})
	if err != nil {
		writeError(w, r, err)
		return
	}
	outcome := "completed"
	if !result.Done {
		outcome = "accepted-pending"
	}
	more := map[string]any{"outcome": outcome}
	if result.Reason != "" {
		more["reason"] = result.Reason
	}
	s.answerSession(w, r, http.StatusOK, result.Session, more)
}
