package jira

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"
)

const (
	refreshEvery   = 5 * time.Minute
	staleOnOpen    = time.Minute
	afterNewKey    = 2 * time.Second
	buttonEvery    = 10 * time.Second
	fixedWait      = 5 * time.Minute // after a token or a permission that cannot be used
	firstBackoff   = time.Minute
	maxBackoff     = 30 * time.Minute
	refreshTimeout = 45 * time.Second
	stepEvery      = time.Second
	// maxSessionKeys is how many of the newest keys of sessions are asked for.
	maxSessionKeys = 500
)

func (c *Cache) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Run refreshes when it is time, until ctx ends.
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

// Step refreshes when it is time. One goroutine calls it at a time.
func (c *Cache) Step(ctx context.Context) {
	keys, err := c.sessionKeys()
	if err != nil {
		log.Printf("jira: the keys of sessions: %v", err)
		return
	}
	c.mu.Lock()
	now := c.now()
	if c.keyDue.IsZero() && slices.ContainsFunc(keys, func(k string) bool { return !c.asked[k] }) {
		c.keyDue = now.Add(afterNewKey)
	}
	due, forced := c.due(now), c.forced
	c.opened = false
	if due {
		c.running, c.forced, c.written, c.last, c.keyDue = true, false, false, now, time.Time{}
	}
	c.mu.Unlock()
	if !due {
		return
	}
	c.asked = map[string]bool{}
	for _, k := range keys {
		c.asked[k] = true
	}
	if c.take(ctx) {
		// Whoever asked before may have been told to wait.
		if !c.mustWait() {
			c.refresh(ctx, keys, forced)
		}
		c.give()
	}
	// Only now, so that whoever reads again after this does not see it as still under way.
	c.mu.Lock()
	c.running, c.state.ChangedAt = false, c.now().UTC()
	c.mu.Unlock()
}

func (c *Cache) mustWait() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waits && c.now().Before(c.next)
}

// due says whether to ask Jira now. The lock is held.
func (c *Cache) due(now time.Time) bool {
	if c.forced {
		// The answer that came meanwhile may have said to wait.
		c.forced = !(c.waits && now.Before(c.next))
		if c.forced {
			return true
		}
	}
	if p := c.state.Problem; p != nil && p.Reason != ReasonBadQuery {
		return !now.Before(c.next)
	}
	switch {
	case c.written || c.last.IsZero() || now.Sub(c.last) >= refreshEvery:
		return true
	case !c.keyDue.IsZero() && !now.Before(c.keyDue):
		return true
	}
	newest := c.last
	if c.state.FetchedAt.After(newest) {
		newest = c.state.FetchedAt
	}
	return c.opened && now.Sub(newest) >= staleOnOpen
}

func (c *Cache) sessionKeys() ([]string, error) {
	all, err := c.keys()
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	for _, key := range all {
		if len(out) == maxSessionKeys {
			break
		}
		if ValidKey(key) && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out, nil
}

// take waits until nobody else asks Jira. One at a time, so that a refused login is not sent by
// the next one, and what an earlier request learns is not undone by a later answer.
func (c *Cache) take(ctx context.Context) bool {
	select {
	case c.asking <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Cache) give() { <-c.asking }

// With lets ask use the login, for what a page wants now. The rules of a refresh hold here too:
// a refused login is not sent again until the token changes or the user asks for a new look,
// and nothing is sent while Jira asked to wait.
func (c *Cache) With(ctx context.Context, ask func(*Client, Login) error) error {
	if !c.take(ctx) {
		return failed(ReasonTimeout)
	}
	defer c.give()
	err := c.usable(ctx)
	if err == nil {
		err = ask(c.client, c.held)
	}
	var problem *Error
	if errors.As(err, &problem) && !problem.known && (problem.Reason == ReasonAuth || problem.Reason == ReasonRateLimited || problem.RetryAfter > 0) {
		c.fail(problem)
		c.mu.Lock()
		c.state.ChangedAt = c.now().UTC()
		c.mu.Unlock()
	}
	return err
}

// usable makes sure that there is a login that Jira may be asked with.
func (c *Cache) usable(ctx context.Context) error {
	c.mu.Lock()
	problem, waits, next, now := c.state.Problem, c.waits, c.next, c.now()
	c.mu.Unlock()
	switch {
	case waits && now.Before(next):
		return &Error{Reason: ReasonRateLimited, RetryAfter: next.Sub(now), known: true}
	case problem != nil && problem.Reason == ReasonAuth:
		return &Error{Reason: ReasonAuth, known: true}
	case c.held.header != nil:
		if c.refusals.has(c.client.base, c.held) {
			return c.refusedElsewhere()
		}
		return nil
	}
	token, err := c.token(ctx)
	if err != nil {
		return failed(ReasonToken)
	}
	// Most of Jira answers nobody with an empty list, so a new login is tried first.
	login := c.login(token)
	c.held = login
	if err := c.client.Check(ctx, c.refusals, login, false); err != nil {
		var e *Error
		if errors.As(err, &e) && e.Kept() {
			return c.refusedElsewhere()
		}
		if !errors.As(err, &e) || e.Reason != ReasonAuth {
			c.held = Login{} // not known to be good, so the next one tries it again
		}
		return err
	}
	return nil
}

// refusedElsewhere takes over what another one learned of the login. The caller has taken asking.
func (c *Cache) refusedElsewhere() error {
	c.fail(&Error{Reason: ReasonAuth, known: true})
	c.mu.Lock()
	c.state.ChangedAt = c.now().UTC()
	c.mu.Unlock()
	return &Error{Reason: ReasonAuth, known: true}
}

func (c *Cache) refresh(ctx context.Context, keys []string, forced bool) {
	// Repeated refused logins can lock the account, so a refused one is not sent again.
	refused := c.problem() == ReasonAuth && !forced
	if forced {
		c.badQuery = nil
	}
	all, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	if forced || refused || c.held.header == nil {
		token, err := c.token(all)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if refused {
				c.postpone(fixedWait)
				return
			}
			c.held = Login{}
			c.fail(failed(ReasonToken))
			return
		}
		login := c.login(token)
		// Another one that holds it may have got in since, and then it is tried here too.
		if refused && login.same(c.held) && c.refusals.has(c.client.base, login) {
			c.postpone(fixedWait)
			return
		}
		c.held = login
	}
	data, err := c.fetch(all, keys, forced)
	switch {
	case ctx.Err() != nil: // the daemon ends
	case err != nil:
		var problem *Error
		if !errors.As(err, &problem) {
			problem = failed(ReasonUnreachable)
		}
		if all.Err() != nil {
			problem = failed(ReasonTimeout)
		}
		c.fail(problem)
	default:
		c.succeed(data)
	}
}

// fetch makes one refresh. With a bad query, my tickets stay as they were and those of
// sessions are still asked for.
func (c *Cache) fetch(ctx context.Context, keys []string, forced bool) (Data, error) {
	old := c.State().Data
	if err := c.client.Check(ctx, c.refusals, c.held, forced); err != nil {
		return Data{}, err
	}
	data := Data{Issues: map[string]Issue{}, Missing: map[string]bool{}, Mine: old.Mine, Truncated: old.Truncated, FetchedAt: old.FetchedAt}
	if c.badQuery == nil {
		mine, truncated, err := c.client.Search(ctx, c.held, c.jql)
		var problem *Error
		switch {
		case errors.As(err, &problem) && problem.Reason == ReasonBadQuery:
			// Cut only now: a cut through the email would leave a part of it.
			problem.Detail = Clean(c.scrub(problem.Detail), maxDetail)
			c.badQuery = problem
		case err != nil:
			return Data{}, err
		default:
			data.Mine, data.Truncated, data.FetchedAt = []string{}, truncated, c.now().UTC()
			for _, issue := range mine {
				if _, twice := data.Issues[issue.Key]; !twice && c.keeps(issue.Key) {
					data.Mine = append(data.Mine, issue.Key)
					data.Issues[issue.Key] = issue
				}
			}
		}
	}
	// With a bad query my tickets are not read; one that a session is about still is.
	var kept map[string]Issue
	if c.badQuery != nil {
		kept = map[string]Issue{}
		for _, key := range data.Mine {
			if issue, ok := old.Issues[key]; ok {
				kept[key] = issue
			}
		}
	}
	return data, c.related(ctx, keys, data, kept)
}

// related adds to data the tickets of sessions, the parents of subtasks and the epics, in
// at most these three rounds. Those of kept are added where the first round brought nothing.
func (c *Cache) related(ctx context.Context, keys []string, data Data, kept map[string]Issue) error {
	round := func(wanted []string) error {
		var ask []string
		for _, key := range wanted {
			if _, known := data.Issues[key]; !known && key != "" && c.keeps(key) && !data.Missing[key] && !slices.Contains(ask, key) {
				ask = append(ask, key)
			}
		}
		found, err := c.client.Fetch(ctx, c.held, ask)
		if err != nil {
			return err
		}
		for _, issue := range found {
			if !c.keeps(issue.Key) {
				continue // it was moved, and has another key now
			}
			data.Issues[issue.Key] = issue
		}
		for _, key := range ask {
			if _, ok := data.Issues[key]; !ok {
				data.Missing[key] = true
			}
		}
		return nil
	}
	parents := func(level int) (out []string) {
		for _, issue := range data.Issues {
			if issue.Level == level {
				out = append(out, issue.Parent)
			}
		}
		slices.Sort(out)
		return out
	}
	if err := round(keys); err != nil {
		return err
	}
	for key, issue := range kept {
		if _, fresh := data.Issues[key]; !fresh && !data.Missing[key] {
			data.Issues[key] = issue
		}
	}
	if err := round(parents(levelSubtask)); err != nil {
		return err
	}
	return round(parents(0))
}

func (c *Cache) problem() Reason {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Problem == nil {
		return ""
	}
	return c.state.Problem.Reason
}

func (c *Cache) postpone(wait time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next = c.now().Add(wait)
}

func (c *Cache) succeed(data Data) {
	if err := save(c.file, c.hash, data); err != nil {
		log.Printf("jira: the cache of the tickets cannot be written: %v", err)
	}
	c.failures = 0
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now().UTC()
	var problem *Problem
	if c.badQuery != nil {
		problem = c.asProblem(c.badQuery, now)
	} else {
		c.logged = ""
	}
	c.state.Data, c.state.Problem = data, problem
	c.waits, c.next = false, time.Time{}
}

// fail keeps the data and says why it is not newer.
func (c *Cache) fail(e *Error) {
	c.failures++
	// A 401 of any request counts for everyone who holds the login.
	if e.Reason == ReasonAuth && !e.known && c.held.header != nil {
		c.refusals.note(c.refusals.of(c.client.base, c.held), true)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now().UTC()
	problem := c.asProblem(e, now)
	var wait time.Duration
	switch e.Reason {
	case ReasonToken, ReasonForbidden, ReasonScope, ReasonAuth:
		wait = fixedWait
	default:
		wait = e.RetryAfter
		if wait == 0 {
			wait = c.backoff()
		}
	}
	c.next = now.Add(wait)
	c.waits = e.Reason == ReasonRateLimited || e.RetryAfter > 0
	problem.MustWait = c.waits
	// A refused login is tried again only when the token changes, so no time is named.
	if e.Reason != ReasonAuth {
		at := c.next
		problem.RetryAt = &at
	}
	c.state.Problem = problem
}

// asProblem keeps the time of the first failure in a row and logs the reason when it
// changes. The lock is held.
func (c *Cache) asProblem(e *Error, now time.Time) *Problem {
	since := now
	if c.state.Problem != nil {
		since = c.state.Problem.Since
	}
	if c.logged != e.Reason {
		log.Printf("jira: %s", e.Reason)
		c.logged = e.Reason
	}
	return &Problem{Reason: e.Reason, Message: e.Message(), Since: since}
}

// backoff is 1, 2, 4 and so on minutes, up to a fifth less by chance.
func (c *Cache) backoff() time.Duration {
	wait := maxBackoff
	if c.failures <= 5 {
		wait = firstBackoff << (c.failures - 1)
	}
	return wait - time.Duration(c.jitter()*float64(wait)/5)
}
