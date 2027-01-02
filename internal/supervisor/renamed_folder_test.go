package supervisor

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// Codex remembers the folder a conversation began in, and asks which one to use when that is gone.
func TestCodexGoesOnInARenamedFolder(t *testing.T) {
	for name, tc := range map[string]struct {
		began, last string // in a folder of the test, where only "there" is
		told        bool
	}{
		"renamed":                    {"gone", "", true},
		"still there":                {"there", "", false},
		"went on after the renaming": {"gone", "there", false},
		"moved, and that is gone":    {"there", "gone", true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "there"), 0o700); err != nil {
				t.Fatal(err)
			}
			r := newRig(t)
			row := r.talking("plain-codex", "")
			r.killed(row.ID)
			path, err := harness.Transcript(row.Harness, r.configDir(row), row.ConversationID)
			if err != nil || path == "" {
				t.Fatalf("%q, %v", path, err)
			}
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			began := strings.Replace(string(text), `"cwd":"`+row.Cwd+`"`, `"cwd":"`+filepath.Join(dir, tc.began)+`"`, 1)
			if began == string(text) {
				t.Fatalf("no folder in %s", text)
			}
			if tc.last != "" {
				began += fmt.Sprintf(`{"type":"turn_context","payload":{"cwd":%q}}`+"\n", filepath.Join(dir, tc.last))
			}
			if err := os.WriteFile(path, []byte(began), 0o600); err != nil {
				t.Fatal(err)
			}

			r.resumed(row.ID)
			argv := r.run(row.ID).Argv
			if at := slices.Index(argv, "--cd"); (at >= 0) != tc.told || tc.told && argv[at+1] != row.Cwd {
				t.Fatalf("argv %q", argv)
			}
			r.started(2)
			file, err := r.Conversation(t.Context(), row.ID)
			if err != nil || file.ID != row.ConversationID {
				t.Fatalf("the chat has %+v, %v", file, err)
			}
		})
	}
}

// Chosen among the past conversations, it is the session's too, under the new name of the folder.
func TestAPastConversationOfARenamedFolderIsTheSessions(t *testing.T) {
	for name, h := range map[string]store.Harness{"plain-claude": store.HarnessClaude, "plain-codex": store.HarnessCodex} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			id := r.foreign(h, r.work())
			first, err := r.ResumeConversation(t.Context(), id, LaunchRequest{Agent: r.agents[name]}, store.PermissionAsk)
			if err != nil {
				t.Fatal(err)
			}
			row := first.Session
			r.started(1)
			r.killed(row.ID)
			path, err := harness.Transcript(h, r.configDir(row), id)
			if err != nil || path == "" {
				t.Fatalf("%q, %v", path, err)
			}
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			began := strings.ReplaceAll(string(text), `"`+r.work()+`"`, `"`+r.work()+`-old-name"`)
			if err := os.WriteFile(path, []byte(began), 0o600); err != nil {
				t.Fatal(err)
			}
			found, err := r.FindConversations(t.Context(), r.agents[name], "", 10)
			if err != nil || len(found.Items) != 1 || !found.Items[0].Keeps || found.Items[0].Cwd != row.Cwd {
				t.Fatalf("%+v, %v", found, err)
			}
			got, err := r.ResumeConversation(t.Context(), id, LaunchRequest{Agent: r.agents[name]}, store.PermissionAsk)
			if err != nil || got.Session.ID != row.ID {
				t.Fatalf("%+v, %v", got.Session, err)
			}
		})
	}
}
