package jira

import (
	"slices"
	"strconv"
	"sync"
	"time"
)

// Jira's search is behind for a moment after a write, and shows the old values as if they were new. It
// is asked to look the named tickets up again, by their numbers, so those written lately are kept.
// https://developer.atlassian.com/cloud/jira/platform/search-and-reconcile/
const (
	writtenFor = 5 * time.Minute
	// maxReconcile is how many Jira takes in one search.
	maxReconcile = 50
)

// recent are the tickets written lately, the newest last.
type recent struct {
	mu  sync.Mutex
	now func() time.Time // set by NewCache in tests
	ids []written
}

type written struct {
	id int64
	at time.Time
}

func (r *recent) time() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// Wrote notes a ticket that is about to be changed, or was made, by the number that Jira gives it. It is
// noted before the change, which may arrive although no answer comes.
func (c *Client) Wrote(id string) {
	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil || number <= 0 {
		return
	}
	c.recent.mu.Lock()
	defer c.recent.mu.Unlock()
	c.recent.ids = slices.DeleteFunc(c.recent.ids, func(w written) bool { return w.id == number })
	c.recent.ids = append(c.recent.ids, written{number, c.recent.time()})
	c.recent.ids = c.recent.ids[max(0, len(c.recent.ids)-maxReconcile):]
}

// reconcile are the numbers to send with a search, nil if nothing was written lately.
func (c *Client) reconcile() (out []int64) {
	c.recent.mu.Lock()
	defer c.recent.mu.Unlock()
	now := c.recent.time()
	c.recent.ids = slices.DeleteFunc(c.recent.ids, func(w written) bool { return now.Sub(w.at) >= writtenFor })
	for _, w := range c.recent.ids {
		out = append(out, w.id)
	}
	return out
}
