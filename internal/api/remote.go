package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/engeloded/helmyard/internal/remote"
)

// Remote access is an address at which the user's own devices reach this Helmyard. The record of it is
// read at the start, as the configuration is, so a change is in force after a restart.

func (s *Server) remoteTable() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/remote":    s.remoteStatus,
		"PUT /api/remote":    s.setRemote,
		"DELETE /api/remote": s.removeRemote,
	}
}

// origins are the addresses at which browsers log in besides this machine's own, as of the start.
func (s *Server) origins() []string {
	return remote.Origins(s.cfg.Config.AllowedOrigins, s.cfg.Remote)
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
	// Unproven says that the address was saved although no check found this Helmyard there.
	Unproven bool `json:"unproven,omitempty"`
	// Problem says why the record is not used. A newer one is not removed here either.
	Problem string `json:"problem,omitempty"`
	Newer   bool   `json:"newer,omitempty"`
	// Ways are those that can be set up here.
	Ways []remote.Way `json:"ways"`
	// Origins are the https addresses in force, for each of which there can be a QR code.
	Origins []string `json:"origins"`
	// ConnectedServers is how many other Helmyards a login here reaches as well.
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
	record, problem := remote.Load(s.cfg.DataDir)
	out := RemoteStatus{Ways: remote.Ways, Origins: remote.HTTPS(s.origins()), StartedAt: s.started, InForce: sameRecord(record, s.cfg.Remote)}
	if record != nil {
		out.Way, out.Origin, out.Unproven = record.Way, record.Origin, record.Unproven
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

func sameRecord(a, b *remote.Record) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Way == b.Way && a.Origin == b.Origin
}

// The reasons with which a change of the remote access is refused. The outcomes of a check are such
// reasons as well.
const (
	reasonNewerRecord  = "newer_record"
	reasonBrokenRecord = "broken_record"
	reasonOwnAddress   = "own_address"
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
		Anyway bool       `json:"anyway"`
		Leave  bool       `json:"leave"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if !slices.Contains(remote.Ways, body.Way) {
		writeError(w, r, invalidRequest("this version has no such way"))
		return
	}
	origin, err := remote.ParseOrigin(body.Origin)
	if err != nil {
		writeError(w, r, invalidRequest(err.Error()))
		return
	}
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	// A check can take long, and is not to go on for a login that ends or a daemon that stops.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer s.hold(r, &canceler{cancel})()
	outcome, ok := s.checkAddress(ctx, origin)
	if !ok {
		writeJSON(w, http.StatusConflict, apiError{Error: "another address is being checked: try again in some seconds", Reason: reasonCheckRuns})
		return
	}
	if s.refuseEnded(w, r) {
		return
	}
	if outcome != remote.OutcomeHere && !(outcome.MayBeRight() && body.Anyway) {
		writeJSON(w, http.StatusConflict, apiError{Error: outcomeWords[outcome], Reason: string(outcome)})
		return
	}
	s.changeRemote(ctx, w, r, &remote.Record{Way: body.Way, Origin: origin, Unproven: outcome != remote.OutcomeHere}, body.Leave)
}

var outcomeWords = map[remote.Outcome]string{
	remote.OutcomeOther:       "something else answers at this address, or nothing behind it does: it has to lead to this Helmyard",
	remote.OutcomeHostChanged: "the address leads here, but the proxy on the way changes the name of the host: let it pass the Host header on unchanged",
	remote.OutcomeSignIn:      "a sign-in or a redirect stands in front of this address, or it refused the request, so it could not be checked",
	remote.OutcomeUnreachable: "this address could not be reached from this machine",
	remote.OutcomeUntrusted:   "this machine does not trust the certificate at this address, and most phones will not either",
}

// checkAddress asks at the address whether it leads here. Only one check runs at a time.
func (s *Server) checkAddress(ctx context.Context, origin string) (remote.Outcome, bool) {
	check := remote.NewCheck(origin)
	if !s.addressCheck.CompareAndSwap(nil, check) {
		return "", false
	}
	defer s.addressCheck.Store(nil)
	return check.Run(ctx, s.addressVia), true
}

func (s *Server) removeRemote(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.changeRemote(ctx, w, r, nil, r.URL.Query().Get("leave") == "true")
}

// changeRemote replaces the record, nil for none, and restarts the daemon. Whatever would keep the
// daemon from coming back is looked for before anything is written.
func (s *Server) changeRemote(ctx context.Context, w http.ResponseWriter, r *http.Request, next *remote.Record, leave bool) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	before, broken := remote.Load(s.cfg.DataDir)
	switch err := broken; {
	case errors.Is(err, remote.ErrNewer):
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error() + ": use that version to change it", Reason: reasonNewerRecord})
		return
	case err != nil && next != nil:
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error() + ": remove it first", Reason: reasonBrokenRecord})
		return
	}
	check, ok := s.nextConfig(w, r)
	if !ok {
		return
	}
	if !leave && !s.letsIn(r, remote.Origins(check.Settings.AllowedOrigins, next)) {
		writeJSON(w, http.StatusConflict, apiError{Error: "this page is open at the address that goes away, and would lose its connection", Reason: reasonOwnAddress})
		return
	}
	if s.refuseListen(w, r, check) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	byHandOnly := s.supervised(ctx)
	inForce := sameRecord(next, s.cfg.Remote)
	if byHandOnly == nil && !inForce && s.refuseBusyEditor(w) {
		return
	}
	// No login ends from here until it is written: what is written stays after a logout.
	s.codes.mu.Lock()
	defer s.codes.mu.Unlock()
	if s.refuseEnded(w, r) {
		return
	}
	if err := s.writeRecord(next); err != nil {
		writeError(w, r, err)
		return
	}
	answer := map[string]any{"restarting": false, "started_at": s.started}
	switch {
	case inForce:
		writeJSON(w, http.StatusOK, answer)
		return
	case byHandOnly != nil:
		answer["how"] = byHand(byHandOnly)
		writeJSON(w, http.StatusOK, answer)
		return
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
				Error: "Helmyard could not restart, and could not put back what was set up before. The change is in force after the next start"})
			return
		}
		// Also when somebody stops the daemon at this moment.
		writeJSON(w, http.StatusInternalServerError, apiError{Reason: reasonNoRestart, Error: "Helmyard could not restart, so everything stays as it was. The reason is in its log"})
		return
	}
	answer["restarting"] = true
	writeJSON(w, http.StatusAccepted, answer)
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
