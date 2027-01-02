package supervisor

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/tmux"
)

type fakeStreams struct {
	fail    error
	handles []*fakeStream
	yielded int
	// failClaimed lets a stream take the window and then fail, as with a first snapshot that
	// does not come.
	failClaimed error
	// claiming, if set, holds every Claim until it is closed.
	claiming chan struct{}
}

func (f *fakeStreams) CheckStream(context.Context) error { return f.fail }

func (f *fakeStreams) Stream(_ context.Context, _ string, o tmux.StreamOptions) (streamClient, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	if f.failClaimed != nil {
		if !o.Yield {
			for _, other := range f.handles {
				other.release()
			}
		}
		return nil, f.failClaimed
	}
	c := &fakeStream{pid: 2_000_000_000 + len(f.handles), holds: !o.Yield, size: [2]uint16{o.Cols, o.Rows}}
	for _, other := range f.handles {
		if !o.Yield {
			other.release()
		}
	}
	c.all = f
	f.handles = append(f.handles, c)
	return c, nil
}

func (f *fakeStreams) YieldStreams(context.Context, string) {
	f.yielded++
	for _, c := range f.handles {
		c.release()
	}
}

func (f *fakeStreams) last() *fakeStream { return f.handles[len(f.handles)-1] }

// holder is the stream that has the window, -1 for none.
func (f *fakeStreams) holder() int {
	return slices.IndexFunc(f.handles, func(c *fakeStream) bool { return c.has() })
}

type fakeStream struct {
	all *fakeStreams
	pid int

	mu      sync.Mutex
	holds   bool
	closed  bool
	size    [2]uint16
	input   strings.Builder
	history int
}

func (c *fakeStream) release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.holds = false
}

func (c *fakeStream) has() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.holds && !c.closed
}

func (c *fakeStream) Claim() error {
	if c.all.claiming != nil {
		<-c.all.claiming
	}
	for _, other := range c.all.handles {
		other.release()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.holds = true
	return nil
}

func (c *fakeStream) Next() (tmux.Frame, error) { return tmux.Frame{}, io.EOF }

func (c *fakeStream) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.input.Write(p)
}

func (c *fakeStream) Paste(_ context.Context, text string, _ bool) error {
	_, err := c.Write([]byte(text))
	return err
}

func (c *fakeStream) SetSize(cols, rows uint16) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.size = [2]uint16{cols, rows}
	return nil
}

func (c *fakeStream) Confirm(context.Context) error { return nil }
func (c *fakeStream) LoadHistory() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.history++
	return nil
}

func (c *fakeStream) Refresh() error { return nil }
func (c *fakeStream) PID() int       { return c.pid }

func (c *fakeStream) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *fakeStream) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func newStreamRig(t *testing.T) (*viewRig, *fakeScreens, *fakeStreams) {
	t.Helper()
	sup, screens := newViewRig(t)
	fake := &fakeStreams{}
	sup.streams = fake
	return sup, screens, fake
}

func streamAs(t *testing.T, sup *viewRig, viewer string, idle time.Duration) StreamTerminal {
	t.Helper()
	h, err := sup.Stream(ctx, sup.row.ID, AttachRequest{Viewer: viewer, Cols: 80, Rows: 24, Idle: idle})
	if err != nil {
		t.Fatalf("stream %s: %v", viewer, err)
	}
	return h
}

func TestStreamViewersTheOneUsedLastHasTheWindow(t *testing.T) {
	sup, _, fake := newStreamRig(t)
	desk := streamAs(t, sup, "desk", time.Minute)
	phone := streamAs(t, sup, "phone", time.Second)
	streamAs(t, sup, "wall", time.Hour)
	if fake.holder() != 1 {
		t.Fatalf("the phone was used last, not %d", fake.holder())
	}
	// A terminal's answer is nobody's input.
	if _, err := desk.Write([]byte("\x1b[?1;2c")); err != nil || fake.holder() != 1 {
		t.Fatalf("an answer claimed the window (%v)", err)
	}
	if _, err := desk.Write([]byte("x")); err != nil || fake.holder() != 0 {
		t.Fatalf("typing did not claim the window (%v)", err)
	}
	if err := phone.Paste(ctx, "text", false); err != nil || fake.holder() != 1 {
		t.Fatalf("a paste did not claim the window (%v)", err)
	}
	if err := desk.SetSize(120, 40, false); err != nil || fake.holder() != 1 {
		t.Fatalf("a size alone claimed the window (%v)", err)
	}
	if err := desk.SetSize(100, 30, true); err != nil || fake.holder() != 0 || fake.handles[0].size != [2]uint16{100, 30} {
		t.Fatalf("take-over: %v %d", err, fake.holder())
	}
	// The window goes to the viewer used last of those that are left.
	if err := desk.Close(); err != nil || fake.holder() != 1 {
		t.Fatalf("after leaving: %v %d", err, fake.holder())
	}
}

func TestStreamViewersAPageTakesItsEarlierPlace(t *testing.T) {
	sup, _, fake := newStreamRig(t)
	old := streamAs(t, sup, "page", time.Minute)
	oldClient := fake.last()
	for _, name := range []string{"a", "b", "c"} {
		streamAs(t, sup, name, time.Hour)
	}
	if _, err := sup.Stream(ctx, sup.row.ID, AttachRequest{Viewer: "fifth", Cols: 80, Rows: 24}); !errors.Is(err, ErrTooManyViewers) {
		t.Fatalf("a fifth viewer got %v", err)
	}
	successor := streamAs(t, sup, "page", 0)
	if !oldClient.isClosed() || !fake.last().has() {
		t.Fatal("the successor has the place and the window")
	}
	for name, err := range map[string]error{
		"write": second(old.Write([]byte("late"))), "paste": old.Paste(ctx, "late", false), "size": old.SetSize(10, 10, true),
		"history": old.LoadHistory(), "refresh": old.Refresh(),
	} {
		if !errors.Is(err, os.ErrClosed) {
			t.Errorf("late %s of the earlier attach got %v", name, err)
		}
	}
	_ = old.Close()
	if _, err := successor.Write([]byte("x")); err != nil || fake.last().isClosed() {
		t.Fatal("the end of the earlier attach took the successor's place")
	}
}

func second(_ int, err error) error { return err }

func TestStreamViewersShareTheWindowWithAttachedOnes(t *testing.T) {
	sup, screens, fake := newStreamRig(t)
	stream := streamAs(t, sup, "new-page", time.Minute)
	old := attachAs(t, sup, "old-page", 0)
	client := screens.lastHandle()
	if fake.holder() != -1 || fake.yielded == 0 || client.isYielding() {
		t.Fatalf("the old page was used last: %d %d", fake.holder(), fake.yielded)
	}
	draw(t, old, client)
	if _, err := stream.Write([]byte("x")); err != nil || fake.holder() != 0 {
		t.Fatalf("typing in the new page: %v %d", err, fake.holder())
	}
	if _, err := old.Write([]byte("y")); err != nil || fake.holder() != -1 {
		t.Fatalf("typing in the old page: %v %d", err, fake.holder())
	}
	// Used earlier than the stream's viewer: it yields, and the stream keeps the window.
	if _, err := stream.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	attachAs(t, sup, "idle-old-page", time.Hour)
	if !screens.lastHandle().isYielding() || fake.holder() != 0 {
		t.Fatalf("an idle page took the window: %d", fake.holder())
	}
}

func TestStreamViewersAnOldTmuxGivesNone(t *testing.T) {
	sup, _, fake := newStreamRig(t)
	fake.fail = tmux.ErrTooOld
	if err := sup.CheckStream(ctx); !errors.Is(err, ErrNoStream) {
		t.Fatalf("check: %v", err)
	}
	if _, err := sup.Stream(ctx, sup.row.ID, AttachRequest{Viewer: "page", Cols: 80, Rows: 24}); !errors.Is(err, ErrNoStream) {
		t.Fatalf("stream: %v", err)
	}
	fake.fail = tmux.ErrGone
	if _, err := sup.Stream(ctx, sup.row.ID, AttachRequest{Viewer: "page", Cols: 80, Rows: 24}); !errors.Is(err, ErrNoTerminal) {
		t.Fatalf("gone: %v", err)
	}
	if len(sup.viewers.of(sup.row.ID)) != 0 {
		t.Fatal("a viewer is left")
	}
}

// With a real tmux: a stream and an attached client hand the window to each other, and a page
// that attaches again takes its earlier place.
func TestTheWindowHasTheSizeOfTheStreamInUse(t *testing.T) {
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	width := func(want string) {
		t.Helper()
		waitFor(t, "a width of "+want, func() bool {
			return r.tmux("display-message", "-p", "-t", "="+row.TmuxSession+":", "#{window_width}") == want
		})
	}
	open := func(viewer string, cols uint16, idle time.Duration) StreamTerminal {
		t.Helper()
		h, err := r.Stream(ctx, row.ID, AttachRequest{Viewer: viewer, Cols: cols, Rows: 24, Idle: idle})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Close() })
		go func() {
			for {
				if _, err := h.Next(); err != nil {
					return
				}
			}
		}()
		return h
	}
	desk := open("desk", 112, time.Minute)
	width("112")
	old, seen := r.watch(row.ID, AttachRequest{Viewer: "old", Cols: 45, Rows: 28})
	waitFor(t, "the old view", func() bool { return seen() != "" })
	width("45")
	if _, err := desk.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	width("112")
	if _, err := old.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}
	width("45")
	open("phone", 60, 0)
	width("60")
	again := open("phone", 70, 0)
	width("70")
	if err := desk.SetSize(100, 24, true); err != nil {
		t.Fatal(err)
	}
	width("100")
	if err := desk.Close(); err != nil {
		t.Fatal(err)
	}
	width("70")
	if err := again.Refresh(); err != nil {
		t.Fatal(err)
	}
}

// A viewer that took the window and then failed to start gives it back.
func TestStreamViewersAFailedOneGivesTheWindowBack(t *testing.T) {
	sup, _, fake := newStreamRig(t)
	desk := streamAs(t, sup, "desk", time.Minute)
	fake.failClaimed = errors.New("no snapshot")
	if _, err := sup.Stream(ctx, sup.row.ID, AttachRequest{Viewer: "phone", Cols: 40, Rows: 20}); err == nil {
		t.Fatal("the failure was not reported")
	}
	if fake.holder() != 0 {
		t.Fatalf("nobody has the window: %d", fake.holder())
	}
	if _, err := desk.Write([]byte("x")); err != nil || fake.holder() != 0 {
		t.Fatalf("typing: %v %d", err, fake.holder())
	}
}

// The claim after a pause changes nothing as a rule, so no key waits for it.
func TestStreamViewersAKeyDoesNotWaitForAClaimAgain(t *testing.T) {
	sup, _, fake := newStreamRig(t)
	desk := streamAs(t, sup, "desk", time.Minute)
	fake.claiming = make(chan struct{})
	typed := make(chan error, 1)
	go func() {
		_, err := desk.Write([]byte("a"))
		if err == nil {
			_, err = desk.Write([]byte("b"))
		}
		typed <- err
	}()
	select {
	case err := <-typed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a key waited for the claim")
	}
	fake.handles[0].release()
	close(fake.claiming)
	waitFor(t, "the claim", func() bool { return fake.holder() == 0 })
}
