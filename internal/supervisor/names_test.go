package supervisor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

var namedAgents = []string{"plain-claude", "plain-codex"}

// talking is a launched session whose agent has a conversation that the ledger knows.
func (r *rig) talking(agent, label string) store.Session {
	r.t.Helper()
	before := len(r.starts())
	req := r.request(agent)
	req.Label, req.Prompt = label, "hello"
	row := r.launched(req)
	r.started(before + 1)
	waitFor(r.t, "the conversation", func() bool {
		r.reconcile()
		return r.row(row.ID).ConversationID != ""
	})
	return r.row(row.ID)
}

// processFile is what the fake Claude of the session says of itself.
func (r *rig) claudeSays(row store.Session) (path string, fields map[string]string) {
	r.t.Helper()
	run := r.run(row.ID)
	for _, start := range r.starts() {
		if start.Run == run.ID {
			path = filepath.Join(r.dir, ".claude", "sessions", itoa(start.PID)+".json")
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		r.t.Fatal(err)
	}
	return path, fields
}

func (r *rig) setProcess(row store.Session, change map[string]string) {
	r.t.Helper()
	path, fields := r.claudeSays(row)
	for key, value := range change {
		fields[key] = value
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) transcriptOf(row store.Session) string {
	r.t.Helper()
	path, err := r.TranscriptPath(row)
	if err != nil || path == "" {
		r.t.Fatal("no transcript", err)
	}
	return path
}

// renameThere is the user's /rename in the agent, which writes what the agent writes. A Claude that
// ended is renamed in its file only, as by another program.
func (r *rig) renameThere(row store.Session, name string) {
	r.t.Helper()
	row = r.row(row.ID)
	if row.Harness == store.HarnessCodex {
		indexCodex(filepath.Join(r.dir, ".codex"), row.ConversationID, name)
		return
	}
	titleIn(r.transcriptOf(row), row.Cwd, name)
	if row.State == store.StateRunning {
		r.setProcess(row, map[string]string{"name": name, "nameSource": "user"})
	}
}

// agentCalls is what the agent calls the session's conversation.
func (r *rig) agentCalls(row store.Session) string {
	r.t.Helper()
	row = r.row(row.ID)
	if row.Harness == store.HarnessCodex {
		names, err := harness.CodexNames(filepath.Join(r.dir, ".codex"))
		if err != nil {
			r.t.Fatal(err)
		}
		return names[row.ConversationID].Text
	}
	_, fields := r.claudeSays(row)
	return fields["name"]
}

func (r *rig) look() {
	r.t.Helper()
	if err := r.SyncNames(ctx); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) aMinuteLater() {
	r.names.mu.Lock()
	defer r.names.mu.Unlock()
	r.names.ended = r.names.ended.Add(-endedNamesEvery)
}

func (r *rig) wantLabel(row store.Session, label string) {
	r.t.Helper()
	if got := r.row(row.ID).Label; got != label {
		r.t.Fatalf("label %q, want %q", got, label)
	}
}

func (r *rig) title(row store.Session) string {
	r.t.Helper()
	return r.tmux("display-message", "-p", "-t", "="+row.TmuxSession+":", "#{window_name}")
}

func TestARenameInTheAgentRenamesTheSession(t *testing.T) {
	for _, agent := range namedAgents {
		t.Run(agent, func(t *testing.T) {
			r := newRig(t)
			row := r.talking(agent, "")
			r.look()
			r.renameThere(row, "theirs")
			r.look()
			r.wantLabel(row, "theirs")
			if title := r.title(row); title != "theirs" {
				t.Errorf("window %q", title)
			}
			if got := r.row(row.ID); !got.UpdatedAt.Equal(row.UpdatedAt) && got.State != store.StateRunning {
				t.Error("moved in lists")
			}
		})
	}
}

func TestARenameWhileEndedIsSeen(t *testing.T) {
	for _, agent := range namedAgents {
		t.Run(agent, func(t *testing.T) {
			r := newRig(t)
			row := r.talking(agent, "mine")
			r.look()
			r.killed(row.ID)
			r.renameThere(row, "from outside")
			r.aMinuteLater() // ended sessions are looked at less often
			r.look()
			r.wantLabel(row, "from outside")

			r.renameThere(row, "again")
			resumed := r.resumed(row.ID) // before the agent starts
			if resumed.Label != "again" || r.title(resumed) != "again" {
				t.Errorf("label %q, window %q", resumed.Label, r.title(resumed))
			}
		})
	}
}

func TestARenameWhileTheDaemonWasDownIsSeen(t *testing.T) {
	for _, agent := range namedAgents {
		t.Run(agent, func(t *testing.T) {
			r := newRig(t)
			row := r.talking(agent, "mine")
			r.look()
			r.killed(row.ID)
			if err := r.store.Close(); err != nil {
				t.Fatal(err)
			}
			titleOrIndex(r, row, "while down")
			r.open()
			r.look()
			r.wantLabel(row, "while down")
		})
	}
}

// titleOrIndex renames an ended conversation without the ledger, which is closed.
func titleOrIndex(r *rig, row store.Session, name string) {
	r.t.Helper()
	if row.Harness == store.HarnessCodex {
		indexCodex(filepath.Join(r.dir, ".codex"), row.ConversationID, name)
		return
	}
	titleIn(r.transcriptOf(row), row.Cwd, name)
}

func TestTheNewerNameIsTheSessions(t *testing.T) {
	for _, agent := range namedAgents {
		t.Run(agent, func(t *testing.T) {
			r := newRig(t)
			row := r.talking(agent, "")
			r.look()
			r.renameThere(row, "theirs") // and nobody has looked yet
			if got, err := r.SetLabel(ctx, row.ID, "mine"); err != nil || got.Label != "mine" {
				t.Fatal(got, err)
			}
			r.look()
			r.wantLabel(row, "mine")
			r.renameThere(row, "later")
			r.look()
			r.wantLabel(row, "later")
		})
	}
}

func TestAClearedLabelStaysCleared(t *testing.T) {
	for _, agent := range namedAgents {
		t.Run(agent, func(t *testing.T) {
			r := newRig(t)
			row := r.talking(agent, "")
			r.renameThere(row, "theirs") // before anything was looked at
			if _, err := r.SetLabel(ctx, row.ID, ""); err != nil {
				t.Fatal(err)
			}
			r.look()
			r.look()
			r.wantLabel(row, "")
		})
	}
}

// After /clear the agent is in another conversation, whose name is no rename.
func TestAnotherConversationKeepsTheLabel(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "mine")
	r.look()
	r.setProcess(row, map[string]string{"sessionId": uuid.NewString(), "name": "hello (Branch)", "nameSource": "user"})
	r.look()
	r.reconcile()
	r.look()
	r.wantLabel(row, "mine")
}

func TestAShellHasNoName(t *testing.T) {
	r := newRig(t)
	row := r.launched(LaunchRequest{Agent: AgentSpec{Name: "shell", Harness: store.HarnessShell, Command: []string{"bash"}}, Cwd: filepath.Join(r.dir, "work")})
	if _, err := r.SetLabel(ctx, row.ID, "mine"); err != nil {
		t.Fatal(err)
	}
	r.look()
	if _, known, err := r.store.AgentName(row.ID); known || err != nil {
		t.Fatal(known, err)
	}
	r.wantLabel(row, "mine")
}

// What cannot be read is not the same as no name: nothing changes, and the reason is told.
func TestAnUnreadableNameChangesNothing(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "mine")
	r.look()
	path, _ := r.claudeSays(row)
	if err := os.WriteFile(path, []byte(fmt.Sprintf("{broken %s", row.ID)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.SyncNames(ctx); err == nil {
		t.Error("said nothing")
	}
	r.wantLabel(row, "mine")
	if _, err := r.SetLabel(ctx, row.ID, "new"); err != nil {
		t.Fatal(err)
	}
	r.wantLabel(row, "new")
}
