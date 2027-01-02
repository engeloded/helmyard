package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

// HookSetup installs the agents' hooks. Nothing does that but the user's own click or command.
type HookSetup interface {
	Status(ctx context.Context) []hooks.Status
	Missing() []store.Harness
	Install(ctx context.Context, plan []string) error
	Approve(ctx context.Context, plan []string) error
}

// setupTable is what the first-run page needs, and the hooks for the settings too.
func (s *Server) setupTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/setup":       s.setup,
		"POST /api/setup/done": s.setupDone,

		"GET /api/setup/tasks":            s.tasksSetup,
		"POST /api/setup/tasks/install":   s.installTasks,
		"POST /api/setup/tasks/uninstall": s.uninstallTasks,
	}
}

func (s *Server) hookTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/hooks":          s.hooks,
		"POST /api/hooks/install": s.changeHooks("installed", HookSetup.Install),
		"POST /api/hooks/approve": s.changeHooks("approved", HookSetup.Approve),
	}
}

// setupPending reports a new install: nothing is configured, no session yet, and nobody was through
// the first-run page or left it.
func (s *Server) setupPending() bool {
	if s.settled.Load() {
		return false
	}
	if s.unconfigured() && !appdir.SetupDone(s.cfg.DataDir) {
		if n, err := s.cfg.Store.CountSessions(store.Filter{}); err == nil && n == 0 {
			return true
		}
	}
	s.settled.Store(true)
	return false
}

// unconfigured says that the user has no configuration. The address to listen at is none when a command
// wrote it in a new install, which left a mark then. Without that mark any file is the user's own.
func (s *Server) unconfigured() bool {
	file, err := config.ReadFile(s.cfg.ConfigPath)
	if err != nil || !file.Exists {
		return err == nil
	}
	if !appdir.SetupOpen(s.cfg.DataDir) {
		return false
	}
	c, err := config.Parse(file.Text, s.cfg.ConfigPath, s.cfg.Home)
	return err == nil && !slices.ContainsFunc(c.Given, func(key string) bool { return key != "listen" })
}

func (s *Server) setup(w http.ResponseWriter, _ *http.Request) {
	type agent struct {
		Harness store.Harness `json:"harness"`
		// Program is where it is, "" when it is not found.
		Program string `json:"program"`
	}
	agents := []agent{}
	for _, h := range []store.Harness{store.HarnessClaude, store.HarnessCodex} {
		one := agent{Harness: h}
		for _, name := range s.cfg.Config.Programs(h) {
			if s.cfg.Programs == nil {
				break
			}
			if path, err := s.cfg.Programs(name); err == nil {
				one.Program = path
				break
			}
		}
		agents = append(agents, one)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pending": s.setupPending(), "agents": agents, "jira_fields": jiraFields(),
		// by names what sets the address over the configuration, "" when nothing does.
		// waits_for is the address while this machine does not have it, "" when it is served.
		"listen": map[string]any{"address": s.cfg.Listen, "by": s.cfg.ListenBy, "waits_for": s.waitsFor(), "network": networkIPs("0.0.0.0:1")},
	})
}

func (s *Server) setupDone(w http.ResponseWriter, r *http.Request) {
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if err := appdir.WriteSetupDone(s.cfg.DataDir, time.Now()); err != nil {
		writeError(w, r, err)
		return
	}
	s.settled.Store(true)
	w.WriteHeader(http.StatusNoContent)
}

// missingHooks are the agents here without the app's hooks, as another SessionBay is told. nil is
// that nobody knows.
func (s *Server) missingHooks() []string {
	if s.cfg.HookSetup == nil {
		return nil
	}
	out := []string{}
	for _, h := range s.cfg.HookSetup.Missing() {
		out = append(out, string(h))
	}
	return out
}

func (s *Server) answerHooks(ctx context.Context, w http.ResponseWriter) {
	items := []hooks.Status{}
	if s.cfg.HookSetup != nil {
		items = s.cfg.HookSetup.Status(ctx)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) hooks(w http.ResponseWriter, r *http.Request) { s.answerHooks(r.Context(), w) }

// changeHooks does what the page showed, and nothing else: plan is what it showed.
func (s *Server) changeHooks(what string, change func(HookSetup, context.Context, []string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Plan []string `json:"plan"`
		}
		if !readBody(w, r, &body) {
			return
		}
		if len(body.Plan) == 0 || s.cfg.HookSetup == nil {
			writeError(w, r, invalidRequest("plan is required: what GET /api/hooks says would be done"))
			return
		}
		ctx, done, ok := s.act(w, r)
		if !ok {
			return
		}
		defer done()
		if err := change(s.cfg.HookSetup, ctx, body.Plan); err != nil {
			reason := "hooks_failed"
			if errors.Is(err, hooks.ErrPlan) {
				reason = "hooks_changed"
			}
			writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: reason})
			return
		}
		log.Printf("api: hooks %s", what)
		s.answerHooks(ctx, w)
	}
}
