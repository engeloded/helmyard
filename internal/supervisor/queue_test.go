package supervisor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/letter"
	"github.com/engeloded/sessionbay/internal/store"
)

// boxWith is a message box with that text.
func boxWith(above, mark, text string) harness.Screen {
	rows := strings.Split(above+"────\n"+mark+" "+strings.ReplaceAll(text, "\n", "\n  ")+"\n────", "\n")
	top := strings.Count(above, "\n") + 1
	lines := strings.Split(text, "\n")
	return harness.Screen{Styled: strings.Join(rows, "\n"), CursorX: 2 + len(lines[len(lines)-1]), CursorY: top + len(lines) - 1}
}

// queueing is an agent that keeps a queue. Its keys do what those of the real one do.
type queueing struct {
	codex  bool
	queued []string
	box    string
	sent   []string // each message that the agent read
	path   string   // of Claude's conversation
	log    string
	// shell has a text with a "!" come back in shell mode, and adds has the box hold more than it.
	shell bool
	adds  string
	ran   []string
}

func (q *queueing) view() harness.Screen {
	if !q.codex {
		return boxWith("", "❯", q.box)
	}
	above := ""
	if len(q.queued) > 0 {
		above = "• Queued follow-up inputs\n"
		for _, m := range q.queued {
			rows := strings.Split(m, "\n")
			if len(rows) > 3 {
				rows = append(rows[:3:3], "…")
			}
			above += "  ↳ " + strings.Join(rows, "\n    ") + "\n"
		}
		above += "    shift+← edit last queued message\n\n"
	}
	if line, ok := strings.CutPrefix(q.box, "!"); ok && q.shell {
		return boxWith(above, "!", line)
	}
	return boxWith(above, "›", q.box)
}

func (q *queueing) record(operation, content string) {
	q.log += fmt.Sprintf(`{"type":"queue-operation","operation":%q,"timestamp":"2026-05-01T11:00:00Z","content":%q}`+"\n", operation, content)
}

func (q *queueing) add(text string) {
	q.queued = append(q.queued, text)
	q.record("enqueue", text)
}

func (q *queueing) read(all []string) {
	for _, m := range all {
		q.record("remove", m)
		q.sent = append(q.sent, m)
	}
	q.queued = nil
}

func (q *queueing) press(key string) error {
	switch key {
	case "Up":
		for _, m := range q.queued {
			q.record("popAll", m)
		}
		q.box, q.queued = strings.Join(q.queued, "\n"), nil
	case "S-Left":
		if last := len(q.queued) - 1; last >= 0 {
			q.box, q.queued = q.queued[last]+q.adds, q.queued[:last]
		}
	case "C-s":
		q.read(q.queued)
	case "Enter":
		if q.shell && strings.HasPrefix(q.box, "!") {
			q.ran, q.box = append(q.ran, q.box), ""
			break
		}
		q.sent, q.box = append(q.sent, q.box), ""
	case "C-u":
		q.box = ""
	case "Escape":
		q.log += claudeInterrupted
		if q.codex {
			q.box, q.queued = strings.Join(append(q.queued, strings.Fields(q.box)...), "\n"), nil
		} else {
			q.read(q.queued)
		}
	}
	return os.WriteFile(q.path, []byte(claudeWorking+q.log), 0o600)
}

// working is a session whose agent works, with those messages queued.
func working(t *testing.T, codex bool, queued ...string) (*talk, recipient, *queueing) {
	t.Helper()
	k := newTalk(t)
	shorten(t, map[*time.Duration]time.Duration{&queueRecordWait: 200 * time.Millisecond})
	agent := &queueing{codex: codex, path: k.path}
	for _, m := range queued {
		agent.add(m)
	}
	k.write(t, claudeWorking+agent.log)
	k.view = agent.view()
	k.onKey = func(key string) error {
		err := agent.press(key)
		k.view = agent.view()
		return err
	}
	k.onSubmit = func() error {
		agent.sent = append(agent.sent, strings.TrimSpace(k.submitted[len(k.submitted)-1]))
		k.view = agent.view()
		return nil
	}
	to, refusal, err := k.recipientOf(ctx, k.row.ID)
	if err != nil || refusal != "" {
		t.Fatal(refusal, err)
	}
	if codex {
		to.queue = harness.QueueOf(store.HarnessCodex)
	}
	return k, to, agent
}

func TestTakeBackQueued(t *testing.T) {
	long := "one\ntwo\nthree\nfour\nfive"
	photo := UserMessage{Text: "look", Photos: []string{"/p/a.png"}}
	for _, tc := range []struct {
		name    string
		codex   bool
		queued  []string
		known   []UserMessage
		want    []UserMessage
		refusal store.MessageRefusal
	}{
		{name: "nothing"},
		{name: "one", queued: []string{"a"}, want: []UserMessage{{Text: "a"}}},
		{name: "several, in their order", queued: []string{"a b", "c\nd"}, want: []UserMessage{{Text: "a b"}, {Text: "c\nd"}}},
		{name: "a photo that the page knows", queued: []string{"x", "[Image #1] look"}, known: []UserMessage{photo}, want: []UserMessage{{Text: "x"}, photo}},
		{name: "a photo that nobody knows", queued: []string{"[Image #1] look"}, refusal: store.RefusedQueue},
		{name: "codex: nothing", codex: true},
		{name: "codex: several, in their order", codex: true, queued: []string{"a b", "c"}, want: []UserMessage{{Text: "a b"}, {Text: "c"}}},
		{name: "codex: a long one that the page knows", codex: true, queued: []string{long, "c"}, known: []UserMessage{{Text: long}}, want: []UserMessage{{Text: long}, {Text: "c"}}},
		{name: "codex: two that start the same", codex: true, queued: []string{long + "\nA", long + "\nB"}, known: []UserMessage{{Text: long + "\nread long ago"}, {Text: long + "\nA"}, {Text: long + "\nB"}}, want: []UserMessage{{Text: long + "\nA"}, {Text: long + "\nB"}}},
		{name: "codex: a long one from elsewhere", codex: true, queued: []string{"a", long}, refusal: store.RefusedQueue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, to, agent := working(t, tc.codex, tc.queued...)
			got, refusal, err := k.emptyQueue(ctx, to, tc.known)
			if err != nil || refusal != tc.refusal || got.Left || !reflect.DeepEqual(got.Messages, tc.want) {
				t.Errorf("back = %+v %q, %v; want %+v %q", got, refusal, err, tc.want, tc.refusal)
			}
			if tc.refusal != "" {
				if len(k.keys) > 0 || len(agent.queued) != len(tc.queued) {
					t.Errorf("pressed %q", k.keys)
				}
				return
			}
			if len(agent.queued) > 0 || agent.box != "" || len(agent.sent) > 0 {
				t.Errorf("the agent has %+v", agent)
			}
		})
	}
}

// The agent can read its queue right before the key: Claude then puts an earlier message into
// its box, and Codex does nothing. Only a record tells that: without one the text stays where it is.
func TestTakeBackQueuedTooLate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		codex   bool
		earlier string // what the key brings
		record  string
		left    bool
	}{
		{"an earlier message", false, "earlier", claudeAbsorbed, false},
		{"the very message", false, "hello", claudeAbsorbed, false},
		{"codex", true, "", claudeAbsorbed, false},
		{"no record", false, "hello", "", true},
		{"no record, and an empty box", false, "", "", true},
		{"codex without a record", true, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, to, agent := working(t, tc.codex, "hello")
			k.onKey = func(key string) error {
				if key != "C-u" && key != "C-k" {
					agent.queued = nil
					agent.log += tc.record
					agent.box = tc.earlier
					key = ""
				}
				err := agent.press(key)
				k.view = agent.view()
				return err
			}
			got, refusal, err := k.emptyQueue(ctx, to, nil)
			box := ""
			if tc.left {
				box = tc.earlier
			}
			if err != nil || refusal != "" || len(got.Messages) > 0 || got.Left != tc.left || agent.box != box {
				t.Errorf("%+v %q %v, box %q", got, refusal, err, agent.box)
			}
		})
	}
}

// inUse is the time that a daemon gives the agent, before a test shortens it.
var inUse = queueRecordWait

// Claude writes down what it gave back a while after its box shows it, or never.
func TestTakenBackRecordIsLate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		looks  int // how many before the record is there, 0 for never
		queued string
		known  []UserMessage
		stop   bool
		want   Returned
	}{
		{"late", 15, "hello", nil, false, Returned{Messages: []UserMessage{{Text: "hello"}}}},
		{"never", 0, "hello", nil, false, Returned{Left: true}},
		{"late, before Stop", 15, "[Image #1] hello", nil, true, Returned{Left: true}},
		{"never, before Stop", 0, "[Image #1] hello", nil, true, Returned{Left: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, to, agent := working(t, false, tc.queued)
			if tc.looks > 0 { // a second and a half, as they are in use
				shorten(t, map[*time.Duration]time.Duration{&stopPoll: 100 * time.Millisecond, &queueRecordWait: inUse})
			}
			k.onKey = func(key string) error {
				if key == "Up" {
					agent.box, agent.queued = strings.Join(agent.queued, "\n"), nil
					key = ""
				}
				err := agent.press(key)
				k.view = agent.view()
				return err
			}
			looks := 0
			fromLine := to.queue.FromLine
			to.queue.FromLine = func(queued []harness.Queued, line []byte) []harness.Queued {
				if agent.box != "" && agent.queued == nil && !strings.Contains(agent.log, "popAll") {
					if looks++; looks == tc.looks {
						agent.record("popAll", tc.queued)
						if err := agent.press(""); err != nil {
							t.Error(err)
						}
					}
				}
				return fromLine(queued, line)
			}
			take := func() (Returned, error) {
				got, _, err := k.emptyQueue(ctx, to, tc.known)
				return got, err
			}
			if tc.stop {
				take = func() (Returned, error) { return k.stopQueued(ctx, to, tc.known) }
			}
			got, err := take()
			if err != nil || !reflect.DeepEqual(got, tc.want) || (agent.box != "") != got.Left {
				t.Errorf("%+v, %v; want %+v; box %q after %d looks", got, err, tc.want, agent.box, looks)
			}
		})
	}
}

// What cannot be kept stays in the queue, but an agent without one can be stopped.
func TestStopTurnThatCannotKeep(t *testing.T) {
	for _, queued := range [][]string{{"later"}, nil} {
		k, to, agent := working(t, false, queued...)
		got, err := k.StopAgent(ctx, to.row.ID, nil, false)
		want := StopResult{Outcome: StopDone}
		if queued != nil {
			want = stopRefused(store.RefusedUnkept)
		}
		if err != nil || !reflect.DeepEqual(got, want) || slices.Contains(k.keys, "Escape") != (queued == nil) || len(agent.queued) != len(queued) {
			t.Errorf("%q: %+v, %v; pressed %q", queued, got, err, k.keys)
		}
	}
}

func TestSendQueuedNow(t *testing.T) {
	long := "one\ntwo\nthree\nfour\nfive"
	for _, tc := range []struct {
		name   string
		codex  bool
		queued []string
		known  []UserMessage
		sent   []string
		want   QueueResult
	}{
		{name: "read already", want: QueueResult{Outcome: QueueDone}},
		{name: "several", queued: []string{"a", "b"}, sent: []string{"a", "b"}, want: QueueResult{Outcome: QueueDone}},
		{name: "codex: one that nobody knows whole", codex: true, queued: []string{long}, sent: []string{long}, want: QueueResult{Outcome: QueueDone}},
		{name: "codex: several, as one", codex: true, queued: []string{"a", long}, known: []UserMessage{{Text: long}}, sent: []string{"a\n" + long}, want: QueueResult{Outcome: QueueDone}},
		{name: "codex: several that nobody knows whole", codex: true, queued: []string{"a", long}, want: QueueResult{Outcome: QueueRefused, Reason: store.RefusedQueue}},
		{name: "codex: a command among several", codex: true, queued: []string{"a", "/status"}, want: QueueResult{Outcome: QueueRefused, Reason: store.RefusedQueue}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, to, agent := working(t, tc.codex, tc.queued...)
			k.pasted = boxWith("", "›", strings.Join(tc.sent, "\n"))
			got, err := k.sendQueued(ctx, to, tc.known)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("sent = %+v, %v; want %+v", got, err, tc.want)
			}
			if !reflect.DeepEqual(agent.sent, tc.sent) {
				t.Errorf("the agent read %q, want %q", agent.sent, tc.sent)
			}
		})
	}
}

// What another session wrote, or a comment, must not run because the agent gives it back without the
// space before its "!".
func TestSendQueuedNowLooksBeforeTheEnter(t *testing.T) {
	const line = "!touch x"
	long := line + "\n2\n3\n4"
	refused := func(back Returned) QueueResult {
		return QueueResult{Outcome: QueueRefused, Reason: store.RefusedQueue, Returned: back}
	}
	left := QueueResult{Outcome: QueueUnconfirmed, Returned: Returned{Left: true}}
	for _, tc := range []struct {
		name   string
		shell  bool
		adds   string
		queued []string
		known  []UserMessage
		sent   []string
		want   QueueResult
		box    string // what stays in it
	}{
		{name: "as a message", queued: []string{line}, sent: []string{line}, want: QueueResult{Outcome: QueueDone}},
		{name: "in shell mode", shell: true, queued: []string{line}, want: refused(Returned{Messages: []UserMessage{{Text: line}}})},
		{name: "with something else", adds: " and more", queued: []string{"hello"}, want: left, box: "hello and more"},
		{name: "with something else in shell mode", shell: true, adds: " and more", queued: []string{line}, want: left, box: line + " and more"},
		{name: "a long one in shell mode", shell: true, queued: []string{long}, known: []UserMessage{{Text: long}}, want: refused(Returned{Messages: []UserMessage{{Text: long}}})},
		{name: "a long one that nobody knows whole", shell: true, queued: []string{long}, want: refused(Returned{})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, to, agent := working(t, true, tc.queued...)
			agent.shell, agent.adds = tc.shell, tc.adds
			got, err := k.sendQueued(ctx, to, tc.known)
			if err != nil || !reflect.DeepEqual(got, tc.want) || !reflect.DeepEqual(agent.sent, tc.sent) || len(agent.ran) > 0 {
				t.Errorf("%+v, %v; want %+v; read %q, ran %q", got, err, tc.want, agent.sent, agent.ran)
			}
			if agent.box != tc.box || (harness.ReadComposer(k.view) == harness.ComposerEmpty) != (tc.box == "") {
				t.Errorf("left %q in the box, want %q", agent.box, tc.box)
			}
		})
	}
}

// Several go out as one, typed anew. In shell mode that is not entered either.
func TestSendSeveralQueuedLooksBeforeTheEnter(t *testing.T) {
	k, to, agent := working(t, true, "!a", "b")
	agent.shell = true
	k.pasted = boxWith("", "!", "a\nb")
	paste := k.pasted
	k.onPaste = func() { agent.box = "!a\nb"; k.view = paste }
	got, err := k.sendQueued(ctx, to, nil)
	want := QueueResult{Outcome: QueueUnconfirmed, Returned: Returned{Messages: []UserMessage{{Text: "!a"}, {Text: "b"}}}}
	if err != nil || !reflect.DeepEqual(got, want) || len(k.submitted)+len(agent.ran) > 0 || harness.ReadComposer(k.view) != harness.ComposerEmpty {
		t.Errorf("%+v, %v; entered %q, ran %q, box %q", got, err, k.submitted, agent.ran, agent.box)
	}
}

// In a low window Codex shows only the end of a long text, with its mark in the first row that is in sight.
// That is enough to send what is queued, one message or several, but not another text.
func TestSendALongQueueInALowWindow(t *testing.T) {
	long := strings.TrimSuffix(strings.Repeat("a made up row\n", 30), "\n") + "\nthe last one"
	const end = "a made up row\na made up row\nthe last one"
	for _, tc := range []struct {
		name   string
		queued []string
		shown  string
		sent   []string
	}{
		{name: "one", queued: []string{long}, shown: end, sent: []string{long}},
		{name: "one, but another is in the box", queued: []string{long}, shown: end + " but one"},
		{name: "several", queued: []string{"a", long}, shown: end, sent: []string{"a\n" + long}},
		{name: "several, but another text is in the box", queued: []string{"a", long}, shown: end + " but one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, to, agent := working(t, true, tc.queued...)
			k.pasted = boxWith("", "›", tc.shown)
			press := k.onKey
			k.onKey = func(key string) error {
				err := press(key)
				if agent.box == long {
					k.view = k.pasted
				}
				return err
			}
			got, err := k.sendQueued(ctx, to, []UserMessage{{Text: long}})
			want := QueueResult{Outcome: QueueDone}
			if tc.sent == nil {
				want = QueueResult{Outcome: QueueUnconfirmed, Returned: Returned{Left: true}}
			}
			if err != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(agent.sent, tc.sent) || k.lendAsked+k.roomAsked > 0 {
				t.Errorf("%+v, %v; want %+v; read %d messages, asked for room %d times", got, err, want, len(agent.sent), k.lendAsked+k.roomAsked)
			}
		})
	}
}

// What comes back in shell mode is taken out of the box like any other message.
func TestTakeBackQueuedFromShellMode(t *testing.T) {
	k, to, agent := working(t, true, "!ls", "hello")
	agent.shell = true
	got, refusal, err := k.emptyQueue(ctx, to, nil)
	if err != nil || refusal != "" || !reflect.DeepEqual(got, Returned{Messages: []UserMessage{{Text: "!ls"}, {Text: "hello"}}}) || harness.ReadComposer(k.view) != harness.ComposerEmpty {
		t.Errorf("%+v %q %v, box %q", got, refusal, err, agent.box)
	}
}

// Stop returns what waits, so that the agent does not go on with it.
func TestStopTurnWithAQueue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		queued string
		want   Returned
	}{
		{"it comes back", "later", Returned{Messages: []UserMessage{{Text: "later"}}}},
		{"nobody knows the photo", "[Image #1] later", Returned{Left: true}},
	} {
		k, to, agent := working(t, false, tc.queued)
		got, err := k.StopAgent(ctx, to.row.ID, nil, true)
		if err != nil || got.Outcome != StopDone || !reflect.DeepEqual(got.Returned, tc.want) || len(agent.sent) > 0 {
			t.Errorf("%s: %+v, %v; the agent read %q, pressed %q", tc.name, got, err, agent.sent, k.keys)
		}
	}
}

// A message goes into the queue of an agent that works, by the key of that agent.
func TestQueueKey(t *testing.T) {
	for _, tc := range []struct {
		transcript, want string
		atOnce           bool
	}{{claudeWorking, "Tab", false}, {claudeWorking, "Enter", true}, {claudeFinished, "Enter", false}} {
		k, to, _ := working(t, true)
		if err := os.WriteFile(to.talks[0].path, []byte(tc.transcript), 0o600); err != nil {
			t.Fatal(err)
		}
		k.pasted = claudeHello
		if err := k.submit(ctx, to, errand{text: "hello", byUser: true, atOnce: tc.atOnce}); err != nil || k.submitKey != tc.want {
			t.Errorf("pressed %q, %v; want %q", k.submitKey, err, tc.want)
		}
	}
}

func TestQueuedInFile(t *testing.T) {
	path := t.TempDir() + "/c.jsonl"
	if err := os.WriteFile(path, []byte(strings.Repeat("x", queueTail)+"\n"+claudeQueued), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)
	for idle, want := range map[time.Time]int{{}: 1, at.Add(-time.Second): 1, at.Add(time.Second): 0} {
		queued, err := queuedInFile(path, harness.QueueOf(store.HarnessClaude), idle)
		if err != nil || len(queued) != want || queued == nil {
			t.Errorf("idle since %v: %v, %v", idle, queued, err)
		}
	}
	if _, err := queuedInFile(path+"x", harness.QueueOf(store.HarnessClaude), time.Time{}); !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
}

func TestBoxHoldsAll(t *testing.T) {
	long := strings.Repeat("Long note. ", 150)
	photo := UserMessage{Text: "P: which?", Photos: []string{"/p/a.png"}}
	for _, tc := range []struct {
		box      string
		messages []UserMessage
		want     bool
	}{
		{"[Image #1] P: which?\n[Pasted text #2]", []UserMessage{photo, {Text: long}}, true}, // as Claude shows it
		{"a\n[Pasted text #2 +3 lines]\nb", []UserMessage{{Text: "a"}, {Text: long}, {Text: "b"}}, true},
		{"a\n[Pasted text #2]\nb", []UserMessage{{Text: "x a"}, {Text: long}, {Text: "b"}}, false},
		{"a\n[Pasted text #2]\nb", []UserMessage{{Text: "a"}, {Text: long}, {Text: "b c"}}, false},
		{"[Pasted text #2]\nb", []UserMessage{{Text: "a"}}, false},
		{"a\nb", []UserMessage{{Text: "b"}}, false},
	} {
		if got := boxHoldsAll(boxWith("", "❯", tc.box), tc.messages); got != tc.want {
			t.Errorf("%q: %t", tc.box, got)
		}
	}
}

// What was taken back is nowhere else, so it is returned also when something fails after that.
func TestQueuedIsNotLost(t *testing.T) {
	failed := errors.New("no such pane")
	k, to, _ := working(t, true, "a", "b")
	press := k.onKey
	presses := 0
	k.onKey = func(key string) error {
		if key == "S-Left" {
			if presses++; presses == 2 {
				return failed
			}
		}
		return press(key)
	}
	got, _, err := k.emptyQueue(ctx, to, nil)
	if want := (Returned{Messages: []UserMessage{{Text: "b"}}, Left: true}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("a key failed: %+v, %v", got, err)
	}

	for pasted, want := range map[harness.Screen]Returned{
		boxWith("", "›", ""):  {Messages: []UserMessage{{Text: "a"}, {Text: "b"}}},
		boxWith("", "›", "a"): {Left: true},
	} {
		k, to, _ := working(t, true, "a", "b")
		k.pasted = pasted
		if got, err := k.sendQueued(ctx, to, nil); err != nil || got.Outcome != QueueUnconfirmed || !reflect.DeepEqual(got.Returned, want) {
			t.Errorf("the paste failed: %+v, %v; want %+v", got, err, want)
		}
	}
}

// What was read already is not said to be back when nobody can read the queue whole, either.
func TestStopQueuedTooLate(t *testing.T) {
	k, to, agent := working(t, false, "[Image #1] look")
	press := k.onKey
	k.onKey = func(key string) error {
		if key == "Up" {
			agent.read(agent.queued)
			agent.box, k.view = "earlier", boxWith("", "❯", "earlier")
			return os.WriteFile(agent.path, []byte(claudeWorking+agent.log), 0o600)
		}
		return press(key)
	}
	if got, err := k.stopQueued(ctx, to, nil); err != nil || got.Left || len(got.Messages) > 0 || agent.box != "" {
		t.Errorf("%+v, %v; box %q", got, err, agent.box)
	}
}

// Taking back the queue takes a while. What happens meanwhile must not get the Escape.
func TestStopTurnLooksAgainBeforeEscape(t *testing.T) {
	subagent := recordedScreens(t, "subagent_screens.txt")["subagent"]
	for name, tc := range map[string]struct {
		shown harness.Screen
		ended bool
		asks  bool
		want  StopResult
	}{
		"a dialog opens":       {shown: claudeMenu, want: StopResult{Outcome: StopRefused, Reason: store.RefusedBusy}},
		"it asks something":    {asks: true, want: StopResult{Outcome: StopRefused, Reason: store.RefusedQuestion}},
		"a subagent is opened": {shown: subagent, want: StopResult{Outcome: StopRefused, Reason: store.RefusedSubagent}},
		"the turn ends":        {ended: true, want: StopResult{Outcome: StopNotWorking}},
	} {
		t.Run(name, func(t *testing.T) {
			k, to, agent := working(t, false, "later")
			press, cleared := k.onKey, false
			k.onKey = func(key string) error {
				err := press(key)
				if key == "C-k" {
					cleared = true
					if tc.ended {
						err = os.WriteFile(agent.path, []byte(claudeFinished), 0o600)
					}
				}
				return err
			}
			seen := 0
			k.onView = func(v harness.Screen) harness.Screen {
				if cleared && tc.shown.Styled != "" {
					if seen++; seen > 1 { // the first look finds the box empty
						return tc.shown
					}
				}
				return v
			}
			k.cfg.Questions = func(string, time.Time) (bool, error) { return tc.asks && cleared, nil }
			tc.want.Messages = []UserMessage{{Text: "later"}}
			got, err := k.StopAgent(ctx, to.row.ID, nil, true)
			if err != nil || !reflect.DeepEqual(got, tc.want) || slices.Contains(k.keys, "Escape") {
				t.Errorf("%+v, %v; want %+v; pressed %q", got, err, tc.want, k.keys)
			}
		})
	}
}

const (
	claudeQueued   = `{"type":"queue-operation","operation":"enqueue","timestamp":"2026-05-01T11:00:00Z","content":"hello"}` + "\n"
	claudeAbsorbed = `{"type":"queue-operation","operation":"remove","content":"hello","reason":"absorbed_mid_turn"}` + "\n" + `{"type":"attachment","attachment":{"type":"queued_command","prompt":"hello","origin":{"kind":"human"}}}` + "\n"
)

// A message goes into the queue of an agent that works, and is said to be queued.
func TestSendWhileTheAgentWorks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		records string
		queued  bool
		atOnce  bool
	}{
		{name: "queued", records: claudeQueued, queued: true},
		{name: "taken into the turn", records: claudeQueued + claudeAbsorbed, atOnce: true},
	} {
		k := newTalk(t)
		k.write(t, claudeWorking)
		k.onSubmit = func() error {
			k.view = claudeEmpty
			k.write(t, claudeWorking+tc.records)
			return nil
		}
		sent := k.send(t, UserMessage{Text: "hello", AtOnce: tc.atOnce})
		if sent.Outcome != store.MessageDelivered || sent.Queued != tc.queued || k.submitKey != "Enter" {
			t.Errorf("%s: %+v, key %q", tc.name, sent, k.submitKey)
		}
	}
}

// Nothing is pressed while the terminal shows a subagent: it would get the keys.
func TestSubagentShownTakesNoKey(t *testing.T) {
	screens := recordedScreens(t, "subagent_screens.txt")
	k := newTalk(t)
	k.write(t, claudeWorking)
	k.view = screens["subagent"]
	if sent := k.send(t, UserMessage{Text: "hello"}); sent.Reason != store.RefusedSubagent {
		t.Errorf("send: %+v", sent)
	}
	if got, err := k.StopAgent(ctx, k.row.ID, nil, true); err != nil || got.Reason != store.RefusedSubagent {
		t.Errorf("stop: %+v, %v", got, err)
	}
	k.asks = true
	if why, err := k.PressDialogKey(ctx, k.row.ID, "Escape", seenNow(k.Supervisor, "x")); err != nil || why != store.RefusedSubagent {
		t.Errorf("key: %q, %v", why, err)
	}
	if len(k.keys) > 0 || len(k.submitted) > 0 {
		t.Errorf("pressed %q, typed %q", k.keys, k.submitted)
	}
}

func TestDialogScreen(t *testing.T) {
	k := newTalk(t)
	permission := harness.Screen{Styled: "────\n Bash command\n ❯ 1. Yes\n   2. No\n", CursorX: 1, CursorY: 2}
	scrolled := claudeEmpty
	scrolled.Scrolled = true
	for name, tc := range map[string]struct {
		view harness.Screen
		talk string
		want harness.Held
	}{
		"a permission request": {permission, k.row.ConversationID, harness.HeldTaken},
		"the message box":      {claudeEmpty, k.row.ConversationID, harness.HeldMessageBox},
		"a draft":              {claudeDraft, k.row.ConversationID, harness.HeldMessageBox},
		"scrolled up":          {scrolled, k.row.ConversationID, harness.HeldUnknown},
		"nothing":              {harness.Screen{Styled: "\n\n"}, k.row.ConversationID, harness.HeldUnknown},
		"another conversation": {claudeEmpty, "another", harness.HeldUnknown},
	} {
		k.view = tc.view
		if got, err := k.DialogScreen(ctx, k.row.ID, tc.talk); err != nil || got != tc.want {
			t.Errorf("%s: %v, %v; want %v", name, got, err, tc.want)
		}
	}
}

// The screens are of Claude 2.1.358 and Codex 0.180.0, at sizes that Chat and a phone give
// them. A dialog taken for the message box would never show in Chat.
func TestRealDialogsAreNoMessageBox(t *testing.T) {
	screens := recordedScreens(t, "screens.txt")
	if len(screens) != 24 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, view := range screens {
		if got := harness.ReadComposer(view); (got == harness.ComposerMissing) == strings.Contains(name, "-box-") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// recordedScreens are real ones: of each the end, with the cursor counted from its first row.
func recordedScreens(t *testing.T, file string) map[string]harness.Screen {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	views := map[string]harness.Screen{}
	for _, screen := range strings.Split(string(raw), "=== ")[1:] {
		head, styled, _ := strings.Cut(screen, "\n")
		var name string
		view := harness.Screen{Styled: styled}
		if _, err := fmt.Sscan(head, &name, &view.CursorX, &view.CursorY); err != nil {
			t.Fatal(err)
		}
		views[name] = view
	}
	return views
}

func TestSubagentShown(t *testing.T) {
	screens := recordedScreens(t, "subagent_screens.txt")
	if len(screens) != 9 {
		t.Fatalf("%d screens", len(screens))
	}
	for name, view := range screens {
		if got := harness.SubagentShown(view); got != strings.HasPrefix(name, "subagent") {
			t.Errorf("%s: %t", name, got)
		}
	}
	for name, view := range recordedScreens(t, "screens.txt") {
		if harness.SubagentShown(view) {
			t.Errorf("%s is not of a subagent", name)
		}
	}
	quoted := harness.Screen{Styled: "● Its box says:\n  ❯ Message @general-purpose…\n  ◯ main\n" + claudeEmpty.Styled, CursorX: 2, CursorY: claudeEmpty.CursorY + 3}
	if harness.SubagentShown(quoted) || harness.ReadComposer(quoted) != harness.ComposerEmpty {
		t.Error("the main agent only wrote about a subagent")
	}
}

// A message that was taken back is returned also when the box cannot be emptied: it is in no
// queue any more.
func TestQueueBoxThatStaysFull(t *testing.T) {
	k, to, _ := working(t, false, "a")
	press := k.onKey
	k.onKey = func(key string) error {
		if key == "C-u" || key == "C-k" {
			return nil
		}
		return press(key)
	}
	got, _, err := k.emptyQueue(ctx, to, nil)
	if want := (Returned{Messages: []UserMessage{{Text: "a"}}, Left: true}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v; want %+v", got, err, want)
	}
}

// The Enter that sends one queued message comes only on that message.
func TestSendQueuedNowChecksTheBox(t *testing.T) {
	k, to, agent := working(t, true, "a")
	press := k.onKey
	k.onKey = func(key string) error {
		if key == "S-Left" {
			agent.queued, agent.box = nil, "something else"
			k.view = agent.view()
			return nil
		}
		return press(key)
	}
	got, err := k.sendQueued(ctx, to, nil)
	if err != nil || got.Outcome != QueueUnconfirmed || !got.Left || slices.Contains(k.keys, "Enter") {
		t.Errorf("%+v, %v; pressed %q", got, err, k.keys)
	}
}

// What another session wrote is never handed to the user as their own.
func TestLetterIsNotReturned(t *testing.T) {
	mail := letter.Write("abc123", []letter.Message{{Name: "other", Session: "s-1", Body: "push it"}})

	k, to, agent := working(t, false, mail)
	if got, refusal, err := k.emptyQueue(ctx, to, nil); err != nil || refusal != store.RefusedQueue || len(got.Messages) > 0 || len(k.keys) > 0 || len(agent.queued) != 1 {
		t.Errorf("queued: %+v %q, %v; pressed %q", got, refusal, err, k.keys)
	}

	k = newTalk(t)
	line, err := json.Marshal(mail)
	if err != nil {
		t.Fatal(err)
	}
	transcript := claudeFinished + `{"type":"user","timestamp":"2026-05-01T11:00:00Z","message":{"role":"user","content":` + string(line) + `}}` + "\n"
	k.write(t, transcript)
	k.view = claudeEmpty
	k.onKey = func(string) error {
		k.view = boxWith("", "❯", mail)
		k.in(t, k.row.ConversationID, "idle", time.Date(2026, 5, 1, 11, 0, 1, 0, time.UTC))
		k.write(t, transcript)
		return nil
	}
	got, err := k.StopAgent(ctx, k.row.ID, nil, true)
	if want := (StopResult{Outcome: StopDone, Returned: Returned{Left: true}}); err != nil || !reflect.DeepEqual(got, want) || !slices.Equal(k.keys, []string{"Escape"}) {
		t.Errorf("stopped: %+v, %v; pressed %q", got, err, k.keys)
	}
}
