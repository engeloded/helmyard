package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os/user"
	"runtime"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
)

// The way through Tailscale: the installed program leads an https address of the user's own network to this
// daemon. Only the user can install it, sign in and allow certificates, so those are told and not done.

// tailscalePorts are those that are offered. Funnel can open 443, 8443 and 10000 to the whole internet and no
// other port, so the first of these stays private whatever is turned on later.
var tailscalePorts = []int{7443, 443}

var (
	// tailscaleTimeout bounds a whole setup. With the wait for the change before and the restart it stays below the
	// 90 s that the command line waits.
	tailscaleTimeout = 70 * time.Second
	// The certificate is made at the first use of the address, which takes a while.
	certificateWait  = 45 * time.Second
	certificateEvery = 2 * time.Second
	// undoTimeout is for what must be taken away also when nobody waits any more.
	undoTimeout = 45 * time.Second
)

const (
	reasonTailscale = "tailscale_not_ready"
	reasonDenied    = "tailscale_denied"
	reasonPortTaken = "port_taken"
	reasonFunnel    = "funnel"
	reasonLeftover  = "leftover"
)

// TailscaleStatus is how far this machine is, and what the user does next.
type TailscaleStatus struct {
	State tailscale.State `json:"state"`
	// Do is the next step of the user, "" when there is none, with a command or a page for it.
	Do      string          `json:"do,omitempty"`
	Command string          `json:"command,omitempty"`
	Link    string          `json:"link,omitempty"`
	Ports   []TailscalePort `json:"ports"`
}

// TailscalePort is a port that the address can have, and what is there now.
type TailscalePort struct {
	Port   int             `json:"port"`
	Origin string          `json:"origin"`
	Entry  tailscale.Entry `json:"entry"`
}

func (s *Server) tailscaleStatus(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Tailscale == nil {
		writeError(w, r, invalidRequest("this version has no such way"))
		return
	}
	machine, err := s.cfg.Tailscale.Machine(r.Context())
	if err != nil {
		refuseTailscale(w, err)
		return
	}
	out := nextStep(machine.State, runtime.GOOS)
	out.Ports = []TailscalePort{}
	if machine.State == tailscale.Ready {
		for _, port := range tailscalePorts {
			at := s.placeAt(machine, port)
			entry, err := s.cfg.Tailscale.Look(r.Context(), at)
			if err != nil {
				refuseTailscale(w, err)
				return
			}
			out.Ports = append(out.Ports, TailscalePort{port, at.Origin(), entry})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) placeAt(machine tailscale.Machine, port int) tailscale.Place {
	return tailscale.Place{Name: machine.Name, Port: port, To: s.cfg.Port}
}

// nextStep never offers to run the command: on Linux it needs root, and "up" can change settings that the user
// chose.
func nextStep(state tailscale.State, goos string) TailscaleStatus {
	out := TailscaleStatus{State: state}
	switch state {
	case tailscale.Missing:
		out.Do, out.Link = "Install Tailscale on this computer and on your phone, with one account", "https://tailscale.com/download"
	case tailscale.SignedOut, tailscale.Stopped:
		out.Do = "Sign this computer in to Tailscale"
		if state == tailscale.Stopped {
			out.Do = "Turn Tailscale on"
		}
		if goos == "darwin" {
			out.Do += ", in its app"
		} else {
			out.Command = "sudo tailscale up"
		}
	case tailscale.NoHTTPS:
		out.Do = "Turn on MagicDNS and HTTPS certificates for your network, on the DNS page of Tailscale. The names of your machines then stand in public lists of certificates"
		out.Link = "https://login.tailscale.com/admin/dns"
	}
	return out
}

// refuseTailscale says what the program did not do, never what it said.
func refuseTailscale(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tailscale.ErrDenied):
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonDenied, Command: operatorCommand(), Error: "Tailscale does not let your user change what it serves. Allow it once, and try again: " + operatorCommand()})
	case errors.Is(err, tailscale.ErrTaken):
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonPortTaken, Error: "Tailscale serves something else at this port already, which stays as it is: take another port"})
	case errors.Is(err, tailscale.ErrMissing):
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonTailscale, Error: err.Error()})
	case errors.Is(err, tailscale.ErrChanged):
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonLeftover, Error: err.Error() + ": take it away yourself, and have SessionBay forget it"})
	default:
		log.Printf("api: %v", err)
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonTailscale, Error: "Tailscale did not do it, or not in time. See what it says to: tailscale status"})
	}
}

func operatorCommand() string {
	name := "$USER"
	if who, err := user.Current(); err == nil {
		name = who.Username
	}
	return "sudo tailscale set --operator=" + name
}

// setTailscale has an address lead here, checks it, records it and restarts the daemon. What it made is taken
// away again when any step fails. The caller holds remoteMu.
func (s *Server) setTailscale(w http.ResponseWriter, r *http.Request, port int, anyway, leave bool) {
	leaveGate, ok := s.begin(w, r)
	if !ok {
		return
	}
	defer leaveGate()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), tailscaleTimeout)
	defer cancel()
	defer s.hold(r, &canceler{cancel})()

	machine, err := s.cfg.Tailscale.Machine(ctx)
	if err != nil {
		refuseTailscale(w, err)
		return
	}
	if machine.State != tailscale.Ready {
		next := nextStep(machine.State, runtime.GOOS)
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonTailscale, Error: next.Do})
		return
	}
	at := s.placeAt(machine, port)
	if err := s.takeOldPortAway(ctx, at); err != nil {
		refuseTailscale(w, err)
		return
	}
	view, err := s.cfg.Tailscale.View(ctx, at)
	entry := view.Entry
	open := slices.DeleteFunc(view.OpenAt, func(port int) bool { // one of ours goes with this change
		return slices.ContainsFunc(s.made(), func(ours tailscale.Place) bool { return ours.Port == port })
	})
	switch {
	case err != nil:
		refuseTailscale(w, err)
		return
	case len(open) > 0:
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonFunnel, Error: fmt.Sprintf("Tailscale Funnel opens SessionBay to the whole internet at port %d: turn it off there first", open[0])})
		return
	case entry == tailscale.Public:
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonFunnel, Error: "Tailscale Funnel opens this port to the whole internet: turn it off there, or take another port"})
		return
	case entry == tailscale.Foreign:
		refuseTailscale(w, tailscale.ErrTaken)
		return
	}
	next := &remote.Record{Way: remote.Tailscale, Origin: at.Origin(), Tailscale: &remote.Served{Place: at, Made: entry == tailscale.None || s.madeBefore(at)}}
	// Whatever would refuse the change does so before there is an address.
	if !s.couldChangeRemote(ctx, w, r, next, leave) {
		return
	}
	s.replaceRemote(w, r, next, func() bool {
		if s.refuseEnded(w, r) {
			return false
		}
		s.noFunnel.Store(true) // before anything leads here
		made, err := s.cfg.Tailscale.Serve(ctx, at)
		if err != nil {
			refuseTailscale(w, err)
			return false
		}
		if !made && entry == tailscale.None { // the user was faster, so it is the user's
			next.Tailscale.Made = false
			if err := s.unlist(at); err != nil {
				writeError(w, r, err)
				return false
			}
		}
		outcome := s.checkTailscale(ctx, machine, at.Origin(), !anyway)
		if !s.takesOutcome(w, r, outcome, anyway) {
			return false
		}
		next.Unproven = outcome != remote.OutcomeHere
		if sameRecord(next, s.cfg.Remote) {
			_ = s.WatchRemote(ctx) // the daemon goes on, with an address that it may have closed
		}
		return s.changeRemote(ctx, w, r, next, leave)
	})
}

// madeBefore reports that the entry there is one that SessionBay made earlier.
func (s *Server) madeBefore(at tailscale.Place) bool { return slices.Contains(s.made(), at) }

// made are the entries that SessionBay made, or was about to make: that of the record, and those of the list,
// where a setup that was stopped half way left its own.
func (s *Server) made() []tailscale.Place {
	places, _ := remote.ToUndo(s.cfg.DataDir) // one that cannot be read refuses the change later
	if record := s.recordNow(); record != nil && record.Tailscale != nil && record.Tailscale.Made {
		places = append(places, record.Tailscale.Place)
	}
	return places
}

// takeOldPortAway makes room where an entry of ours leads to a port that SessionBay had before.
func (s *Server) takeOldPortAway(ctx context.Context, at tailscale.Place) error {
	for _, old := range s.made() {
		if old.Name != at.Name || old.Port != at.Port || old.To == at.To {
			continue
		}
		if _, err := s.cfg.Tailscale.Unserve(ctx, old); err != nil && !errors.Is(err, tailscale.ErrChanged) {
			return err
		}
	}
	return nil
}

func (s *Server) unlist(at tailscale.Place) error {
	places, err := remote.ToUndo(s.cfg.DataDir)
	if err != nil {
		return err
	}
	return remote.SaveUndo(s.cfg.DataDir, slices.DeleteFunc(places, func(one tailscale.Place) bool { return one == at }))
}

// checkTailscale asks this machine's own address in the network, so that no name server and no proxy of this
// machine counts. With patience it asks again while there may be no certificate yet.
func (s *Server) checkTailscale(ctx context.Context, machine tailscale.Machine, origin string, patient bool) remote.Outcome {
	via := func(t *http.Transport) {
		t.Proxy = nil
		t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			err = errors.New("the machine has no address in its network")
			for _, ip := range machine.IPs {
				var conn net.Conn
				if conn, err = (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip, port)); err == nil {
					return conn, nil
				}
			}
			return nil, err
		}
	}
	if s.addressVia != nil {
		via = s.addressVia
	}
	until := time.Now().Add(certificateWait)
	for {
		outcome := s.checkAddress(ctx, origin, via)
		again := outcome == remote.OutcomeUnreachable || outcome == remote.OutcomeUntrusted
		if !again || !patient || ctx.Err() != nil || !time.Now().Before(until) {
			return outcome
		}
		select {
		case <-ctx.Done():
		case <-time.After(certificateEvery):
		}
	}
}

// replaceRemote runs a change of the record. Before it, everything that SessionBay made or will make for the old
// and the new address goes on a list. After it, all of that which the record does not name is taken away: so
// it does not matter where a change stops.
func (s *Server) replaceRemote(w http.ResponseWriter, r *http.Request, next *remote.Record, change func() bool) bool {
	places, err := remote.ToUndo(s.cfg.DataDir)
	if err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: reasonLeftover})
		return false
	}
	if _, err := remote.MadeTunnel(s.cfg.DataDir); err != nil {
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: reasonLeftover})
		return false
	}
	for _, record := range []*remote.Record{s.recordNow(), next} {
		if record != nil && record.Tailscale != nil && record.Tailscale.Made && !slices.Contains(places, record.Tailscale.Place) {
			places = append(places, record.Tailscale.Place)
		}
	}
	if err := remote.SaveUndo(s.cfg.DataDir, places); err != nil {
		writeError(w, r, err)
		return false
	}
	// The page has its whole answer before an entry goes that it may be open at. It asks its next question on
	// another connection, since this one is busy until the end.
	w.Header().Set("Connection", "close")
	changed := change()
	s.remoteClearing.Store(true)
	_ = http.NewResponseController(w).Flush() // it has left when this fails
	// Also when the login has ended or the caller has left meanwhile.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), undoTimeout)
	defer cancel()
	undo := s.takeAway
	if !changed && next != nil && next.Way == remote.Cloudflare {
		undo = s.takeEntriesAway // the next try goes on with the tunnel, whose service has stopped
	}
	if err := undo(ctx); err != nil {
		log.Printf("api: something is left of the remote access: %v", err)
	}
	return changed
}

// takeAway undoes everything that SessionBay made and the record does not name. The caller holds remoteMu.
func (s *Server) takeAway(ctx context.Context) error {
	return errors.Join(s.takeEntriesAway(ctx), s.takeTunnelAway(ctx))
}

// takeEntriesAway undoes what is on the list and not in the record. What cannot be undone stays on it. The caller
// holds remoteMu.
func (s *Server) takeEntriesAway(ctx context.Context) error {
	places, err := remote.ToUndo(s.cfg.DataDir)
	if err != nil || len(places) == 0 {
		return err
	}
	record, err := remote.Load(s.cfg.DataDir)
	if errors.Is(err, remote.ErrNewer) {
		return err // it may name one of them
	}
	var left []tailscale.Place
	var failed error
	for _, at := range places {
		if record != nil && record.Tailscale != nil && record.Tailscale.Place == at {
			continue
		}
		if s.cfg.Tailscale == nil {
			err = tailscale.ErrMissing
		} else {
			var other bool
			if other, err = s.cfg.Tailscale.Unserve(ctx, at); other && err == nil {
				log.Printf("api: tailscale serves something else at port %d now, which stays", at.Port)
			}
			if errors.Is(err, tailscale.ErrOtherName) {
				log.Printf("api: the entry of tailscale at port %d is of another name of this machine, and stays", at.Port)
				err = nil
			}
		}
		if err != nil {
			left, failed = append(left, at), errors.Join(failed, err)
		}
	}
	return errors.Join(failed, remote.SaveUndo(s.cfg.DataDir, left))
}

// RemoteLeftover is an entry of Tailscale or a tunnel of Cloudflare that SessionBay did not take away.
type RemoteLeftover struct {
	Way    remote.Way `json:"way"`
	Origin string     `json:"origin"`
	// Command takes it away by hand.
	Command string `json:"command"`
}

// leftovers are none while a change is still taking things away.
func (s *Server) leftovers() []RemoteLeftover {
	if s.remoteBusy.Load() {
		return []RemoteLeftover{}
	}
	places, err := remote.ToUndo(s.cfg.DataDir)
	if err != nil {
		log.Printf("api: %v", err)
	}
	record, out := s.recordNow(), []RemoteLeftover{}
	for _, at := range places {
		if record == nil || record.Tailscale == nil || record.Tailscale.Place != at {
			out = append(out, RemoteLeftover{remote.Tailscale, at.Origin(), at.OffCommand()})
		}
	}
	tunnel, err := s.spareTunnel()
	if err != nil {
		log.Printf("api: %v", err)
	}
	if tunnel != nil {
		out = append(out, RemoteLeftover{remote.Cloudflare, "https://" + tunnel.Host, tunnel.DeleteCommand()})
	}
	return out
}

// clearLeftovers tries again to take away what is left. With forget the user has seen to it, and SessionBay only
// drops its list.
func (s *Server) clearLeftovers(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if !s.lockRemote(w) {
		return
	}
	defer s.unlockRemote()
	if r.URL.Query().Get("forget") == "true" {
		if err := errors.Join(remote.SaveUndo(s.cfg.DataDir, nil), s.forgetTunnel(ctx)); err != nil {
			writeError(w, r, err)
			return
		}
		log.Print("api: the list of what is left of the remote access was dropped, as the user asked")
	} else if err := s.takeAway(ctx); err != nil {
		if isTailscaleError(err) {
			refuseTailscale(w, err)
			return
		}
		if tunnel, broken := s.spareTunnel(); broken == nil && tunnel != nil {
			refuseCloudflare(w, err)
			return
		}
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: reasonLeftover})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func isTailscaleError(err error) bool {
	return errors.Is(err, tailscale.ErrDenied) || errors.Is(err, tailscale.ErrMissing) || errors.Is(err, tailscale.ErrUnclear) || errors.Is(err, tailscale.ErrChanged)
}
