package api

import (
	"context"
	"log"
	"net/http"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/remote"
)

type cloudflareState string

const (
	cloudflaredMissing   cloudflareState = "missing"
	cloudflaredSignedOut cloudflareState = "signed_out"
	cloudflareNoService  cloudflareState = "no_service"
	cloudflareNoSocket   cloudflareState = "no_socket"
	cloudflareIsReady    cloudflareState = "ready"
)

// CloudflareStatus is how far this machine is, and what the user does next.
type CloudflareStatus struct {
	State cloudflareState `json:"state"`
	// Do is the next step of the user, "" when there is none, with a command or a page for it.
	Do      string `json:"do,omitempty"`
	Command string `json:"command,omitempty"`
	Link    string `json:"link,omitempty"`
	// Origin and Rule are those of the tunnel that is set up, to change who comes through.
	Origin string       `json:"origin,omitempty"`
	Rule   *access.Rule `json:"rule,omitempty"`
}

func (s *Server) cloudflareStatus(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Cloudflared == nil {
		writeError(w, r, invalidRequest("this version has no such way"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), serviceTimeout)
	defer cancel()
	record := s.recordNow()
	has := record != nil && record.Cloudflare != nil
	out := s.cloudflareStep(ctx, !has)
	if has {
		out.Origin, out.Rule = record.Origin, &record.Cloudflare.Rule
	}
	writeJSON(w, http.StatusOK, out)
}

// cloudflareStep never signs in by itself: that picks a domain of the user, on a page of Cloudflare. A tunnel that
// is there runs and changes without it, so signedIn says whether it is needed.
func (s *Server) cloudflareStep(ctx context.Context, signedIn bool) CloudflareStatus {
	if _, err := s.cfg.Cloudflared.Find(); err != nil {
		return CloudflareStatus{State: cloudflaredMissing, Do: "Install cloudflared, the program of Cloudflare, on this computer",
			Link: "https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/"}
	}
	if _, err := s.cfg.Cloudflared.Cert(); err != nil && signedIn {
		return CloudflareStatus{State: cloudflaredSignedOut, Do: "Sign cloudflared in on this computer, and pick your domain on the page that it opens", Command: "cloudflared tunnel login"}
	}
	if _, err := remote.TunnelSocket(s.cfg.DataDir); err != nil {
		return CloudflareStatus{State: cloudflareNoSocket, Do: "The path of the data folder is too long for the socket of a tunnel: use a folder with a shorter one"}
	}
	if err := s.cfg.Tunnel.Reachable(ctx); err != nil {
		log.Printf("api: a service for the tunnel: %v", err)
		return CloudflareStatus{State: cloudflareNoService, Do: "The tunnel runs as a service of your user, and none can be started here. Log in to this computer as this user, not with sudo or su, and try again"}
	}
	if err := s.cfg.Tunnel.Taken(); err != nil {
		return CloudflareStatus{State: cloudflareNoService, Do: "This user can have one tunnel of SessionBay: " + err.Error()}
	}
	return CloudflareStatus{State: cloudflareIsReady}
}

// tunnelLog is where the user sees what cloudflared says. SessionBay does not show it.
func (s *Server) tunnelLog() string { return s.cfg.Tunnel.LogCommand() }
