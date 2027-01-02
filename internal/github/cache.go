package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
)

const (
	refreshEvery = 5 * time.Minute
	runningEvery = time.Minute
	soonEvery    = 30 * time.Second
	lowEvery     = 15 * time.Minute
	lowQuota     = 500
	// soonTimes bounds how often in a row an unknown mergeability hurries the next read.
	soonTimes = 5
	// fresh is how young an outcome hurries it, and busy how long a check that runs does.
	freshOutcome = 3 * time.Minute
	busyFor      = 2 * time.Hour
	staleOnOpen  = 30 * time.Second
	buttonEvery  = 10 * time.Second
	fixedWait    = 5 * time.Minute // after a login or a program that cannot be used
	firstBackoff = time.Minute
	maxBackoff   = 30 * time.Minute
	stepEvery    = time.Second
	maxFile      = 8 << 20
)

// Problem is why the list is not newer.
type Problem struct {
	Reason  Reason     `json:"reason"`
	Message string     `json:"message"`
	Since   time.Time  `json:"since"` // the first failure in a row
	RetryAt *time.Time `json:"retry_at,omitempty"`
	// MustWait says that GitHub is not asked before RetryAt, also not by the user.
	MustWait bool `json:"must_wait,omitempty"`
}

// data is what was read. It is replaced whole and never changed, so that those who were given it can
// read it without a lock.
type data struct {
	Login     string    `json:"login"`
	Host      string    `json:"host,omitempty"`
	FetchedAt time.Time `json:"fetched_at,omitzero"`
	Items     []Pull    `json:"items"`
	Truncated bool      `json:"truncated,omitempty"`
	Partial   bool      `json:"partial,omitempty"`
}

type cacheFile struct {
	data
	Memory memory `json:"memory"`
	Gaps   gaps   `json:"gaps,omitzero"`
}

// gaps says of each list since when a part of it was never seen: the time of a first read that did not
// hold all of it, zero once a read did. What shows up then is not news, unless it was opened after
// that time.
type gaps struct {
	Mine   time.Time `json:"mine,omitzero"`
	Review time.Time `json:"review,omitzero"`
}

// unseen says that one of which nothing is known can be one that was left out.
func unseen(since time.Time, n node, known memory) bool {
	_, there := known[n.ID]
	return !there && !since.IsZero() && !n.CreatedAt.After(since)
}

// State is what is known, how old it is and what is being done about it.
type State struct {
	data
	// Installed says that gh is there, and On that the user asked for this.
	Installed, On bool
	Problem       *Problem
	Refreshing    bool
	// ChangedAt moves when the list or the problem did.
	ChangedAt time.Time
}

// Options is what a Cache needs.
type Options struct {
	Client *Client
	// File is where the list and what was seen are kept between runs.
	File string
	// On is what the user chose.
	On bool
	// Host is GH_HOST, "" for GitHub itself.
	Host string
	// Alerts takes all that is true now, after each read and nothing when this is turned off.
	Alerts func([]Alert)

	// The rest is set by tests only.
	Now    func() time.Time
	Jitter func() float64 // from 0 up to 1
}

// Cache keeps the pull requests and says when to ask again. Its methods can be called while Run or
// Step works, and none of them but those two waits for GitHub.
type Cache struct {
	client *Client
	file   string
	host   string
	alerts func([]Alert)
	now    func() time.Time
	jitter func() float64
	wake   chan struct{}

	// applying keeps the end of a read and Turn apart. It is taken before mu.
	applying sync.Mutex

	mu      sync.Mutex
	on      bool
	gen     int // moves with Turn, so that an older read is dropped
	cancel  context.CancelFunc
	data    data
	memory  memory // nil before the first read, which then is silent
	gaps    gaps
	problem *Problem
	changed time.Time

	forced, opened, running, waits bool
	next, last, button             time.Time
	every                          time.Duration
	failures, unknowns             int
	logged                         Reason
}

// NewCache returns the cache, filled from the file of an earlier run. With it off there is no file.
func NewCache(o Options) *Cache {
	if o.Now == nil {
		// Without the monotonic clock, so that the time of a sleep counts.
		o.Now = func() time.Time { return time.Now().Round(0) }
	}
	if o.Jitter == nil {
		o.Jitter = rand.Float64
	}
	c := &Cache{client: o.Client, file: o.File, host: o.Host, alerts: o.Alerts, now: o.Now, jitter: o.Jitter, wake: make(chan struct{}, 1), on: o.On, every: refreshEvery}
	if c.alerts == nil {
		c.alerts = func([]Alert) {}
	}
	if err := removeLeftovers(filepath.Dir(o.File)); err != nil {
		log.Printf("github: %v", err)
	}
	if !o.On {
		c.remove()
		return c
	}
	if kept, ok := load(o.File); ok && kept.Host == o.Host {
		c.data, c.memory, c.gaps = kept.data, kept.Memory, kept.Gaps
	}
	c.changed = o.Now().UTC()
	return c
}

// State is what is known now.
func (c *Cache) State() State {
	installed := c.installed()
	c.mu.Lock()
	defer c.mu.Unlock()
	s := State{data: c.data, Installed: installed, On: c.on, Problem: c.problem, ChangedAt: c.changed}
	s.Refreshing = c.on && (c.running || c.forced || c.opened && c.due(c.now()))
	return s
}

func (c *Cache) installed() bool {
	_, err := c.client.Program()
	return err == nil
}

// Installed reports whether gh is there.
func (c *Cache) Installed() bool { return c.installed() }

// Open says that the user looks at the list: an old one is then read again.
func (c *Cache) Open() {
	c.mu.Lock()
	c.opened = c.on
	c.mu.Unlock()
	c.poke()
}

// Retry asks for a read now, unless one was asked for a moment ago or GitHub said to wait.
func (c *Cache) Retry() {
	c.mu.Lock()
	now := c.now()
	ok := c.on && (c.button.IsZero() || now.Sub(c.button) >= buttonEvery) && !(c.waits && now.Before(c.next))
	if ok {
		c.button, c.forced = now, true
	}
	c.mu.Unlock()
	if ok {
		c.poke()
	}
}

// Turn starts or stops asking. Off cancels a gh that runs and forgets all, also the file.
func (c *Cache) Turn(on bool) {
	c.applying.Lock()
	defer c.applying.Unlock()
	c.mu.Lock()
	if c.on == on {
		c.mu.Unlock()
		return
	}
	c.on, c.gen = on, c.gen+1
	if c.cancel != nil {
		c.cancel()
	}
	c.data, c.memory, c.gaps, c.problem, c.changed = data{}, nil, gaps{}, nil, c.now().UTC()
	c.forced, c.opened, c.waits, c.failures, c.unknowns, c.logged = false, false, false, 0, 0, ""
	c.last, c.next, c.button, c.every = time.Time{}, time.Time{}, time.Time{}, refreshEvery
	c.mu.Unlock()
	if on {
		c.poke()
		return
	}
	c.remove()
	c.alerts(nil)
}

func (c *Cache) remove() {
	if err := os.Remove(c.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("github: the list of pull requests is not removed: %v", err)
	}
}

func (c *Cache) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Run reads when it is time, until ctx ends.
func (c *Cache) Run(ctx context.Context) {
	tick := time.NewTicker(stepEvery)
	defer tick.Stop()
	for ctx.Err() == nil {
		c.Step(ctx)
		select {
		case <-ctx.Done():
		case <-tick.C:
		case <-c.wake:
		}
	}
}

// due says whether to ask GitHub now. The lock is held.
func (c *Cache) due(now time.Time) bool {
	switch {
	case !c.on:
		return false
	case c.forced && !(c.waits && now.Before(c.next)):
		return true
	case c.problem != nil:
		return !now.Before(c.next)
	case c.last.IsZero() || now.Sub(c.last) >= c.every:
		return true
	}
	// With little of the quota left, looking at the page hurries nothing; the button still does.
	return c.opened && c.every != lowEvery && now.Sub(c.last) >= staleOnOpen
}

// Step reads when it is time. One goroutine calls it at a time.
func (c *Cache) Step(ctx context.Context) {
	c.mu.Lock()
	now := c.now()
	due := c.due(now)
	c.opened = false
	if !due {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.running, c.forced, c.last, c.cancel = true, false, now, cancel
	gen := c.gen
	c.mu.Unlock()

	found, failed := c.client.guardedRead(ctx)

	c.applying.Lock()
	defer c.applying.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running, c.cancel = false, nil
	if gen != c.gen || ctx.Err() != nil {
		return // turned off meanwhile, or the daemon stops
	}
	if failed != nil {
		c.fail(failed)
		return
	}
	if guard.Do("taking the pull requests", func() error { c.take(found); return nil }) != nil {
		c.fail(failure(ReasonBadAnswer))
	}
}

// fail notes why the list stays as it was. The lock is held.
func (c *Cache) fail(failed *Error) {
	now := c.now()
	var wait time.Duration
	c.failures++
	switch failed.Reason {
	case ReasonNoProgram, ReasonAuth, ReasonForbidden:
		wait = fixedWait
	case ReasonRateLimited:
		wait = failed.Wait
	default:
		wait = min(firstBackoff<<min(c.failures-1, 10), maxBackoff)
		wait += time.Duration(float64(wait) * 0.1 * c.jitter())
	}
	c.next, c.waits = now.Add(wait), failed.Reason == ReasonRateLimited
	at := c.next.UTC()
	p := &Problem{Reason: failed.Reason, Message: failed.Message(), Since: now.UTC(), RetryAt: &at, MustWait: c.waits}
	if c.problem != nil {
		p.Since = c.problem.Since
	}
	if c.problem == nil || c.problem.Reason != p.Reason {
		c.changed = now.UTC()
	}
	c.problem = p
	if c.logged != failed.Reason {
		c.logged = failed.Reason
		log.Print(failed)
	}
}

// take makes an answer the list. The file is written before the alerts are handed over, so that a
// stop in between rings once, and the list moves only after them, so that who reads it then sees the
// bells as they are. Both locks are held; mu is let go of for the writing.
func (c *Cache) take(found answer) {
	now := c.now()
	silent := c.memory == nil || found.login != c.data.Login
	before := c.memory
	if silent {
		before = memory{}
	}
	previous := map[string]*Pull{}
	for _, p := range c.data.Items {
		previous[p.ID] = &p
	}
	seen, items, unknown := memory{}, []Pull{}, false
	var alerts []Alert
	every := refreshEvery
	add := func(one classified, headSince time.Time, quiet bool) {
		e := before.note(one, headSince, quiet, now)
		seen[one.ID] = e
		if e.Outcome != "" && !e.Old {
			at := e.Since.UTC()
			one.Since = &at
			if now.Sub(e.Since) < freshOutcome {
				every = min(every, soonEvery)
			}
		}
		if one.Group == GroupRunning && now.Sub(e.Changed) < busyFor {
			every = min(every, runningEvery)
		}
		items = append(items, one.Pull)
		if a, ok := alertOf(one.Pull, e, now); ok {
			alerts = append(alerts, a)
		}
	}
	wholeMine, wholeReview := !found.partial && found.mineTotal <= wanted, !found.partial && found.reviewTotal <= wanted
	left := c.gaps
	if silent {
		left = gaps{Mine: now.UTC(), Review: now.UTC()}
	}
	for _, n := range found.mine {
		quiet := silent || unseen(left.Mine, n, before)
		headSince := before.headSince(n, quiet, now)
		old := previous[n.ID]
		one, ok := classify(n, old, old != nil && before[n.ID].Head == n.HeadOid, headSince, now)
		if ok {
			unknown = unknown || one.unknown
			add(one, headSince, quiet)
		}
	}
	for _, n := range found.review {
		if one, ok := basic(n, RoleReview); ok {
			add(one, time.Time{}, silent || unseen(left.Review, n, before))
		}
	}
	if unknown {
		c.unknowns++
		if c.unknowns <= soonTimes {
			every = min(every, soonEvery)
		}
	} else {
		c.unknowns = 0
	}
	if found.remaining >= 0 && found.remaining < lowQuota {
		every = lowEvery
	}
	if wholeMine {
		left.Mine = time.Time{}
	}
	if wholeReview {
		left.Review = time.Time{}
	}
	complete := wholeMine && wholeReview
	next := data{
		Login: found.login, Host: c.host, FetchedAt: now.UTC(), Items: items,
		Truncated: found.mineTotal > wanted || found.reviewTotal > wanted, Partial: found.partial,
	}
	kept := before.merge(seen, complete, now)
	moved := c.problem != nil || c.data.FetchedAt.IsZero() || next.Login != c.data.Login || next.Truncated != c.data.Truncated ||
		next.Partial != c.data.Partial || !reflect.DeepEqual(next.Items, c.data.Items)

	func() {
		c.mu.Unlock()
		defer c.mu.Lock() // also after a panic, since Step goes on with it
		if err := save(c.file, cacheFile{next, kept, left}); err != nil {
			log.Printf("github: the list of pull requests is not saved: %v", err)
		}
		c.alerts(alerts)
	}()
	c.data, c.memory, c.gaps, c.every = next, kept, left, every
	c.problem, c.waits, c.failures, c.logged = nil, false, 0, ""
	if moved {
		c.changed = now.UTC()
	}
}

// load reads the file of an earlier run. One that cannot be read is as none.
func load(path string) (cacheFile, bool) {
	var file cacheFile
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return file, false
	}
	if err == nil {
		defer f.Close()
		var raw []byte
		if raw, err = io.ReadAll(io.LimitReader(f, maxFile)); err == nil {
			err = json.Unmarshal(raw, &file)
		}
	}
	if err != nil {
		// The cause could quote the file.
		log.Print("github: the list of pull requests cannot be read and is ignored")
		return cacheFile{}, false
	}
	if file.Memory == nil {
		file.Memory = memory{}
	}
	file.Items = slices.DeleteFunc(file.Items, func(p Pull) bool { return !idShape.MatchString(p.ID) })
	return file, true
}

// tempPrefix starts the name of the file that a new one is written to.
const tempPrefix = ".pulls-cache-"

// removeLeftovers deletes what a save that was cut short left in the folder.
func removeLeftovers(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), tempPrefix) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// save writes the file anew, readable by the user alone.
func save(path string, file cacheFile) error {
	raw, err := json.Marshal(file)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), tempPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // it is gone once renamed
	_, err = f.Write(raw)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
