package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/store"
)

// setupIn is the model and the effort of a command line, "-" for none.
func setupIn(args []string) string {
	model, effort := "-", "-"
	for i, arg := range args {
		switch {
		case arg == "--model":
			model = args[i+1]
		case arg == "--effort":
			effort = args[i+1]
		case strings.HasPrefix(arg, "model="):
			model = strings.TrimPrefix(arg, "model=")
		case strings.HasPrefix(arg, "model_reasoning_effort="):
			effort = strings.TrimPrefix(arg, "model_reasoning_effort=")
		}
	}
	return model + " " + effort
}

// setModel has the ledger name another model and effort.
func setModel(ledger *store.Store, id, model, effort string) error {
	row, err := ledger.GetSession(id)
	if err == nil {
		_, err = ledger.SetSettings(id, store.Settings{Model: model, Effort: effort, PermissionMode: row.PermissionMode})
	}
	return err
}

func TestAnEffortIsKept(t *testing.T) {
	r := newRig(t)
	row, err := r.Launch(ctx, LaunchRequest{Agent: r.agents["plain-claude"], Cwd: r.work(), Model: "opus", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if got := setupIn(r.started(1).Args); got != "opus high" || r.row(row.ID).Effort != "high" {
		t.Fatalf("launched with %s", got)
	}
	for i, c := range []struct {
		choice Choice
		want   string
	}{
		{Choice{}, "opus high"}, {Choice{Effort: "low"}, "opus low"}, {Choice{}, "opus low"},
		{Choice{Model: "opus"}, "opus low"}, {Choice{Model: "sonnet"}, "sonnet -"}, {Choice{Model: "opus", Effort: "max"}, "opus max"},
	} {
		r.killed(row.ID)
		if _, err := r.ResumeWith(ctx, row.ID, "", c.choice); err != nil {
			t.Fatal(err)
		}
		if got := setupIn(r.started(i + 2).Args); got != c.want {
			t.Errorf("%+v: resumed with %s, want %s", c.choice, got, c.want)
		}
	}
	// One that runs goes on as it is.
	if got, err := r.ResumeWith(ctx, row.ID, "", Choice{Effort: "low"}); err != nil || !got.AlreadyRunning || r.row(row.ID).Effort != "max" {
		t.Errorf("%+v %v", got, err)
	}
	r.killed(row.ID)
	for _, bad := range []Choice{{Effort: "--x"}, {Effort: "a b"}, {Effort: `high"`}, {Model: "-m"}} {
		if _, err := r.ResumeWith(ctx, row.ID, "", bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := r.Launch(ctx, LaunchRequest{Agent: r.agents["plain-claude"], Cwd: r.work(), Effort: "--x"}); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
}

// Codex takes its default model when it is told only an effort, and not that of the conversation.
func TestAnEffortDoesNotChangeTheModelOfCodex(t *testing.T) {
	r := newRig(t)
	id := r.foreign(store.HarnessCodex, r.work())
	path := filepath.Join(r.dir, ".codex", "sessions", "2026", "01", "02", "rollout-1-"+id+".jsonl")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"type":"turn_context","payload":{"model":"sol","effort":"high"}}` + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := r.ResumeConversation(ctx, id, LaunchRequest{Agent: r.agents["plain-codex"], Effort: "low"}, store.PermissionAsk)
	if err != nil {
		t.Fatal(err)
	}
	if said := setupIn(r.started(1).Args); said != "sol low" {
		t.Errorf("a new session: %s", said)
	}
	r.killed(got.Session.ID)
	if err := setModel(r.store, got.Session.ID, "", "low"); err != nil { // as one launched without a model
		t.Fatal(err)
	}
	for i, c := range []struct{ effort, want string }{{"", "- -"}, {"max", "sol max"}, {"", "sol max"}} {
		if _, err := r.ResumeWith(ctx, got.Session.ID, "", Choice{Effort: c.effort}); err != nil {
			t.Fatal(err)
		}
		if said := setupIn(r.started(i + 2).Args); said != c.want {
			t.Errorf("effort %q: %s, want %s", c.effort, said, c.want)
		}
		r.killed(got.Session.ID)
	}
}

func TestAChoiceInChatIsWhatAResumeHas(t *testing.T) {
	for _, before := range []string{"", "max"} {
		menu := modelMenuShown{at: 2}
		sup, _, row := choosingFixture(t, &menu)
		if err := setModel(sup.cfg.Store, row.ID, "", before); err != nil {
			t.Fatal(err)
		}
		if got, err := sup.ChooseModel(ctx, row.ID, "haiku 5.5", "low"); err != nil || got.Outcome != ModelChanged {
			t.Fatalf("%+v %v", got, err)
		}
		want := []string{"haiku 5.5", "low"}
		if now, err := sup.cfg.Store.GetSession(row.ID); err != nil || !slices.Equal([]string{now.Model, now.Effort}, want) {
			t.Errorf("launched with effort %q: %q %q", before, now.Model, now.Effort)
		}
	}
}
