package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/engeloded/sessionbay/internal/notifier"
	"github.com/engeloded/sessionbay/internal/remote"
	"github.com/engeloded/sessionbay/internal/tailscale"
)

// An address that Tailscale serves is private only as long as Funnel is off for it, which the user can turn on
// at any time. So the entry is looked at again and again, and a public address is closed.

type remoteWatch struct {
	// looking is held for a whole look, so that an older answer never comes after a newer one.
	looking sync.Mutex

	mu   sync.Mutex
	view tailscale.View // of the last answer, with no entry while there was none
	// name is the one that this machine has in Tailscale, as far as it said.
	name string
	// failed is how many looks in a row had no answer.
	failed int
	// left says that our entry of a former port is still there, and gone that it was taken away: from then on
	// whatever is there is the user's.
	left, gone bool
	// shut is so from the start until tailscale has said that the address is private and leads here.
	shut bool
	// looked says that one look has ended, with an answer or without.
	looked bool
	// sure says that Tailscale itself said both the entry and the machine's name at the last look, and that they
	// fit the record. After a restart nothing is remembered, and only such an answer opens the address again.
	sure bool
}

// failedLooks are so many without an answer that the user is told. Each is two minutes after the one before.
const failedLooks = 3

var errNoName = errors.New("tailscale does not say which name this machine has")

const oldPort = "If others use this machine too, log your devices out: a program of theirs could have had the old port"

// funnelHeader is on each request that comes by Funnel. Tailscale takes away one that the sender wrote.
const funnelHeader = "Tailscale-Funnel-Request"

// startWatch is called once, before anything is served.
func (s *Server) startWatch() {
	s.remoteWatch.shut = s.watched() != nil
	s.weighFunnel()
}

// weighFunnel decides whether what comes by Funnel is refused: as long as anything that SessionBay made in Tailscale
// is there or may be. Without that a Funnel is the user's own business.
func (s *Server) weighFunnel() {
	record, unread := remote.Load(s.cfg.DataDir)
	places, err := remote.ToUndo(s.cfg.DataDir)
	s.noFunnel.Store(s.watched() != nil || record != nil && record.Tailscale != nil || len(places) > 0 || errors.Join(unread, err) != nil)
}

// watched is the entry of the record that the daemon runs with, nil when there is none to look at.
func (s *Server) watched() *remote.Served {
	if s.cfg.Tailscale == nil || s.cfg.Remote == nil {
		return nil
	}
	return s.cfg.Remote.Tailscale
}

// RemoteIsUnknown reports that the address is closed since tailscale has not answered yet.
func (s *Server) RemoteIsUnknown() bool {
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	return s.remoteWatch.shut && s.remoteWatch.view.Entry == ""
}

// WatchRemote looks at the entry once.
func (s *Server) WatchRemote(ctx context.Context) error {
	s.remoteWatch.looking.Lock()
	defer s.remoteWatch.looking.Unlock()
	return s.look(ctx, false)
}

// firstLook waits for the look after the start, so that nobody is told of an address that is still being looked at.
func (s *Server) firstLook(ctx context.Context) {
	if s.watched() == nil || s.hasLooked() {
		return
	}
	s.remoteWatch.looking.Lock()
	defer s.remoteWatch.looking.Unlock()
	if !s.hasLooked() {
		_ = s.look(ctx, false) // the warning says it
	}
}

func (s *Server) hasLooked() bool {
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	return s.remoteWatch.looked
}

// look needs the lock on looking. asked says that the user wants to know it now.
func (s *Server) look(ctx context.Context, asked bool) error {
	served := s.watched()
	if served == nil {
		s.lookAtTunnel(ctx, asked)
		return nil
	}
	s.leaveOldPort(ctx, served)
	// What counts is the port that SessionBay has now, whichever it had when the address was set up.
	at := served.Place
	at.To = s.cfg.Port
	view, err := s.cfg.Tailscale.View(ctx, at)
	name, said := "", false
	if err == nil {
		name, said, err = s.nameNow(ctx)
	}
	if ctx.Err() != nil {
		return nil // the daemon stops, or nobody waits any more
	}
	watch := &s.remoteWatch
	watch.mu.Lock()
	watch.looked = true
	if err != nil {
		watch.failed++
		watch.sure = false
		watch.mu.Unlock()
		return err // what was known last still counts
	}
	wasPublic, wasShut := isPublic(watch.view), watch.shut
	// One that leads elsewhere is closed as well: whoever is there gets the login cookie of each device, and
	// could come here with it, or with a new code.
	watch.view, watch.name, watch.failed = view, name, 0
	watch.shut = isPublic(view) || !view.Reaches || !strings.EqualFold(name, served.Name)
	shut := watch.shut
	watch.sure = said && !shut
	watch.mu.Unlock()
	if shut && !wasShut {
		s.gate.closeBrowsers() // each connects again, and by this address none can
	}
	switch {
	case isPublic(view) && !wasPublic:
		log.Printf("api: Tailscale Funnel opens SessionBay to the internet, so the address of the remote access is closed")
		if s.cfg.Tell != nil {
			s.cfg.Tell(notifier.AddressEvent("Your remote address was public, so it is closed",
				fmt.Sprintf("Tailscale Funnel is on for port %d. Turn it off to use the address again.", publicPort(view, served.Port))))
		}
	case shut != wasShut:
		log.Printf("api: the address of the remote access is closed: %v", shut)
	}
	return nil
}

// nameNow is the name of this machine in Tailscale. One that signed out or gives no answer still has the last one,
// and said is then false.
func (s *Server) nameNow(ctx context.Context) (name string, said bool, err error) {
	machine, err := s.cfg.Tailscale.Machine(ctx)
	if err == nil && machine.Name != "" {
		return machine.Name, true, nil
	}
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	if s.remoteWatch.name == "" {
		return "", false, errors.Join(errNoName, err)
	}
	return s.remoteWatch.name, false, nil
}

// leaveOldPort takes our entry away when it leads to a port that SessionBay had before. Whoever has that port now
// would get what the devices send, the login's cookie too. It is done once: what is there later is not ours.
func (s *Server) leaveOldPort(ctx context.Context, served *remote.Served) {
	watch := &s.remoteWatch
	watch.mu.Lock()
	wasLeft, gone := watch.left, watch.gone
	watch.mu.Unlock()
	// A change that is under way sees to it, and may be making a new entry at this very place.
	if !served.Made || gone || served.To == s.cfg.Port || !s.remoteMu.TryLock() {
		return
	}
	s.remoteLooks.Store(true)
	defer func() {
		s.remoteLooks.Store(false)
		s.remoteMu.Unlock()
	}()
	changed, err := s.cfg.Tailscale.Unserve(ctx, served.Place)
	if ctx.Err() != nil {
		return
	}
	if changed { // something of the user's is there now, and nobody may be told to take that away
		watch.mu.Lock()
		watch.left = false
		watch.mu.Unlock()
		return
	}
	if err == nil {
		err = s.disown(served.Place)
	}
	if err != nil && !wasLeft {
		log.Printf("api: the entry of tailscale that leads to the port from before is left: %v", err)
	}
	watch.mu.Lock()
	watch.left, watch.gone = err != nil, err == nil
	watch.mu.Unlock()
}

// disown writes down that the entry of the record is not there any more. The caller holds remoteMu.
func (s *Server) disown(at tailscale.Place) error {
	record := s.recordNow()
	if record == nil || record.Tailscale == nil || record.Tailscale.Place != at {
		return nil
	}
	next, served := *record, *record.Tailscale
	served.Made, next.Tailscale = false, &served
	return remote.Save(s.cfg.DataDir, next)
}

func isPublic(view tailscale.View) bool {
	return view.Entry == tailscale.Public || len(view.OpenAt) > 0
}

func publicPort(view tailscale.View, own int) int {
	if view.Entry == tailscale.Public {
		return own
	}
	return view.OpenAt[0]
}

// lookAtRemote is for the user who has just put something right. What was found is in the status.
func (s *Server) lookAtRemote(w http.ResponseWriter, r *http.Request) {
	ctx, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.remoteWatch.looking.Lock()
	defer s.remoteWatch.looking.Unlock()
	if err := s.look(ctx, true); err != nil {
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

// opensAgain says that the address in force would be open after a restart, as far as can be told. Only that of
// Tailscale is closed until a look has gone well.
func (s *Server) opensAgain() bool {
	if s.cfg.Remote == nil || s.cfg.Remote.Way != remote.Tailscale {
		return true
	}
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	return s.remoteWatch.sure
}

// isShut reports that a request comes by the closed address, or from a page of it. Whether allowed_origins has
// it as well does not matter.
func (s *Server) isShut(r *http.Request) bool {
	// With SessionBay's way through Tailscale nothing comes by Funnel, whatever address it names.
	if s.noFunnel.Load() && len(r.Header.Values(funnelHeader)) > 0 {
		return true
	}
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

// underOldName is the entry of the record when the machine has another name or account in Tailscale now: then it can
// neither be used nor taken away, and works again with the old one.
func (s *Server) underOldName(record *remote.Record) *RemoteLeftover {
	if record == nil || record.Tailscale == nil || !record.Tailscale.Made {
		return nil
	}
	s.remoteWatch.mu.Lock()
	defer s.remoteWatch.mu.Unlock()
	at := record.Tailscale.Place
	if name := s.remoteWatch.name; name == "" || strings.EqualFold(name, at.Name) {
		return nil
	}
	return &RemoteLeftover{remote.Tailscale, at.Origin(), at.OffCommand()}
}

// remoteWarning is what is wrong with the entry, "" for nothing that is known.
func (s *Server) remoteWarning() string {
	if s.tunnel != nil {
		return s.tunnelWarning()
	}
	served := s.watched()
	if served == nil {
		return ""
	}
	s.remoteWatch.mu.Lock()
	view, shut, name, failed, left := s.remoteWatch.view, s.remoteWatch.shut, s.remoteWatch.name, s.remoteWatch.failed, s.remoteWatch.left
	s.remoteWatch.mu.Unlock()
	entry := view.Entry
	switch {
	case shut && entry == "":
		return "Tailscale does not answer, so SessionBay does not know whether this address is private and keeps it closed: look at tailscale status"
	// Before Funnel, which Tailscale does not turn off for a name that is not the machine's now.
	case name != "" && !strings.EqualFold(name, served.Name):
		return "this machine is " + name + " in Tailscale now, so SessionBay has closed the address with the old name: set it up again, at another port. If another machine can have taken the old name, log your devices out"
	case isPublic(view):
		return fmt.Sprintf("Tailscale Funnel opens port %d to the whole internet, so SessionBay has closed this address: turn Funnel off for it", publicPort(view, served.Port))
	case !view.Reaches && left:
		return fmt.Sprintf("SessionBay has port %s now, and could not take away its entry of Tailscale that leads to port %s. Take it away with: %s. Then set the address up again. ",
			s.cfg.Port, served.To, served.OffCommand()) + oldPort
	case !view.Reaches && served.To != s.cfg.Port && entry != tailscale.None:
		return fmt.Sprintf("your own entry of Tailscale at this address does not lead to port %s, which SessionBay has now, so it has closed this address: change the entry, or set up another port here. ", s.cfg.Port) + oldPort
	case !view.Reaches && served.To != s.cfg.Port:
		return "SessionBay has another port now, so this address does not lead to it any more: set it up again. " + oldPort
	case entry == tailscale.None:
		return "Tailscale does not serve this address any more: set it up again"
	case !view.Reaches:
		return "Tailscale serves something else at this address now, so SessionBay has closed it: set it up again with another port"
	case failed >= failedLooks:
		return "Tailscale has not said for some minutes whether this address is still private: look at tailscale status"
	}
	return ""
}

// refuseOtherPort refuses a configuration with another port while Tailscale leads devices to this one: whoever took
// it next would get what they send. With an address on record it does, also when nothing can be seen now, as with
// another account. Without one, what Tailscale serves counts, whoever made it. next is the record that is to come,
// nil when that is not what changes.
func (s *Server) refuseOtherPort(ctx context.Context, w http.ResponseWriter, check configCheck, next *remote.Record) bool {
	_, port, err := net.SplitHostPort(check.Settings.Listen)
	if s.cfg.Tailscale == nil || s.cfg.ListenBy != "" || err != nil || port == s.cfg.Port {
		return false
	}
	refuse := func(format string, args ...any) bool {
		writeJSON(w, http.StatusConflict, apiError{Reason: reasonOtherPort, Error: fmt.Sprintf(format, args...)})
		return true
	}
	if next != nil && next.Tailscale != nil {
		return refuse("the configuration has another port than SessionBay runs at, %s instead of %s: apply it first, or put listen back", port, s.cfg.Port)
	}
	first := fmt.Sprintf("give listen the port %s and remove the address of the remote access. Then change the port", s.cfg.Port)
	record, err := remote.Load(s.cfg.DataDir)
	switch {
	case errors.Is(err, remote.ErrNewer):
		return refuse("%v, so Tailscale may lead your devices to port %s of this computer. Use that version to change the port, or put listen back", err, s.cfg.Port)
	case err != nil:
		return refuse("%v, so Tailscale may lead your devices to port %s of this computer. First %s", err, s.cfg.Port, first)
	case record != nil && record.Tailscale != nil:
		return refuse("Tailscale leads your devices to port %s of this computer. First %s, and set the address up again", s.cfg.Port, first)
	}
	ctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	at, err := s.cfg.Tailscale.LeadingTo(ctx, s.cfg.Port)
	switch {
	case errors.Is(err, tailscale.ErrMissing) || err != nil && !s.noFunnel.Load():
		return false // nothing of SessionBay's is there
	case err != nil:
		return refuse("something that SessionBay made in Tailscale may still lead your devices to port %s, and Tailscale does not answer. See sessionbay remote status, and take it away or have SessionBay forget it", s.cfg.Port)
	case len(at) == 0:
		return false
	}
	return refuse("Tailscale still leads your devices to port %s of this computer, by its port %d. First take that away: see tailscale serve status", s.cfg.Port, at[0])
}
