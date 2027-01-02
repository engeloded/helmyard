package chat

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

const (
	claudeWaits  = `{"type":"system","subtype":"informational","pluginRow":{"plugin":"cc-plugin-plan","name":"state:kept","data":{"key":"isWaiting","value":true}}}`
	claudeBegins = `{"type":"user","message":{"role":"user","content":"Start the plan"}}`
)

func besideOf(t *testing.T, files *SideFiles, file File) SideFile {
	t.Helper()
	got, err := files.Read(file)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestSideFileOfClaude(t *testing.T) {
	talk, files := newPlanTalk(t), &SideFiles{}
	if got := besideOf(t, files, talk.file); got != (SideFile{}) {
		t.Fatalf("without a file: %+v", got)
	}
	if err := os.Mkdir(talk.plan("c1-drafts"), 0o700); err != nil {
		t.Fatal(err)
	}
	talk.write("c1-drafts/plan-for-review.md", "\n# Plan: refunds\n\n1. Pay once\n")
	talk.says(claudeWaits)
	first := besideOf(t, files, talk.file)
	if first.Title != "Plan: refunds" || first.Name != "plan-for-review.md" || !first.Plan || !first.Waiting || !first.Markdown || !strings.Contains(first.Text, "Pay once") {
		t.Fatalf("the plan: %+v", first)
	}
	talk.says(`{"type":"user","message":{"role":"user","content":"On the plan: Start the plan later"}}`)
	talk.write("c1-drafts/plan-for-review.md", "# Plan: refunds\n\n1. Pay twice\n")
	if got := besideOf(t, files, talk.file); !got.Waiting || got.Version == first.Version {
		t.Errorf("after a comment: %+v", got)
	}
	talk.says(claudeBegins)
	if got := besideOf(t, files, talk.file); got.Waiting || got.Text == "" {
		t.Errorf("once it began: %+v", got)
	}
	talk.says(claudeWaits)
	if got := besideOf(t, files, talk.file); !got.Waiting {
		t.Errorf("the next plan: %+v", got)
	}
}

func TestSideFileStaysInTheFolder(t *testing.T) {
	const name = "c1-drafts/plan-for-review.md"
	for what, prepare := range map[string]func(planTalk) error{
		"a link out": func(p planTalk) error {
			p.write("other.md", "# Another plan")
			return errors.Join(os.Mkdir(p.plan("c1-drafts"), 0o700), os.Symlink(p.plan("other.md"), p.plan(name)))
		},
		"the folder is a link": func(p planTalk) error {
			if err := os.Mkdir(p.plan("c2-drafts"), 0o700); err != nil {
				return err
			}
			p.write("c2-drafts/plan-for-review.md", "# Another plan")
			return os.Symlink(p.plan("c2-drafts"), p.plan("c1-drafts"))
		},
		"a pipe": func(p planTalk) error {
			return errors.Join(os.Mkdir(p.plan("c1-drafts"), 0o700), syscall.Mkfifo(p.plan(name), 0o600))
		},
		"too long": func(p planTalk) error {
			err := os.Mkdir(p.plan("c1-drafts"), 0o700)
			p.write(name, "# Plan\n"+strings.Repeat("x", maxPlanFile))
			return err
		},
		"no text": func(p planTalk) error {
			err := os.Mkdir(p.plan("c1-drafts"), 0o700)
			p.write(name, "# Plan\x00\n")
			return err
		},
	} {
		t.Run(what, func(t *testing.T) {
			talk := newPlanTalk(t)
			if err := prepare(talk); err != nil {
				t.Fatal(err)
			}
			if got := besideOf(t, &SideFiles{}, talk.file); got != (SideFile{}) {
				t.Errorf("read: %+v", got)
			}
		})
	}
}

// codexSide is a conversation of a Codex that works in cwd.
type codexSide struct {
	planTalk
	cwd string
}

func newCodexSide(t *testing.T) codexSide {
	t.Helper()
	talk := codexSide{planTalk{t, t.TempDir(), File{}}, t.TempDir()}
	talk.file = File{ID: "c1", Path: filepath.Join(talk.home, "rollout-c1.jsonl"), Format: runtime.TranscriptFormatCodex}
	if err := os.WriteFile(talk.file.Path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	talk.line("turn_context", map[string]any{"cwd": talk.cwd})
	return talk
}

func (c codexSide) line(kind string, payload map[string]any) {
	c.t.Helper()
	raw, err := json.Marshal(map[string]any{"timestamp": time.Now().UTC().Format(time.RFC3339Nano), "type": kind, "payload": payload})
	if err != nil {
		c.t.Fatal(err)
	}
	c.says(string(raw))
}

func (c codexSide) item(item map[string]any) {
	c.t.Helper()
	c.line("event_msg", map[string]any{"type": "item_completed", "item": item})
}

func (c codexSide) opens(path string) {
	c.t.Helper()
	c.item(map[string]any{"type": "McpToolCall", "server": "codex_tui", "tool": "open_in_codex", "status": "completed", "arguments": map[string]any{"target": map[string]any{"type": "file", "path": path}}})
}

func (c codexSide) user(text string) {
	c.t.Helper()
	c.item(map[string]any{"type": "UserMessage", "content": []any{map[string]any{"type": "text", "text": text}}})
}

func (c codexSide) has(name, text string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.cwd, name), []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func TestSideFileOfCodex(t *testing.T) {
	talk, files := newCodexSide(t), &SideFiles{}
	talk.has("PLAN.md", "- [ ] Pay once\n")
	talk.has("notes.txt", "a note\n")
	talk.user("Write a plan")
	if got := besideOf(t, files, talk.file); got != (SideFile{}) {
		t.Fatalf("before it opened one: %+v", got)
	}
	talk.opens("PLAN.md")
	if got := besideOf(t, files, talk.file); got.Title != "PLAN.md" || !got.Plan || !got.Waiting || !got.Markdown || got.Text != "- [ ] Pay once\n" {
		t.Errorf("the plan: %+v", got)
	}
	talk.user(OnPlan + "pay twice")
	if got := besideOf(t, files, talk.file); !got.Waiting {
		t.Errorf("after a comment: %+v", got)
	}
	talk.user(StartPlan)
	if got := besideOf(t, files, talk.file); got.Waiting || !got.Plan {
		t.Errorf("once it began: %+v", got)
	}
	talk.opens(filepath.Join(talk.cwd, "notes.txt"))
	if got := besideOf(t, files, talk.file); got.Name != "notes.txt" || got.Plan || got.Waiting || got.Markdown {
		t.Errorf("another file: %+v", got)
	}
	talk.opens("../" + filepath.Base(talk.home) + "/rollout-c1.jsonl")
	if got := besideOf(t, files, talk.file); got != (SideFile{}) {
		t.Errorf("outside its folder: %+v", got)
	}
	if again := besideOf(t, &SideFiles{}, talk.file); again != (SideFile{}) {
		t.Errorf("read anew: %+v", again)
	}
}

// What the changes of a folder only name is not shown here either, by none of its names.
func TestSideFileIsNoSecret(t *testing.T) {
	talk, files := newCodexSide(t), &SideFiles{}
	if err := os.Mkdir(filepath.Join(talk.cwd, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".env", "credentials.json", ".aws/config"} {
		talk.has(name, "KEY=1\n")
		talk.opens(name)
		if got := besideOf(t, files, talk.file); got != (SideFile{}) {
			t.Errorf("%s: %+v", name, got)
		}
		talk.opens(filepath.Join(talk.cwd, name))
		if got := besideOf(t, files, talk.file); got != (SideFile{}) {
			t.Errorf("%s by its whole path: %+v", name, got)
		}
	}
	if err := os.Symlink(".env", filepath.Join(talk.cwd, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	talk.opens("notes.txt")
	if got := besideOf(t, files, talk.file); got != (SideFile{}) {
		t.Errorf("a link to one: %+v", got)
	}
}

// Codex opens a file again whenever it likes. One that the user has answered waits no more, until
// it says something else.
func TestStartedPlanOpenedAgain(t *testing.T) {
	talk, files := newCodexSide(t), &SideFiles{}
	written := func(name string, at time.Time) {
		t.Helper()
		talk.has(name, "- [ ] "+at.String())
		if err := os.Chtimes(filepath.Join(talk.cwd, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	waits := func(what string, want bool) {
		t.Helper()
		for _, known := range []*SideFiles{files, {}} {
			if got := besideOf(t, known, talk.file); !got.Plan || got.Waiting != want {
				t.Errorf("%s: plan %v, waiting %v", what, got.Plan, got.Waiting)
			}
		}
	}
	written("PLAN.md", time.Now().Add(-time.Minute))
	written("plan-2.md", time.Now().Add(-time.Minute))
	talk.opens("PLAN.md")
	waits("opened", true)
	talk.opens("PLAN.md")
	waits("opened twice", true)
	talk.user(OnPlan + "pay twice")
	talk.opens("PLAN.md")
	waits("after a comment", true)
	talk.user(StartPlan)
	talk.opens("PLAN.md")
	waits("begun", false)
	talk.opens(filepath.Join(talk.cwd, "PLAN.md"))
	waits("begun, by its whole path", false)
	talk.opens("plan-2.md")
	waits("another plan", true)
	talk.opens("PLAN.md")
	waits("begun, after another", false)
	written("PLAN.md", time.Now().Add(time.Minute))
	waits("another text", true)
}

func TestPlanName(t *testing.T) {
	for name, want := range map[string]bool{
		"PLAN.md": true, "plan.md": true, "my-plan.md": true, "plan_v2.md": true, "plan2.txt": true, "Plan for refunds.md": true, "PlanForRefunds.md": true, "RefundPlan.md": true,
		"explanation.md": false, "EXPLANATION.md": false, "planet.md": false, "Planning.md": false, "floorplan.md": false, "notes.md": false,
	} {
		if got := planName.MatchString(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The first look at a long conversation takes a while. No other one waits for it.
func TestSideFilesReadSideBySide(t *testing.T) {
	first, second, files := newCodexSide(t), newCodexSide(t), &SideFiles{}
	second.has("PLAN.md", "# Pay once\n")
	second.opens("PLAN.md")
	besideOf(t, files, first.file)
	for _, at := range files.besides.seen {
		at.Lock()
		defer at.Unlock()
	}
	read := make(chan SideFile, 1)
	go func() {
		got, _ := files.Read(second.file)
		read <- got
	}()
	select {
	case got := <-read:
		if got.Title != "Pay once" {
			t.Errorf("read %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for another conversation")
	}
}

// A line that is only half there is read once it is whole, also when it is longer than a chunk.
func TestLinesFrom(t *testing.T) {
	long := strings.Repeat("x", searchChunk+5) + "\n"
	text := "a\n" + long + "b\nhalf"
	var got []string
	next := func(line []byte) { got = append(got, string(line)) }
	end, err := linesFrom(strings.NewReader(text), 0, int64(len(text)), next)
	if err != nil || end != int64(len(text)-len("half")) || len(got) != 3 || got[1] != long || got[2] != "b\n" {
		t.Fatalf("%d lines up to %d, %v", len(got), end, err)
	}
	text, got = text+" now\n", nil
	if end, err = linesFrom(strings.NewReader(text), end, int64(len(text)), next); err != nil || end != int64(len(text)) || len(got) != 1 || got[0] != "half now\n" {
		t.Errorf("then %q up to %d, %v", got, end, err)
	}
}
