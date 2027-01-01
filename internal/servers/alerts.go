package servers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	bellsPath  = "/api/notifications"
	listPath   = "/api/sessions/derived"
	maxAnswer  = 32 << 20
	askTimeout = 30 * time.Second
	// A bell can be a moment ahead of the list that says what waits, so after a new one that seems to be
	// answered it is soon looked again.
	soon = 3 * time.Second
	// lookEvery is how often it is looked whether something still waits, and the pause after a look that
	// failed. While nothing does, the bell says when to look, and idleEvery is for a wait that comes back.
	lookEvery = 30 * time.Second
	idleEvery = 2 * time.Minute
	// lookGap is the least time between two looks, however often it rings there.
	lookGap = time.Second
	// settled is how long a wait has to be gone before its bell goes: one can leave the list for a while,
	// such as while a finished agent has work in the background. The page hides it at once.
	settled = 10 * time.Minute

	// maxBells is how many bells a SessionBay keeps, and maxKey how long the key of one can be.
	maxBells = 50
	maxKey   = 300
	// maxID is the last whole number that a page can tell from the next.
	maxID = 1<<53 - 1

	maxBellText = 2000
	maxBellName = 200
)

// Link is what Alerts needs of a peer.Link.
type Link interface {
	Transport() http.RoundTripper
	Dial(context.Context) (net.Conn, error)
}

// Alerts brings what other servers announce to the bell and the devices of this one. The other
// server has decided what is worth an alert and when; here it is only looked at whether it still waits.
type Alerts struct {
	// Bell is nil where the bell is off.
	Bell *notifier.InApp
	// Notify is told all that waits at a server, and says of which it had not known.
	Notify func(server string, waits []notifier.RemoteWait) (news []string)
	Mark   func(server string, mark uint64) error
	// Wants says which kinds of alert the user wants here; nil wants all.
	Wants func(asks marker.Kind, sessionID string) bool

	// Soon, Gap and Settled are set by tests only.
	Soon, Gap, Settled time.Duration
}

// follower follows one server for as long as one link lasts.
type follower struct {
	*Alerts
	row  store.Server
	link Link
	// mark is the last bell that was dealt with.
	mark int64
	// owed are the keys of waits whose bell is not taken over yet although the mark is past it.
	owed map[string]bool
	// gone is since when a bell that was taken over tells of nothing that waits.
	gone map[string]time.Time
}

// Follow takes over the bells of a server until ctx ends, first those that rang while there was no
// link. It returns how far it came.
func (a *Alerts) Follow(ctx context.Context, row store.Server, link Link) int64 {
	f := &follower{Alerts: a, row: row, link: link, mark: row.BellMark, owed: map[string]bool{}, gone: map[string]time.Time{}}
	// Nobody knows any more what waits there.
	defer a.Notify(row.Key, nil)
	failed := ""
	for ctx.Err() == nil {
		err := f.listen(ctx)
		if ctx.Err() != nil {
			break
		}
		if said := err.Error(); said != failed {
			log.Printf("servers: %s: its alerts: %v", row.Key, err)
			failed = said
		}
		select {
		case <-ctx.Done():
		case <-time.After(lookEvery):
		}
	}
	return f.mark
}

// Only drops the bells of all servers but these.
func (a *Alerts) Only(rows []store.Server) {
	if a.Bell == nil {
		return
	}
	for _, b := range a.Bell.Recent(0) {
		if b.Server != "" && !slices.ContainsFunc(rows, func(row store.Server) bool { return row.Key == b.Server }) {
			a.Bell.Dismiss(b.ID)
		}
	}
}

// Forget drops all that is kept of a server's alerts.
func (a *Alerts) Forget(server string) {
	a.Notify(server, nil)
	if a.Bell != nil {
		a.Bell.Settle(server, func(notifier.Bell) bool { return false })
	}
}

// listen looks at once, and again at every bell. What a bell says is read with all the others, so that
// one that rings between two links is not missed.
func (f *follower) listen(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dialer := websocket.Dialer{HandshakeTimeout: askTimeout, Subprotocols: []string{"sessionbay"},
		NetDialContext: func(dial context.Context, _, _ string) (net.Conn, error) {
			conn, err := f.link.Dial(dial)
			if err == nil { // the handshake does not end with its context
				context.AfterFunc(ctx, func() { _ = conn.Close() })
			}
			return conn, err
		}}
	conn, response, err := dialer.DialContext(ctx, "ws://server"+bellsPath+"/ws", nil)
	if err != nil {
		if response != nil {
			return fmt.Errorf("the bell answered %d", response.StatusCode)
		}
		return errors.New("the bell cannot be reached")
	}
	defer conn.Close()
	conn.SetReadLimit(maxAnswer)
	rang, ended := make(chan struct{}, 1), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			if _, _, err := conn.NextReader(); err != nil {
				return
			}
			select {
			case rang <- struct{}{}:
			default:
			}
		}
	}()
	for {
		again, err := f.look(ctx)
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(cmp.Or(f.Gap, lookGap)):
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ended:
			return errors.New("the bell was closed")
		case <-rang:
		case <-time.After(again):
		}
	}
}

// waiting is what of a server's live list matters here. It only ever gains fields.
type waiting struct {
	NeedsYou []struct {
		Key string `json:"key"`
	} `json:"needs_you"`
	Sessions []struct {
		ID     string         `json:"id"`
		Paused *harness.Limit `json:"paused"`
	} `json:"sessions"`
}

func (w waiting) keys() map[string]bool {
	out := map[string]bool{}
	for _, one := range w.NeedsYou {
		out[one.Key] = true
	}
	for _, one := range w.Sessions {
		if one.Paused != nil {
			out[notifier.LimitKey(one.ID, *one.Paused)] = true
		}
	}
	return out
}

// look reads the bells and what waits, and says when to look again without being told.
func (f *follower) look(ctx context.Context) (again time.Duration, err error) {
	var bells struct{ Items []notifier.Bell }
	if err := f.ask(ctx, bellsPath, &bells); err != nil {
		return 0, err
	}
	var list waiting // after the bells, so that it knows of what they tell
	if err := f.ask(ctx, listPath, &list); err != nil {
		return 0, err
	}
	bells.Items = slices.DeleteFunc(bells.Items, func(b notifier.Bell) bool {
		return b.ID == 0 || b.ID > maxID || b.Key == "" || len(b.Key) > maxKey || b.Server != ""
	})
	slices.SortFunc(bells.Items, func(a, b notifier.Bell) int { return cmp.Compare(a.ID, b.ID) })
	bells.Items = bells.Items[max(0, len(bells.Items)-maxBells):]

	open := list.keys()
	again = idleEvery
	var waits []notifier.RemoteWait
	for _, b := range bells.Items {
		if open[b.Key] {
			// What waited before the server was first asked does not ring.
			waits = append(waits, notifier.RemoteWait{Event: f.event(b), Old: f.mark == store.NoBellMark})
			again = lookEvery
		}
	}
	for _, b := range bells.Items {
		if isNew := int64(b.ID) > f.mark; isNew && !open[b.Key] && !stands(b) { //nolint:gosec // up to maxID
			again = cmp.Or(f.Soon, soon)
		}
	}
	// First what to send, which is stored too: were the mark first, a stop in between would lose it.
	for _, key := range f.Notify(f.row.Key, waits) {
		f.owed[key] = true
	}
	err = f.take(bells.Items, open)
	if len(f.gone) > 0 {
		again = min(again, cmp.Or(f.Settled, settled))
	}
	return again, err
}

// stands reports a bell that tells of no wait, and stays until the user dismisses it.
func stands(b notifier.Bell) bool {
	return b.Asks == notifier.Limited || b.Asks == marker.Message && b.SessionID == ""
}

// take puts into the bell of this server what is new and says something still. A bell that seemed to be
// answered when the mark passed it is taken when its wait comes back.
func (f *follower) take(bells []notifier.Bell, open map[string]bool) error {
	isFirst := f.mark == store.NoBellMark
	there := map[string]bool{}
	if f.Bell != nil {
		for _, b := range f.Bell.Recent(0) {
			there[b.Key] = true
		}
	}
	for _, b := range bells {
		key, id := f.key(b), int64(b.ID) //nolint:gosec // up to maxID
		isNew := id > f.mark
		if f.Bell != nil && !there[key] && (open[b.Key] && (isNew || f.owed[key]) || isNew && stands(b) && !isFirst) {
			// The kind as it is here, where an unknown one is a dialog. One that is off is passed
			// over, and the mark moves on, so that it does not appear later.
			if shown := f.clean(b); f.Wants == nil || f.Wants(shown.Asks, shown.SessionID) {
				if err := f.Bell.Import(f.row.Key, b.ID, shown); err != nil {
					return err
				}
				f.mark, there[key] = max(f.mark, id), true // Import has stored the mark
			}
		}
		delete(f.owed, key)
	}
	f.settle(open)
	mark := max(f.mark, 0)
	if len(bells) > 0 {
		mark = max(mark, int64(bells[len(bells)-1].ID)) //nolint:gosec // up to maxID
	}
	if mark == f.mark {
		return nil
	}
	if err := f.Mark(f.row.Key, uint64(mark)); err != nil { //nolint:gosec // never below 0
		return err
	}
	f.mark = mark
	return nil
}

// settle removes the bells of what was answered there.
func (f *follower) settle(open map[string]bool) {
	if f.Bell == nil {
		return
	}
	still := map[string]time.Time{}
	f.Bell.Settle(f.row.Key, func(b notifier.Bell) bool {
		if stands(b) || open[strings.TrimPrefix(b.Key, f.row.Key+"~")] {
			return true
		}
		since, ok := f.gone[b.Key]
		if !ok {
			since = time.Now()
		}
		still[b.Key] = since
		return time.Since(since) < cmp.Or(f.Settled, settled)
	})
	f.gone = still
}

// key is what a bell of the server is called here.
func (f *follower) key(b notifier.Bell) string { return f.row.Key + "~" + b.Key }

var (
	idPattern   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	kindPattern = []marker.Kind{marker.Question, marker.Dialog, marker.Plan, marker.Message, notifier.Limited}
)

// clean is a bell of another machine as it may be shown and stored here.
func (f *follower) clean(b notifier.Bell) notifier.Bell {
	id := func(text string) string {
		if idPattern.MatchString(text) {
			return text
		}
		return ""
	}
	out := notifier.Bell{
		Key: f.key(b), Timestamp: b.Timestamp, Title: notifier.Plain(b.Title, maxBellName), LedgerID: id(b.LedgerID), SessionID: id(b.SessionID),
		Cwd: notifier.Plain(b.Cwd, maxBellText), TicketKey: id(b.TicketKey), Asks: b.Asks, Prompt: notifier.Plain(b.Prompt, maxBellText),
		Message: notifier.Plain(b.Message, maxBellText), InTerminal: b.InTerminal,
	}
	if !slices.Contains(kindPattern, b.Asks) { // of a newer SessionBay; it is certain only that it waits
		out.Asks = marker.Dialog
	}
	return out
}

func (f *follower) event(b notifier.Bell) notifier.Event {
	b = f.clean(b)
	return notifier.Event{
		Key: b.Key, Title: b.Title, Message: b.Message, Prompt: b.Prompt, Cwd: b.Cwd, LedgerID: b.LedgerID, SessionID: b.SessionID,
		TicketKey: b.TicketKey, Asks: b.Asks, InTerminal: b.InTerminal, Server: f.row.Key, ServerName: f.row.Name,
	}
}

func (f *follower) ask(ctx context.Context, path string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://server"+path, nil)
	if err != nil {
		return err
	}
	response, err := f.link.Transport().RoundTrip(request)
	if err != nil {
		return errors.New("it did not answer")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("it answered %d", response.StatusCode)
	}
	// No error holds what was read.
	if json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(into) != nil {
		return errors.New("its answer makes no sense")
	}
	return nil
}

var _ Link = (*peer.Link)(nil)
