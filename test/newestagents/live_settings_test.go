//go:build newestagents && linux

package newestagents

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// The supervisor launches the agents through the same envelope that the daemon uses.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == envelope.ExecCommand {
		fmt.Fprintln(os.Stderr, envelope.Exec(os.Args[2:]))
		os.Exit(75)
	}
	if len(os.Args) > 1 && os.Args[1] == harness.NameHookCommand {
		agentname.Hook(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestSupervisorNativeLiveSettings(t *testing.T) {
	for _, h := range agents {
		t.Run(string(h), func(t *testing.T) { checkNativeLiveSettings(t, h) })
	}
}

func checkNativeLiveSettings(t *testing.T, h store.Harness) {
	t.Helper()
	ctx := context.Background()
	r := newRig(t)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "POST" || (!strings.HasSuffix(req.URL.Path, "/messages") && !strings.HasSuffix(req.URL.Path, "/responses")) {
			http.NotFound(w, req)
			return
		}
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-req.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)
	r.connect(&model{Server: server})
	serverTmux, err := tmux.New(tmux.Options{Dir: filepath.Join(r.dir, "run"), NoSystemd: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-S", serverTmux.Socket(), "kill-server").Run() })
	dir := filepath.Join(r.dir, "data")
	ledger, err := store.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	op := map[string]string{}
	for _, pair := range r.env {
		k, v, _ := strings.Cut(pair, "=")
		op[k] = v
	}
	spec := supervisor.AgentSpec{Name: string(h), Harness: h, Command: []string{filepath.Join(os.Getenv(agentsEnv), string(h))}, Env: op}
	sup, err := supervisor.New(supervisor.Config{Store: ledger, Tmux: serverTmux, DataDir: dir, Home: r.home, SessionPath: op["PATH"], Resolve: func(context.Context, string) (supervisor.AgentSpec, error) { return spec, nil }, Questions: func(string, time.Time) (bool, error) { return false, nil }})
	if err != nil {
		t.Fatal(err)
	}
	began, want, permission := "sonnet", "Haiku 5.5", store.PermissionPlan
	modelEffort := "low"
	if h == store.HarnessCodex {
		began, want, permission = "gpt-6.2-sol", "GPT-6.1 Sol", store.PermissionAsk
	}
	row, err := sup.Launch(ctx, supervisor.LaunchRequest{Agent: spec, Model: began, Cwd: r.work, PermissionMode: store.PermissionAcceptEdits, Prompt: "Made up prompt", ByUser: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := sup.Kill(ctx, row.ID, supervisor.KillOptions{}); err != nil {
			t.Errorf("stop private agent: %v", err)
		}
	}()
	screen := func() string {
		out, _ := exec.Command("tmux", "-S", serverTmux.Socket(), "capture-pane", "-p", "-t", "="+row.TmuxSession+":").Output()
		return blankLines.ReplaceAllString(strings.TrimSpace(string(out)), "\n")
	}
	select {
	case <-started:
	case <-time.After(turnWait):
		t.Fatalf("no request\n%s", screen())
	}
	var conversation chat.File
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		conversation, err = sup.Conversation(ctx, row.ID)
		if err == nil && strings.Contains(screen(), "esc to interrupt") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent never showed an active turn: %v\n%s", err, screen())
		}
	}
	before, found, err := serverTmux.Session(ctx, row.TmuxSession)
	if err != nil || !found {
		t.Fatalf("session missing: %v", err)
	}
	models, err := sup.Models(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(models, func(m harness.Model) bool { return m.Runs == want })
	if at < 0 {
		t.Fatalf("model %s not offered: %v", want, models)
	}
	if got, err := sup.ChooseModel(ctx, row.ID, models[at].ID, modelEffort); err != nil || got.Outcome != supervisor.ModelChanged {
		t.Errorf("model %+v %v\n%s", got, err, screen())
	}
	if observed, err := sup.AgentScreen(ctx, row.ID); err != nil || observed.Now.Model != want || observed.Now.Effort != modelEffort {
		t.Errorf("screen model %q, effort %q: %v", observed.Now.Model, observed.Now.Effort, err)
	}
	if got, err := sup.ChooseMode(ctx, row.ID, permission, false); err != nil || got.Outcome != supervisor.ModelChanged || got.Mode != permission {
		t.Errorf("permissions %+v %v\n%s", got, err, screen())
	}
	if text := screen(); !strings.Contains(text, "esc to interrupt") {
		t.Errorf("agent stopped working\n%s", text)
	}
	after, found, err := serverTmux.Session(ctx, row.TmuxSession)
	if err != nil || !found || before.RunID != after.RunID {
		t.Errorf("the original run was replaced: %v", err)
	}
	if _, over, err := harness.TurnOver(conversation.Path); err != nil || over {
		t.Errorf("the turn ended while its model response was still pending: %v", err)
	}
}
