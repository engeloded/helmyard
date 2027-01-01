package supervisor

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
)

const compactAnswer = `{"type":"control_response","response":{"response":{"commands":[{"name":"compact","description":"Free up\n context"}]}}}`

// asked has the agent of a session run a script instead when it is asked for its commands.
func asked(t *testing.T, script string) (*rig, string) {
	t.Helper()
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	program := filepath.Join(r.dir, "bin", "asked")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	spec := r.agents["plain-claude"]
	spec.Command = []string{program, "first"}
	r.agents["plain-claude"] = spec
	r.input = &tap{view: claudeEmpty}
	return r, row.ID
}

func TestCommandsAreAskedOnceForAFolder(t *testing.T) {
	r, id := asked(t, `echo "$1 $2 [$SESSIONBAY_SESSION_ID]" >> log; read -r question; echo '{"type":"system"}'; echo '`+strings.ReplaceAll(compactAnswer, `\n`, `\\n`)+`'; cat > /dev/null; echo ended >> log`+"\n")
	want := Offer{Commands: []harness.Command{{Name: "/compact", Description: "Free up context", Skill: true, Rule: harness.RuleFirst, Loses: true}}}
	for range 2 {
		if got, err := r.Commands(ctx, id); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("commands = %+v, %v", got, err)
		}
	}
	if log, err := os.ReadFile(filepath.Join(r.dir, "work", "log")); err != nil || string(log) != "first -p []\nended\n" {
		t.Errorf("the program: %q %v", log, err)
	}
	for place, list := range r.commands.lists {
		list.at = time.Now().Add(-commandsKept)
		r.commands.lists[place] = list
	}
	if got, err := r.Commands(ctx, id); err != nil || len(got.Commands) != 1 {
		t.Errorf("an old list was kept: %+v, %v", got, err)
	}
}

func TestCommandsOfAProgramThatDoesNotAnswer(t *testing.T) {
	for name, script := range map[string]string{
		"it ends": "exit 3\n", "nonsense": "echo oops; sleep 60\n",
		// On macOS one that is just being started can escape the kill of the group in the same way.
		"nonsense, and what it started is not killed with it": "exec bash -c 'set -m; sleep 15 & echo oops; wait'\n",
	} {
		r, id := asked(t, script)
		began := time.Now()
		if got, err := r.Commands(ctx, id); err == nil || len(r.commands.lists) != 0 {
			t.Errorf("%s: %+v, kept %v", name, got, r.commands.lists)
		}
		if time.Since(began) > 10*time.Second {
			t.Errorf("%s: it was waited for", name)
		}
	}
}

// The program that lists the commands runs in the folder without asking to trust it, so it must
// not run while the agent still asks that, or anything else, at its start.
func TestCommandsAreNotAskedWhileTheAgentAsksAtItsStart(t *testing.T) {
	r, id := asked(t, `echo ran >> log; read -r question; echo '`+strings.ReplaceAll(compactAnswer, `\n`, `\\n`)+`'; cat > /dev/null`+"\n")
	r.input = &tap{view: harness.Screen{Styled: " Trust this folder?\n ❯ No, exit\n   Yes, I trust this folder"}}
	if got, err := r.Commands(ctx, id); !errors.Is(err, ErrStartQuestion) {
		t.Fatalf("commands = %+v, %v", got, err)
	}
	if log, err := os.ReadFile(filepath.Join(r.dir, "work", "log")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the program ran: %q %v", log, err)
	}
	r.input = &tap{view: claudeEmpty}
	if got, err := r.Commands(ctx, id); err != nil || len(got.Commands) != 1 {
		t.Fatalf("commands after the start = %+v, %v", got, err)
	}
}

// Before the screen shows that the start is over, a question can still be on its way.
func TestCommandsNeedASignThatTheStartIsOver(t *testing.T) {
	answer := `echo ran >> log; read -r question; echo '` + strings.ReplaceAll(compactAnswer, `\n`, `\\n`) + `'; cat > /dev/null` + "\n"
	for name, tc := range map[string]struct {
		view     harness.Screen
		terminal bool
		talked   bool
		want     error
	}{
		"nothing drawn yet":               {terminal: true, want: ErrStarting},
		"loading":                         {view: harness.Screen{Styled: "Loading"}, terminal: true, want: ErrStarting},
		"no terminal":                     {want: ErrStarting},
		"a dialog in a conversation":      {view: claudeMenu, terminal: true, talked: true},
		"no terminal, but a conversation": {talked: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, id := asked(t, answer)
			r.input = &tap{view: tc.view}
			row, err := r.store.GetSession(id)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.terminal {
				r.tmux("kill-session", "-t", "="+row.TmuxSession)
			}
			if tc.talked {
				path := filepath.Join(r.configDir(row), "projects", "p", row.ConversationID+".jsonl")
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := r.Commands(ctx, id)
			if !errors.Is(err, tc.want) || (tc.want == nil) != (len(got.Commands) == 1) {
				t.Fatalf("commands = %+v, %v, want %v", got, err, tc.want)
			}
			if _, err := os.Stat(filepath.Join(r.dir, "work", "log")); errors.Is(err, os.ErrNotExist) != (tc.want != nil) {
				t.Errorf("whether the program ran: %v", err)
			}
		})
	}
}
