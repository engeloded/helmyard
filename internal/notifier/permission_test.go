package notifier

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/watcher"
)

func TestCodexAutomaticReviewDoesNotPublishAWaitOrAlert(t *testing.T) {
	const head = "{\"type\":\"session_meta\",\"payload\":{\"source\":\"cli\"}}\n"
	r := newRig(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "thread.jsonl")
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	options := marker.Options{DataDir: dir, SessionID: "row", Now: func() time.Time { return r.now }}
	report := func() {
		t.Helper()
		raw := fmt.Appendf(nil, `{"session_id":"conv","transcript_path":%q,"hook_event_name":"PermissionRequest","tool_name":"Bash"}`, path)
		if err := marker.Report(store.HarnessCodex, raw, options); err != nil {
			t.Fatal(err)
		}
	}
	shown := harness.HeldUnknown
	w := watcher.New(watcher.Config{Markers: marker.Dir(dir), Now: options.Now, Screen: func(string, string) harness.Held { return shown }})
	publish := func() []Wait {
		t.Helper()
		snap := w.Refresh([]watcher.Session{{ID: "row", Conversation: "conv", RunStarted: t0}})
		return r.see(0, snap.Asks...)
	}

	write(head)
	report()
	if got := publish(); len(got) != 0 {
		t.Fatalf("a new, unconfirmed marker was published: %+v", got)
	}
	r.want(0, "before automatic review resolves")

	r.now = t0.Add(2 * time.Second)
	write(head + "{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call_output\"}}\n")
	if got := publish(); len(got) != 0 {
		t.Fatalf("a resolved marker was published: %+v", got)
	}
	r.want(0, "after automatic review resolves")

	report()
	shown = harness.HeldTaken
	if got := publish(); len(got) != 1 || got[0].Asks != marker.Dialog {
		t.Fatalf("an interactive approval did not publish: %+v", got)
	}
	r.want(1, "an interactive approval")
}
