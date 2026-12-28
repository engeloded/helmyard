package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/engeloded/helmyard/internal/notifier"
	"github.com/engeloded/helmyard/internal/remote"
	"github.com/engeloded/helmyard/internal/tailscale"
)

// An address that Tailscale serves is private only as long as Funnel is off for it, which the user can turn on
// at any time. So the entry is looked at again and again, and a public address is closed.

type remoteWatch struct {
	// looking is held for a whole look, so that an older answer never comes after a newer one.
	looking sync.Mutex

	mu    sync.Mutex
	entry tailscale.Entry // "" while it is not known
	// shut is so from the start until the first look, so that a public address is not open for a moment.
	shut bool
}

// startWatch is called once, before anything is served.
func (s *Server) startWatch() { s.remoteWatch.shut = s.watched() != nil }

// watched is the entry of the record that the daemon runs with, nil when there is none to look at.
func (s *Server) watched() *remote.Served {
	if s.cfg.Tailscale == nil || s.cfg.Remote == nil {
		return nil
	}
	return s.cfg.Remote.Tailscale
}

// WatchRemote looks at the entry once.
func (s *Server) WatchRemote(ctx context.Context) error {
	served := s.watched()
	if served == nil {
		return nil
	}
	s.remoteWatch.looking.Lock()
	defer s.remoteWatch.looking.Unlock()
	entry, err := s.cfg.Tailscale.Look(ctx, served.Place)
	if ctx.Err() != nil {
		return nil // the daemon stops
	}
	s.remoteWatch.mu.Lock()
	was := s.remoteWatch.entry
	if err != nil && was == tailscale.Public {
		s.remoteWatch.mu.Unlock()
		return err // it stays shut until it is known to be private
	}
	s.remoteWatch.entry, s.remoteWatch.shut = entry, entry == tailscale.Public
	s.remoteWatch.mu.Unlock()
	switch {
	case entry == tailscale.Public && was != tailscale.Public:
		log.Printf("api: Tailscale Funnel makes the address of the remote access public, so it is closed")
		s.gate.closeBrowsers() // each connects again, and by this address none can
		if s.cfg.Tell != nil {
			s.cfg.Tell(notifier.AddressEvent("Your remote address was public, so it is closed",
				fmt.Sprintf("Tailscale Funnel is on for port %d. Turn it off to use the address again.", served.Port)))
		}
	case was == tailscale.Public:
		log.Printf("api: the address of the remote access is private again, so it is open")
	}
	return err
}

// lookAtRemote is for the user who has just put something right. What was found is in the status.
func (s *Server) lookAtRemote(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if err := s.WatchRemote(ctx); err != nil {
		refuseTailscale(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) isShutNow() bool {
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	return s.remoteWatch.shut
}

// isShut reports that a request comes by the closed address, or from a page of it. Whether allowed_origins has
// it as well does not matter.
func (s *Server) isShut(r *http.Request) bool {
	if s.cfg.Remote == nil || !s.isShutNow() {
		return false
	}
	return strings.EqualFold("https://"+r.Host, s.cfg.Remote.Origin) || strings.EqualFold(r.Header.Get("Origin"), s.cfg.Remote.Origin)
}

// openOrigins leaves the closed address out.
func (s *Server) openOrigins(all []string) []string {
	if !s.isShutNow() {
		return all
	}
	return slices.DeleteFunc(slices.Clone(all), func(one string) bool { return strings.EqualFold(one, s.cfg.Remote.Origin) })
}

// remoteWarning is what is wrong with the entry, "" for nothing that is known.
func (s *Server) remoteWarning() string {
	served := s.watched()
	if served == nil {
		return ""
	}
	s.remoteWatch.mu.Lock()
	entry := s.remoteWatch.entry
	s.remoteWatch.mu.Unlock()
	switch {
	case entry == tailscale.Public:
		return fmt.Sprintf("Tailscale Funnel opens port %d to the whole internet, so Helmyard has closed this address: turn Funnel off for it", served.Port)
	case served.To != s.cfg.Port:
		return "the address leads to the port that Helmyard had before: set it up again"
	case entry == tailscale.None:
		return "Tailscale does not serve this address any more: set it up again"
	case entry == tailscale.Foreign:
		return "Tailscale serves something else at this address now: set it up again with another port"
	}
	return ""
}
