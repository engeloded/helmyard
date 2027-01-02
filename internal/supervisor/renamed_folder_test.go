package supervisor

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/harness"
)

// Codex remembers the folder a conversation began in, and asks which one to use when that is gone.
func TestCodexGoesOnInARenamedFolder(t *testing.T) {
	for name, tc := range map[string]struct {
		began func(t *testing.T) string
		told  bool
	}{
		"renamed":     {func(t *testing.T) string { return t.TempDir() + "/old-name" }, true},
		"still there": {func(t *testing.T) string { return t.TempDir() }, false},
	} {
		t.Run(name, func(t *testing.T) {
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
			began := strings.Replace(string(text), `"cwd":"`+row.Cwd+`"`, `"cwd":"`+tc.began(t)+`"`, 1)
			if began == string(text) {
				t.Fatalf("no folder in %s", text)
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
