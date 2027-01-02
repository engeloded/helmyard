package chat

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// logged is a Codex terminal log beside the conversations of its process.
type logged struct {
	t     *testing.T
	dir   string
	clock time.Time
	file  File
}

func newLogged(t *testing.T) *logged {
	l := &logged{t: t, dir: t.TempDir(), clock: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l.write("a.1.log", "2026-01-01T12:00:00.000000Z DEBUG connected app-server platform has_platform_os=true\n")
	l.file = File{ID: "c1", Path: l.rollout("c1", "task_started"), Format: runtime.TranscriptFormatCodex, Live: l.live("a.1.log")}
	return l
}

func (l *logged) live(name string, others ...string) *LiveLog {
	l.t.Helper()
	info, err := os.Stat(filepath.Join(l.dir, name))
	if err != nil {
		l.t.Fatal(err)
	}
	return &LiveLog{Name: name, Path: filepath.Join(l.dir, name), Inode: info.Sys().(*syscall.Stat_t).Ino, Others: others}
}

func (l *logged) write(name, text string) string {
	l.t.Helper()
	path := filepath.Join(l.dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		l.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		l.t.Fatal(err)
	}
	return path
}

func (l *logged) stamp() string {
	l.clock = l.clock.Add(100 * time.Millisecond)
	return l.clock.Format("2006-01-02T15:04:05.000000Z")
}

func (l *logged) rollout(id string, events ...string) string {
	path := filepath.Join(l.dir, id+".jsonl")
	for _, e := range events {
		l.write(id+".jsonl", `{"timestamp":"`+l.stamp()+`","type":"event_msg","payload":{"type":"`+e+`"}}`+"\n")
	}
	return path
}

// says writes pieces as Codex quotes them.
func (l *logged) says(pieces ...string) {
	for _, p := range pieces {
		l.write("a.1.log", l.stamp()+` TRACE push_delta: "`+p+`"`+"\n")
	}
}

func (l *logged) ends() {
	l.write("a.1.log", l.stamp()+" DEBUG ConsolidateAgentMessage: replacing cells [3..28] with AgentMarkdownCell\n")
}

func (l *logged) shown(d *Drafts) string {
	l.t.Helper()
	if err := d.Follow("s1", l.file, l.clock); err != nil {
		l.t.Fatal(err)
	}
	if got := d.Of("s1", "c1", l.clock); got != nil {
		return got.Text
	}
	return ""
}

func (l *logged) want(d *Drafts, want string) {
	l.t.Helper()
	if got := l.shown(d); got != want {
		l.t.Errorf("shown %q, want %q", got, want)
	}
}

func TestFollowGrowsLineByLine(t *testing.T) {
	l, d := newLogged(t), &Drafts{}
	l.want(d, "")
	l.says("One", " line")
	l.want(d, "") // Claude reports whole lines too, so half of a word or a mark never shows
	l.says(`\n\nTw`, "o")
	l.want(d, "One line")
	id := d.Of("s1", "c1", l.clock).ID
	l.says(`\n\"q\" \\ \t\u{200d}\u{1f3fd} שלום\n`)
	l.want(d, "One line\n\nTwo\n\"q\" \\ \t\u200d\U0001F3FD שלום")
	l.says("end")
	l.ends()
	l.want(d, "One line\n\nTwo\n\"q\" \\ \t\u200d\U0001F3FD שלום\nend")
	if got := d.Of("s1", "c1", l.clock); got.ID != id || !got.At.Before(l.clock) {
		t.Errorf("another message: %+v", got)
	}
	l.says(`Next\n`)
	l.want(d, "Next")
	if d.Of("s1", "c1", l.clock).ID == id {
		t.Error("the next message has the same name")
	}
}

func TestFollowFromTheMiddle(t *testing.T) {
	l := newLogged(t)
	l.says("Before")
	l.ends()
	l.says(`Now\n`, "half")
	l.want(&Drafts{}, "Now") // a page that opens later

	l.ends()
	l.clock = l.clock.Add(time.Minute)
	l.want(&Drafts{}, "") // the conversation has it long since
}

func TestFollowShowsNothingOfWhatItDoesNotKnow(t *testing.T) {
	for name, do := range map[string]func(*logged, *Drafts){
		"an escape":    func(l *logged, _ *Drafts) { l.says(`\x41\n`) },
		"no quote":     func(l *logged, _ *Drafts) { l.write("a.1.log", l.stamp()+" TRACE push_delta: One\n") },
		"another form": func(l *logged, _ *Drafts) { l.write("a.1.log", l.stamp()+` TRACE push_delta(id=1): "One\n"`+"\n") },
		"a quote of a log": func(l *logged, _ *Drafts) {
			l.write("a.1.log", `2025-01-01T00:00:00.000000Z TRACE push_delta: "One\n"`+"\n")
		},
		"another entry":      func(l *logged, _ *Drafts) { l.write("a.1.log", l.stamp()+` DEBUG prompt: "secret"`+"\nsecret\n") },
		"half an entry":      func(l *logged, _ *Drafts) { l.write("a.1.log", l.stamp()+` TRACE push_delta: "One\n`) },
		"another file there": func(l *logged, _ *Drafts) { l.says(`One\n`); l.file.Live.Inode++ },
		"a file that goes on from another": func(l *logged, _ *Drafts) {
			l.write("a.2.log", l.stamp()+` TRACE push_delta: "One\n"`+"\n")
			l.file.Live = l.live("a.2.log")
		},
		"a turn that is over": func(l *logged, _ *Drafts) { l.rollout("c1", "task_complete"); l.says(`One\n`) },
		"another one runs too": func(l *logged, _ *Drafts) {
			l.file.Live.Others = []string{l.rollout("c2", "task_started")}
			l.says(`One\n`)
		},
		"another one just ran": func(l *logged, _ *Drafts) {
			l.says(`One\n`)
			l.file.Live.Others = []string{l.rollout("c2", "task_started", "task_complete")}
		},
		"another one says nothing": func(l *logged, _ *Drafts) {
			l.file.Live.Others = []string{l.write("c3.jsonl", "{}\n")}
			l.says(`One\n`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			l, d := newLogged(t), &Drafts{}
			l.want(d, "")
			do(l, d)
			if err := d.Follow("s1", l.file, l.clock); err != nil && strings.Contains(err.Error(), "One") {
				t.Errorf("the error quotes the log: %v", err)
			}
			if got := d.Of("s1", "c1", l.clock); got != nil {
				t.Errorf("shown %q", got.Text)
			}
		})
	}
	l, d := newLogged(t), &Drafts{}
	l.file.Live.Others = []string{l.rollout("c2", "task_started", "task_complete")}
	l.says(`One\n`)
	l.want(d, "One") // the other conversation is over
	l.says(`\q\n`)
	l.want(d, "One") // it stays, and nothing is added
	l.says(`Two\n`)
	l.want(d, "One")
	l.ends()
	l.says(`Three\n`)
	l.want(d, "Three")
}

func TestFollowReadsOnlySoMuch(t *testing.T) {
	l, d := newLogged(t), &Drafts{}
	l.says(`Start\n`)
	l.want(d, "Start")
	l.write("a.1.log", l.stamp()+" DEBUG x\n"+strings.Repeat("y\n", maxLogRead/2))
	l.says(`Later\n`)
	l.want(d, "Start") // something was passed over
	l.ends()
	l.says(`Fresh\n`)
	l.want(d, "Fresh")
	for range 3 {
		l.says(strings.Repeat("ä", maxMessage) + `\n`)
	}
	if got := l.shown(d); len(got) > maxMessage {
		t.Errorf("holds %d bytes", len(got))
	}
	for id := range maxDrafts + 5 {
		if err := d.Follow(string(rune('A'+id)), l.file, l.clock); err != nil {
			t.Fatal(err)
		}
	}
	if len(d.logs) > maxDrafts || len(d.held) > maxDrafts {
		t.Errorf("follows %d, holds %d", len(d.logs), len(d.held))
	}
}

// The text is only missing, and the reason is said once, however often somebody looks.
func TestFollowSaysAProblemOnce(t *testing.T) {
	for name, breaks := range map[string]func(*logged){
		"it was not found":   func(l *logged) { l.file.Live, l.file.LiveProblem = nil, errors.New("too many processes") },
		"it is gone":         func(l *logged) { l.file.Live.Path += ".gone" },
		"it is another file": func(l *logged) { l.file.Live.Inode++ },
		"it is a directory":  func(l *logged) { l.file.Live = l.live(".") },
		"it is a FIFO": func(l *logged) {
			if err := syscall.Mkfifo(filepath.Join(l.dir, "f.1.log"), 0o600); err != nil {
				l.t.Fatal(err)
			}
			l.file.Live = l.live("f.1.log")
		},
	} {
		t.Run(name, func(t *testing.T) {
			l, d := newLogged(t), &Drafts{}
			l.says(`One\n`)
			l.want(d, "One")
			good := l.file
			live := *good.Live
			good.Live = &live
			breaks(l)
			if err := d.Follow("s1", l.file, l.clock); err == nil {
				t.Error("nobody hears of it")
			}
			for range 3 {
				l.want(d, "One") // it stays, and says nothing more
			}
			l.file = good
			l.says(`Two\n`)
			l.want(d, "One") // nobody knows what is between
			l.ends()
			l.says(`Three\n`)
			l.want(d, "Three")
		})
	}
}

func TestFollowGoesOnInARotatedFile(t *testing.T) {
	l, d := newLogged(t), &Drafts{}
	l.says(`One\n`)
	l.want(d, "One")
	l.write("a.2.log", l.stamp()+` TRACE push_delta: "Two\n"`+"\n")
	l.file.Live = l.live("a.2.log")
	l.want(d, "One")
	l.write("a.2.log", l.stamp()+" DEBUG ConsolidateAgentMessage: x\n"+l.stamp()+` TRACE push_delta: "Three\n"`+"\n")
	l.want(d, "Three")
	// The agent was started again.
	l.write("b.1.log", l.stamp()+` TRACE push_delta: "Four\n"`+"\n")
	l.file.Live = l.live("b.1.log")
	l.want(d, "Four")
}

func TestFollowForTwoViewers(t *testing.T) {
	l, d := newLogged(t), &Drafts{}
	var all sync.WaitGroup
	for n := range 40 {
		l.says(`line\n`)
		now := l.clock
		for range 2 {
			all.Go(func() {
				if err := d.Follow("s1", l.file, now); err != nil {
					t.Error(err)
				}
			})
		}
		if n%4 == 0 {
			all.Wait()
		}
	}
	all.Wait()
	l.want(d, strings.TrimSpace(strings.Repeat("line\n", 40)))
}

// Codex logs the words before a plan and the plan as one text.
func TestFollowLeavesAPlanToItsCard(t *testing.T) {
	l, d := newLogged(t), &Drafts{}
	l.write("c1.jsonl", `{"timestamp":"`+l.stamp()+`","type":"event_msg","payload":{"type":"task_started","turn_id":"x","collaboration_mode_kind":"plan"}}`+"\n")
	l.says(`Here is the plan.\n\n1. Go\n`)
	l.want(d, "")
	l.ends()
	l.rollout("c1", "task_complete", "task_started")
	l.says(`Done\n`)
	l.want(d, "Done")
}

func TestLastCodexTurn(t *testing.T) {
	const at = `{"timestamp":"2026-01-01T12:00:00.5Z","type":"event_msg","payload":{"type":`
	quoted := `{"timestamp":"2026-01-01T12:00:09Z","type":"response_item","payload":{"type":"message","text":"\"type\":\"task_complete\""}}` + "\n"
	long := `{"timestamp":"2026-01-01T12:00:09Z","payload":{"text":"` + strings.Repeat("x", 3*turnReadStep) + "\"}}\n"
	ended := time.Date(2026, 1, 1, 12, 0, 0, 5e8, time.UTC)
	for name, c := range map[string]struct {
		text  string
		want  lastTurn
		known bool
	}{
		"runs":              {at + `"task_started"}}` + "\n" + quoted + long, lastTurn{began: ended}, true},
		"plans":             {at + `"task_started","collaboration_mode_kind":"plan"}}` + "\n" + long, lastTurn{plans: true, began: ended}, true},
		"ended":             {at + `"task_started"}}` + "\n" + at + `"task_complete","last_agent_message":"` + strings.Repeat("x", 1<<17) + `"}}` + "\n", lastTurn{ended: ended}, true},
		"stopped":           {at + `"turn_aborted"}}` + "\n" + quoted, lastTurn{ended: ended}, true},
		"nothing":           {quoted, lastTurn{}, false},
		"empty":             {"", lastTurn{}, false},
		"no time":           {`{"payload":{"type":"task_started"}}` + "\n", lastTurn{}, false},
		"between two steps": {strings.Repeat("y", 100) + "\n" + at + `"task_started"}}` + "\n" + strings.Repeat("z", turnReadStep-20), lastTurn{began: ended}, true},
	} {
		path := filepath.Join(t.TempDir(), "a.jsonl")
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, known := lastCodexTurn(path); got != c.want || known != c.known {
			t.Errorf("%s: %+v, %v", name, got, known)
		}
	}
	if _, known := lastCodexTurn(filepath.Join(t.TempDir(), "none")); known {
		t.Error("a file that is not there")
	}
}

func TestCodexTurn(t *testing.T) {
	const at = `{"timestamp":"2026-01-01T12:00:00.5Z","type":"event_msg","payload":{"type":`
	when := time.Date(2026, 1, 1, 12, 0, 0, 5e8, time.UTC)
	for name, c := range map[string]struct {
		text        string
		runs, known bool
		began       time.Time
	}{
		"started":      {at + `"task_started"}}` + "\n", true, true, when},
		"complete":     {at + `"task_started"}}` + "\n" + at + `"task_complete"}}` + "\n", false, true, time.Time{}},
		"aborted":      {at + `"turn_aborted"}}` + "\n", false, true, time.Time{}},
		"no turn":      {`{"type":"session_meta"}` + "\n", false, true, time.Time{}},
		"empty":        {"", false, true, time.Time{}},
		"no time":      {`{"payload":{"type":"task_started"}}` + "\n", false, false, time.Time{}},
		"out of reach": {at + `"task_started"}}` + "\n" + strings.Repeat("z", maxTurnRead+turnReadStep), false, false, time.Time{}},
	} {
		path := filepath.Join(t.TempDir(), "a.jsonl")
		if err := os.WriteFile(path, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		runs, began, known := CodexTurn(path)
		if runs != c.runs || known != c.known || !began.Equal(c.began) {
			t.Errorf("%s: %v %v %v", name, runs, began, known)
		}
	}
	if _, _, known := CodexTurn(filepath.Join(t.TempDir(), "none")); known {
		t.Error("a file that is not there")
	}
}

// An update of Codex can drop what this reads, and nobody would notice: Chat then shows complete
// messages. This looks into the Codex of this computer. When it fails, see what a session writes
// to ~/.codex/log/tui now, and change live_log.go.
func TestInstalledCodexStillLogsItsText(t *testing.T) {
	launcher, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("no Codex here")
	}
	launcher, err = filepath.EvalSymlinks(launcher)
	if err != nil {
		t.Fatal(err)
	}
	found, _ := filepath.Glob(filepath.Join(filepath.Dir(launcher), "../node_modules/@openai/codex-*/vendor/*/bin/codex"))
	found = append(found, launcher)
	for _, path := range found {
		program, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.HasPrefix(program, []byte("\x7fELF")) {
			for _, form := range []string{"push_delta", "ConsolidateAgentMessage: replacing cells"} {
				if !bytes.Contains(program, []byte(form)) {
					t.Errorf("%s does not write %q any more", path, form)
				}
			}
			return
		}
	}
	t.Skip("the program of Codex was not found")
}
