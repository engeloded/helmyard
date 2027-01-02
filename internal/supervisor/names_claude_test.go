package supervisor

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/agentname"
	"github.com/engeloded/sessionbay/internal/store"
)

// startedAs is the name that the current run was started with, "" for none.
func (r *rig) startedAs(row store.Session) string {
	r.t.Helper()
	for _, arg := range r.run(row.ID).Argv {
		if name, ok := strings.CutPrefix(arg, "--name="); ok {
			return name
		}
	}
	return ""
}

// message is what the hook answers to a message of the user in the session, "" for nothing.
func (r *rig) message(row store.Session) string {
	r.t.Helper()
	_, fields := r.claudeSays(row)
	payload := `{"session_id":"` + fields["sessionId"] + `","session_title":"` + fields["name"] + `","prompt":"p"}`
	var out bytes.Buffer
	agentname.Answer(filepath.Join(r.dir, "data"), row.ID, strings.NewReader(payload), &out)
	return out.String()
}

func (r *rig) waits(row store.Session) bool {
	r.t.Helper()
	_, err := os.Stat(filepath.Join(r.dir, "data", "names", row.ID+".json"))
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
	}
	return err == nil
}

func TestAClaudeSessionStartsWithItsName(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "from the start")
	if got := r.startedAs(row); got != "from the start" {
		t.Errorf("started as %q", got)
	}
	argv := r.run(row.ID).Argv
	if at := slices.Index(argv, "--settings"); at < 0 || !strings.Contains(argv[at+1], " name-hook ") {
		t.Errorf("no hook for names: %q", argv)
	}
	r.look()
	if r.wanted(row) != "" || r.waits(row) {
		t.Error("still to be handed over")
	}
	plain := r.talking("plain-claude", "")
	if got := r.startedAs(plain); got != "" {
		t.Errorf("an unnamed one started as %q", got)
	}
}

func TestAnUnsupportedNameOptionDoesNotPreventLaunch(t *testing.T) {
	for _, version := range []string{"2.1.70 (Claude Code)", "9.1.70 (a wrapper)"} {
		t.Run(version, func(t *testing.T) { testClaudeWithoutNameOption(t, version) })
	}
}

func testClaudeWithoutNameOption(t *testing.T, version string) {
	t.Helper()
	r := newRig(t)
	program := filepath.Join(r.dir, "bin", "old-claude")
	script := `#!/bin/sh
if [ "$#" = 1 ] && [ "$1" = --version ]; then
    echo '` + version + `'
    exit
fi
for arg do
    case "$arg" in
        --name=*|*name-hook*) exit 2 ;;
    esac
done
exec claude "$@"
`
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	r.agents["old"] = AgentSpec{Name: "old", Harness: store.HarnessClaude, Command: []string{program}}
	row := r.talking("old", "the SessionBay label")
	r.wantLabel(row, "the SessionBay label")
	if got := r.startedAs(row); got != "" {
		t.Errorf("older Claude started as %q", got)
	}
}

func TestClaudeWrapperVersionFollowsTheLaunch(t *testing.T) {
	r := newRig(t)
	wrapper := filepath.Join(r.dir, "bin", "provider-wrapper")
	script := `#!/bin/sh
version=2.1.358
if [ "$ANTHROPIC_BASE_URL" = 'http://127.0.0.1:1' ] || [ -f .old-claude ]; then
    version=2.1.70
fi
if [ "$#" = 1 ] && [ "$1" = --version ]; then
    echo "$version (Claude Code)"
    exit
fi
if [ "$version" = 2.1.70 ]; then
    for arg do
        case "$arg" in --name=*|*name-hook*) exit 2 ;; esac
    done
fi
exec claude "$@"
`
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	r.agents["new"] = AgentSpec{Name: "new", Harness: store.HarnessClaude, Command: []string{wrapper}}
	r.agents["old"] = AgentSpec{Name: "old", Harness: store.HarnessClaude, Command: []string{wrapper},
		Env: map[string]string{"ANTHROPIC_BASE_URL": "http://127.0.0.1:1"}}

	row := r.talking("new", "modern")
	if got := r.startedAs(row); got != "modern" {
		t.Fatalf("the modern wrapper got %q", got)
	}
	row = r.talking("old", "older provider")
	r.wantLabel(row, "older provider")
	if got := r.startedAs(row); got != "" {
		t.Fatalf("the older provider got %q", got)
	}

	// The wrapper itself has not changed. Its target in the project has.
	if err := os.WriteFile(filepath.Join(r.request("new").Cwd, ".old-claude"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	row = r.talking("new", "changed target")
	r.wantLabel(row, "changed target")
	if got := r.startedAs(row); got != "" {
		t.Fatalf("the downgraded target got %q", got)
	}
}

func TestARenameHereReachesClaudeWithTheNextMessage(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "first")
	r.look()
	r.input = noKeys{r.input, t}
	if _, err := r.SetLabel(ctx, row.ID, "second"); err != nil {
		t.Fatal(err)
	}
	if r.agentCalls(row) != "first" {
		t.Fatal("renamed already")
	}
	answer := r.message(row)
	if !strings.Contains(answer, `"sessionTitle":"second"`) {
		t.Fatalf("the hook answers %q", answer)
	}
	r.setProcess(row, map[string]string{"name": "second", "nameSource": "hook"}) // as Claude does then
	r.look()
	if r.wanted(row) != "" || r.waits(row) {
		t.Error("still to be handed over")
	}
	r.wantLabel(row, "second")
}

// A rename in Claude that nobody has looked at yet is newer than what waits for the hook.
func TestTheHookDoesNotUndoARename(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "first")
	r.look()
	if _, err := r.SetLabel(ctx, row.ID, "second"); err != nil {
		t.Fatal(err)
	}
	r.renameThere(row, "third")
	if answer := r.message(row); answer != "" {
		t.Fatalf("the hook answers %q", answer)
	}
	r.look()
	r.wantLabel(row, "third")
	if r.waits(row) {
		t.Error("still waits")
	}
}

func TestAnEndedClaudeGetsItsNameAtTheStart(t *testing.T) {
	for what, change := range map[string]func(r *rig, row store.Session){
		"renamed here": func(r *rig, row store.Session) {
			if _, err := r.SetLabel(ctx, row.ID, "new"); err != nil {
				r.t.Fatal(err)
			}
		},
		"renamed by another program": func(r *rig, row store.Session) { r.renameThere(row, "new") },
		"renamed while the daemon was down": func(r *rig, row store.Session) {
			r.renameThere(row, "new")
			r.restart()
		},
	} {
		t.Run(what, func(t *testing.T) {
			r := newRig(t)
			row := r.talking("plain-claude", "old")
			r.look()
			r.killed(row.ID)
			change(r, row)
			resumed := r.resumed(row.ID)
			if resumed.Label != "new" || r.startedAs(resumed) != "new" {
				t.Errorf("label %q, started as %q", resumed.Label, r.startedAs(resumed))
			}
			r.started(2)
			r.look()
			r.look()
			r.wantLabel(row, "new")
			if r.wanted(row) != "" {
				t.Error("still to be handed over")
			}
		})
	}
}

func TestClaudeResumeDoesNotRestoreAnUnverifiedOldName(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "old")
	r.look()
	r.killed(row.ID)
	path := r.transcriptOf(row)
	filler := strings.Repeat(`{"type":"assistant","message":{"content":"`+strings.Repeat("x", 1000)+`"}}`+"\n", 2500)
	sayTo(path, filler)
	r.renameThere(row, "new")
	sayTo(path, filler)
	resumed := r.resumed(row.ID)
	if got := r.startedAs(resumed); got != "" {
		t.Errorf("resume tried to set an unverified name: %q", got)
	}
}

// A label that differs on purpose, as after /clear, is not forced on the conversation at a resume.
func TestADifferentNameOnPurposeStays(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "mine")
	r.look()
	other := uuid.NewString()
	titleIn(filepath.Join(filepath.Dir(r.transcriptOf(row)), other+".jsonl"), row.Cwd, "another one")
	r.setProcess(row, map[string]string{"sessionId": other, "name": "another one", "nameSource": "user"})
	r.look()
	r.reconcile()
	r.killed(row.ID)
	resumed := r.resumed(row.ID)
	if resumed.Label != "mine" || r.startedAs(resumed) != "" {
		t.Errorf("label %q, started as %q", resumed.Label, r.startedAs(resumed))
	}
}

func TestAPastConversationKeepsItsName(t *testing.T) {
	for what, c := range map[string]struct{ label, want string }{
		"without a label": {"", ""},
		"with one":        {"asked for", "asked for"},
	} {
		t.Run(what, func(t *testing.T) {
			r := newRig(t)
			row := r.talking("plain-claude", "")
			r.renameThere(row, "as it was")
			r.killed(row.ID)
			if err := r.Delete(ctx, row.ID); err != nil {
				t.Fatal(err)
			}
			req := r.request("plain-claude")
			req.Label = c.label
			result, err := r.ResumeConversation(ctx, row.ConversationID, req, store.PermissionAsk)
			if err != nil {
				t.Fatal(err)
			}
			taken := result.Session
			if got := r.startedAs(taken); got != c.want {
				t.Errorf("started as %q", got)
			}
			r.started(2)
			r.look()
			want := c.label
			if want == "" {
				want = "as it was"
			}
			r.wantLabel(taken, want)
			if got := r.agentCalls(taken); got != want {
				t.Errorf("Claude calls it %q", got)
			}
		})
	}
}

func TestDeletingASessionDropsWhatWaitsForIt(t *testing.T) {
	r := newRig(t)
	row := r.talking("plain-claude", "first")
	r.look()
	r.killed(row.ID)
	if _, err := r.SetLabel(ctx, row.ID, "second"); err != nil {
		t.Fatal(err)
	}
	if !r.waits(row) {
		t.Fatal("nothing waits")
	}
	if err := r.Delete(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	if r.waits(row) {
		t.Error("still there")
	}
}
