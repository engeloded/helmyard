package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/engeloded/helmyard/internal/config"
	"github.com/engeloded/helmyard/internal/tasks"
)

// pythonTimeout bounds the look for a Python that can run the ticket engine.
const pythonTimeout = 20 * time.Second

// jiraSetup are the settings that Jira needs, which the setup asks for before tickets are turned on.
var jiraSetup = []string{"projects.*.tasks.site", "projects.*.tasks.cloud_id", "projects.*.tasks.email", "projects.*.tasks.token"}

func jiraFields() []config.Field {
	out := []config.Field{}
	for _, f := range config.Fields() {
		for _, path := range jiraSetup {
			if f.Path == path {
				out = append(out, f)
			}
		}
	}
	return out
}

// tasksSetup says how the ticket engine is. It asks a Python for its version, so a page asks only once the user
// chose Helmyard Tasks.
func (s *Server) tasksSetup(w http.ResponseWriter, r *http.Request) {
	s.answerTasksSetup(w, r, http.StatusOK)
}

func (s *Server) answerTasksSetup(w http.ResponseWriter, r *http.Request, code int) {
	if s.cfg.TaskEngine == nil {
		writeJSON(w, http.StatusOK, map[string]any{"supported": false})
		return
	}
	job := s.tasksJob.view() // before the state, which is then at least as new
	ctx, cancel := context.WithTimeout(r.Context(), pythonTimeout)
	defer cancel()
	ready, err := s.cfg.TaskEngine(&s.tasksJob).Ready(ctx)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, code, map[string]any{
		"supported": true, "installed": ready.Installed, "usable": ready.Usable, "mcp": ready.MCP,
		"python": ready.Version, "problem": ready.Problem, "job": job,
	})
}

// installTasks installs the ticket engine with the packages of its MCP server. The click is the wish: the
// configuration turns tickets on only when the setup is finished.
func (s *Server) installTasks(w http.ResponseWriter, r *http.Request) {
	if s.cfg.TaskEngine == nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "Helmyard Tasks cannot be installed here"})
		return
	}
	busy := apiError{Error: "Helmyard Tasks is being installed already", Reason: "tasks_busy"}
	engine := s.cfg.TaskEngine(&s.tasksJob)
	if s.runJob(w, r, &s.tasksJob, "ticket engine", "install", busy, func(ctx context.Context) error { return plainInstall(engine.Install(ctx, true)) }) {
		s.answerTasksSetup(w, r, http.StatusAccepted)
	}
}

// plainInstall leaves out what a command printed, for the log and the page.
func plainInstall(err error) error {
	var command *tasks.CommandError
	if errors.As(err, &command) {
		return errors.New(command.What + " (once Helmyard Tasks is turned on, helmyard tasks install --mcp in a terminal says more)")
	}
	return err
}
