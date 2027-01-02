package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/doctor"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/jira"
)

// diagnoseTimeout bounds the reads of keys or of Jira for one request.
const diagnoseTimeout = 45 * time.Second

// tokenOnly refuses a logged-in browser and another SessionBay: what follows is for the command line.
func tokenOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if loginOf(r) != "" || isPeer(r) {
			writeJSON(w, http.StatusForbidden, apiError{Error: "this is for the command line only"})
			return
		}
		next(w, r)
	}
}

// diagnostics says what only the daemon knows of its own environment. It holds names of
// variables and reasons, never a value or a key.
func (s *Server) diagnostics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), diagnoseTimeout)
	defer cancel()
	c := s.cfg.Config
	out := doctor.Diagnostics{Env: doctor.Names(os.Environ(), c), Agents: []doctor.AgentState{}, WaitsFor: s.waitsFor()}
	for _, agent := range c.Agents {
		state := doctor.AgentState{Name: agent.Name, Harness: agent.Harness}
		if !s.onMachine(agent) {
			state.ProgramError = notFound(programOf(agent))
		}
		if agent.APIKey != nil {
			if _, err := agent.APIKey.Read(ctx); err != nil {
				state.KeyError = err.Error()
			}
		}
		out.Agents = append(out.Agents, state)
	}
	unavailable, missing := s.unavailable()
	out.DefaultMissing = missing
	for _, a := range unavailable {
		i := slices.IndexFunc(out.Agents, func(state doctor.AgentState) bool { return state.Name == a.Name })
		if i < 0 {
			i, out.Agents = len(out.Agents), append(out.Agents, doctor.AgentState{Name: a.Name, Harness: a.Harness})
		}
		if a.pending {
			out.Agents[i].Pending, out.Agents[i].ProgramError = true, ""
		} else {
			out.Agents[i].ProgramError = a.Reason
		}
	}
	out.Versions = s.agentVersions(ctx)
	writeJSON(w, http.StatusOK, out)
}

// diagnoseJira logs in for each project with Jira and reads the ticket types and statuses of its site.
func (s *Server) diagnoseJira(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), diagnoseTimeout)
	defer cancel()
	out := []doctor.JiraState{}
	// A login that Jira refuses in this run is not sent for the next project: Atlassian locks accounts.
	refused := map[jiraLogin]error{}
	for _, name := range s.cfg.Config.ProjectOrder {
		t := s.cfg.Config.Projects[name].Tasks
		if t.Mode != config.TasksJira {
			continue
		}
		state := doctor.JiraState{Project: name}
		if err := s.askJira(ctx, t, r.URL.Query().Get("fresh") == "true", refused, &state); err != nil {
			var problem *jira.Error
			if errors.As(err, &problem) {
				state.Problem = problem.Message()
				if problem.Kept() {
					state.Problem += ` It was not sent again. "sessionbay doctor --fresh" asks anew.`
				}
			} else {
				state.Problem = err.Error() // of the token's reference, which holds none of it
			}
		}
		out = append(out, state)
	}
	writeJSON(w, http.StatusOK, out)
}

// jiraLogin is what tells one login from another. It is kept for one request only.
type jiraLogin struct{ site, cloudID, email, token string }

func (s *Server) askJira(ctx context.Context, t config.Tasks, fresh bool, refused map[jiraLogin]error, out *doctor.JiraState) error {
	token, err := t.Token.Read(ctx)
	if err != nil {
		return err
	}
	id := jiraLogin{strings.TrimRight(t.Site, "/"), t.CloudID, t.Email, token}
	if id.cloudID != "" {
		id.site = "" // the cloud id alone says where it goes
	}
	if err := refused[id]; err != nil {
		return err
	}
	client := jira.NewClient(t.Site, t.CloudID, s.cfg.JiraTransport, 0)
	login := jira.NewLogin(t.Email, token)
	if err := client.Check(ctx, s.cfg.JiraRefusals, login, fresh); err != nil {
		var problem *jira.Error
		if errors.As(err, &problem) && problem.Reason == jira.ReasonAuth {
			refused[id] = err
		}
		return err
	}
	if out.Types, err = client.IssueTypes(ctx, login); err != nil {
		return err
	}
	out.Statuses, err = client.Statuses(ctx, login)
	return err
}

// transcript says whether the session's conversation has its file and an answer in it, and
// nothing of what is written there.
func (s *Server) transcript(w http.ResponseWriter, r *http.Request) {
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	var out doctor.Transcript
	path, err := s.cfg.Supervisor.TranscriptPath(row)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if path != "" {
		_, answered, err := harness.TurnEnd(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			writeError(w, r, err)
			return
		}
		out.Found, out.Answered = err == nil, answered
	}
	writeJSON(w, http.StatusOK, out)
}

// secretName is what variables that hold a secret are usually called.
var secretName = regexp.MustCompile(`(?i)(?:KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIALS)$`)

// screen is the end of what the session's terminal shows, for a terminal or a log that others
// may read: without the agent's keys and what looks like one. When the keys cannot be read,
// nothing is shown.
func (s *Server) screen(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), diagnoseTimeout)
	defer cancel()
	row, err := s.cfg.Store.GetSession(r.PathValue("id"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if row.Harness.IsShell() {
		writeError(w, r, invalidRequest("a shell's screen is only shown in its terminal"))
		return
	}
	spec, err := s.cfg.Config.Resolve(ctx, row.Agent)
	if err != nil {
		writeError(w, r, err)
		return
	}
	text, err := s.cfg.Supervisor.TerminalText(ctx, row.ID, false)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var secrets []string
	for _, secret := range spec.Secrets {
		secrets = append(secrets, secret)
	}
	for _, kv := range os.Environ() { // agents inherit these
		if name, value, _ := strings.Cut(kv, "="); secretName.MatchString(name) {
			secrets = append(secrets, value)
		}
	}
	writeJSON(w, http.StatusOK, doctor.ScreenText{Lines: doctor.Screen(text.Text, secrets)})
}
