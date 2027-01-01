package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"

	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/remote"
)

// spareTunnel is the tunnel that SessionBay made and the record does not name, nil for none.
func (s *Server) spareTunnel() (*cloudflared.Tunnel, error) {
	made, err := remote.MadeTunnel(s.cfg.DataDir)
	if err != nil || made == nil {
		return nil, err
	}
	record, err := remote.Load(s.cfg.DataDir)
	switch {
	case errors.Is(err, remote.ErrNewer):
		return nil, err // it may name this one
	case record != nil && record.Cloudflare != nil && record.Cloudflare.Tunnel.Name == made.Name:
		return nil, nil
	}
	return made, nil
}

// takeTunnelAway ends the tunnel that the record does not name: its service, then the tunnel at Cloudflare, and
// its credentials here at last. The record of the DNS and the rule of Access stay: cloudflared cannot delete
// them, so the user is told. The caller holds remoteMu.
func (s *Server) takeTunnelAway(ctx context.Context) error {
	made, err := s.spareTunnel()
	if err != nil || made == nil {
		return err
	}
	if s.cfg.Cloudflared == nil {
		return cloudflared.ErrMissing
	}
	if err := s.cfg.Tunnel.Remove(ctx); err != nil {
		return err
	}
	if err := s.cfg.Cloudflared.Delete(ctx, s.cfg.Tunnel.Folder, *made); err != nil {
		return err
	}
	return remote.ForgetTunnel(s.cfg.DataDir)
}

// forgetTunnel drops what this machine has of the tunnel. The service goes in any case: without its files it
// would only fail again and again.
func (s *Server) forgetTunnel(ctx context.Context) error {
	made, err := s.spareTunnel()
	if errors.Is(err, remote.ErrNewer) || err == nil && made == nil {
		return err
	}
	if record := s.recordNow(); record != nil && record.Cloudflare != nil && err != nil {
		return remote.SaveTunnel(s.cfg.DataDir, record.Cloudflare.Tunnel) // only the file is broken: the tunnel is in use
	}
	if s.cfg.Tunnel != nil {
		if err := s.cfg.Tunnel.Remove(ctx); err != nil {
			return err
		}
	}
	return remote.ForgetTunnel(s.cfg.DataDir)
}

// staleNames are those that the DNS may still lead to a tunnel of SessionBay, and that no address uses. None while
// a tunnel for them is left: the next try goes on with it.
func (s *Server) staleNames() []string {
	names, err := remote.Names(s.cfg.DataDir)
	if err != nil {
		log.Printf("api: %v", err)
	}
	uses := s.usesName()
	var out []string
	for _, one := range names {
		if !uses(one) {
			out = append(out, one.Host)
		}
	}
	return out
}

func (s *Server) usesName() func(remote.Name) bool {
	var used []string
	if record := s.recordNow(); record != nil && record.Cloudflare != nil {
		used = append(used, record.Cloudflare.Tunnel.Host)
	}
	if made, err := remote.MadeTunnel(s.cfg.DataDir); err == nil && made != nil {
		used = append(used, made.Host)
	}
	return func(one remote.Name) bool { return slices.Contains(used, one.Host) }
}

// forgetNames is for the user who has deleted at Cloudflare what SessionBay cannot.
func (s *Server) forgetNames(w http.ResponseWriter, r *http.Request) {
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if !s.lockRemote(w) {
		return
	}
	defer s.unlockRemote()
	names, err := remote.Names(s.cfg.DataDir)
	if err != nil {
		log.Printf("api: %v", err)
	}
	uses := s.usesName()
	if err := remote.SaveNames(s.cfg.DataDir, slices.DeleteFunc(names, func(one remote.Name) bool { return !uses(one) })); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
