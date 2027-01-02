package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/tasks"
)

const engineUninstall = "uninstall"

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
// chose SessionBay Tasks.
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
	var program string
	if home, err := os.UserHomeDir(); err == nil {
		program, _ = hooks.Program(home)
	}
	writeJSON(w, code, map[string]any{
		"supported": true, "installed": ready.Installed, "usable": ready.Usable, "mcp": ready.MCP,
		"python": ready.Version, "problem": ready.Problem, "used_by": s.builtinProjects(), "job": job,
		// For the command that connects an agent to the MCP server.
		"program": program,
	})
}

// installTasks installs the ticket engine with the packages of its MCP server. The click is the wish: a
// project gets it only when the setup is finished.
func (s *Server) installTasks(w http.ResponseWriter, r *http.Request) {
	if s.cfg.TaskEngine == nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "SessionBay Tasks cannot be installed here"})
		return
	}
	engine := s.cfg.TaskEngine(&s.tasksJob)
	s.runTasksJob(w, r, "install", func(ctx context.Context) error { return plainInstall(engine.Install(ctx, true)) })
}

// uninstallTasks removes the ticket engine, and no board or ticket. A project that uses it would be left with a page
// that only fails, so it has to leave first.
func (s *Server) uninstallTasks(w http.ResponseWriter, r *http.Request) {
	if s.cfg.TaskEngine == nil {
		writeJSON(w, http.StatusNotFound, apiError{Error: "SessionBay Tasks cannot be installed here"})
		return
	}
	s.configMu.Lock() // no save is halfway
	defer s.configMu.Unlock()
	if used := s.builtinProjects(); len(used) > 0 {
		writeJSON(w, http.StatusConflict, apiError{Error: "SessionBay Tasks is used by " + strings.Join(used, ", ") + ": choose something else there first, and apply it", Reason: "tasks_in_use"})
		return
	}
	engine := s.cfg.TaskEngine(&s.tasksJob)
	s.runTasksJob(w, r, engineUninstall, engine.Uninstall)
}

func (s *Server) runTasksJob(w http.ResponseWriter, r *http.Request, action string, do func(context.Context) error) {
	busy := apiError{Error: "SessionBay Tasks is being installed or removed already", Reason: "tasks_busy"}
	if s.runJob(w, r, &s.tasksJob, "ticket engine "+action, action, busy, do) {
		s.answerTasksSetup(w, r, http.StatusAccepted)
	}
}

// builtinProjects are the projects with SessionBay Tasks, in force or saved.
func (s *Server) builtinProjects() []string {
	out := []string{}
	for _, c := range []*config.Config{s.cfg.Config, s.fileConfig()} {
		if c == nil {
			continue
		}
		for _, name := range c.ProjectOrder {
			if c.Projects[name].Tasks.Mode == config.TasksBuiltin && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// refuseMissingEngine refuses SessionBay Tasks for a project that did not have it, unless it can start. It is never
// installed by itself. A project that has it keeps it, so that other settings can still be saved.
func (s *Server) refuseMissingEngine(ctx context.Context, check *configCheck, next, before *config.Config) error {
	var chosen []string
	for _, name := range next.ProjectOrder {
		if next.Projects[name].Tasks.Mode == config.TasksBuiltin && before.Projects[name].Tasks.Mode != config.TasksBuiltin {
			chosen = append(chosen, name)
		}
	}
	if len(chosen) == 0 {
		return nil
	}
	why := "SessionBay Tasks cannot be installed here"
	if job := s.tasksJob.view(); job != nil && job.Running && job.Action == engineUninstall {
		why = "SessionBay Tasks is being removed: try again when that is done"
	} else if s.cfg.TaskEngine != nil {
		ctx, cancel := context.WithTimeout(ctx, pythonTimeout)
		defer cancel()
		ready, err := s.cfg.TaskEngine(io.Discard).Ready(ctx)
		if err != nil {
			return err
		}
		if ready.Usable {
			return nil
		}
		why = "SessionBay Tasks is not installed: install it first, under Settings > Projects or with sessionbay tasks install"
		if ready.Problem != "" {
			why = "SessionBay Tasks cannot start: " + ready.Problem
		}
	}
	check.Valid, check.Settings, check.Changed = false, nil, []string{}
	for _, name := range chosen {
		check.Problems = append(check.Problems, configProblem{Path: "projects." + name + ".tasks.mode", Reason: why})
	}
	return nil
}

// plainInstall leaves out what a command printed, for the log and the page.
func plainInstall(err error) error {
	var command *tasks.CommandError
	if errors.As(err, &command) {
		return errors.New(command.What + " (sessionbay tasks install --mcp in a terminal says more)")
	}
	return err
}
