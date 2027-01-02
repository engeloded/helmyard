package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	contain "github.com/engeloded/sessionbay/internal/guard" // guard is who may ask, here
	"github.com/engeloded/sessionbay/internal/overview"
	"github.com/engeloded/sessionbay/internal/store"
)

const (
	eventPage    = 100
	maxEventPage = 500
	// maxEventWait is how long one request can wait for an event, in seconds.
	maxEventWait = 60
)

// Event is one thing that happened to a session. This and Progress are a contract with scripts
// and skills: fields are added, and none is changed.
type Event struct {
	// ID rises with every event. Reading on after the last one misses nothing.
	ID     uint64           `json:"id"`
	At     time.Time        `json:"at"`
	Kind   store.SignalKind `json:"kind"`
	Reason string           `json:"reason,omitempty"`
	// Session is the id in this app, as in the list of sessions.
	Session  string `json:"session"`
	Name     string `json:"name"`
	GroupKey string `json:"group_key"`
	// Stands says that the session is still as the event left it.
	Stands bool `json:"stands"`
}

// signalTable is the routes of what sessions tell others.
func (s *Server) signalTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/events":      s.events,
		"GET /api/events/ws":   s.eventStream,
		"GET /api/progress":    s.listProgress,
		"PATCH /api/progress":  s.patchProgress,
		"DELETE /api/progress": s.dropProgress,
	}
}

// eventQuery is which events a request is about. Its group is looked up for each answer, since
// sessions come and go.
type eventQuery struct {
	filter         store.SignalFilter
	session, group string
}

func positive(query url.Values, name string, otherwise, most uint64) (uint64, error) {
	if !query.Has(name) {
		return otherwise, nil
	}
	n, err := strconv.ParseUint(query.Get(name), 10, 63)
	if err != nil || n > most {
		return 0, invalidRequest(name + " must be a number from 0 to " + strconv.FormatUint(most, 10))
	}
	return n, nil
}

const maxEventID = 1<<63 - 1

func (s *Server) eventQuery(query url.Values) (q eventQuery, err error) {
	if q.filter.After, err = positive(query, "after", 0, maxEventID); err != nil {
		return q, err
	}
	limit, err := positive(query, "limit", eventPage, maxEventPage)
	if err != nil {
		return q, err
	}
	if limit <= maxEventPage { // positive refused more; said again where the number gets smaller
		q.filter.Limit = max(1, int(limit))
	}
	q.filter.Standing = query.Get("standing") == "true"
	for kind := range strings.SplitSeq(query.Get("kind"), ",") {
		if kind == "" {
			continue
		}
		if !slices.Contains(store.SignalKinds, store.SignalKind(kind)) {
			return q, invalidRequest("there is no such kind of event")
		}
		q.filter.Kinds = append(q.filter.Kinds, store.SignalKind(kind))
	}
	q.session, q.group = query.Get("session"), query.Get("group")
	return q, nil
}

// read answers the query from the ledger.
func (s *Server) readEvents(ctx context.Context, q eventQuery) ([]Event, uint64, error) {
	rows, view, err := s.view()
	if err != nil {
		return nil, 0, err
	}
	byID := make(map[string]store.Session, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	if q.session != "" {
		if _, ok := byID[q.session]; !ok {
			return nil, 0, store.ErrNotFound
		}
	}
	if q.group, err = s.groupKey(view, q.group); err != nil {
		return nil, 0, err
	}
	if q.session != "" || q.group != "" {
		q.filter.Sessions = []string{}
		for _, row := range rows {
			if (q.session == "" || row.ID == q.session) && (q.group == "" || view.GroupOf(row.ID).Key == q.group) {
				q.filter.Sessions = append(q.filter.Sessions, row.ID)
			}
		}
	}
	found, last, err := s.cfg.Store.Signals(ctx, q.filter)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Event, 0, len(found))
	for _, one := range found {
		row, ok := byID[one.SessionID]
		if !ok {
			// It was made since the sessions were read.
			if row, err = s.cfg.Store.GetSession(one.SessionID); err != nil {
				continue // and deleted
			}
		}
		out = append(out, Event{ID: one.ID, At: one.At, Kind: one.Kind, Reason: one.Reason, Session: one.SessionID,
			Name: overview.Name(row), GroupKey: view.GroupOf(one.SessionID).Key, Stands: one.Stands})
	}
	return out, last, nil
}

// closing makes a context end with the server or the login.
type closing struct{ cancel context.CancelFunc }

func (c *closing) Close() error { c.cancel(); return nil }

// events answers what happened after an id, oldest first. With wait it holds the request until
// there is something, or for that many seconds.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	query, err := s.eventQuery(r.URL.Query())
	if err != nil {
		writeError(w, r, err)
		return
	}
	wait, err := positive(r.URL.Query(), "wait", 0, maxEventWait)
	if err != nil {
		writeError(w, r, err)
		return
	}
	done, ok := s.gate.begin()
	if !ok {
		writeError(w, r, errDaemonStopping)
		return
	}
	defer done()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer s.hold(r, &closing{cancel})()
	timeout := time.NewTimer(time.Duration(wait) * time.Second)
	defer timeout.Stop()
	for over := wait == 0; ; {
		news := s.cfg.Store.SignalsChanged()
		found, last, err := s.readEvents(ctx, query)
		if ctx.Err() != nil {
			writeError(w, r, errDaemonStopping)
			return
		}
		if err != nil {
			writeError(w, r, err)
			return
		}
		if over || len(found) > 0 {
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, map[string]any{"items": found, "last": last})
			return
		}
		select {
		case <-news:
		case <-timeout.C:
			over = true
		case <-ctx.Done():
		}
	}
}

// eventStream sends each event as it happens, after those since the id that after names. Without
// it, it begins now.
func (s *Server) eventStream(w http.ResponseWriter, r *http.Request) {
	query, err := s.eventQuery(r.URL.Query())
	if err == nil && !r.URL.Query().Has("after") {
		_, query.filter.After, err = s.cfg.Store.Signals(r.Context(), store.SignalFilter{After: maxEventID, Limit: 1})
	}
	if err == nil && query.session != "" {
		_, err = s.cfg.Store.GetSession(query.session)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	subscribe := func() (<-chan Event, func()) {
		ctx, cancel := context.WithCancel(context.Background())
		events := make(chan Event)
		go func() {
			defer close(events)
			_ = contain.Do("following events", func() error { s.followEvents(ctx, query, events); return nil })
		}()
		return events, cancel
	}
	stream(s, w, r, subscribe, func(e Event) ([]byte, error) {
		return json.Marshal(map[string]any{"type": "event", "data": e})
	})
}

// followEvents hands over every event that matches until ctx ends or its session is deleted.
func (s *Server) followEvents(ctx context.Context, query eventQuery, to chan<- Event) {
	for {
		news := s.cfg.Store.SignalsChanged()
		found, last, err := s.readEvents(ctx, query)
		if err != nil {
			if status, _ := classify(err); status == http.StatusInternalServerError && ctx.Err() == nil {
				log.Printf("api: events: %v", err)
			}
			return
		}
		for _, one := range found {
			select {
			case to <- one:
			case <-ctx.Done():
				return
			}
		}
		query.filter.After = last
		if len(found) > 0 {
			continue // there can be more
		}
		select {
		case <-news:
		case <-ctx.Done():
			return
		}
	}
}
