package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/procfs"
	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

const (
	claudeFinished    = `{"type":"user","timestamp":"2026-05-01T09:00:00Z","message":{"role":"user","content":"work"}}` + "\n" + `{"type":"assistant","timestamp":"2026-05-01T10:00:00Z","message":{"stop_reason":"end_turn"}}` + "\n"
	claudeWorking     = `{"type":"assistant","timestamp":"2026-05-01T10:00:00Z","message":{"stop_reason":"tool_use"}}` + "\n"
	claudeStarted     = `{"type":"user","timestamp":"2026-05-01T11:00:00Z","message":{"role":"user","content":"hello"}}` + "\n"
	claudeInterrupted = `{"type":"user","timestamp":"2026-05-01T11:00:01Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}` + "\n"
	claudeWithPhotos  = `{"type":"user","timestamp":"2026-05-01T11:00:00Z","message":{"role":"user","content":[{"type":"text","text":"[Image #3] [Image #4] hello"},{"type":"image"}]}}` + "\n"
	codexStarted      = `{"type":"event_msg","timestamp":"2026-05-01T11:00:00Z","payload":{"type":"task_started"}}` + "\n"
)

var (
	claudeEmpty = harness.Screen{Styled: "────\n❯\u00a0\n────", CursorX: 2, CursorY: 1}
	claudeDraft = harness.Screen{Styled: "────\n❯\u00a0wait\n────", CursorX: 6, CursorY: 1}
	claudeHello = harness.Screen{Styled: "────\n❯\u00a0hello\n────", CursorX: 7, CursorY: 1}
	claudeMenu  = harness.Screen{Styled: "Choose a model\n 1. one"}
)

// tap stands between the supervisor and tmux: it shows what the test says and keeps what is
// typed. The session, its processes and its files are real.
type tap struct {
	view, pasted harness.Screen // before and after a paste
	roomy        harness.Screen // once Chat gave it room, nothing when a terminal is attached
	borrowed     int
	inUse        bool // somebody types in the open terminal
	onCanBorrow  func()
	borrowAsked  int
	onBorrow     func(roomy bool)
	roomAsked    int
	viewErr      error
	photos       []string
	typing       string // what is pasted
	submitted    []string
	pastes       []string
	keys         []string
	onPaste      func()
	onRoom       func()
	onSubmit     func() error
	onView       func(harness.Screen) harness.Screen
	submitKey    string
	looks        int // how often Submit looks whether the text is ready, 0 for once
	onKey        func(key string) error
	onPasteText  func(text string)
	// A terminal of that size is open, unless terminalRows is 0. lentRows is what its window has more.
	terminalRows, terminalCols, lentRows int
	lent, lendAsked                      int
	inline                               bool // Claude does not draw a full screen
	lendErr                              error
	onLend                               func()
	onKeep                               func() (resized bool, err error) // each time that a loan is renewed
	onPastes                             func(n int)
}

func (f *tap) View(context.Context, tmux.Pane) (harness.Screen, error) {
	view := f.view
	if f.onView != nil {
		view = f.onView(view)
	}
	view.Cramped = f.roomy.Styled != ""
	if f.terminalRows > 0 && view.Styled != claudeEmpty.Styled {
		rows := max(f.terminalRows, f.lentRows)
		if harness.ReadComposer(view) != harness.ComposerMissing {
			view = clippedBox(view, rows, f.inline)
		} else {
			view = clipped(view, rows)
		}
	}
	return view, f.viewErr
}

func (f *tap) GiveRoom(context.Context, tmux.Pane) (bool, error) {
	f.roomAsked++
	if f.roomy.Styled == "" {
		return false, nil
	}
	f.view, f.roomy = f.roomy, harness.Screen{}
	f.view.Roomy = true
	if f.onRoom != nil {
		f.onRoom()
	}
	return true, nil
}

func (f *tap) CanBorrowRows(context.Context, tmux.Pane) (bool, error) {
	if f.inUse {
		return false, tmux.ErrInUse
	}
	if f.onCanBorrow != nil {
		f.onCanBorrow()
	}
	return f.onBorrow != nil, nil
}

func (f *tap) BorrowRows(context.Context, tmux.Pane) (func() error, error) {
	f.borrowAsked++
	switch {
	case f.inUse:
		return nil, tmux.ErrInUse
	case f.onBorrow == nil:
		return nil, nil
	}
	f.borrowed++
	f.onBorrow(true)
	return func() error { f.onBorrow(false); return nil }, nil
}

func (f *tap) Press(_ context.Context, _ tmux.Pane, key string) error {
	f.keys = append(f.keys, key)
	if f.onKey != nil {
		return f.onKey(key)
	}
	return nil
}

// closesOnEnter has Enter answer the dialog, as an agent does, after what the key does otherwise.
func (f *tap) closesOnEnter() {
	press := f.onKey
	f.onKey = func(key string) error {
		if key == "Enter" {
			f.view = claudeEmpty
		}
		if press == nil {
			return nil
		}
		return press(key)
	}
}

func (f *tap) LeaveCopyMode(context.Context, tmux.Pane) error {
	f.view.Scrolled = false
	return nil
}

func (f *tap) Paste(_ context.Context, pane tmux.Pane, text string) error {
	if pane.ID == "" {
		return errors.New("a paste into no pane")
	}
	f.pastes = append(f.pastes, text)
	if f.onPasteText != nil {
		f.onPasteText(text)
	}
	if f.onPastes != nil {
		f.onPastes(len(f.pastes))
	}
	return nil
}

func (f *tap) Submit(_ context.Context, _ tmux.Pane, photos []string, text string, ready func() string) error {
	f.photos, f.view, f.typing = append(f.photos, photos...), f.pasted, text
	if f.onPaste != nil {
		f.onPaste()
	}
	for look := 0; look == 0 || look < f.looks && f.submitKey == ""; look++ {
		f.submitKey = ready()
	}
	if f.submitKey == "" {
		return tmux.ErrNotSubmitted
	}
	f.submitted = append(f.submitted, text)
	if f.onSubmit != nil {
		return f.onSubmit()
	}
	return nil
}

// talk is one idle Claude that several cases of a test speak to.
type talk struct {
	*rig
	*tap
	row  store.Session
	path string // of its conversation
	pid  int
	asks bool // it waits for the user
}

func newTalk(t *testing.T) *talk {
	t.Helper()
	shorten(t, map[*time.Duration]time.Duration{&turnStartWait: 50 * time.Millisecond, &turnStartPoll: time.Millisecond, &busyWait: 20 * time.Millisecond,
		&busyPoll: time.Millisecond, &menuSettle: 5 * time.Millisecond, &stopWait: 50 * time.Millisecond, &stopPoll: time.Millisecond, &lineBack: 20 * time.Millisecond, &deliveryWait: 20 * time.Millisecond,
		&dialogWait: 40 * time.Millisecond, &answerDrawn: 40 * time.Millisecond, &borrowWait: 40 * time.Millisecond, &borrowPoll: time.Millisecond, &answerWait: 60 * time.Millisecond, &dialogPoll: time.Millisecond, &roomDrawn: time.Millisecond,
		&quietWait: 20 * time.Millisecond, &quietPoll: time.Millisecond, &unreadableWait: 10 * time.Millisecond, &keepPoll: time.Millisecond})
	r := newRig(t)
	k := &talk{rig: r}
	k.row, k.path = r.idleClaude("plain-claude")
	k.pid = r.started(1).PID
	r.cfg.Questions = func(string, time.Time) (bool, error) { return k.asks, nil }
	k.fresh(t)
	return k
}

// fresh has the agent idle at its empty input box again.
func (k *talk) fresh(t *testing.T) {
	t.Helper()
	k.tap = &tap{view: claudeEmpty, pasted: claudeHello}
	k.input, k.asks = k.tap, false
	k.in(t, k.row.ConversationID, "", time.Time{})
	k.write(t, claudeFinished)
	if err := os.Remove(k.exitFile(k.run(k.row.ID).ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func (k *talk) write(t *testing.T, lines string) {
	t.Helper()
	if lines == "" {
		if err := os.Remove(k.path); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.WriteFile(k.path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
}

// in has the agent say which conversation it is in and what it does since when.
func (k *talk) in(t *testing.T, conversation, status string, since time.Time) {
	t.Helper()
	stat, err := procfs.ReadStat(k.pid)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"sessionId":%q,"procStart":%q,"status":%q,"statusUpdatedAt":%d}`, conversation, harness.ClaudeStart(stat.Process), status, since.UnixMilli())
	// Publish a complete snapshot when a waiting line is polling the agent.
	if err := replaceFile(filepath.Join(k.dir, ".claude", "sessions", fmt.Sprintf("%d.json", k.pid)), []byte(body)); err != nil {
		t.Fatal(err)
	}
}

// ends writes the record of the agent's end.
func (k *talk) ends(t *testing.T) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"run_id": k.run(k.row.ID).ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(k.exitFile(k.run(k.row.ID).ID), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (k *talk) send(t *testing.T, m UserMessage) Sent {
	t.Helper()
	sent, err := k.SendFromChat(ctx, k.row.ID, uuid.NewString(), m)
	if err != nil {
		t.Fatal(err)
	}
	return sent
}

// shorten makes waiting quick for a test.
func shorten(t *testing.T, values map[*time.Duration]time.Duration) {
	t.Helper()
	for at, value := range values {
		old := *at
		*at = value
		t.Cleanup(func() { *at = old })
	}
}

// onFakeClock does the call on a clock that stands still while anything runs. A wait then ends by how often
// it looked, and not because the computer was slow between two looks.
func onFakeClock[T any](t *testing.T, call func() (T, error)) (got T, err error) {
	t.Helper()
	synctest.Test(t, func(*testing.T) { got, err = call() })
	return got, err
}
