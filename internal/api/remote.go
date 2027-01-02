package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/engeloded/sessionbay/internal/remote"
)

// Remote access is an address at which the user's own devices reach this SessionBay. The record of it is
// read at the start, as the configuration is, so a change is in force after a restart.

func (s *Server) remoteTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/remote":    s.remoteStatus,
		"PUT /api/remote":    s.setRemote,
		"DELETE /api/remote": s.removeRemote,
		// How far this machine is with Tailscale.
		"GET /api/remote/tailscale": s.tailscaleStatus,
		// And with cloudflared.
		"GET /api/remote/cloudflare": s.cloudflareStatus,
		// What an earlier change could not take away.
		"DELETE /api/remote/leftovers": s.clearLeftovers,
		"DELETE /api/remote/names":     s.forgetNames,
		// Whether what leads here is as it should be, now and not at the next look of the daemon.
		"POST /api/remote/look": s.lookAtRemote,
	}
}

// origins are the addresses at which browsers log in besides this machine's own, as of the start.
func (s *Server) origins() []string {
	return s.openOrigins(remote.Origins(s.cfg.Config.AllowedOrigins, s.cfg.Remote))
}

// recordNow is the record that the next start will read, nil when it will take none from it.
func (s *Server) recordNow() *remote.Record {
	record, err := remote.Load(s.cfg.DataDir)
	if err != nil {
		return nil
	}
	return record
}

// RemoteStatus is what the user is told of the remote access.
type RemoteStatus struct {
	// Way and Origin are of the record as it is now, "" without one.
	Way    remote.Way `json:"way"`
	Origin string     `json:"origin"`
	// InForce says that the daemon runs with this record. If not, it needs a restart.
	InForce bool `json:"in_force"`
	// Unproven says that the address was saved although no check found this SessionBay there.
	Unproven bool `json:"unproven,omitempty"`
	// Problem says why the record is not used. A newer one is not removed here either.
	Problem string `json:"problem,omitempty"`
	Newer   bool   `json:"newer,omitempty"`
	// Warning says what is wrong with an address that is in force.
	Warning string `json:"warning,omitempty"`
	// Changing says that a change is under way. What it leaves is known after it.
	Changing bool `json:"changing,omitempty"`
	// Leftovers are what SessionBay made for an earlier address and could not take away.
	Leftovers []RemoteLeftover `json:"leftovers"`
	// OutOfReach is what Tailscale serves for this address under another name of the machine. It outlives a removal.
	OutOfReach *RemoteLeftover `json:"out_of_reach,omitempty"`
	// Names are former ones of a tunnel. Only the user can delete what Cloudflare still has for them.
	Names []string `json:"names,omitempty"`
	// Ways are those that can be set up here.
	Ways []remote.Way `json:"ways"`
	// Origins are the https addresses in force, for each of which there can be a QR code.
	Origins []string `json:"origins"`
	// OpenListen is the address on the network that the page which asks can have closed. See openListen.
	OpenListen string `json:"open_listen,omitempty"`
	// ConnectedServers is how many other SessionBays a login here reaches as well.
	ConnectedServers int           `json:"connected_servers"`
	Restart          remoteRestart `json:"restart"`
	StartedAt        time.Time     `json:"started_at"`
}

type remoteRestart struct {
	// Available means that a change restarts the daemon by itself. Else How says what the user does.
	Available bool   `json:"available"`
	How       string `json:"how,omitempty"`
}

func (s *Server) remoteStatus(w http.ResponseWriter, r *http.Request) {
	s.firstLook(r.Context())
	record, problem := remote.Load(s.cfg.DataDir)
	out := RemoteStatus{Changing: s.remoteBusy.Load(), Ways: s.ways(), Leftovers: s.leftovers(), Origins: remote.HTTPS(s.origins()), StartedAt: s.started, InForce: sameRecord(record, s.cfg.Remote)}
	if !out.Changing {
		out.Names = s.staleNames()
	}
	if record != nil {
		out.Way, out.Origin, out.Unproven = record.Way, record.Origin, record.Unproven
	}
	out.OutOfReach = s.underOldName(record)
	if out.InForce {
		out.Warning = s.remoteWarning()
		// A restart closes an address of Tailscale until it has answered again, so only one of which nothing
		// is wrong, and that would open again, may be left as the only one.
		if out.Warning == "" && s.opensAgain() {
			out.OpenListen = s.openListen(r)
		}
	}
	if problem != nil {
		out.Problem, out.Newer = problem.Error(), errors.Is(problem, remote.ErrNewer)
	}
	if s.cfg.Servers != nil {
		out.ConnectedServers = len(s.cfg.Servers.Status())
	}
	ctx, cancel := context.WithTimeout(r.Context(), serviceTimeout)
	defer cancel()
	if err := s.supervised(ctx); err != nil {
		out.Restart.How = byHand(err)
	} else {
		out.Restart.Available = true
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) ways() []remote.Way {
	out := []remote.Way{}
	if s.cfg.Tailscale != nil {
		out = append(out, remote.Tailscale)
	}
	if s.cfg.Cloudflared != nil {
		out = append(out, remote.Cloudflare)
	}
	return append(out, remote.Other)
}

func sameRecord(a, b *remote.Record) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Way == b.Way && a.Origin == b.Origin && (a.Tailscale == nil || a.Tailscale.Place == b.Tailscale.Place) &&
		(a.Cloudflare == nil || *a.Cloudflare == *b.Cloudflare)
}

// The reasons with which a change of the remote access is refused. The outcomes of a check are such
// reasons as well.
const (
	reasonNewerRecord  = "newer_record"
	reasonBrokenRecord = "broken_record"
	reasonOwnAddress   = "own_address"
	reasonOtherPort    = "other_port"
	reasonCheckRuns    = "check_runs"
	reasonHalfDone     = "half_done"
	reasonNoRestart    = "no_restart"
)

// setRemote checks an address, records it and restarts the daemon. Anyway saves one that the check could
// not prove, and Leave one with which the page that asks loses its own address.
func (s *Server) setRemote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Way    remote.Way `json:"way"`
		Origin string     `json:"origin"`
		Port   int        `json:"port"` // of the way through Tailscale, which knows the rest
		// Team, Audience and Email are the rule of Access, of the way through Cloudflare.
		Team     string `json:"team"`
		Audience string `json:"audience"`
		Email    string `json:"email"`
		Anyway   bool   `json:"anyway"`
		Leave    bool   `json:"leave"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if !slices.Contains(s.ways(), body.Way) {
		writeError(w, r, invalidRequest("this version has no such way"))
		return
	}
	if body.Way == remote.Tailscale {
		if body.Port < 1 || body.Port > 65535 || body.Origin != "" {
			writeError(w, r, invalidRequest("this way takes a port up to 65535, and no address"))
			return
		}
		if s.lockRemote(w) {
			defer s.unlockRemote()
			s.setTailscale(w, r, body.Port, body.Anyway, body.Leave)
		}
		return
	}
	if body.Way == remote.Cloudflare {
		want, err := parseCloudflare(body.Origin, body.Team, body.Audience, body.Email)
		if err != nil {
			writeError(w, r, invalidRequest(err.Error()))
			return
		}
		want.anyway, want.leave = body.Anyway, body.Leave
		if s.lockRemote(w) {
			defer s.unlockRemote()
			s.setCloudflare(w, r, want)
		}
		return
	}
	origin, err := remote.ParseOrigin(body.Origin)
	if err != nil {
		writeError(w, r, invalidRequest(err.Error()))
		return
	}
	if !s.lockRemote(w) {
		return
	}
	defer s.unlockRemote()
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	// A check can take long, and is not to go on for a login that ends or a daemon that stops.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer s.hold(r, &canceler{cancel})()
	outcome := s.checkAddress(ctx, origin, s.addressVia)
	if !s.takesOutcome(w, r, outcome, body.Anyway) {
		return
	}
	next := &remote.Record{Way: body.Way, Origin: origin, Unproven: outcome != remote.OutcomeHere}
	s.replaceRemote(w, r, next, func() bool { return s.changeRemote(ctx, w, r, next, body.Leave) })
}

// clearingWait is how long a change waits for the end of the one before it.
const clearingWait = 5 * time.Second

// lockRemote lets one change of the remote access run at a time, or answers that one does.
func (s *Server) lockRemote(w http.ResponseWriter) bool {
	refused := 0
	for until := time.Now().Add(clearingWait); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		if s.remoteMu.TryLock() {
			s.remoteBusy.Store(true)
			return true
		}
		// Two are waited for: a change that has its answer already and only takes away what is not needed, since
		// the user has seen that answer, and a look. Asked twice, as either can begin or end between the questions.
		if s.remoteClearing.Load() || s.remoteLooks.Load() {
			refused = 0
		} else if refused++; refused > 1 {
			break
		}
	}
	writeJSON(w, http.StatusConflict, apiError{Error: "the remote access is being changed already: try again in some seconds", Reason: reasonCheckRuns})
	return false
}

func (s *Server) unlockRemote() {
	s.weighFunnel()
	s.remoteBusy.Store(false)
	s.remoteClearing.Store(false)
	s.remoteMu.Unlock()
}

// takesOutcome says whether an address may be recorded after its check, or answers why not.
func (s *Server) takesOutcome(w http.ResponseWriter, r *http.Request, outcome remote.Outcome, anyway bool) bool {
	if s.refuseEnded(w, r) {
		return false
	}
	if outcome != remote.OutcomeHere && !(outcome.MayBeRight() && anyway) {
		writeJSON(w, http.StatusConflict, apiError{Error: outcomeWords[outcome], Reason: string(outcome)})
		return false
	}
	return true
}

var outcomeWords = map[remote.Outcome]string{
	remote.OutcomeOther:       "something else answers at this address, or nothing behind it does: it has to lead to this SessionBay",
	remote.OutcomeHostChanged: "the address leads here, but the proxy on the way changes the name of the host: let it pass the Host header on unchanged",
	remote.OutcomeSignIn:      "a sign-in or a redirect stands in front of this address, or it refused the request, so it could not be checked",
	remote.OutcomeUnreachable: "this address could not be reached from this machine",
	remote.OutcomeUntrusted:   "this machine does not trust the certificate at this address, and most phones will not either",
}

// checkAddress asks at the address whether it leads here. The caller holds remoteMu, so only one check runs.
func (s *Server) checkAddress(ctx context.Context, origin string, via func(*http.Transport)) remote.Outcome {
	check := remote.NewCheck(origin)
	s.addressCheck.Store(check)
	defer s.addressCheck.Store(nil)
	return check.Run(ctx, via)
}

func (s *Server) removeRemote(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	if !s.lockRemote(w) {
		return
	}
	defer s.unlockRemote()
	s.replaceRemote(w, r, nil, func() bool { return s.changeRemote(ctx, w, r, nil, r.URL.Query().Get("leave") == "true") })
}

// couldChangeRemote reports that nothing speaks against the change yet, or answers what does.
func (s *Server) couldChangeRemote(ctx context.Context, w http.ResponseWriter, r *http.Request, next *remote.Record, leave bool) bool {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	_, _, ok := s.readyToChange(ctx, w, r, next, leave)
	return ok
}

// readyToChange looks for whatever would keep the daemon from coming back, and answers it. It gives the
// record as it is and why the daemon cannot restart itself, if so. The caller holds configMu.
func (s *Server) readyToChange(ctx context.Context, w http.ResponseWriter, r *http.Request, next *remote.Record, leave bool) (before *remote.Record, byHandOnly error, ok bool) {
	before, err := remote.Load(s.cfg.DataDir)
	switch {
	case errors.Is(err, remote.ErrNewer):
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error() + ": use that version to change it", Reason: reasonNewerRecord})
		return nil, nil, false
	case err != nil && next != nil:
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error() + ": remove it first", Reason: reasonBrokenRecord})
		return nil, nil, false
	}
	check, ok := s.nextConfig(w, r, nil)
	if !ok {
		return nil, nil, false
	}
	if !leave && !s.letsIn(r, remote.Origins(check.Settings.AllowedOrigins, next)) {
		writeJSON(w, http.StatusConflict, apiError{Error: "this page is open at the address that goes away, and would lose its connection", Reason: reasonOwnAddress})
		return nil, nil, false
	}
	if s.refuseListen(w, r, check) || s.refuseOtherPort(ctx, w, check, next) {
		return nil, nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	byHandOnly = s.supervised(ctx)
	if byHandOnly == nil && !sameRecord(next, s.cfg.Remote) {
		// Before anything is made at a service that would have to be undone.
		if s.restartPending() {
			writeJSON(w, http.StatusConflict, errRestarting)
			return nil, nil, false
		}
		if s.refuseBusyEditor(w) {
			return nil, nil, false
		}
	}
	return before, byHandOnly, true
}

// changeRemote replaces the record, nil for none, and restarts the daemon. It reports whether the record is the
// new one.
func (s *Server) changeRemote(ctx context.Context, w http.ResponseWriter, r *http.Request, next *remote.Record, leave bool) bool {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	restarted := false
	_, broken := remote.Load(s.cfg.DataDir)
	before, byHandOnly, ok := s.readyToChange(ctx, w, r, next, leave)
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	if byHandOnly == nil && !sameRecord(next, s.cfg.Remote) {
		if !s.reserveRestart(w) {
			return false
		}
		defer func() {
			if !restarted {
				s.releaseRestart()
			}
		}()
	}
	// No login ends from here until it is written: what is written stays after a logout.
	s.codes.mu.Lock()
	defer s.codes.mu.Unlock()
	if s.refuseEnded(w, r) {
		return false
	}
	if err := s.writeRecord(next); err != nil {
		writeError(w, r, err)
		return false
	}
	answer := map[string]any{"restarting": false, "started_at": s.started}
	switch {
	case sameRecord(next, s.cfg.Remote):
		writeJSON(w, http.StatusOK, answer)
		return true
	case byHandOnly != nil:
		answer["how"] = byHand(byHandOnly)
		writeJSON(w, http.StatusOK, answer)
		return true
	}
	who := "the command line"
	if loginOf(r) != "" {
		who = "a browser"
	}
	log.Printf("api: %s changed the remote access; restarting", who)
	// The restart stops this daemon, which gives up what the request holds, and may not give up the restart with it.
	restarting, stop := context.WithTimeout(context.WithoutCancel(ctx), serviceTimeout)
	defer stop()
	if err := s.cfg.Service.Restart(restarting); err != nil {
		log.Printf("api: %v", err)
		undo := broken // a file that could not be read cannot be written again
		if undo == nil {
			undo = s.writeRecord(before)
		}
		if undo != nil {
			log.Printf("api: %v", undo)
			writeJSON(w, http.StatusInternalServerError, apiError{Reason: reasonHalfDone,
				Error: "SessionBay could not restart, and could not put back what was set up before. The change is in force after the next start"})
			return true
		}
		// Also when somebody stops the daemon at this moment.
		writeJSON(w, http.StatusInternalServerError, apiError{Reason: reasonNoRestart, Error: "SessionBay could not restart, so everything stays as it was. The reason is in its log"})
		return false
	}
	restarted = true
	answer["restarting"] = true
	writeJSON(w, http.StatusAccepted, answer)
	return true
}

// refuseEnded answers for a change that is under way while its login ends or the daemon stops, which would
// otherwise come up again.
func (s *Server) refuseEnded(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case s.gate.isClosed():
		writeError(w, r, errDaemonStopping)
	case s.hasEnded(r):
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
	default:
		return false
	}
	return true
}

func (s *Server) writeRecord(record *remote.Record) error {
	if record == nil {
		return remote.Remove(s.cfg.DataDir)
	}
	return remote.Save(s.cfg.DataDir, *record)
}
