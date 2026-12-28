package supervisor

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"slices"
	"sync"
	"time"
)

// AttachRequest is what a viewer asks for.
type AttachRequest struct {
	// Viewer names the page that attaches. A page that attaches again to the same session takes
	// the place of its own earlier attach, which may look alive although its network is gone.
	Viewer     string
	Cols, Rows uint16
	// Idle is how long ago the user last did something in that page. A page that reconnects by
	// itself must not take the window from the viewer in use.
	Idle time.Duration
}

// Terminal is one viewer's attach to a session's terminal.
//
// Close ends the attach client ONLY. The tmux session, its agent and the other viewers keep
// running. It is idempotent and safe for concurrent call.
type Terminal interface {
	// Read reads what the terminal shows.
	Read(p []byte) (int, error)
	// Write sends one message of input: a key, a paste or a mouse report, whole.
	Write(p []byte) (int, error)
	// SetSize gives the viewer's size. With claim, the window takes it from now on.
	SetSize(cols, rows uint16, claim bool) error
	Close() error
}

// viewers knows who looks at each session: it bounds their number, lets a page take its own
// earlier place, and decides whose size the window has. That is the viewer used last.
type viewers struct {
	// window is held while the window changes hands, so that what is noted here of who has it
	// is what tmux was told. It is taken before mu and a viewer's mu.
	window sync.Mutex

	mu        sync.Mutex
	bySession map[string][]*viewer
	// pids are the attach clients of all viewers. Any other client of a session is someone's
	// own tmux.
	pids map[int]struct{}
}

// viewClient is the tmux client of a viewer: an attachClient, or a streamClient.
type viewClient interface {
	SetSize(cols, rows uint16) error
	PID() int
	Close() error
}

type viewer struct {
	registry *viewers
	session  string
	id       string
	onClose  func()
	// streaming says that the client is a stream, which tmux never gives the window to by
	// itself: it has to claim it.
	streaming bool
	// yieldStreams has the streams of the session let go of the window.
	yieldStreams func()

	// input is held while a message is handled.
	input sync.Mutex
	muted bool

	drawn sync.Once

	mu     sync.Mutex
	client viewClient
	// predecessor is the same page's earlier attach. It is mute, but its client stays until this
	// one has drawn: without any, the window would take another viewer's size in between.
	predecessor *viewer

	size     struct{ cols, rows uint16 }
	usedAt   time.Time
	yields   bool // its size does not count for the window
	hasDrawn bool // tmux knows the client
	claimDue bool // it is to stop yielding as soon as tmux knows the client
	// superseded says that another took the window before the client was there.
	superseded bool
	ended      bool
}

// admit adds a viewer. One with the same id leaves its place to it.
func (r *viewers) admit(session string, req AttachRequest, streaming bool) (*viewer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	predecessor, others := without(r.bySession[session], req.Viewer)
	if len(others) >= MaxViewers {
		return nil, fmt.Errorf("%w: session %s", ErrTooManyViewers, session)
	}
	v := &viewer{registry: r, session: session, streaming: streaming, id: req.Viewer, predecessor: predecessor, usedAt: time.Now().Add(-req.Idle)}
	v.size.cols, v.size.rows = req.Cols, req.Rows
	if r.bySession == nil {
		r.bySession = map[string][]*viewer{}
	}
	r.bySession[session] = append(others, v)
	return v, nil
}

// check tells whether admit would add the viewer.
func (r *viewers) check(session, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, others := without(r.bySession[session], id); len(others) >= MaxViewers {
		return fmt.Errorf("%w: session %s", ErrTooManyViewers, session)
	}
	return nil
}

// without splits the viewer with that id, if any, from a copy of the others.
func without(all []*viewer, id string) (found *viewer, others []*viewer) {
	for _, v := range all {
		if v.id == id {
			found = v
		} else {
			others = append(others, v)
		}
	}
	return found, others
}

// remove takes a viewer out, and tells whether it was still in: a successor may have its place.
func (r *viewers) remove(session string, gone *viewer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	found, others := without(r.bySession[session], gone.id)
	if found != gone {
		return false
	}
	if len(others) == 0 {
		delete(r.bySession, session)
	} else {
		r.bySession[session] = others
	}
	return true
}

func (r *viewers) of(session string) []*viewer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*viewer(nil), r.bySession[session]...)
}

// takeFrom notes that v takes the window from the others. Between attach clients tmux sees to
// that itself, so only where a stream is one of the two is there anything to note.
func (r *viewers) takeFrom(v *viewer) {
	for _, other := range r.of(v.session) {
		if other == v || !v.streaming && !other.streaming {
			continue
		}
		other.mu.Lock()
		other.yields, other.claimDue, other.superseded = true, false, true
		other.mu.Unlock()
	}
}

// streamsOf tells whether a viewer of the session is a stream.
func (r *viewers) streamsOf(session string) bool {
	return slices.ContainsFunc(r.of(session), func(v *viewer) bool { return v.streaming })
}

func (r *viewers) addPID(pid int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pids == nil {
		r.pids = map[int]struct{}{}
	}
	r.pids[pid] = struct{}{}
}

func (r *viewers) dropPID(pid int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pids, pid)
}

func (r *viewers) ownsPID(pid int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, owns := r.pids[pid]
	return owns
}

// Attach attaches a viewer to a session's live tmux. A session without one gets the typed
// ErrNoTerminal, and one with too many viewers ErrTooManyViewers, before any process is
// spawned.
//
// Once it returns, nothing that the same page sent over an earlier attach reaches the terminal
// any more: the page has given that input up, and may send it again.
//
// ctx bounds only the questions to tmux. The attach client lives until Close, so ctx must not be
// that of a request whose connection is hijacked.
func (s *Supervisor) Attach(ctx context.Context, sessionRowID string, req AttachRequest) (Terminal, error) {
	v, tmuxSession, err := s.admit(ctx, sessionRowID, req, false)
	if err != nil {
		return nil, err
	}
	// A viewer whose attach fails goes again, and its predecessor with it.
	mixed := s.viewers.streamsOf(sessionRowID)
	var yields bool
	if mixed {
		// A stream may hold the window. Only a viewer used after all others takes it.
		if yields = s.otherUsedLater(ctx, sessionRowID, tmuxSession, v); !yields {
			s.viewers.window.Lock()
			s.viewers.takeFrom(v)
			v.yieldStreams()
			s.viewers.window.Unlock()
		}
	}
	if !mixed || !yields {
		if err := s.cfg.Tmux.FollowLatestClient(ctx, tmuxSession); err != nil {
			_ = v.Close()
			return nil, err
		}
	}
	if !mixed {
		yields = s.otherUsedLater(ctx, sessionRowID, tmuxSession, v)
	}
	client, err := s.screens.Attach(tmuxSession, req.Cols, req.Rows, yields)
	if err != nil {
		_ = v.Close()
		return nil, fmt.Errorf("supervisor: start tmux attach pty: %w", err)
	}
	v.bind(client, yields)
	return v, nil
}

// admit gives a page its place among the viewers of a session with a live terminal, and takes
// the input of its earlier attach away.
func (s *Supervisor) admit(ctx context.Context, sessionRowID string, req AttachRequest, streaming bool) (*viewer, string, error) {
	saved, _, err := s.terminalOf(ctx, sessionRowID)
	if err != nil {
		return nil, "", err
	}
	v, err := s.viewers.admit(sessionRowID, req, streaming)
	if err != nil {
		return nil, "", err
	}
	v.onClose = func() { s.viewerLeft(sessionRowID, saved.TmuxSession, v) }
	v.yieldStreams = func() {
		if s.viewers.streamsOf(sessionRowID) {
			s.streams.YieldStreams(context.Background(), saved.TmuxSession)
		}
	}
	if v.predecessor != nil {
		v.predecessor.mute()
	}
	return v, saved.TmuxSession, nil
}

// CheckAttach returns the error Attach would for a session without a live terminal or with
// too many viewers. It changes nothing.
func (s *Supervisor) CheckAttach(ctx context.Context, sessionRowID, viewerID string) error {
	if err := s.CheckTerminal(ctx, sessionRowID); err != nil {
		return err
	}
	return s.viewers.check(sessionRowID, viewerID)
}

// otherUsedLater tells whether the user did something in another viewer of the session, or in a
// tmux of their own, after they last did in v.
func (s *Supervisor) otherUsedLater(ctx context.Context, sessionRowID, tmuxSession string, v *viewer) bool {
	usedAt := v.lastUse()
	for _, other := range s.viewers.of(sessionRowID) {
		if other != v && other.lastUse().After(usedAt) {
			return true
		}
	}
	clients, err := s.screens.Clients(ctx, tmuxSession)
	if err != nil {
		log.Print(err) // The viewers known here still count.
		return false
	}
	for _, client := range clients {
		if !client.IgnoresSize && !s.viewers.ownsPID(client.PID) && client.UsedAt.After(usedAt) {
			return true
		}
	}
	return false
}

// viewerLeft ends a viewer's client. If all others yield, the one used last gets the window first.
func (s *Supervisor) viewerLeft(sessionRowID, tmuxSession string, gone *viewer) {
	if !s.viewers.remove(sessionRowID, gone) {
		return // Its successor ends the client.
	}
	defer gone.end()
	var latest *viewer
	for _, v := range s.viewers.of(sessionRowID) {
		if !v.isYielding() {
			return
		}
		if latest == nil || v.lastUse().After(latest.lastUse()) {
			latest = v
		}
	}
	if latest != nil && !s.otherUsedLater(context.Background(), sessionRowID, tmuxSession, latest) {
		latest.claim()
	}
}

func (v *viewer) bind(client viewClient, yields bool) {
	v.registry.addPID(client.PID())
	v.mu.Lock()
	v.client, v.yields = client, yields || v.superseded
	// A stream is known to tmux from the start: it has its first snapshot.
	v.hasDrawn = v.streaming
	claimDue, ended := v.streaming && v.claimDue, v.ended
	v.mu.Unlock()
	if ended {
		v.end()
		return
	}
	if claimDue {
		v.claim()
	}
	if v.streaming {
		v.endPredecessor()
	}
}

// end lets go of the client, and of a predecessor's.
func (v *viewer) end() {
	v.endPredecessor()
	v.mu.Lock()
	v.ended = true
	client := v.client
	v.mu.Unlock()
	if client != nil {
		_ = client.Close()
		v.registry.dropPID(client.PID())
	}
}

func (v *viewer) endPredecessor() {
	v.mu.Lock()
	predecessor := v.predecessor
	v.predecessor = nil
	v.mu.Unlock()
	if predecessor != nil {
		predecessor.end()
	}
}

// mute drops all input and sizes from now on. One that is just being handled is through when mute
// returns.
func (v *viewer) mute() {
	v.input.Lock()
	defer v.input.Unlock()
	v.muted = true
}

func (v *viewer) Read(p []byte) (int, error) {
	n, err := v.client.(attachClient).Read(p)
	v.drawn.Do(v.onDrawn)
	return n, err
}

// onDrawn runs with the first output: tmux knows the client now.
func (v *viewer) onDrawn() {
	v.mu.Lock()
	v.hasDrawn = true
	claimDue := v.claimDue
	v.mu.Unlock()
	if claimDue {
		v.claim()
	}
	v.endPredecessor()
}

var errReplaced = fmt.Errorf("supervisor: the page has attached again: %w", os.ErrClosed)

// terminalReply matches what a terminal sends without its user: changes of the focus, and
// answers to a program.
var terminalReply = regexp.MustCompile(`^\x1b(?:\[(?:[?>]|[IO]$|\d+;\d+R$)|[\]P])`)

func (v *viewer) Write(p []byte) (int, error) {
	v.input.Lock()
	defer v.input.Unlock()
	if v.muted {
		return 0, errReplaced
	}
	if !terminalReply.Match(p) {
		v.use()
	}
	if v.streaming {
		return v.client.(streamClient).Write(p)
	}
	return v.client.(attachClient).Write(p)
}

// claimAgain is the pause after which input of a stream's viewer claims the window anew: a
// tmux of the user's own may have had it meanwhile.
const claimAgain = time.Second

// use notes that the user is at this viewer. tmux gives the window to a client that gets input,
// but not to one that yields, and never to a stream. A claim that only makes sure of a window
// that the stream should have is not waited for: it takes a few milliseconds, and as a rule
// changes nothing.
func (v *viewer) use() {
	v.mu.Lock()
	now := time.Now()
	yields, again := v.yields, v.streaming && now.Sub(v.usedAt) > claimAgain
	v.usedAt = now
	v.mu.Unlock()
	switch {
	case yields:
		v.claim()
	case again:
		go v.reclaim()
	}
}

// reclaim claims the window anew for a stream that holds it, unless another took it meanwhile.
func (v *viewer) reclaim() {
	v.registry.window.Lock()
	defer v.registry.window.Unlock()
	v.mu.Lock()
	gone := v.yields || v.ended || v.client == nil
	client := v.client
	v.mu.Unlock()
	if gone {
		return
	}
	// Not under v.mu, which the next key needs.
	if err := client.(streamClient).Claim(); err != nil && !errors.Is(err, os.ErrClosed) {
		log.Print(err)
	}
}

func (v *viewer) SetSize(cols, rows uint16, claim bool) error {
	v.input.Lock()
	defer v.input.Unlock()
	if v.muted {
		return errReplaced
	}
	v.mu.Lock()
	v.size.cols, v.size.rows = cols, rows
	if !claim {
		defer v.mu.Unlock()
		return v.client.SetSize(cols, rows)
	}
	v.usedAt = time.Now()
	v.mu.Unlock()
	return v.takeWindow()
}

func (v *viewer) claim() {
	if err := v.takeWindow(); err != nil {
		log.Print(err)
	}
}

// takeWindow gives the window this viewer's size, and notes that the others do not have it.
func (v *viewer) takeWindow() error {
	v.registry.window.Lock()
	defer v.registry.window.Unlock()
	v.registry.takeFrom(v)
	if !v.streaming && v.yieldStreams != nil {
		v.yieldStreams()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.claimLocked()
}

// claimLocked tells tmux that the window is this viewer's.
func (v *viewer) claimLocked() error {
	if v.client == nil {
		v.claimDue, v.superseded = true, false
		return nil
	}
	if v.streaming {
		stream := v.client.(streamClient)
		// Noted first: a stream that holds the window sizes it with this, another only keeps it.
		if err := stream.SetSize(v.size.cols, v.size.rows); err != nil || !v.yields {
			return err
		}
		if err := stream.Claim(); err != nil {
			return err
		}
		v.yields, v.claimDue = false, false
		return nil
	}
	if v.yields {
		if !v.hasDrawn {
			v.claimDue = true
		} else if err := v.client.(attachClient).StopYielding(); err != nil {
			return err
		} else {
			v.yields, v.claimDue = false, false
		}
	}
	return v.client.SetSize(v.size.cols, v.size.rows)
}

func (v *viewer) lastUse() time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.usedAt
}

func (v *viewer) isYielding() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.yields && !v.claimDue
}

func (v *viewer) Close() error {
	v.onClose()
	return nil
}
