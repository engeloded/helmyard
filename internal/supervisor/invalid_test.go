package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestInvalidRequests(t *testing.T) {
	r := newRig(t)
	for name, change := range map[string]func(*LaunchRequest){
		"relative folder": func(q *LaunchRequest) { q.Cwd = "work" },
		"missing folder":  func(q *LaunchRequest) { q.Cwd = "/no/such" },
		"label":           func(q *LaunchRequest) { q.Label = "a\nb" },
		"model":           func(q *LaunchRequest) { q.Model = "--yolo" },
		"recovery":        func(q *LaunchRequest) { q.Recovery = "maybe" },
		"permissions":     func(q *LaunchRequest) { q.PermissionMode = "all" },
	} {
		request := r.request("plain-claude")
		change(&request)
		if row, err := r.Launch(ctx, request); !errors.Is(err, ErrInvalid) || row.ID != "" {
			t.Errorf("%s: %+v %v", name, row, err)
		}
	}
	if _, err := r.SetLabel(ctx, "none", "a\nb"); !errors.Is(err, ErrInvalid) {
		t.Errorf("label: %v", err)
	}
}

func TestTranscriptPathUsesTheSessionsFolder(t *testing.T) {
	r := newRig(t)
	moved := filepath.Join(r.dir, "moved")
	row := store.Session{Harness: store.HarnessClaude, ConfigDir: moved, ConversationID: "c1"}
	want := filepath.Join(moved, "projects", "p", "c1.jsonl")
	if got, err := r.TranscriptPath(row); err != nil || got != "" {
		t.Fatalf("%q %v", got, err)
	}
	if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := r.TranscriptPath(row); err != nil || got != want {
		t.Fatalf("%q %v", got, err)
	}
}

func TestAgentDoesNotGetWhatItsSpecUnsets(t *testing.T) {
	r := newRig(t)
	spec := r.agents["plain-claude"]
	spec.Unset = []string{"SOME_KEY"}
	_, unset := r.env(spec, store.Session{Harness: store.HarnessClaude}, "run")
	if len(unset) != 2 || unset[1] != "SOME_KEY" {
		t.Errorf("unset %v", unset)
	}
}
