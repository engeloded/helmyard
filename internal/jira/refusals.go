package jira

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
)

// Refusals remembers the logins that a site refused, so that the others who hold the same one, such as
// the caches of several projects, do not send it again: Atlassian locks accounts. It keeps a digest of
// site, email and token, and none of them.
type Refusals struct {
	mu     sync.Mutex
	logins map[[32]byte]*standing
}

// standing is what is known of one login on one site.
type standing struct {
	asking  chan struct{} // holds one while the login is tried
	refused bool          // under Refusals.mu
}

// NewRefusals remembers nothing yet.
func NewRefusals() *Refusals { return &Refusals{logins: map[[32]byte]*standing{}} }

// Share has the caches remember the refused logins together, and those with one login on one site what was written
// lately: a ticket that one of them changed can be in the search of another. It is called before any of them runs.
func Share(caches []*Cache) *Refusals {
	r := NewRefusals()
	wrote := map[[32]byte]*recent{}
	for _, c := range caches {
		c.refusals = r
		// The token is read later: one site and email are one account.
		account := sha256.Sum256([]byte(c.client.base + "\x00" + c.login("").header()))
		if wrote[account] == nil {
			wrote[account] = c.client.recent
		}
		c.client.recent = wrote[account]
	}
	return r
}

func (r *Refusals) of(site string, login Login) *standing {
	key := sha256.Sum256([]byte(site + "\x00" + login.header()))
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.logins[key]
	if s == nil {
		s = &standing{asking: make(chan struct{}, 1)}
		r.logins[key] = s
	}
	return s
}

func (r *Refusals) refused(s *standing) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return s.refused
}

func (r *Refusals) note(s *standing, refused bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s.refused = refused
}

// has reports that the site refused the login.
func (r *Refusals) has(site string, login Login) bool { return r.refused(r.of(site, login)) }

// Kept says that the login was not sent, since Jira refused it before.
func (e *Error) Kept() bool { return e.known && e.Reason == ReasonAuth }

// Check asks Jira whether it accepts the login, one at a time for each. One that was refused is not sent
// again unless fresh says that the user asks for that. r can be nil.
func (c *Client) Check(ctx context.Context, r *Refusals, login Login, fresh bool) error {
	if r == nil {
		return c.Myself(ctx, login)
	}
	s := r.of(c.base, login)
	select {
	case s.asking <- struct{}{}:
	case <-ctx.Done():
		return failed(ReasonTimeout)
	}
	defer func() { <-s.asking }()
	if !fresh && r.refused(s) {
		return &Error{Reason: ReasonAuth, known: true}
	}
	err := c.Myself(ctx, login)
	var e *Error
	switch {
	case err == nil:
		r.note(s, false)
	case errors.As(err, &e) && e.Reason == ReasonAuth:
		r.note(s, true)
	}
	return err
}
