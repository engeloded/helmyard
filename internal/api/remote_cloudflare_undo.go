package api

import (
	"context"
	"errors"

	"github.com/engeloded/helmyard/internal/cloudflared"
	"github.com/engeloded/helmyard/internal/remote"
)

// spareTunnel is the tunnel that Helmyard made and the record does not name, nil for none.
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
	if s.cfg.Tunnel != nil {
		if err := s.cfg.Tunnel.Remove(ctx); err != nil {
			return err
		}
	}
	return remote.ForgetTunnel(s.cfg.DataDir)
}
