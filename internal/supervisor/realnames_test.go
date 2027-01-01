package supervisor

// These tests run a real claude and a real codex, with a stand-in for their models' API in the test
// itself: no login, no model and no token. They are skipped unless the programs are named:
//
//	SESSIONBAY_REAL_CLAUDE=$(command -v claude) SESSIONBAY_REAL_CODEX=$(command -v codex) \
//	  go test ./internal/supervisor -run 'TestReal.*(Names|Settings)' -v
//
// Everything is in a folder of the test's own, with a home, a tmux server and settings of its own.
// They notice when an agent changes how it names conversations or where it writes that.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/google/uuid"
)

// madeTitle is what the stand-in answers when Codex asks for a title.
const madeTitle = "Fix the login button"

// standIn is an API of a model that only ever says "ok", and keeps what it was asked.
type standIn struct {
	url string

	mu     sync.Mutex
	bodies []string
}

func newStandIn(t *testing.T) *standIn {
	t.Helper()
	s := &standIn{}
	server := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(server.Close)
	s.url = server.URL
	return s
}

func (s *standIn) serve(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	codex := strings.Contains(req.URL.Path, "responses")
	if req.Method != http.MethodPost || !codex && !strings.HasSuffix(req.URL.Path, "/messages") {
		http.NotFound(w, req)
		return
	}
	s.mu.Lock()
	s.bodies = append(s.bodies, string(body))
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(name string, data any) {
		raw, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw)
	}
	type m = map[string]any
	if codex {
		text := "ok"
		if bytes.Contains(body, []byte("json_schema")) && bytes.Contains(body, []byte("title")) {
			text = `{"title":"` + madeTitle + `"}`
		}
		event("response.created", m{"type": "response.created", "response": m{"id": "r1"}})
		event("response.output_item.done", m{"type": "response.output_item.done", "output_index": 0, "item": m{
			"type": "message", "role": "assistant", "id": "m1", "content": []m{{"type": "output_text", "text": text, "annotations": []any{}}}}})
		event("response.completed", m{"type": "response.completed", "response": m{"id": "r1", "usage": m{
			"input_tokens": 1, "output_tokens": 1, "total_tokens": 2, "input_tokens_details": nil, "output_tokens_details": nil}}})
		return
	}
	var request struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &request)
	event("message_start", m{"type": "message_start", "message": m{"id": "msg_1", "type": "message", "role": "assistant",
		"model": request.Model, "content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": m{"input_tokens": 1, "output_tokens": 1}}})
	event("content_block_start", m{"type": "content_block_start", "index": 0, "content_block": m{"type": "text", "text": ""}})
	event("content_block_delta", m{"type": "content_block_delta", "index": 0, "delta": m{"type": "text_delta", "text": "ok"}})
	event("content_block_stop", m{"type": "content_block_stop", "index": 0})
	event("message_delta", m{"type": "message_delta", "delta": m{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": m{"output_tokens": 1}})
	event("message_stop", m{"type": "message_stop"})
}

// asked reports whether the text went to the model.
func (s *standIn) asked(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, body := range s.bodies {
		if strings.Contains(body, text) {
			return true
		}
	}
	return false
}

// realAgent is a rig with one real program, named by the variable, which talks to the stand-in.
type realAgent struct {
	*rig
	api  *standIn
	work string
}

func newRealAgent(t *testing.T, variable string, kind store.Harness) *realAgent {
	t.Helper()
	program := os.Getenv(variable)
	if program == "" {
		t.Skip(variable + " names no program")
	}
	// Nothing of the caller's may point the agent elsewhere.
	for _, kv := range os.Environ() {
		key, value, _ := strings.Cut(kv, "=")
		for _, prefix := range []string{"ANTHROPIC_", "CLAUDE", "OPENAI_", "CODEX_", "SESSIONBAY_SESSION", "SESSIONBAY_RUN", "TMUX", "XDG_"} {
			if strings.HasPrefix(key, prefix) {
				t.Setenv(key, value) // restored at the end
				os.Unsetenv(key)
			}
		}
	}
	r := &realAgent{rig: newRig(t), api: newStandIn(t)}
	var err error
	if r.work, err = filepath.EvalSymlinks(filepath.Join(r.dir, "work")); err != nil {
		t.Fatal(err)
	}
	spec := AgentSpec{Name: "real", Harness: kind, Command: []string{program}}
	if kind == store.HarnessClaude {
		spec.Command = append(spec.Command, "--strict-mcp-config")
		spec.Env = map[string]string{"ANTHROPIC_API_KEY": "none", "ANTHROPIC_BASE_URL": r.api.url, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1"}
		settings, err := json.Marshal(map[string]any{"hasCompletedOnboarding": true,
			"customApiKeyResponses": map[string]any{"approved": []string{"none"}},
			"projects":              map[string]any{r.work: map[string]any{"hasTrustDialogAccepted": true}}})
		if err != nil {
			t.Fatal(err)
		}
		r.put(filepath.Join(r.dir, ".claude.json"), string(settings))
	} else {
		r.put(filepath.Join(r.dir, ".codex", "config.toml"), fmt.Sprintf(`model_provider = "fake"
model = "gpt-5"
[model_providers.fake]
name = "fake"
base_url = "%s/v1"
wire_api = "responses"
[projects.%q]
trust_level = "trusted"
[tui]
screen_reader_detection_done = true
`, r.api.url, r.work))
	}
	// Node, for a program that is a script, is beside it.
	r.cfg.SessionPath = filepath.Dir(program) + ":/usr/bin:/bin"
	r.cfg.Env[appdir.DataEnv] = r.cfg.DataDir
	r.agents["real"] = spec
	return r
}

func (r *rig) put(path, content string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *realAgent) screen(row store.Session) string {
	out, _ := exec.Command("tmux", "-u", "-S", r.cfg.Tmux.Socket(), "capture-pane", "-p", "-t", "="+row.TmuxSession+":").Output()
	return strings.TrimSpace(string(out))
}

func (r *realAgent) until(row store.Session, what string, ok func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(300 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("timed out: %s\n%s", what, r.screen(row))
		}
	}
}

// types is the user at the keyboard of the agent.
func (r *realAgent) types(row store.Session, line string) {
	r.t.Helper()
	r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "-l", line)
	time.Sleep(700 * time.Millisecond)
	r.tmux("send-keys", "-t", "="+row.TmuxSession+":", "Enter")
	time.Sleep(700 * time.Millisecond)
}

// claude is what the process of the session says of itself.
func (r *realAgent) claude(row store.Session) harness.ClaudeProcess {
	r.t.Helper()
	terminal, found, err := r.cfg.Tmux.Session(ctx, row.TmuxSession)
	if err != nil || !found {
		return harness.ClaudeProcess{}
	}
	pane, ok := terminal.AgentPane()
	if !ok {
		return harness.ClaudeProcess{}
	}
	process, err := harness.ClaudeUnder(r.configDir(row), pane.PID)
	if err != nil {
		r.t.Fatal(err)
	}
	return process
}

func (r *realAgent) claudeIsCalled(row store.Session, name string, origin harness.NameOrigin) {
	r.t.Helper()
	r.until(row, "Claude to call it "+name, func() bool {
		process := r.claude(row)
		return process.Name() == harness.Name{Text: name, Origin: origin} && process.Status == "idle"
	})
}

func (r *realAgent) begin(label, prompt string) store.Session {
	r.t.Helper()
	req := r.request("real")
	req.Label, req.Prompt = label, prompt
	return r.launched(req)
}

func TestRealClaudeNames(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CLAUDE", store.HarnessClaude)
	row := r.begin("alpha", "say ok")
	r.claudeIsCalled(row, "alpha", harness.NameByUser)
	r.look()
	if r.wanted(row) != "" {
		t.Fatal("the name of the start did not arrive")
	}

	// A rename here reaches Claude with the next message and never goes to the model.
	if _, err := r.SetLabel(ctx, row.ID, `gamma "quoted" $(x)`); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	r.types(row, "say ok again")
	r.claudeIsCalled(row, `gamma "quoted" $(x)`, harness.NameByHook)
	t.Logf("the message with the hook took %s", time.Since(started))
	r.look()
	if r.wanted(row) != "" || r.row(row.ID).Label != `gamma "quoted" $(x)` {
		t.Fatalf("label %q, wanted %q", r.row(row.ID).Label, r.wanted(row))
	}
	r.types(row, "and once more")
	r.claudeIsCalled(row, `gamma "quoted" $(x)`, harness.NameByHook)
	for _, told := range []string{"named this session", "gamma"} {
		if r.api.asked(told) {
			t.Errorf("the model was told %q", told)
		}
	}
	if shown := r.screen(row); strings.Contains(shown, "hook error") || strings.Contains(shown, "hook failed") {
		t.Error("the hook shows:\n" + shown)
	}

	// A rename in Claude is the session's.
	r.types(row, "/rename beta")
	r.claudeIsCalled(row, "beta", harness.NameByUser)
	r.look()
	r.wantLabel(row, "beta")

	// A name that another live session has is changed by Claude, and the label stays.
	second := r.begin("beta", "say ok")
	r.until(second, "a second Claude", func() bool { return r.claude(second).Name().Text != "" })
	adjusted := r.claude(second).Name()
	if adjusted.Origin != harness.NameAdjusted {
		t.Errorf("a taken name: %+v", adjusted)
	}
	r.look()
	r.look()
	r.wantLabel(second, "beta")
	r.killed(second.ID)

	// /branch is another conversation, whose name Claude makes up.
	before := r.claude(row).Conversation
	r.types(row, "/branch")
	r.until(row, "a branch", func() bool { p := r.claude(row); return p.Conversation != before && p.Status == "idle" })
	t.Logf("a branch is called %+v", r.claude(row).Name())
	r.look()
	r.reconcile()
	r.look()
	r.wantLabel(row, "beta")

	// Renamed by another program while it was closed, as the SDK does: the label follows, and the next
	// start gives Claude the name, which by itself keeps the old one.
	r.types(row, "/rename before closing")
	r.claudeIsCalled(row, "before closing", harness.NameByUser)
	r.types(row, "say ok")
	r.claudeIsCalled(row, "before closing", harness.NameByUser)
	r.look()
	r.killed(row.ID)
	path := r.transcriptOf(r.row(row.ID))
	sayTo(path, fmt.Sprintf(`{"type":"custom-title","customTitle":"from outside","sessionId":%q}`, r.row(row.ID).ConversationID))
	resumed := r.resumed(row.ID)
	if resumed.Label != "from outside" {
		t.Errorf("label %q", resumed.Label)
	}
	r.claudeIsCalled(resumed, "from outside", harness.NameByUser)

	// Renamed here while it was closed.
	r.killed(row.ID)
	if _, err := r.SetLabel(ctx, row.ID, "-while closed"); err != nil {
		t.Fatal(err)
	}
	resumed = r.resumed(row.ID)
	r.claudeIsCalled(resumed, "-while closed", harness.NameByUser)
	r.look()
	r.wantLabel(row, "-while closed")
	if r.wanted(row) != "" {
		t.Error("still to be handed over")
	}
	// The start itself wrote the name down, also without a message.
	r.killed(row.ID)
	r.aMinuteLater()
	r.look()
	r.wantLabel(row, "-while closed")
}

func TestRealCodexNames(t *testing.T) {
	r := newRealAgent(t, "SESSIONBAY_REAL_CODEX", store.HarnessCodex)
	indexed := func(row store.Session) harness.Name {
		names, err := harness.CodexNames(r.configDir(row))
		if err != nil {
			t.Fatal(err)
		}
		return names[r.row(row.ID).ConversationID]
	}
	called := func(row store.Session, name string) {
		t.Helper()
		r.until(row, "Codex to call it "+name, func() bool {
			r.reconcile()
			return indexed(row).Text == name
		})
	}

	// Codex names a conversation by itself after its first message. An unlabeled session takes it.
	row := r.begin("", "please look at the login button")
	r.until(row, "a title of Codex", func() bool { r.reconcile(); return indexed(row).Text != "" })
	made := indexed(row).Text
	t.Logf("Codex made the title %q", made)
	r.look()
	r.wantLabel(row, made)

	r.types(row, "/rename mine")
	called(row, "mine")
	r.look()
	r.wantLabel(row, "mine")

	// A rename here reaches an open conversation at once, without keys.
	if _, err := r.SetLabel(ctx, row.ID, `other "quoted" $(x)`); err != nil {
		t.Fatal(err)
	}
	r.look()
	called(row, `other "quoted" $(x)`)
	r.look()
	r.wantLabel(row, `other "quoted" $(x)`)
	if r.wanted(row) != "" || r.api.asked("other \\\"quoted") {
		t.Error("still to be handed over, or told to the model")
	}

	// And a closed one.
	r.killed(row.ID)
	if _, err := r.SetLabel(ctx, row.ID, "-while closed"); err != nil {
		t.Fatal(err)
	}
	r.look()
	called(row, "-while closed")
	r.resumed(row.ID)
	r.look()
	r.wantLabel(row, "-while closed")

	// A session that starts with a label keeps it: Codex then makes no title.
	labelled := r.begin("from the start", "please look at the logout button")
	r.until(labelled, "its conversation", func() bool { r.reconcile(); return r.row(labelled.ID).ConversationID != "" })
	r.look()
	called(labelled, "from the start")
	time.Sleep(3 * time.Second)
	r.look()
	r.wantLabel(labelled, "from the start")
	if got := indexed(labelled).Text; got != "from the start" {
		t.Errorf("Codex calls it %q", got)
	}
}

// This tests the real TUI's pre-submit save failure and retry against a local API.
// Only Codex's private temporary directory is made read-only.
func TestRealCodexInputFailure(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatal(err)
	}
	r := newRealAgent(t, "SESSIONBAY_REAL_CODEX", store.HarnessCodex)
	temp := filepath.Join(r.dir, "codex-temp")
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	spec := r.agents["real"]
	spec.Env = map[string]string{"TMPDIR": temp, "TERM": "xterm-256color", "COLORTERM": "truecolor"}
	r.agents["real"] = spec
	req := r.request("real")
	req.Model, req.Prompt = "gpt-5.4", "warm up this test session"
	row := r.launched(req)
	r.until(row, "the input box", func() bool {
		r.reconcile()
		shown := r.screen(row)
		return r.api.asked(req.Prompt) && strings.Contains(shown, "›") && strings.Contains(shown, "ok")
	})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(r.dir, "photo.png")
	if err := os.WriteFile(photo, encoded.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(temp, 0o500); err != nil {
		t.Fatal(err)
	}

	msg := UserMessage{Text: "please inspect this test image", Photos: []string{photo}}
	sent, err := r.SendFromChat(ctx, row.ID, uuid.NewString(), msg)
	if err != nil || sent.Reason != store.RefusedNotSubmitted || !strings.Contains(sent.Detail, "Failed to paste image: Permission denied") {
		t.Fatalf("want a paste error before submit, got %+v, %v\n%s", sent, err, r.screen(row))
	}
	if r.api.asked(msg.Text) {
		t.Fatal("Codex submitted the message with the failed attachment")
	}
	if err := os.Chmod(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	sent, err = r.SendFromChat(ctx, row.ID, uuid.NewString(), msg)
	if err != nil || sent.Outcome != store.MessageDelivered || !r.api.asked(msg.Text) {
		t.Fatalf("retry = %+v, %v\n%s", sent, err, r.screen(row))
	}
}
