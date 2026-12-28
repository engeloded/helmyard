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

	"github.com/engeloded/helmyard/internal/harness"
	"github.com/engeloded/helmyard/internal/marker"
	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/peer"
	"github.com/engeloded/helmyard/internal/store"
)

const (
	bellsPath  = "/api/notifications"
	listPath   = "/api/sessions/derived"
	maxAnswer  = 32 << 20
	askTimeout = 30 * time.Second
	// unsure is how long a bell can be ahead of the list that says what waits.
	unsure = 3 * time.Second
	// lookEvery is how often it is looked again whether something still waits, and the pause after a look
	// that failed. While nothing waits, the bell alone says when to look, and idleEvery is for a doubt.
	lookEvery = 30 * time.Second
	idleEvery = 5 * time.Minute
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
	Bell   *notifier.InApp
	Notify func(server string, waits []notifier.RemoteWait)
	Mark   func(server string, mark uint64) error

	// Unsure is set by tests only.
	Unsure time.Duration
}

// follower follows one server for as long as one link lasts.
type follower struct {
	*Alerts
	row  store.Server
	link Link
	mark int64
	// seen is when a bell was first read of which it is not known whether it waits.
	seen map[uint64]time.Time
}

// Follow takes over the bells of a server until ctx ends, first those that rang while there was no
// link. It returns how far it came.
func (a *Alerts) Follow(ctx context.Context, row store.Server, link Link) int64 {
	f := &follower{Alerts: a, row: row, link: link, mark: row.BellMark, seen: map[uint64]time.Time{}}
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
	dialer := websocket.Dialer{HandshakeTimeout: askTimeout, Subprotocols: []string{"helmyard"},
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return f.link.Dial(ctx) }}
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
	bells.Items = slices.DeleteFunc(bells.Items, func(b notifier.Bell) bool { return b.ID == 0 || b.ID > maxID || b.Key == "" || b.Server != "" })
	slices.SortFunc(bells.Items, func(a, b notifier.Bell) int { return cmp.Compare(a.ID, b.ID) })
	open := list.keys()
	again = idleEvery
	due := len(bells.Items) // the first bell of which nothing is known yet
	for i, b := range bells.Items {
		if int64(b.ID) > f.mark && !open[b.Key] && !stands(b) && f.isUnsure(b.ID) { //nolint:gosec // up to maxID
			due, again = i, cmp.Or(f.Unsure, unsure)
			break
		}
	}
	isFirst := f.mark == store.NoBellMark
	if isFirst && due < len(bells.Items) {
		return again, nil
	}
	var waits []notifier.RemoteWait
	for _, b := range bells.Items {
		if open[b.Key] {
			waits = append(waits, notifier.RemoteWait{Event: f.event(b), Old: isFirst || int64(b.ID) <= f.mark}) //nolint:gosec // up to maxID
		}
	}
	if len(waits) > 0 {
		again = min(again, lookEvery)
	}
	// First what to send, which is stored too: were the mark first, a stop in between would lose it.
	f.Notify(f.row.Key, waits)
	return again, f.take(bells.Items[:due], open)
}

func (f *follower) isUnsure(id uint64) bool {
	first, ok := f.seen[id]
	if !ok {
		first = time.Now()
		f.seen[id] = first
	}
	return time.Since(first) < cmp.Or(f.Unsure, unsure)
}

// stands reports a bell that tells of no wait, and stays until the user dismisses it.
func stands(b notifier.Bell) bool {
	return b.Asks == notifier.Limited || b.Asks == marker.Message && b.SessionID == ""
}

// take puts the new bells into the one of this server, those that say something still, and drops
// what was answered there.
func (f *follower) take(bells []notifier.Bell, open map[string]bool) error {
	mark := max(f.mark, 0)
	for _, b := range bells {
		id := int64(b.ID) //nolint:gosec // up to maxID
		if id <= f.mark {
			continue
		}
		if f.Bell != nil && (open[b.Key] || stands(b)) {
			if err := f.Bell.Import(f.row.Key, b.ID, f.clean(b)); err != nil {
				return err
			}
		}
		mark = id
		delete(f.seen, b.ID)
	}
	if f.Bell != nil {
		f.Bell.Settle(f.row.Key, func(b notifier.Bell) bool { return stands(b) || open[strings.TrimPrefix(b.Key, f.row.Key+"~")] })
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
		Key: f.row.Key + "~" + b.Key, Timestamp: b.Timestamp, Title: notifier.Plain(b.Title, maxBellName), LedgerID: id(b.LedgerID), SessionID: id(b.SessionID),
		Cwd: notifier.Plain(b.Cwd, maxBellText), TicketKey: id(b.TicketKey), Asks: b.Asks, Prompt: notifier.Plain(b.Prompt, maxBellText),
		Message: notifier.Plain(b.Message, maxBellText), InTerminal: b.InTerminal,
	}
	if !slices.Contains(kindPattern, b.Asks) { // of a newer Helmyard; it is certain only that it waits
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
