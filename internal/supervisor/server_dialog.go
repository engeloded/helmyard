package supervisor

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// servers is how the agent there shows its MCP servers.
func (to recipient) servers() harness.ServerPages {
	return harness.RulesOf(to.row.Harness).Servers
}

// serversPage reads the menu of the servers from a screen, nil for any other.
func (to recipient) serversPage(rows []string) *harness.ServersPage {
	if read := to.servers().Page; read != nil {
		return read(dialogPart(rows))
	}
	return nil
}

// dialogIn is the dialog on the screen. The menu of the servers is known also where a small screen
// leaves out how to close it.
func (to recipient) dialogIn(shown harness.Screen) ([]string, store.MessageRefusal) {
	if to.screenChoice {
		if rows, ok := to.readScreenChoice(shown); ok {
			return rows, ""
		}
		return nil, store.RefusedQuestion
	}
	rows, no := dialogIn(shown)
	if no == "" {
		return withoutAbove(rows, to.above), ""
	}
	if page := pageIn(shown); page != nil && to.serversPage(page) != nil {
		return page, ""
	}
	return nil, no
}

// withScreenChoice recognizes structural selectors during a conversation. Existing structured
// requests still use their own handlers.
func (to recipient) withScreenChoice(shown harness.Screen) recipient {
	if !to.screenChoice && len(to.talks) > 0 {
		_, to.screenChoice = to.readScreenChoice(shown)
	}
	return to
}

func (to recipient) readScreenChoice(shown harness.Screen) ([]string, bool) {
	var rows []string
	var ok bool
	if len(to.talks) == 0 {
		rows, _, _, ok = harness.ReadScreenChoice(shown)
	} else {
		var framed bool
		startup := false
		if to.resumeTranscriptUnchanged() {
			var options harness.StartupOptions
			rows, options, framed, ok = harness.ReadScreenChoice(shown)
			startup = ok && options.StartupOnly
		}
		if !startup {
			rows, _, framed, ok = harness.ReadActiveScreenChoice(shown)
		}
		part := dialogPart(rows)
		// A frameless dialog below a known boundary already has its normal keys.
		// Use the structural path when that boundary or its key hints are missing.
		if !startup && !framed && len(part) < len(rows) && asksThere(part) {
			ok = false
		}
	}
	return rows, ok && elsewhere(shown) == "" && !boxShown(shown) && !isHeldMessage(dialogPart(rows)) &&
		!slices.ContainsFunc(rows, planAsked.MatchString) && to.serversPage(rows) == nil &&
		harness.ReadStart(shown).Wait.Kind == harness.StartupChoiceKind
}

// serversOpen says that the menu of the servers can be on the screen in the pane of that PID. A
// message box that was there before until is no sign that it is closed.
type serversOpen struct {
	pid   int
	until time.Time
}

// pageMark names an unread page. The words and numbers count, not the signs that move. Its key is
// of this daemon alone, so nobody can try out what a page has.
func (s *Supervisor) pageMark(rows []string) string {
	mac := hmac.New(sha256.New, s.markKey)
	for _, row := range dialogPart(rows) {
		mac.Write([]byte(strings.Join(strings.FieldsFunc(row, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + "\n"))
	}
	return hex.EncodeToString(mac.Sum(nil)[:12])
}

// serversOpening is how long the message box can stay after the command for the menu.
const serversOpening = 10 * time.Second

// maybeServers says that what cannot be recognised on the screen can be a page of the servers. While
// the pane gets smaller, tmux cuts the page before the agent draws it anew, and nothing marks that.
func (s *Supervisor) maybeServers(to recipient) bool {
	open, ok := s.inServers.Load(to.row.ID)
	return ok && open.(serversOpen).pid == to.pane.PID
}

// boxCame notes that the message box was on the screen then.
func (s *Supervisor) boxCame(id string, taken time.Time) {
	if open, ok := s.inServers.Load(id); ok && taken.After(open.(serversOpen).until) {
		s.inServers.CompareAndDelete(id, open)
	}
}

// heldBy tells what the dialog is. The menu of the servers is known by itself: the agent may
// already wait for something else, which it shows only once the user has closed the menu. waits
// says so. The words of another session and a plan come first, since they can look like anything.
// It keeps in mind whether that menu is open: until something else was recognised, what is not has
// no text. While the agent asks something, what is not recognised can be that or still the menu: then
// hidden says that nothing of it is told and that it gets no key. It is answered in Terminal.
func (s *Supervisor) heldBy(to recipient, rows []string, taken time.Time) (hold Hold, servers *harness.ServersPage, waits, hidden bool, err error) {
	id := to.row.ID
	hold, err = s.holdOf(id, rows, to.talks)
	if hold == HoldMessage || hold == HoldPlan {
		s.inServers.Delete(id)
		return hold, nil, false, false, err
	}
	if servers = to.serversPage(rows); servers != nil {
		if servers.Kind == harness.ServersUnread {
			servers.Mark = s.pageMark(rows)
		}
		s.inServers.Store(id, serversOpen{pid: to.pane.PID, until: taken})
		return HoldMenu, servers, hold == HoldRequest, false, err
	}
	if to.screenChoice || slices.ContainsFunc(dialogPart(rows), chosenRow.MatchString) {
		s.inServers.Delete(id)
	} else if s.maybeServers(to) {
		if hold == HoldRequest {
			return hold, nil, false, true, err // Escape could say no to it
		}
		return HoldMenu, &harness.ServersPage{Kind: harness.ServersUnread, Mark: s.pageMark(rows)}, false, false, err
	}
	return hold, nil, false, false, err
}

// answered puts what was read of an answer about the servers in place of its text.
func (to recipient) answered(said *Said) (*Said, *harness.ServersPage) {
	read := to.servers().Answer
	if said == nil || read == nil {
		return said, nil
	}
	page := read(said.Command, said.Text)
	if page == nil {
		return said, nil
	}
	told := *said
	told.Text = page.Text()
	return &told, page
}

// moveInServers presses a key that goes on in the menu of the servers. PageDown would leave the
// cursor of a list where it is, so there the cursor goes over what was in sight.
func (s *Supervisor) moveInServers(ctx context.Context, d shownDialog, key string) (store.MessageRefusal, error) {
	p, down := d.servers, key == "PageDown"
	if hidden := p.Above + p.Below; hidden > 0 && (down && p.Below > 0 || !down && p.Above > 0) {
		if steps, arrow := stepsInList(d.rows, p, down); steps > 0 {
			for step := range steps {
				if step > 0 {
					if there, err := s.awaitServers(ctx, d); err != nil || !there {
						return store.RefusedQuestion, err
					}
				}
				if err := s.input.Press(ctx, d.pane, arrow); err != nil {
					return "", err
				}
			}
			return "", nil
		}
	}
	if down && p.Later || !down && p.Earlier || down && p.Below > 0 || !down && p.Above > 0 {
		return "", s.input.Press(ctx, d.pane, key)
	}
	return store.RefusedQuestion, nil
}

// awaitServers reports that the menu is still at that page. It may be only half drawn for a moment.
func (s *Supervisor) awaitServers(ctx context.Context, d shownDialog) (bool, error) {
	for deadline := time.Now().Add(dialogWait); ; time.Sleep(dialogPoll) {
		shown, err := s.input.View(ctx, d.pane)
		if err != nil {
			return false, err
		}
		if rows, no := d.to.dialogIn(shown); no == "" {
			if page := d.to.serversPage(rows); page != nil && page.Kind == d.servers.Kind && page.Title == d.servers.Title {
				return true, nil
			}
		}
		if time.Now().After(deadline) {
			return false, nil
		}
	}
}

// stepsInList is how far the cursor has to go for the next lines, 0 when it is not in sight.
func stepsInList(rows []string, p *harness.ServersPage, down bool) (int, string) {
	unmarked, at := cursorRow(rows)
	var lines []int
	for i, row := range unmarked {
		if strings.HasPrefix(row, "    ") && !outOfSight.MatchString(row) {
			lines = append(lines, i)
		}
	}
	cursor := slices.Index(lines, at)
	if at < 0 || cursor < 0 {
		return 0, ""
	}
	if down {
		return len(lines) - 1 - cursor + min(p.Below, len(lines)-1), "Down"
	}
	return cursor + min(p.Above, len(lines)-1), "Up"
}

var outOfSight = regexp.MustCompile(`^\s*[↑↓] \d+ more$`)

// EnterSignInAddress gives the agent the address where the sign-in to a server ended, which has the
// code of it. The page has to wait for just that one. The address is never logged or stored.
func (s *Supervisor) EnterSignInAddress(ctx context.Context, id, address string, seen Seen) (store.MessageRefusal, error) {
	ctx = context.WithoutCancel(ctx)
	return s.inShownDialog(ctx, id, "Enter", seen, func(d shownDialog) (store.MessageRefusal, error) {
		if d.servers == nil || !d.servers.TakesAddress {
			return store.RefusedQuestion, nil
		}
		if !harness.EndsSignIn(d.servers.Link, address) {
			return store.RefusedAddress, nil
		}
		if !d.servers.FieldShown {
			if err := s.input.Press(ctx, d.pane, "PageDown"); err != nil {
				return "", err
			}
			if ok, err := s.awaitSignIn(ctx, d, func(p *harness.ServersPage) bool { return p.FieldShown }); err != nil || !ok {
				return store.RefusedQuestion, err
			}
		}
		if err := s.input.Paste(ctx, d.pane, address); err != nil {
			return "", err
		}
		if ok, err := s.awaitSignIn(ctx, d, func(p *harness.ServersPage) bool { return p.FieldShown && p.FieldFull }); err != nil || !ok {
			return store.RefusedQuestion, err
		}
		return "", s.answer(ctx, id, d, "Enter")
	})
}

// awaitSignIn waits until the page of that sign-in is so. It is over when the agent has any other
// page, such as when a browser there finished it meanwhile.
func (s *Supervisor) awaitSignIn(ctx context.Context, d shownDialog, is func(*harness.ServersPage) bool) (bool, error) {
	for deadline := time.Now().Add(dialogWait); time.Now().Before(deadline); time.Sleep(dialogPoll) {
		shown, err := s.input.View(ctx, d.pane)
		if err != nil {
			return false, err
		}
		rows, _ := d.to.dialogIn(shown)
		page := d.to.serversPage(rows)
		// A small screen has no room for the start of the link beside the field.
		if page == nil || page.Kind != harness.ServersSignIn || page.Link != "" && page.Link != d.servers.Link {
			return false, nil
		}
		if is(page) {
			return true, nil
		}
	}
	return false, nil
}
