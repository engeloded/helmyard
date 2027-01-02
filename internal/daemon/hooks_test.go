package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/supervisor"
)

// buildProgram builds the app into the rig.
func buildProgram(t *testing.T, r *rig, goEnv []string) string {
	t.Helper()
	program := filepath.Join(r.dir, "sessionbay")
	build := exec.Command("go", "build", "-p", "4", "-o", program, "github.com/engeloded/sessionbay/cmd/sessionbay")
	build.Env = goEnv
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	return program
}

// installedHooks builds the app, installs its hooks into a settings file of the rig and
// returns what an agent would run for each event.
func installedHooks(t *testing.T, r *rig, goEnv []string) map[string]string {
	t.Helper()
	program := buildProgram(t, r, goEnv)
	file := hooks.File{Harness: store.HarnessClaude, Path: filepath.Join(r.dir, "settings.json")}
	_, err := hooks.Install(file, program, false)
	r.check(err)
	raw, err := os.ReadFile(file.Path)
	r.check(err)
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string }
		}
	}
	r.check(json.Unmarshal(raw, &settings))
	out := map[string]string{}
	for event, entries := range settings.Hooks {
		out[event] = entries[0].Hooks[0].Command
	}
	return out
}

// The hook command that the installer writes, given what Claude sends, makes one wait appear
// and go; a restarted daemon has it under the same key and alerts no second time.
func TestTheHooksMakeAWaitAppearAndGo(t *testing.T) {
	goEnv := os.Environ() // before the rig moves the home, where Go keeps its caches
	r := newRig(t)
	commands := installedHooks(t, r, goEnv)
	d, stop := r.serve()
	spec, err := r.opts.Config.Resolve(context.Background(), "wrapped")
	r.check(err)
	row, err := d.Supervisor().Launch(context.Background(), supervisor.LaunchRequest{
		Agent: spec, Cwd: filepath.Join(r.dir, "work"), Prompt: "hello", Label: "mine",
	})
	r.check(err)
	r.waitFor("the agent", func() bool { return len(r.starts()) == 1 })
	conversation := r.starts()[0].Conversation
	transcript := filepath.Join(r.dir, ".claude", "projects", "p", conversation+".jsonl")
	say := func(kind, block string) {
		f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0)
		r.check(err)
		_, err = fmt.Fprintf(f, `{"type":%q,"timestamp":%q,"message":{"content":[%s]}}`+"\n", kind, time.Now().UTC().Format(time.RFC3339Nano), block)
		r.check(err)
		r.check(f.Close())
	}
	hook := func(event string, more map[string]any) {
		payload := map[string]any{"session_id": conversation, "cwd": row.Cwd, "transcript_path": transcript, "hook_event_name": event}
		for k, v := range more {
			payload[k] = v
		}
		raw, err := json.Marshal(payload)
		r.check(err)
		cmd := exec.Command("sh", "-c", commands[event])
		cmd.Env = []string{"HOME=" + r.dir, "SESSIONBAY_DATA_DIR=" + r.opts.DataDir, "SESSIONBAY_SESSION_ID=" + row.ID}
		cmd.Stdin = strings.NewReader(string(raw))
		if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
			t.Fatalf("hook: %v %q", err, out)
		}
	}

	say("assistant", `{"type":"tool_use","id":"toolu_1","name":"AskUserQuestion"}`)
	hook("PreToolUse", map[string]any{"tool_name": "AskUserQuestion", "tool_use_id": "toolu_1",
		"tool_input": map[string]any{"questions": []any{map[string]any{"question": "Merge now?"}}}})
	r.waitFor("the wait", func() bool { return len(d.Waits()) == 1 })
	r.waitFor("the bell", func() bool { return len(d.Bell().Recent(0)) == 1 })
	wait := d.Waits()[0]
	if wait.Asks != marker.Question || wait.LedgerID != row.ID || wait.Name != "mine" || wait.Prompt != "Merge now?" || wait.Outside {
		t.Fatalf("wait = %+v", wait)
	}
	// Claude's permission notice follows; it is the same wait.
	hook("Notification", map[string]any{"notification_type": "permission_prompt", "message": "Claude needs your permission"})

	stop()
	d, _ = r.serve()
	if got := d.Waits(); len(got) != 1 || got[0].Key != wait.Key || !got[0].Since.Equal(wait.Since) {
		t.Fatalf("after a restart: %+v", got)
	}
	time.Sleep(2 * watchEvery)
	if bells := d.Bell().Recent(0); len(bells) != 1 {
		t.Fatalf("alerts after a restart: %+v", bells)
	}

	say("user", `{"type":"tool_result","tool_use_id":"toolu_1"}`)
	r.waitFor("the answer", func() bool { return len(d.Waits()) == 0 })

	// The end of the turn shows at once. Claude's notice a minute later is of the same one.
	hook("Stop", nil)
	r.waitFor("the end of the turn", func() bool { return len(d.Waits()) == 1 })
	end := d.Waits()[0]
	if end.Asks != marker.Message || end.LedgerID != row.ID {
		t.Fatalf("end = %+v", end)
	}
	hook("Notification", map[string]any{"notification_type": "idle_prompt", "message": "Claude is waiting for your input"})
	time.Sleep(2 * watchEvery)
	if got := d.Waits(); len(got) != 1 || got[0].Key != end.Key || got[0].TurnKey != end.TurnKey || !got[0].Since.Equal(end.Since) {
		t.Fatalf("after the notice: %+v, before %+v", got, end)
	}
	if bells := d.Bell().Recent(0); len(bells) != 1 {
		t.Fatalf("alerts: %+v", bells)
	}
}
