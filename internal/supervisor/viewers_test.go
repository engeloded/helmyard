package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// viewRig has a real session, watched through fake clients.
type viewRig struct {
	*rig
	row store.Session
}

func newViewRig(t *testing.T) (*viewRig, *fakeScreens) {
	t.Helper()
	r := newRig(t)
	row := r.launched(r.request("plain-claude"))
	fake := &fakeScreens{}
	r.screens = fake
	return &viewRig{rig: r, row: row}, fake
}

type fakeScreens struct {
	failStart error
	clients   []tmux.ClientInfo
	handles   []*fakeClient
}

func (f *fakeScreens) Attach(_ string, _, _ uint16, yields bool) (attachClient, error) {
	if f.failStart != nil {
		return nil, f.failStart
	}
	r, w := io.Pipe()
	client := &fakeClient{r: r, w: w, pid: 1_000_000_000 + len(f.handles), yields: yields}
	f.handles = append(f.handles, client)
	return client, nil
}

func (f *fakeScreens) Clients(context.Context, string) ([]tmux.ClientInfo, error) {
	return f.clients, nil
}

func (f *fakeScreens) lastHandle() *fakeClient { return f.handles[len(f.handles)-1] }

// fakeClient shows what is written to w, and takes input without keeping it.
type fakeClient struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	pid int

	mu     sync.Mutex
	yields bool
	closed bool
	sizes  [][2]uint16
}

func (c *fakeClient) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c *fakeClient) Write(p []byte) (int, error) { return len(p), nil }
func (c *fakeClient) PID() int                    { return c.pid }

func (c *fakeClient) SetSize(cols, rows uint16) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sizes = append(c.sizes, [2]uint16{cols, rows})
	return nil
}

func (c *fakeClient) StopYielding() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.yields = false
	return nil
}

func (c *fakeClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return c.w.Close()
}

func (c *fakeClient) isYielding() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.yields
}

func (c *fakeClient) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *fakeClient) sizesSeen() [][2]uint16 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sizes)
}

func attachAs(t *testing.T, sup *viewRig, viewer string, idle time.Duration) Terminal {
	t.Helper()
	h, err := sup.Attach(ctx, sup.row.ID, AttachRequest{Viewer: viewer, Cols: 80, Rows: 24, Idle: idle})
	if err != nil {
		t.Fatalf("attach %s: %v", viewer, err)
	}
	return h
}

// draw lets the attach client show something, as tmux does once it knows the client.
func draw(t *testing.T, h Terminal, client *fakeClient) {
	t.Helper()
	go func() { _, _ = client.w.Write([]byte("x")) }()
	if _, err := h.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
}

func TestViewersAPageTakesTheOwnEarlierPlace(t *testing.T) {
	sup, starter := newViewRig(t)
	second := sup.launched(sup.request("plain-claude"))
	elsewhere, err := sup.Attach(ctx, second.ID, AttachRequest{Viewer: "page", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	other, old := attachAs(t, sup, "other", 0), attachAs(t, sup, "page", 0)
	oldClient := starter.lastHandle()
	for i := range MaxViewers - 2 {
		attachAs(t, sup, fmt.Sprint("more", i), 0)
	}
	// All places are taken, but this page has one.
	if err := sup.CheckAttach(ctx, sup.row.ID, "page"); err != nil {
		t.Fatalf("the check of a page with a place returned %v", err)
	}
	successor := attachAs(t, sup, "page", 0)
	client := starter.lastHandle()

	if _, err := old.Write([]byte("late")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("late input of the earlier attach got %v", err)
	}
	if err := old.SetSize(200, 50, true); !errors.Is(err, os.ErrClosed) || len(oldClient.sizesSeen()) != 0 {
		t.Fatalf("a late claim of the earlier attach got %v", err)
	}
	// The stream of the earlier attach ends, before and after the new client has drawn. The new
	// one keeps its place.
	_ = old.Close()
	if oldClient.isClosed() {
		t.Fatal("the window would take another viewer's size until the new client has drawn")
	}
	draw(t, successor, client)
	if !oldClient.isClosed() || client.isClosed() {
		t.Fatal("only the earlier client must end")
	}
	_ = old.Close()
	if _, err := sup.Attach(ctx, sup.row.ID, AttachRequest{Viewer: "fifth", Cols: 80, Rows: 24}); !errors.Is(err, ErrTooManyViewers) {
		t.Fatalf("a fifth viewer got %v", err)
	}
	for _, h := range []Terminal{other, elsewhere} {
		if h.(*viewer).client.(*fakeClient).isClosed() {
			t.Fatal("another page, or the same page's terminal of another session, was closed")
		}
	}
}

func TestViewersAFailedSuccessorEndsTheEarlierClientToo(t *testing.T) {
	sup, starter := newViewRig(t)
	attachAs(t, sup, "page", 0)
	starter.failStart = errors.New("spawn boom")
	if _, err := sup.Attach(ctx, sup.row.ID, AttachRequest{Viewer: "page", Cols: 80, Rows: 24}); err == nil {
		t.Fatal("the failure was not reported")
	}
	if !starter.lastHandle().isClosed() || len(sup.viewers.of(sup.row.ID)) != 0 || len(sup.viewers.pids) != 0 {
		t.Fatal("something of the page is left")
	}
}

func TestViewersOnlyTheViewerUsedLastSizesTheWindow(t *testing.T) {
	sup, starter := newViewRig(t)
	attachAs(t, sup, "first", time.Hour)
	firstClient := starter.lastHandle()
	if firstClient.isYielding() {
		t.Fatal("a viewer alone must have its own size")
	}
	attachAs(t, sup, "phone", time.Second)
	phoneClient := starter.lastHandle()
	desktop := attachAs(t, sup, "desktop", time.Minute)
	desktopClient := starter.lastHandle()
	if phoneClient.isYielding() || !desktopClient.isYielding() {
		t.Fatal("the phone was used last")
	}

	// tmux does not know the client before it draws: a claim waits for that.
	if err := desktop.SetSize(100, 30, true); err != nil {
		t.Fatal(err)
	}
	if !desktopClient.isYielding() {
		t.Fatal("tmux was asked about a client it does not know")
	}
	draw(t, desktop, desktopClient)
	if desktopClient.isYielding() {
		t.Fatal("the claim was forgotten")
	}
}

func TestViewersInputClaimsButATerminalsReplyDoesNot(t *testing.T) {
	sup, starter := newViewRig(t)
	attachAs(t, sup, "phone", 0)
	idle := attachAs(t, sup, "idle", time.Minute)
	client := starter.lastHandle()
	draw(t, idle, client)
	for _, reply := range []string{"\x1b[I", "\x1b[O", "\x1b[?1;2c", "\x1b[>0;276;0c", "\x1b[12;5R", "\x1b]11;rgb:0909/0909/0b0b\x1b\\", "\x1bP>|xterm.js\x1b\\"} {
		if _, err := idle.Write([]byte(reply)); err != nil || !client.isYielding() {
			t.Fatalf("%q claimed the window (%v)", reply, err)
		}
	}
	for _, input := range []string{"y", "\x1b", "\x1b[A", "\x1b[<64;5;5M", "\x1b[<0;5;5M", "\x1b[200~text\x1b[201~"} {
		client.mu.Lock()
		client.yields = true
		client.mu.Unlock()
		v := idle.(*viewer)
		v.mu.Lock()
		v.yields = true
		v.mu.Unlock()
		if _, err := idle.Write([]byte(input)); err != nil || client.isYielding() {
			t.Fatalf("%q did not claim the window (%v)", input, err)
		}
	}
}

// Someone may also have the session open in a tmux of their own.
func TestViewersATmuxOfTheUsersOwnCounts(t *testing.T) {
	for name, tc := range map[string]struct {
		client tmux.ClientInfo
		yields bool
	}{
		"used later":   {tmux.ClientInfo{PID: 999, UsedAt: time.Now()}, true},
		"used earlier": {tmux.ClientInfo{PID: 999, UsedAt: time.Now().Add(-time.Hour)}, false},
		"yields too":   {tmux.ClientInfo{PID: 999, UsedAt: time.Now(), IgnoresSize: true}, false},
	} {
		sup, starter := newViewRig(t)
		starter.clients = []tmux.ClientInfo{tc.client}
		attachAs(t, sup, "page", time.Minute)
		if got := starter.lastHandle().isYielding(); got != tc.yields {
			t.Errorf("%s: yields %v, want %v", name, got, tc.yields)
		}
	}
	// The daemon's own client was attached a moment ago. That is not a use.
	sup, starter := newViewRig(t)
	attachAs(t, sup, "other", time.Hour)
	starter.clients = []tmux.ClientInfo{{PID: starter.lastHandle().PID(), UsedAt: time.Now()}}
	attachAs(t, sup, "page", time.Minute)
	if starter.lastHandle().isYielding() {
		t.Error("the attach of another viewer counted as a use")
	}
}

func TestViewersTheLatestGetsTheWindowOnceNobodyElseHasIt(t *testing.T) {
	sup, starter := newViewRig(t)
	phone := attachAs(t, sup, "phone", 0)
	older := attachAs(t, sup, "older", time.Hour)
	olderClient := starter.lastHandle()
	draw(t, older, olderClient)
	newer := attachAs(t, sup, "newer", time.Minute)
	newerClient := starter.lastHandle()
	draw(t, newer, newerClient)
	if err := phone.Close(); err != nil {
		t.Fatal(err)
	}
	if newerClient.isYielding() || !olderClient.isYielding() {
		t.Fatal("the window belongs to the viewer used last of those that are left")
	}
}
