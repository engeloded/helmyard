package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/access"
	"github.com/engeloded/sessionbay/internal/cloudflared"
	"github.com/engeloded/sessionbay/internal/remote"
)

// The way through Cloudflare: a tunnel of our own leads a public name to the daemon's socket, and Cloudflare
// Access lets one person through. The user makes the rule of Access first, since SessionBay cannot see it. The
// daemon turns everybody else away itself, which is tried before the name leads anywhere.

var (
	// cloudflareTimeout bounds a setup. After a refusal the service is ended as well, which is quick.
	cloudflareTimeout = 70 * time.Second
	// nameSettles is for a new name. Whoever asks for one too early is told for long that there is none.
	nameSettles = 3 * time.Second
	accessWait  = 30 * time.Second
	accessEvery = 2 * time.Second
	connectWait = 20 * time.Second
)

const (
	reasonCloudflare   = "cloudflare_not_ready"
	reasonTeam         = "team_unknown"
	reasonTunnelExists = "tunnel_exists"
	reasonRestartFirst = "restart_first"
	reasonNameTaken    = "name_taken"
	reasonOtherZone    = "other_domain"
	reasonNoConnection = "no_connection"
	reasonTunnelGone   = "tunnel_gone"
)

// cloudflareSetup is what the user gives for this way.
type cloudflareSetup struct {
	origin, host  string
	rule          access.Rule
	anyway, leave bool
}

func parseCloudflare(origin, team, audience, email string) (cloudflareSetup, error) {
	origin, err := remote.ParseOrigin(origin)
	if err != nil {
		return cloudflareSetup{}, err
	}
	host := strings.TrimPrefix(origin, "https://")
	if !cloudflared.IsHost(host) {
		return cloudflareSetup{}, errors.New("a tunnel has the name of a host without a port, such as https://sessionbay.example.com")
	}
	rule, err := access.ParseRule(team, audience, email)
	return cloudflareSetup{origin: origin, host: host, rule: rule}, err
}

// setCloudflare opens the address, or changes who comes through one that is open. The caller holds remoteMu.
func (s *Server) setCloudflare(w http.ResponseWriter, r *http.Request, want cloudflareSetup) {
	leaveGate, ok := s.begin(w, r)
	if !ok {
		return
	}
	defer leaveGate()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), cloudflareTimeout)
	defer cancel()
	defer s.hold(r, &canceler{cancel})()

	record := s.recordNow()
	has := record != nil && record.Cloudflare != nil
	switch {
	case has && record.Origin != want.origin:
		refuse(w, reasonTunnelExists, "there is a tunnel for "+record.Origin+" already: remove that address first")
		return
	case has && record.Cloudflare.Rule == want.rule && !sameRecord(record, s.cfg.Remote):
		// All is made, and only the restart did not happen.
		s.replaceRemote(w, r, record, func() bool { return s.changeRemote(ctx, w, r, record, want.leave) })
		return
	case has != (s.tunnel != nil), has && !sameRecord(record, s.cfg.Remote):
		refuse(w, reasonRestartFirst, "the last change of the remote access is not in force yet: restart SessionBay first")
		return
	}
	program, ok := s.cloudflareReady(ctx, w, want.rule, !has)
	if !ok {
		return
	}
	next := &remote.Record{Way: remote.Cloudflare, Origin: want.origin, Cloudflare: &remote.Tunnelled{Rule: want.rule}}
	if has {
		next.Cloudflare.Tunnel = record.Cloudflare.Tunnel
		s.changeRule(ctx, w, r, program, record, next, want)
		return
	}
	// Whatever would refuse the change does so before anything is made.
	if !s.couldChangeRemote(ctx, w, r, next, want.leave) {
		return
	}
	s.replaceRemote(w, r, next, func() bool { return s.openTunnel(ctx, w, r, program, next, want) })
}

// cloudflareReady looks at everything that the setup needs and the user provides. It gives the path of the program.
func (s *Server) cloudflareReady(ctx context.Context, w http.ResponseWriter, rule access.Rule, signedIn bool) (program string, ok bool) {
	if step := s.cloudflareStep(ctx, signedIn); step.State != cloudflareIsReady {
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonCloudflare, Error: step.Do, Command: step.Command})
		return "", false
	}
	program, err := s.cfg.Cloudflared.Find()
	if err != nil {
		refuseCloudflare(w, err)
		return "", false
	}
	if err := access.New(rule, s.cfg.AccessTransport, s.now).Ready(ctx); err != nil {
		log.Printf("api: the keys of Cloudflare Access: %v", err)
		refuse(w, reasonTeam, "Cloudflare gave no keys for the team "+rule.Team+": look whether the name is right, and whether this computer is online")
		return "", false
	}
	return program, true
}

// changeRule is for an address that is open: only who comes through changes. The old rule stays in force until
// the restart.
func (s *Server) changeRule(ctx context.Context, w http.ResponseWriter, r *http.Request, program string, before, next *remote.Record, want cloudflareSetup) {
	// The token of this very page is for the old rule.
	if before.Cloudflare.Rule != want.rule && !want.leave && strings.EqualFold(r.Host, want.host) {
		refuse(w, reasonOwnAddress, "this page is open at this very address, and has to pass the new rule to come back")
		return
	}
	if !s.cfg.Tunnel.Active(ctx) {
		if err := s.startTunnel(ctx, program, next.Cloudflare.Tunnel); err != nil {
			refuseCloudflare(w, err)
			return
		}
	}
	there, link, err := s.awaitConnection(ctx, next.Cloudflare.Tunnel)
	switch {
	case err != nil: // such as no longer signed in, which this change does not need
		log.Printf("api: whether the tunnel is connected is not known: %v", err)
	case !there:
		refuse(w, reasonTunnelGone, goneTunnel)
		return
	case link == cloudflared.LinkDown && !want.anyway:
		s.refuseConnection(w)
		return
	}
	outcome := s.checkAccess(ctx, want, false)
	if !s.takesAccess(w, r, outcome, want.anyway) {
		return
	}
	next.Unproven = outcome != remote.OutcomeHere || link == cloudflared.LinkDown
	s.replaceRemote(w, r, next, func() bool { return s.changeRemote(ctx, w, r, next, want.leave) })
}

// openTunnel makes the tunnel and opens the address last. When it fails nothing runs any more, and the tunnel
// at Cloudflare is kept on the list, so that the next try goes on with it.
func (s *Server) openTunnel(ctx context.Context, w http.ResponseWriter, r *http.Request, program string, next *remote.Record, want cloudflareSetup) (changed bool) {
	if s.refuseEnded(w, r) {
		return false
	}
	tunnel, err := s.makeTunnel(ctx, want.host)
	if err != nil {
		refuseCloudflare(w, err)
		return false
	}
	closeDoor, err := s.tryDoor(ctx, want, access.New(want.rule, s.cfg.AccessTransport, s.now))
	if err != nil {
		log.Printf("api: the door of the tunnel: %v", err)
		refuse(w, reasonCloudflare, "SessionBay could not open its own side of the tunnel, or did not turn a stranger away there. Nothing was opened: see its log")
		return false
	}
	defer closeDoor()
	defer func() {
		if changed {
			return
		}
		stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
		defer cancel()
		if err := s.cfg.Tunnel.Remove(stopping); err != nil {
			log.Printf("api: the service of the tunnel is left: %v", err)
		}
	}()
	if err := s.startTunnel(ctx, program, tunnel); err != nil {
		refuseCloudflare(w, err)
		return false
	}
	// Access answers a stranger before the tunnel is asked, so that nothing else would show a dead one.
	_, link, err := s.awaitConnection(ctx, tunnel)
	switch {
	case err != nil:
		refuseCloudflare(w, err)
		return false
	case s.refuseEnded(w, r):
		return false
	case link == cloudflared.LinkDown && !want.anyway:
		s.refuseConnection(w)
		return false
	}
	if err := s.route(ctx, tunnel); err != nil {
		refuseCloudflare(w, err)
		return false
	}
	outcome := s.checkAccess(ctx, want, !want.anyway)
	if !s.takesAccess(w, r, outcome, want.anyway) {
		return false
	}
	if !s.cfg.Tunnel.Active(ctx) {
		refuse(w, reasonCloudflare, "cloudflared does not stay up. See: "+s.tunnelLog())
		return false
	}
	next.Unproven, next.Cloudflare.Tunnel = outcome != remote.OutcomeHere || link == cloudflared.LinkDown, tunnel
	return s.changeRemote(ctx, w, r, next, want.leave)
}

// makeTunnel gives the tunnel for this name: the one that an earlier try left, or a new one. Each step is
// written down before it is done.
func (s *Server) makeTunnel(ctx context.Context, host string) (cloudflared.Tunnel, error) {
	dir, folder := s.cfg.DataDir, s.cfg.Tunnel.Folder
	if err := remote.PrepareTunnel(dir); err != nil {
		return cloudflared.Tunnel{}, err
	}
	old, err := remote.MadeTunnel(dir)
	if err != nil {
		return cloudflared.Tunnel{}, err
	}
	if old != nil {
		if old.Host == host && old.ID != "" && cloudflared.HasCredentials(folder) {
			// The user may have deleted it at Cloudflare meanwhile.
			there, _, err := s.cfg.Cloudflared.Look(ctx, folder, *old)
			if err != nil || there {
				return *old, err
			}
		}
		if err := s.takeTunnelAway(ctx); err != nil {
			return cloudflared.Tunnel{}, err
		}
	}
	raw := make([]byte, 4)
	_, _ = rand.Read(raw) // never fails
	tunnel := cloudflared.Tunnel{Name: "sessionbay-" + hex.EncodeToString(raw), Host: host}
	if err := remote.SaveTunnel(dir, tunnel); err != nil {
		return cloudflared.Tunnel{}, err
	}
	if tunnel.ID, err = s.cfg.Cloudflared.Create(ctx, folder, tunnel); err != nil {
		return cloudflared.Tunnel{}, err
	}
	return tunnel, remote.SaveTunnel(dir, tunnel)
}

func (s *Server) startTunnel(ctx context.Context, program string, tunnel cloudflared.Tunnel) error {
	socket, err := remote.TunnelSocket(s.cfg.DataDir)
	if err != nil {
		return err
	}
	if err := cloudflared.WriteConfig(s.cfg.Tunnel.Folder, socket, tunnel); err != nil {
		return err
	}
	return s.cfg.Tunnel.Start(ctx, program)
}

// awaitConnection says whether the tunnel is at Cloudflare and connected, and gives a service that has just
// started some time for it.
func (s *Server) awaitConnection(ctx context.Context, tunnel cloudflared.Tunnel) (there bool, link cloudflared.Link, err error) {
	until := time.Now().Add(connectWait)
	for {
		there, link, err = s.cfg.Cloudflared.Look(ctx, s.cfg.Tunnel.Folder, tunnel)
		if err != nil || !there || link != cloudflared.LinkDown || !time.Now().Before(until) {
			return there, link, err
		}
		pause(ctx, accessEvery)
	}
}

const goneTunnel = "the account that cloudflared is signed in to does not have the tunnel of this address any more. If you signed it in to another account since, " +
	"sign in to the one of this domain again. Else remove the address here, delete its DNS record at Cloudflare, and set it up again"

func (s *Server) refuseConnection(w http.ResponseWriter) {
	refuse(w, reasonNoConnection, "cloudflared runs, but has no connection to Cloudflare yet. A firewall may stop it: it needs port 7844 to the internet, "+
		"over UDP or TCP. See: "+s.tunnelLog())
}

// errOldRecord is a record that an earlier tunnel of SessionBay left, as far as is known here.
var errOldRecord = errors.New("the DNS still leads this name to an earlier tunnel")

// route has the DNS lead the name to the tunnel. Before that, the name goes on the list of what only the user can
// delete. A record that turns out to be somebody else's does not stay on it.
func (s *Server) route(ctx context.Context, tunnel cloudflared.Tunnel) error {
	before, err := remote.Names(s.cfg.DataDir)
	if err != nil {
		log.Printf("api: %v", err) // a new list takes its place
	}
	// This tunnel's own record would have been no refusal, so one noted for it was never made.
	before = slices.DeleteFunc(before, func(one remote.Name) bool { return one.Host == tunnel.Host && one.Tunnel == tunnel.ID })
	noted := slices.ContainsFunc(before, func(one remote.Name) bool { return one.Host == tunnel.Host })
	with := func(host string) []remote.Name {
		others := slices.DeleteFunc(slices.Clone(before), func(one remote.Name) bool { return one.Host == host })
		return append(others, remote.Name{Host: host, Tunnel: tunnel.ID})
	}
	if !noted {
		if err := remote.SaveNames(s.cfg.DataDir, with(tunnel.Host)); err != nil {
			return err
		}
	}
	err = s.cfg.Cloudflared.Route(ctx, s.cfg.Tunnel.Folder, tunnel)
	var zone *cloudflared.OtherZoneError
	switch {
	case err == nil:
		return remote.SaveNames(s.cfg.DataDir, with(tunnel.Host))
	case errors.Is(err, cloudflared.ErrNameTaken) && noted:
		return errOldRecord
	case errors.Is(err, cloudflared.ErrNameTaken):
		return errors.Join(err, remote.SaveNames(s.cfg.DataDir, before))
	case errors.As(err, &zone):
		return errors.Join(err, remote.SaveNames(s.cfg.DataDir, with(zone.Made)))
	}
	return err
}

// tryDoor opens the socket until the daemon restarts, and asks at it as a stranger. Nobody comes further than
// the door meanwhile, not even with a token.
func (s *Server) tryDoor(ctx context.Context, want cloudflareSetup, checker tokenChecker) (closeDoor func(), err error) {
	listener, err := remote.ListenTunnel(s.cfg.DataDir)
	if err != nil {
		return nil, err
	}
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: &door{
		host: want.host, origin: want.origin, access: checker, now: s.now, bare: func() {},
		// Another answer than that of the door, or one that lets everybody in would look like one that is shut.
		next: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusServiceUnavailable, apiError{Error: "this address is being set up: try again in a minute"})
		}),
	}}
	go func() { _ = server.Serve(listener) }()
	closeDoor = func() { _ = server.Close() }
	if err := askDoor(ctx, listener.Addr().String(), want.host); err != nil {
		closeDoor()
		return nil, err
	}
	return closeDoor, nil
}

// askDoor sends one request without a token straight to the socket, which has to be turned away.
func askDoor(ctx context.Context, socket, host string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+"/", nil)
	if err != nil {
		return err
	}
	res, err := transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusForbidden || !strings.Contains(string(body), refusedTunnel) {
		return errors.New("a request without a token was let in")
	}
	return nil
}

// checkAccess asks at the public address as a stranger. With patience it waits for a name that is new.
func (s *Server) checkAccess(ctx context.Context, want cloudflareSetup, patient bool) remote.Outcome {
	until := time.Now().Add(accessWait)
	if patient {
		pause(ctx, nameSettles)
	}
	for {
		outcome := remote.CheckAccess(ctx, want.origin, want.rule.Host(), refusedTunnel, s.addressVia)
		again := outcome == remote.OutcomeUnreachable || outcome == remote.OutcomeUntrusted
		if !again || !patient || ctx.Err() != nil || !time.Now().Before(until) {
			return outcome
		}
		pause(ctx, accessEvery)
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// takesAccess says whether the address may be recorded, or answers why not. An address that Access does not
// guard is never taken.
func (s *Server) takesAccess(w http.ResponseWriter, r *http.Request, outcome remote.Outcome, anyway bool) bool {
	if s.refuseEnded(w, r) {
		return false
	}
	if outcome == remote.OutcomeHere || anyway && outcome.MayBeRight() {
		return true
	}
	writeJSON(w, http.StatusConflict, apiError{Error: accessWords[outcome], Reason: string(outcome)})
	return false
}

var accessWords = map[remote.Outcome]string{
	remote.OutcomeOpen: "Cloudflare Access does not guard this address: a request without a sign-in came the whole way to SessionBay, which turned it away. " +
		"Look whether the Access application has exactly this name",
	remote.OutcomeOther: "something else than the sign-in of your team answers at this address: look whether the Access application has exactly this name, " +
		"and whether the team is right",
	remote.OutcomeUnreachable: "this address could not be reached from this machine yet. A new name can take some minutes",
	remote.OutcomeUntrusted: "Cloudflare has no certificate for this address, or not yet. Its usual one is for names such as sessionbay.example.com, " +
		"with one part before your domain",
}

func refuse(w http.ResponseWriter, reason, says string) {
	writeJSON(w, http.StatusConflict, apiError{Reason: reason, Error: says})
}

// refuseCloudflare says what was not done, never what the program said: that can have a secret.
func refuseCloudflare(w http.ResponseWriter, err error) {
	var zone *cloudflared.OtherZoneError
	switch {
	case errors.Is(err, cloudflared.ErrMissing), errors.Is(err, cloudflared.ErrSignedOut):
		refuse(w, reasonCloudflare, err.Error())
	case errors.Is(err, errOldRecord):
		refuse(w, reasonNameTaken, "the DNS of your domain still has the record for this name from an earlier tunnel of SessionBay, unless you changed it since. "+
			"cloudflared cannot delete it: do that at Cloudflare, then try again")
	case errors.Is(err, cloudflared.ErrNameTaken):
		refuse(w, reasonNameTaken, "the DNS of your domain has a record for this name already, which stays as it is: take another name, or delete the record at Cloudflare")
	case errors.As(err, &zone):
		refuse(w, reasonOtherZone, "this name is not in the domain that cloudflared is signed in to, so Cloudflare made a record for "+zone.Made+
			" instead. Delete that record at Cloudflare, and take a name in your domain")
	default:
		log.Printf("api: %v", err)
		refuse(w, reasonCloudflare, "cloudflared or its service did not do it, or not in time. The log of SessionBay says at which step")
	}
}
