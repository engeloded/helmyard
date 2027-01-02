package supervisor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
)

func TestContextLimitIsAskedOnceForABuildAModelAndItsSettings(t *testing.T) {
	kept := filepath.Join(t.TempDir(), "context-limits.json")
	const answers = `read -r a; read -r b; echo asked >> "$HOME/asked"
echo '{"type":"control_response","response":{"request_id":"context","response":{"maxTokens":200000,"isAutoCompactEnabled":false}}}'; cat > /dev/null
`
	r, id := asked(t, answers)
	r.WithContextLimits(kept)
	sup, program := r.Supervisor, r.agents["plain-claude"].Command[0]
	limit := func(model string, want int64, times int) {
		t.Helper()
		got, err := sup.ContextLimit(ctx, id, model, harness.WindowUsual)
		if log, _ := os.ReadFile(filepath.Join(r.dir, "asked")); err != nil || got.Limit != want || strings.Count(string(log), "asked") != times {
			t.Fatalf("%+v, %v, asked %q", got, err, log)
		}
	}
	for range 10 {
		limit("claude-haiku-4-5", 200_000, 1)
	}
	limit("claude-other", 200_000, 2)

	sup.limits = contextLimits{path: kept} // the daemon starts again
	limit("claude-haiku-4-5", 200_000, 2)

	settings := filepath.Join(os.Getenv("HOME"), ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{`{"model":"opus"}`, `{"autoCompactWindow":100000}`} { // the first has no part in it
		if err := os.WriteFile(settings, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		limit("claude-haiku-4-5", 200_000, 2+i)
	}

	// Another build is asked again. One that fails is asked once an hour, and by the next daemon.
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho asked >> \"$HOME/asked\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		limit("claude-haiku-4-5", 0, 4)
	}
	for key, at := range sup.limits.failed {
		sup.limits.failed[key] = at.Add(-limitAskedAgain)
	}
	for range 2 {
		limit("claude-haiku-4-5", 0, 5)
	}
	sup.limits = contextLimits{path: kept}
	limit("claude-haiku-4-5", 0, 6)

	// That Claude itself does not know the model is an answer, and kept.
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"+strings.Replace(answers, `"isAuto`, `"autocompactSource":"unknown-model","isAuto`, 1)), 0o700); err != nil {
		t.Fatal(err)
	}
	limit("claude-haiku-4-5", 0, 7)
	sup.limits = contextLimits{path: kept}
	limit("claude-haiku-4-5", 0, 7)
	if raw, _ := os.ReadFile(kept); strings.Count(string(raw), `"agent"`) != 1 {
		t.Errorf("limits of builds that are gone: %s", raw)
	}
}

// A model id can stand for two windows. A wrong limit is worse than none.
func TestContextLimitOfAModelWithTwoWindows(t *testing.T) {
	r, id := asked(t, `size=200000; case "$*" in *"[1m]"*) size=1000000;; esac; read -r a; read -r b
echo '{"type":"control_response","response":{"request_id":"context","response":{"maxTokens":'$size',"autoCompactThreshold":'$((size-33000))',"autoWindowAhead":'$size',"isAutoCompactEnabled":true}}}'; cat > /dev/null
`)
	for window, want := range map[harness.Window]harness.ContextLimit{
		harness.WindowUsual: {Limit: 167_000, Compacts: true}, harness.WindowLarger: {Limit: 967_000, Compacts: true}, "": {},
	} {
		if got, err := r.ContextLimit(ctx, id, "claude-sonnet-4-6", window); err != nil || got != want {
			t.Errorf("%q: %+v, %v", window, got, err)
		}
	}
}

func TestOneAskForALimitHoldsUpNoOther(t *testing.T) {
	var l contextLimits
	slow, started := make(chan struct{}), make(chan struct{})
	first := make(chan int64, 2)
	asks := 0
	get := func() {
		first <- l.get("claude", "build", "slow", "", func() (harness.ContextLimit, error) {
			asks++
			close(started) // a second ask would panic
			<-slow
			return harness.ContextLimit{Limit: 1}, nil
		}).Limit
	}
	go get()
	<-started
	go get() // it waits for the same answer
	other := make(chan int64, 1)
	go func() {
		other <- l.get("codex", "build", "quick", "", func() (harness.ContextLimit, error) { return harness.ContextLimit{Limit: 2}, nil }).Limit
	}()
	select {
	case got := <-other:
		if got != 2 {
			t.Errorf("the other: %d", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("the other waits")
	}
	close(slow)
	if a, b := <-first, <-first; a != 1 || b != 1 || asks != 1 {
		t.Errorf("%d and %d after %d asks", a, b, asks)
	}
}
