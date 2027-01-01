package supervisor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// noKeys fails the test when anything is typed.
type noKeys struct {
	input
	t *testing.T
}

func (k noKeys) Press(context.Context, tmux.Pane, string) error { return k.typed() }
func (k noKeys) Paste(context.Context, tmux.Pane, string) error { return k.typed() }
func (k noKeys) Submit(context.Context, tmux.Pane, []string, string, func() string) error {
	return k.typed()
}

func (k noKeys) typed() error {
	k.t.Error("a name was typed into a pane")
	return errors.New("no keys")
}

func (r *rig) asked() []string {
	r.t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.dir, ".codex", "asked"))
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
	}
	return strings.Fields(strings.ReplaceAll(string(raw), " ", "_"))
}

func (r *rig) wanted(row store.Session) string {
	r.t.Helper()
	name, _, err := r.store.AgentName(row.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return name.Wanted
}

func TestARenameHereRenamesTheCodexConversation(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-codex", "")
	r.look()
	r.input = noKeys{r.input, t}
	for _, name := range []string{`mine "$(x)"`, "-dash /exit"} {
		if _, err := r.SetLabel(ctx, row.ID, name); err != nil {
			t.Fatal(err)
		}
		r.look()
		if got := r.agentCalls(row); got != name {
			t.Errorf("codex calls it %q", got)
		}
		if r.wanted(row) != "" {
			t.Error("still to be handed over")
		}
		r.wantLabel(row, name)
	}
	r.look()
	if len(r.asked()) != 2 {
		t.Error("asked again:", r.asked())
	}
}

func TestQueuedCodexRenameRechecksTheLabelBeforeSending(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-codex", "")
	r.renameThere(row, "original")
	r.look()
	if _, err := r.SetLabel(ctx, row.ID, "a name that is no longer wanted"); err != nil {
		t.Fatal(err)
	}
	due, err := r.lookAtNames(ctx)
	if err != nil || len(due) != 1 {
		t.Fatalf("expected one pending rename: %d, %v", len(due), err)
	}
	if _, err := r.SetLabel(ctx, row.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.setName(ctx, due[0]); err != nil {
		t.Fatal(err)
	}
	if len(r.asked()) != 0 || r.agentCalls(row) != "original" {
		t.Fatal("Codex received a rename that was cleared before dispatch")
	}
	r.wantLabel(row, "")
}

func TestACodexSessionStartsWithItsName(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-codex", "from the start")
	r.look()
	if got := r.agentCalls(row); got != "from the start" {
		t.Errorf("codex calls it %q", got)
	}
}

func TestAnEndedCodexConversationIsRenamedAtOnce(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-codex", "")
	r.look()
	r.killed(row.ID)
	if _, err := r.SetLabel(ctx, row.ID, "while closed"); err != nil {
		t.Fatal(err)
	}
	r.look() // without waiting for the turn of the ended ones
	if got := r.agentCalls(row); got != "while closed" {
		t.Errorf("codex calls it %q", got)
	}
}

func TestANameThatCodexDoesNotTakeIsTriedAgainLater(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-codex", "")
	r.look()
	refuse := filepath.Join(r.dir, ".codex", failNames)
	if err := os.WriteFile(refuse, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SetLabel(ctx, row.ID, "secret plan"); err != nil {
		t.Fatal(err)
	}
	err := r.SyncNames(ctx)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("%v", err)
	}
	r.look() // not before its time
	if len(r.asked()) != 1 || r.wanted(row) != "secret plan" {
		t.Fatal(r.asked(), r.wanted(row))
	}
	r.wantLabel(row, "secret plan")

	// Another name does not wait for the pause of the one before.
	if _, err := r.SetLabel(ctx, row.ID, "other"); err != nil {
		t.Fatal(err)
	}
	if err := r.SyncNames(ctx); err == nil {
		t.Fatal("said nothing")
	}
	if err := os.Remove(refuse); err != nil {
		t.Fatal(err)
	}
	r.later(time.Hour)
	r.look()
	if got := r.agentCalls(row); got != "other" || r.wanted(row) != "" {
		t.Errorf("%q %q", got, r.wanted(row))
	}
}

// later lets the pauses before the next try pass.
func (r *rig) later(by time.Duration) {
	r.names.mu.Lock()
	defer r.names.mu.Unlock()
	for id, retry := range r.names.retries {
		retry.at = retry.at.Add(-by)
		r.names.retries[id] = retry
	}
}

func TestThePauseBetweenTriesGrows(t *testing.T) {
	for failed, want := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute, 6: 30 * time.Minute, 100: 30 * time.Minute} {
		if got := retryPause(failed); got != want {
			t.Errorf("after %d: %s", failed, got)
		}
	}
}

// Codex writes a quick explicit rename in the same form as a generated title.
func TestCodexFirstExplicitRenameIsTheSessions(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-codex", "")
	rollout := r.transcriptOf(row)
	sayTo(rollout, `{"timestamp":"`+time.Now().UTC().Format(time.RFC3339Nano)+`","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage"}}}`)
	r.renameThere(row, "my first name")
	r.look()
	r.wantLabel(row, "my first name")
	if name := harness.NamingOf(store.HarnessCodex); name.Set == nil {
		t.Fatal("no way to set it")
	}
	r.renameThere(row, "my own")
	r.look()
	r.wantLabel(row, "my own")
}
