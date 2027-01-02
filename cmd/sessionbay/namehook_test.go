package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/harness"
)

// Claude runs the program as its hook for names through a shell, and takes all that it prints.
func TestTheNameHookCommand(t *testing.T) {
	data := t.TempDir()
	const session = "2b1f0c9e-0000-4000-8000-000000000001"
	if err := agentname.Write(data, session, agentname.Handover{Conversation: "c", Name: "mine"}); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for input, want := range map[string]string{
		`{"session_id":"c","prompt":"p"}`:     `{"hookSpecificOutput":{"hookEventName":"UserPromptSubmit","sessionTitle":"mine"}}`,
		`{"session_id":"other","prompt":"p"}`: "",
		"nonsense":                            "",
	} {
		cmd := exec.Command("/bin/sh", "-c", harness.QuoteProgram(self)+" "+harness.NameHookCommand)
		cmd.Env = []string{asProgram + "=1", "HOME=" + data, "SESSIONBAY_DATA_DIR=" + data, "SESSIONBAY_SESSION_ID=" + session, "GOCOVERDIR=" + filepath.Join(data)}
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != want {
			t.Errorf("%s: %q, %v", input, out, err)
		}
	}
}
