package tracker

import (
	"context"
	"sync"
	"time"
)

const (
	// shelfFresh is the age up to which a list is given out as it is.
	shelfFresh = time.Minute
	// shelfWait is how long a source that failed is left alone, unless it says itself or the user asks.
	shelfWait  = 30 * time.Second
	fetchLimit = time.Minute
	// maxLists bounds the lists that are remembered, which searches would add to without end.
	maxLists = 40
)

// Shelf remembers the last lists of a source that is slow to ask. An old list is given out at
// once while a new one is read, and stays when that fails. The zero value is ready.
type Shelf struct {
	// Now is set by tests only.
	Now func() time.Time

	mu      sync.Mutex
	lists   map[string]*shelved
	changed time.Time
}

type shelved struct {
	listing Listing
	known   bool // listing holds an answer
	due     bool // it has to be read again before it is given out
	reading chan struct{}
	used    time.Time
	retry   time.Time
}

func (s *Shelf) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Get returns the list called name. fetch reads it anew, at most once at a time.
func (s *Shelf) Get(ctx context.Context, name string, fresh bool, fetch func(context.Context) ([]Ticket, bool, error)) (Listing, error) {
	s.mu.Lock()
	if s.lists == nil {
		s.lists = map[string]*shelved{}
	}
	list := s.lists[name]
	if list == nil {
		s.makeRoom()
		list = &shelved{}
		s.lists[name] = list
	}
	now := s.now()
	list.used = now
	old := list.listing.FetchedAt == nil || now.Sub(*list.listing.FetchedAt) >= shelfFresh
	failed := list.listing.Problem != nil
	wanted := !list.known || list.due || fresh || old || failed
	if now.Before(list.retry) && (s.limited(list) || !fresh && !list.due) {
		wanted = false
	}
	if wanted {
		s.start(ctx, list, fetch)
	}
	reading, wait := list.reading, waits(list, fresh)
	s.mu.Unlock()
	// A read that began before a write is not the list after it: then one more is waited for.
	for again := false; reading != nil && wait; {
		select {
		case <-reading:
		case <-ctx.Done():
			return Listing{}, Fail(Timeout, "The tickets did not come in time.")
		}
		s.mu.Lock()
		reading = nil
		if list.due && !s.limited(list) {
			// After the second one it is read on, and the caller is told that it is.
			s.start(ctx, list, fetch)
			if !again {
				reading, again = list.reading, true
			}
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := list.listing
	out.Loading = list.reading != nil
	if out.Items == nil {
		out.Items = []Ticket{}
	}
	return out, nil
}

// start reads the list anew, unless that is under way. The lock is held.
func (s *Shelf) start(ctx context.Context, list *shelved, fetch func(context.Context) ([]Ticket, bool, error)) {
	if list.reading == nil {
		list.reading = make(chan struct{})
		go s.fetch(context.WithoutCancel(ctx), list, fetch)
	}
}

// limited says whether the source asked to wait, and the time is not over. The lock is held.
func (s *Shelf) limited(list *shelved) bool {
	p := list.listing.Problem
	return p != nil && p.Reason == Limited && s.now().Before(list.retry)
}

// waits says whether the caller waits for the answer that is on its way. The lock is held.
func waits(list *shelved, fresh bool) bool { return !list.known || list.due || fresh }

func (s *Shelf) fetch(ctx context.Context, list *shelved, fetch func(context.Context) ([]Ticket, bool, error)) {
	ctx, cancel := context.WithTimeout(ctx, fetchLimit)
	defer cancel()
	s.mu.Lock()
	list.due = false // a change from now on is not in this answer
	s.mu.Unlock()
	items, truncated, err := fetch(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	list.known, s.changed = true, now
	if err != nil {
		e, since := As(err), &now
		if p := list.listing.Problem; p != nil {
			since = p.Since
		}
		list.retry = now.Add(max(e.Wait, shelfWait))
		problem := &Problem{Reason: e.Reason, Message: e.Message, Since: since}
		if e.Wait > 0 {
			at := list.retry
			problem.RetryAt = &at
		}
		list.listing.Problem = problem
	} else {
		list.listing, list.retry = Listing{Items: items, Truncated: truncated, FetchedAt: &now}, time.Time{}
	}
	close(list.reading)
	list.reading = nil
}

// Outdate has every list read again before it is given out, as after a write.
func (s *Shelf) Outdate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, list := range s.lists {
		list.due = true
	}
	s.changed = s.now().UTC()
}

// Changed is when a list last came or was outdated.
func (s *Shelf) Changed() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// Find returns the ticket from the newest list that has it, and when that was read.
func (s *Shelf) Find(key string) (found Ticket, at time.Time, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, list := range s.lists {
		read := list.listing.FetchedAt
		if read == nil || ok && !read.After(at) {
			continue
		}
		for _, t := range list.listing.Items {
			if t.Key == key {
				found, at, ok = t, *read, true
				break
			}
		}
	}
	return found, at, ok
}

// makeRoom forgets the list that was not asked for the longest. The lock is held.
func (s *Shelf) makeRoom() {
	if len(s.lists) < maxLists {
		return
	}
	oldest := ""
	for name, list := range s.lists {
		if list.reading == nil && (oldest == "" || list.used.Before(s.lists[oldest].used)) {
			oldest = name
		}
	}
	delete(s.lists, oldest)
}
