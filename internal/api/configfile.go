package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/store"
)

// serviceTimeout bounds a question to the service manager.
const serviceTimeout = 10 * time.Second

// Service restarts the daemon. The sessions live on.
type Service interface {
	// Supervised is nil when the daemon runs as the service, else it says why it cannot restart itself.
	Supervised(ctx context.Context) error
	// Restart asks for a restart and does not wait for it: it ends this process.
	Restart(ctx context.Context) error
}

// The configuration is the only thing here that tells the daemon which programs to run. A
// browser that is logged in may change it, as it may type into a terminal. Its text is never logged.
func (s *Server) configTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/config":           s.configFile,
		"PUT /api/config":           s.saveConfig,
		"POST /api/config/validate": s.validateConfig,
		"POST /api/config/apply":    s.applyConfig,
		"POST /api/ntfy/test":       s.ntfyTest,
	}
}

type configProblem struct {
	Line   int    `json:"line,omitempty"`
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason"`
}

// configCheck is what a text comes to.
type configCheck struct {
	Valid    bool            `json:"valid"`
	Problems []configProblem `json:"problems"`
	Warnings []string        `json:"warnings"`
	// Settings has the defaults filled in; it is null for a text that is not valid. Given are the
	// paths of the keys that the text has itself.
	Settings *config.Settings `json:"settings"`
	Given    []string         `json:"given"`
	// Changed names the top keys that differ from what the daemon runs with.
	Changed []string `json:"changed"`
}

type configRestart struct {
	// Needed means that the file is not what the daemon runs with.
	Needed bool `json:"needed"`
	// Available means that POST /api/config/apply can do it. Else How says what the user does.
	Available bool   `json:"available"`
	How       string `json:"how,omitempty"`
	// Look is the command that shows, on the machine, why the daemon did not come back.
	Look string `json:"look,omitempty"`
}

type configBody struct {
	configCheck
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	Revision string `json:"revision"`
	Text     string `json:"text"`
	// Withheld says why the text and the settings are not shown.
	Withheld  string         `json:"withheld,omitempty"`
	Fields    []config.Field `json:"fields"`
	Restart   configRestart  `json:"restart"`
	StartedAt time.Time      `json:"started_at"`
	// RemoteOrigin is an address that the remote access adds to those of the text.
	RemoteOrigin string `json:"remote_origin,omitempty"`
	Backup       string `json:"backup,omitempty"`
}

// check parses a text. An error is one of the daemon, not of the text.
func (s *Server) checkConfig(text []byte) (*config.Config, configCheck, error, error) {
	out := configCheck{Problems: []configProblem{}, Warnings: []string{}, Given: []string{}, Changed: []string{}}
	c, cause := config.Parse(text, s.cfg.ConfigPath, s.cfg.Home)
	if cause != nil {
		var problems *config.Error
		if !errors.As(cause, &problems) {
			out.Problems = append(out.Problems, configProblem{Reason: cause.Error()})
			return nil, out, cause, nil
		}
		for _, p := range problems.Problems {
			out.Problems = append(out.Problems, configProblem{p.Line, p.Path, p.Reason})
		}
		return nil, out, cause, nil
	}
	changed, err := config.Changed(s.cfg.Config, c)
	if err != nil {
		return nil, out, nil, err
	}
	settings := c.Settings()
	out.Valid, out.Settings, out.Changed = true, &settings, changed
	out.Warnings, out.Given = append(out.Warnings, c.Warnings...), append(out.Given, c.Given...)
	return c, out, nil, nil
}

func (s *Server) answerConfig(w http.ResponseWriter, r *http.Request, backup string) {
	file, err := config.ReadFile(s.cfg.ConfigPath)
	if err != nil {
		writeError(w, r, err)
		return
	}
	c, check, cause, err := s.checkConfig(file.Text)
	if err != nil {
		writeError(w, r, err)
		return
	}
	body := configBody{
		configCheck: check, Path: s.cfg.ConfigPath, Exists: file.Exists, Revision: file.Revision, Text: string(file.Text),
		Fields: s.configFields(), StartedAt: s.started, Backup: backup,
		Restart: configRestart{Needed: !check.Valid || len(check.Changed) > 0, Look: s.cfg.ServiceLook},
	}
	if s.cfg.Remote != nil {
		body.RemoteOrigin = s.cfg.Remote.Origin
	}
	ctx, cancel := context.WithTimeout(r.Context(), serviceTimeout)
	defer cancel()
	if why := config.Exposed(ctx, file.Text, c, cause); why != "" {
		body.Withheld = why + ": change the file on the machine itself, and let it say where the key is"
		body.Text, body.Settings = "", nil
	}
	if err := s.supervised(ctx); err != nil {
		body.Restart.How = byHand(err)
	} else {
		body.Restart.Available = check.Valid
	}
	writeJSON(w, http.StatusOK, body)
}

// configFields offers only the agents that are on this machine, or all while none is found. The
// settings of the tickets are offered only with one of the experimental features on that need them.
func (s *Server) configFields() []config.Field {
	fields := config.Fields()
	modes := s.cfg.Config.Experimental.Modes()
	if len(modes) == 0 {
		fields = slices.DeleteFunc(fields, func(f config.Field) bool {
			top, _, _ := strings.Cut(f.Path, ".")
			return top == "actions" || strings.HasPrefix(f.Path, "projects.*.tasks")
		})
	}
	for i, f := range fields {
		if f.Path == "projects.*.tasks.mode" {
			fields[i].Choices = append([]string{config.TasksOff}, modes...)
		}
		if f.Path != "agents.*.harness" || s.cfg.Programs == nil {
			continue
		}
		found := slices.DeleteFunc(slices.Clone(f.Choices), func(harness string) bool {
			return !slices.ContainsFunc(s.cfg.Config.Programs(store.Harness(harness)), func(name string) bool { _, err := s.cfg.Programs(name); return err == nil })
		})
		if len(found) > 0 {
			fields[i].Choices = found
		}
	}
	return fields
}

func byHand(err error) string {
	return err.Error() + ": end sessionbay serve and start it again; the sessions live on"
}

func (s *Server) supervised(ctx context.Context) error {
	if s.cfg.Service == nil {
		return errors.New("the daemon does not run as a service")
	}
	return s.cfg.Service.Supervised(ctx)
}

func (s *Server) configFile(w http.ResponseWriter, r *http.Request) { s.answerConfig(w, r, "") }

func (s *Server) validateConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if !readBody(w, r, &body) {
		return
	}
	check, err := s.checkNew(r.Context(), []byte(body.Text))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, check)
}

// checkNew checks a text that is to be saved. One that holds a key is not valid: written, the file
// would be withheld from the page from then on.
func (s *Server) checkNew(ctx context.Context, text []byte) (configCheck, error) {
	c, check, cause, err := s.checkConfig(text)
	if err != nil {
		return check, err
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	if why := config.Exposed(ctx, text, c, cause); why != "" {
		check.Valid, check.Settings, check.Changed = false, nil, []string{}
		check.Problems = append(check.Problems, configProblem{Reason: why + ": name where the key is, and leave the key itself out"})
	}
	if c != nil {
		before := s.fileConfig()
		if before == nil {
			before = s.cfg.Config
		}
		s.refuseBrokenAgents(&check, c, before)
		if err := s.refuseMissingEngine(ctx, &check, c, before); err != nil {
			return check, err
		}
	}
	return check, nil
}

// refuseConfig answers that the configuration cannot be used.
func refuseConfig(w http.ResponseWriter, status int, check configCheck) {
	writeJSON(w, status, map[string]any{
		"error": "the configuration is not valid", "reason": "invalid_config", "problems": check.Problems,
	})
}

// saveConfig writes the text as it came, comments and all. It applies nothing.
func (s *Server) saveConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text     *string `json:"text"`
		Revision *string `json:"revision"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if body.Text == nil || body.Revision == nil {
		writeError(w, r, invalidRequest("text and revision are required"))
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.configMu.Lock() // also for the look at what the text needs, which a removal could take away meanwhile
	defer s.configMu.Unlock()
	if s.restartPending() {
		writeJSON(w, http.StatusConflict, errRestarting)
		return
	}
	check, err := s.checkNew(r.Context(), []byte(*body.Text))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !check.Valid {
		refuseConfig(w, http.StatusUnprocessableEntity, check)
		return
	}
	if s.refuseShutOut(w, r, check) || s.refuseOtherPort(ctx, w, check, nil) || s.refuseListen(w, r, check) {
		return
	}
	why, err := s.withheld(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	if why != "" {
		// Its revision is shown all the same, and would let a text replace what was not seen.
		writeJSON(w, http.StatusConflict, apiError{Error: why + ": change the file on the machine itself", Reason: "config_withheld"})
		return
	}
	backup, err := config.Save(s.cfg.ConfigPath, []byte(*body.Text), *body.Revision)
	if errors.Is(err, config.ErrChanged) {
		writeJSON(w, http.StatusConflict, apiError{Error: "the file was changed since it was read: read it again", Reason: "config_changed"})
		return
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	by := "the command line"
	if loginOf(r) != "" {
		by = "a browser"
	}
	log.Printf("api: %s saved the configuration, changed: %v", by, check.Changed)
	if backup != "" {
		backup = filepath.Base(backup)
	}
	s.answerConfig(w, r, backup)
}

// withheld says why the file as it is now is not shown, "" when it is.
func (s *Server) withheld(ctx context.Context) (string, error) {
	file, err := config.ReadFile(s.cfg.ConfigPath)
	if err != nil {
		return "", err
	}
	c, _, cause, err := s.checkConfig(file.Text)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	return config.Exposed(ctx, file.Text, c, cause), nil
}

// refuseShutOut refuses a configuration under which the page that asks would be turned away, so
// that nobody locks themselves out. This machine's own names are always let in.
func (s *Server) refuseShutOut(w http.ResponseWriter, r *http.Request, check configCheck) bool {
	if s.letsIn(r, remote.Origins(check.Settings.AllowedOrigins, s.recordNow())) {
		return false
	}
	writeJSON(w, http.StatusConflict, apiError{
		Error:  "Other addresses no longer has the address of this page: keep it, or change the file from another address",
		Reason: "origin_not_allowed",
	})
	return true
}

// letsIn reports that the page that asks would be let in with these other addresses.
func (s *Server) letsIn(r *http.Request, origins []string) bool {
	next := newGuard("", cookieCredential{}, s.cfg.BrowserHost, origins, nil, nil, nil)
	return next.origin(r.Header.Get("Origin")) || ownIP(r) != nil && next.own(r)
}

// applyConfig restarts the daemon, since its parts take the configuration at the start. It does
// so only with a file that the next start will take: with another the service would stay down. A page can name the
// revision that the user approved, and then no other is applied.
func (s *Server) applyConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Revision *string `json:"revision"`
	}
	if !readBody(w, r, &body) {
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.configMu.Lock() // no save is halfway
	defer s.configMu.Unlock()
	check, ok := s.nextConfig(w, r, body.Revision)
	if !ok {
		return
	}
	if len(check.Changed) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"restarting": false, "started_at": s.started})
		return
	}
	if s.refuseShutOut(w, r, check) || s.refuseOtherPort(ctx, w, check, nil) || s.refuseListen(w, r, check) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	if err := s.supervised(ctx); err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: byHand(err), Reason: "no_service"})
		return
	}
	if !s.reserveRestart(w) {
		return
	}
	log.Printf("api: restarting to apply the configuration, changed: %v", check.Changed)
	if err := s.cfg.Service.Restart(ctx); err != nil {
		s.releaseRestart()
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"restarting": true, "started_at": s.started})
}

// nextConfig is what the next start will read, or an answer that it could not start with that. The
// caller holds configMu. With a revision, only that one will do.
func (s *Server) nextConfig(w http.ResponseWriter, r *http.Request, revision *string) (configCheck, bool) {
	file, err := config.ReadFile(s.cfg.ConfigPath)
	if err != nil {
		writeError(w, r, err)
		return configCheck{}, false
	}
	if revision != nil && *revision != file.Revision {
		writeJSON(w, http.StatusConflict, apiError{Error: "the file was changed since it was read: read it again", Reason: "config_changed"})
		return configCheck{}, false
	}
	next, check, _, err := s.checkConfig(file.Text)
	if err != nil {
		writeError(w, r, err)
		return configCheck{}, false
	}
	if next != nil {
		s.refuseBrokenAgents(&check, next, s.cfg.Config)
		if err := s.refuseMissingEngine(r.Context(), &check, next, s.cfg.Config); err != nil {
			writeError(w, r, err)
			return configCheck{}, false
		}
	}
	if !file.Exists && s.cfg.ConfigNamed {
		check.Valid = false
		check.Problems = append(check.Problems, configProblem{Reason: "the file is named by a variable and does not exist"})
	}
	if !check.Valid {
		refuseConfig(w, http.StatusConflict, check)
		return configCheck{}, false
	}
	return check, true
}

// refuseBusyEditor refuses a restart that would cut an install off, of the editor or of another part.
func (s *Server) refuseBusyEditor(w http.ResponseWriter) bool {
	if s.browser != nil && s.browser.RuntimeBusy() {
		writeJSON(w, http.StatusConflict, apiError{Error: "A Browser runtime operation is in progress: try again when it is done", Reason: "browser_busy"})
		return true
	}
	if s.tasksJob.isRunning() {
		writeJSON(w, http.StatusConflict, apiError{Error: "SessionBay Tasks is being installed or removed: try again when that is done", Reason: "tasks_busy"})
		return true
	}
	if !s.editorJob.isRunning() {
		return false
	}
	writeJSON(w, http.StatusConflict, apiError{Error: "A VS Code operation is in progress: try again when it is done", Reason: "editor_busy"})
	return true
}
