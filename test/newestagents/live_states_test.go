//go:build newestagents && linux

package newestagents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// Both agents draw on a full screen or on the normal one, and each puts its lists and notices in other
// places there. Which one a user gets depends on the agent's version and on their settings.
const (
	fullScreen   = "full screen"
	normalScreen = "normal screen"
)

// TestSettingsInEachState changes the model, the effort and the permission mode as Chat does, in every
// state in which the agent can take it.
func TestSettingsInEachState(t *testing.T) {
	for _, h := range agents {
		for _, screen := range []string{fullScreen, normalScreen} {
			for _, size := range [][2]int{{45, 24}, {80, 24}, {200, 50}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", h, screen, size[0], size[1]), func(t *testing.T) {
					t.Parallel()
					checkStates(t, h, screen, size)
				})
			}
		}
	}
}

// heldModel answers like model, but only when it is let go. It keeps the model of the last turn.
type heldModel struct {
	mu    sync.Mutex
	gate  chan struct{} // closed while turns may end
	last  string
	turns int
}

func (m *heldModel) hold() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gate = make(chan struct{})
}

func (m *heldModel) release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-m.gate:
	default:
		close(m.gate)
	}
}

func (m *heldModel) seen() (turns int, last string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.turns, m.last
}

func (m *heldModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	events := claudeEvents
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages"):
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/responses"):
		events = codexEvents
	default:
		http.Error(w, "{}", http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	var ask struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &ask)
	text, next := `{"title":"Made up"}`, (*step)(nil)
	if len(toolsIn(body)) > 0 {
		m.mu.Lock()
		m.turns, m.last = m.turns+1, ask.Model
		gate := m.gate
		m.mu.Unlock()
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		text = madeUpAnswer
		if strings.Contains(string(body), "Write a long answer") {
			text = strings.Repeat("A made-up paragraph.\n\n", 500) + madeUpAnswer
		}
		if strings.Contains(string(body), "Start a background task") && !strings.Contains(string(body), backgroundTask.id) {
			next = &backgroundTask
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range events(ask.Model, next, text) {
		data, _ := json.Marshal(event) // of texts and numbers
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event["type"], data)
	}
}

// backgroundTask is a command that Claude lists below its message box while it runs.
var backgroundTask = step{"toolu_madeupbackground", "Bash", object{"command": "sleep 300", "description": "Wait", "run_in_background": true}}

// walk is one session that goes through the states.
type walk struct {
	*testing.T
	h      store.Harness
	sup    *supervisor.Supervisor
	server *tmux.Server
	row    store.Session
	model  *heldModel
}

func (w *walk) tmux(args ...string) string {
	out, _ := exec.Command("tmux", append([]string{"-S", w.server.Socket()}, args...)...).Output()
	return string(out)
}

func (w *walk) target() string { return "=" + w.row.TmuxSession + ":" }

func (w *walk) screen() string {
	return blankLines.ReplaceAllString(strings.TrimSpace(w.tmux("capture-pane", "-p", "-t", w.target())), "\n")
}

func (w *walk) until(what string, is func() bool) {
	w.Helper()
	for deadline := time.Now().Add(turnWait); !is(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			w.Fatalf("never %s\n%s", what, w.screen())
		}
	}
}

// typed is what a user types in the terminal.
func (w *walk) typed(text string, keys ...string) {
	w.tmux("send-keys", "-t", w.target(), "-l", "--", text)
	time.Sleep(time.Second)
	if len(keys) > 0 {
		w.tmux(append([]string{"send-keys", "-t", w.target()}, keys...)...)
	}
}

func (w *walk) works() bool { return strings.Contains(w.screen(), "esc to inter") }

// turn has the agent begin a turn, and returns the model that it asked.
func (w *walk) turn(text string) string {
	w.Helper()
	before, _ := w.model.seen()
	w.typed(text, "Enter")
	w.until("asked the model", func() bool { now, _ := w.model.seen(); return now > before })
	_, last := w.model.seen()
	return last
}

func (w *walk) rest() {
	w.Helper()
	w.model.release()
	quiet := 0
	w.until("idle", func() bool {
		if quiet++; w.works() {
			quiet = 0
		}
		return quiet > 10
	})
}

// choose changes both settings, and answers yes to what the agent asks.
func (w *walk) choose(state, runs, effort string, mode store.PermissionMode) {
	w.Helper()
	ctx := context.Background()
	models, err := w.sup.Models(ctx, w.row.ID)
	if err != nil {
		w.Fatal(err)
	}
	at := slices.IndexFunc(models, func(m harness.Model) bool { return m.Runs == runs && m.ID != "default" })
	if at < 0 {
		w.Fatalf("no %s: %v", runs, models)
	}
	got, err := w.sup.ChooseModel(ctx, w.row.ID, models[at].ID, effort)
	if err == nil && got.Outcome == supervisor.ModelAsks {
		got, err = w.sup.AnswerModelQuestion(ctx, w.row.ID, models[at].ID, effort, true)
	}
	if err != nil || got.Outcome != supervisor.ModelChanged {
		w.Errorf("%s: the model: %+v %v\n%s", state, got, err, w.screen())
	}
	if got, err := w.sup.ChooseMode(ctx, w.row.ID, mode, true); err != nil || got.Outcome != supervisor.ModelChanged || got.Mode != mode {
		w.Errorf("%s: the permission mode: %+v %v\n%s", state, got, err, w.screen())
	}
}

func checkStates(t *testing.T, h store.Harness, screen string, size [2]int) {
	r := newRig(t)
	m := &heldModel{}
	m.hold()
	server := httptest.NewServer(m)
	defer server.Close()
	defer m.release()
	r.connect(&model{Server: server})
	r.addLongSkill()
	settings := `{"skipDangerousModePermissionPrompt":true,"permissions":{"allow":["Bash(sleep:*)"]}}`
	if err := os.WriteFile(filepath.Join(r.config(store.HarnessClaude), "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	r.on(screen)
	sup, serverTmux, spec := r.supervise(h)
	w := &walk{T: t, h: h, sup: sup, server: serverTmux, model: m}
	// Each state goes to another model than the one before.
	began, first, second, third := "sonnet", "Haiku 5.5", "Sonnet 5.6", "Opus 5.6"
	ids := map[string]string{first: "haiku", second: "sonnet", third: "opus"}
	modes := []store.PermissionMode{store.PermissionPlan, store.PermissionAcceptEdits}
	if h == store.HarnessCodex {
		began, first, second, third = "gpt-6.2-sol", "GPT-6.1 Sol", "GPT-6.2 Sol", "GPT-6.1 Terra"
		ids = map[string]string{first: "gpt-6.1-sol", second: "gpt-6.2-sol", third: "gpt-6.1-terra"}
		modes = []store.PermissionMode{store.PermissionAsk, store.PermissionAcceptEdits}
	}
	ctx := context.Background()
	row, err := sup.Launch(ctx, supervisor.LaunchRequest{Agent: spec, Model: began, Cwd: r.work, PermissionMode: store.PermissionAcceptEdits, Prompt: "Made up prompt", ByUser: true})
	if err != nil {
		t.Fatal(err)
	}
	w.row = row
	defer func() {
		if _, err := sup.Kill(ctx, row.ID, supervisor.KillOptions{}); err != nil {
			t.Errorf("stop private agent: %v", err)
		}
	}()
	resize := func() {
		w.tmux("resize-window", "-t", w.target(), "-x", fmt.Sprint(size[0]), "-y", fmt.Sprint(size[1]))
	}
	resize()
	w.until("worked", func() bool { _, err := sup.Conversation(ctx, row.ID); return err == nil && w.works() })
	if full := strings.TrimSpace(w.tmux("display-message", "-p", "-t", w.target(), "#{alternate_on}")) == "1"; full != (screen == fullScreen) {
		t.Fatalf("the agent is not on the %s\n%s", screen, w.screen())
	}

	w.choose("working", first, "low", modes[0])
	w.typed("A queued message", "Enter")
	// On the way back from plan mode Claude's key passes one that asks less, which is refused in a turn.
	w.choose("working, with a queued message", second, "high", modes[0])
	const draft = "a made-up draft"
	if h == store.HarnessClaude {
		w.typed(draft)
		w.choose("working, with a draft", first, "", modes[0])
		w.keeps(draft)
	}
	w.rest()
	w.choose("idle", third, "high", modes[1])
	w.choose("idle, the effort it has", second, "high", modes[0])
	w.typed(draft)
	if h == store.HarnessClaude {
		w.choose("idle, with a draft", first, "low", modes[1])
		w.keeps(draft)
	} else if got, err := sup.ChooseModel(ctx, row.ID, ids[first], ""); err != nil || got.Outcome != supervisor.ModelRefused || got.Reason != store.RefusedDraft {
		t.Errorf("a draft of Codex: %+v %v", got, err)
	}
	w.tmux("send-keys", "-t", w.target(), "C-u")
	m.release()
	if h == store.HarnessCodex {
		w.choose("idle", first, "low", modes[1])
	}
	if h == store.HarnessClaude {
		w.turn("Start a background task")
		w.until("ran the task", func() bool { return strings.Contains(w.screen(), "1 shell") })
		w.rest()
		w.choose("with a background task", second, "high", modes[0])
		w.choose("with a background task", first, "low", modes[1])
	}
	if asked := w.turn("Write a long answer"); !strings.Contains(asked, ids[first]) {
		t.Errorf("the next turn went to %q, not to %s", asked, first)
	}
	w.rest()
	w.choose("a long conversation", second, "low", modes[0])

	if _, err := sup.Kill(ctx, row.ID, supervisor.KillOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := sup.Resume(ctx, row.ID, ""); err != nil {
		t.Fatal(err)
	}
	resize()
	w.until("resumed", func() bool {
		_, err := sup.Modes(ctx, row.ID)
		return err == nil && strings.Contains(w.screen(), madeUpAnswer)
	})
	w.rest()
	w.choose("resumed", third, "high", modes[1])
	if asked := w.turn("Go on"); !strings.Contains(asked, ids[third]) {
		t.Errorf("after the resume the next turn went to %q, not to %s", asked, third)
	}
}

func (w *walk) keeps(draft string) {
	w.Helper()
	if !strings.Contains(w.screen(), draft) {
		w.Errorf("the draft is gone\n%s", w.screen())
	}
}

// on has both agents draw on that screen.
func (r *rig) on(screen string) {
	r.t.Helper()
	if screen == fullScreen {
		r.env = append(r.env, "CLAUDE_CODE_NO_FLICKER=1") // Codex does by itself
		return
	}
	r.env = append(r.env, "CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN=1")
	config := filepath.Join(r.config(store.HarnessCodex), "config.toml")
	text, err := os.ReadFile(config)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(config, append([]byte("tui.alternate_screen = \"never\"\n"), text...), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// What an agent suggests in its empty message box was not typed by anybody.
func TestSettingsWithASuggestion(t *testing.T) {
	for _, h := range agents {
		for _, screen := range []string{fullScreen, normalScreen} {
			t.Run(string(h)+"/"+screen, func(t *testing.T) {
				t.Parallel()
				r, m := newRig(t), &heldModel{}
				m.hold()
				server := httptest.NewServer(m)
				defer server.Close()
				r.connect(&model{Server: server})
				r.on(screen)
				// Without other traffic Claude suggests nothing. The made-up model is all that it knows here.
				r.env = slices.DeleteFunc(r.env, func(pair string) bool { return strings.HasPrefix(pair, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=") })
				r.env = append(r.env, "CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION=1", "DISABLE_TELEMETRY=1", "DISABLE_ERROR_REPORTING=1")
				sup, serverTmux, spec := r.supervise(h)
				w := &walk{T: t, h: h, sup: sup, server: serverTmux, model: m}
				began, want, mode, suggested := "sonnet", "Haiku 5.5", store.PermissionPlan, "Try \""
				if h == store.HarnessCodex {
					began, want, mode, suggested = "gpt-6.2-sol", "GPT-6.1 Sol", store.PermissionAsk, "Ask Codex"
				}
				ctx := context.Background()
				row, err := sup.Launch(ctx, supervisor.LaunchRequest{Agent: spec, Model: began, Cwd: r.work, PermissionMode: store.PermissionAcceptEdits, ByUser: true})
				if err != nil {
					t.Fatal(err)
				}
				w.row = row
				defer func() {
					if _, err := sup.Kill(ctx, row.ID, supervisor.KillOptions{}); err != nil {
						t.Errorf("stop private agent: %v", err)
					}
				}()
				w.until("suggested something", func() bool { return strings.Contains(w.screen(), suggested) })
				w.choose("with a suggestion", want, "low", mode)
			})
		}
	}
}
