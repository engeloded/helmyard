// Package overview arranges sessions for the user: which ticket each is about, which session
// looks after which, and which of them belong together. It only reads what it is given.
package overview

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/store"
)

// Kind is what holds the sessions of a group together.
type Kind string

const (
	KindEpic   Kind = "epic"
	KindTicket Kind = "ticket"
	KindName   Kind = "name"
	KindParent Kind = "parent_session"
)

// The values of group_by.
const (
	byEpic   = "epic"
	byTicket = "ticket"
	byName   = "name"
	byParent = "parent_session"
)

// A group_name that starts with this is no name: alone it says "in no group", and with a session's id
// after it "in the group of that session". No name has a control character, so nobody can type it.
const notAName = "\x01"

// NoGroup is the group_name of a session that the user took out of every group.
const NoGroup = notAName

// Joined is the group_name of a session that the user put in the group of that session.
func Joined(id string) string { return notAName + id }

// ChosenName is the name of the group that a group_name holds, "" when it holds none.
func ChosenName(stored string) string {
	if strings.HasPrefix(stored, notAName) {
		return ""
	}
	return stored
}

// Rules are the parts of the configuration that decide how sessions are arranged.
type Rules struct {
	GroupBy []string
	Pattern *regexp.Regexp // of a ticket's key
	Site    string         // of the ticket tracker, "" without one
	// Ticket is what the tracker knows of a key, all "" when it knows nothing; nil knows
	// nothing of any.
	Ticket func(key string) (title, epicKey, epicTitle string)
}

// Group is sessions that belong together.
type Group struct {
	Key       string   `json:"key"`
	Kind      Kind     `json:"kind"`
	Title     string   `json:"title"`
	TicketKey string   `json:"ticket_key,omitempty"`
	URL       string   `json:"url,omitempty"`
	Sessions  []string `json:"session_ids"`
	Live      int      `json:"live"`
	NeedsYou  int      `json:"needs_you"`
	// LastActivity is nil while nothing is known of any of them.
	LastActivity *time.Time `json:"last_activity"`
}

// Member is what a group counts of one of its sessions.
type Member struct {
	ID           string
	Waits        int
	LastActivity time.Time
}

// View is all sessions of the ledger seen together.
type View struct {
	rules  Rules
	rows   map[string]store.Session
	helped map[string]bool   // has a session that it started, or that joined it
	joined map[string]bool   // has a session that joined it
	cut    map[string]bool   // stands alone although it follows another: the oldest of a circle
	epics  map[string]string // the title of each epic that a session's ticket is in
}

// New returns the view of rows, which should be all sessions: an ended parent still says
// where its helpers belong.
func New(rows []store.Session, rules Rules) *View {
	v := &View{rules: rules, rows: make(map[string]store.Session, len(rows)), helped: map[string]bool{}, joined: map[string]bool{}, cut: map[string]bool{}, epics: map[string]string{}}
	for _, row := range rows {
		v.rows[row.ID] = row
	}
	for _, row := range rows {
		if _, ok := v.rows[row.ParentSessionID]; ok {
			v.helped[row.ParentSessionID] = true
		}
		if target := v.joinedTo(row); target != "" {
			v.helped[target], v.joined[target] = true, true
		}
	}
	for _, row := range rows {
		if oldest := v.circle(row.ID); oldest != "" {
			v.cut[oldest] = true
		}
	}
	if rules.Ticket != nil && slices.Contains(rules.GroupBy, byEpic) {
		for _, row := range rows {
			if key := v.Ticket(row); key != "" {
				if _, epic, title := rules.Ticket(key); epic != "" {
					v.epics[epic] = title
				}
			}
		}
	}
	return v
}

// joinedTo is the session whose group this one joined, "" for none and for one that is gone.
func (v *View) joinedTo(row store.Session) string {
	id, ok := strings.CutPrefix(row.GroupName, notAName)
	if _, known := v.rows[id]; !ok || !known || id == row.ID {
		return ""
	}
	return id
}

// follows is the session in whose group this one stands: the one that it joined, else its parent
// while nothing else was chosen. "" for none.
func (v *View) follows(id string) string {
	row := v.rows[id]
	if target := v.joinedTo(row); target != "" {
		return target
	}
	// One that joined a session which is gone is where it would be by itself.
	chose := row.GroupName == NoGroup || ChosenName(row.GroupName) != ""
	if _, ok := v.rows[row.ParentSessionID]; !ok || chose {
		return ""
	}
	return row.ParentSessionID
}

// circle is the oldest session of the circle that id is part of, "" when it is in none.
func (v *View) circle(id string) string {
	seen := []string{id}
	for next := v.follows(id); next != ""; next = v.follows(next) {
		if next == id {
			return slices.MinFunc(seen, func(a, b string) int {
				return cmp.Or(v.rows[a].CreatedAt.Compare(v.rows[b].CreatedAt), strings.Compare(a, b))
			})
		}
		if slices.Contains(seen, next) {
			return "" // it leads into a circle and is not part of it
		}
		seen = append(seen, next)
	}
	return ""
}

// Name is what the user calls the session. One that has no name of its own is told from the others
// of its folder by the start of its id.
func Name(row store.Session) string {
	return cmp.Or(row.Label, "session in "+filepath.Base(row.Cwd)+" #"+row.ID[:min(4, len(row.ID))])
}

// Ticket is the key of the ticket the session is about: the one it was started for, else a
// group name that is a key, else the first key in its label.
func (v *View) Ticket(row store.Session) string {
	switch {
	case row.TicketKey != "":
		return row.TicketKey
	case v.IsTicket(row.GroupName):
		return row.GroupName
	}
	return v.keyIn(row.Label)
}

// IsTicket reports that the whole text is a ticket's key.
func (v *View) IsTicket(text string) bool {
	if v.rules.Pattern == nil || text == "" {
		return false
	}
	return v.rules.Pattern.FindString(text) == text
}

// keyIn is the first key in the text that has no letter or digit beside it.
func (v *View) keyIn(text string) string {
	if v.rules.Pattern == nil {
		return ""
	}
	for _, at := range v.rules.Pattern.FindAllStringIndex(text, -1) {
		before, _ := utf8.DecodeLastRuneInString(text[:at[0]])
		after, _ := utf8.DecodeRuneInString(text[at[1]:])
		if !wordRune(before) && !wordRune(after) {
			return text[at[0]:at[1]]
		}
	}
	return ""
}

// wordRune is false for the rune that stands for "no rune".
func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// TicketURL is the ticket's page, "" without a tracker.
func TicketURL(site, key string) string {
	if site == "" || key == "" {
		return ""
	}
	return strings.TrimRight(site, "/") + "/browse/" + key
}

// Above returns the nearest and the outermost live session above this one, both "" when there
// is none or when the sessions above started each other in a circle. exited holds the sessions
// whose agent has ended, which are not live although their pane may run on.
func (v *View) Above(id string, exited map[string]bool) (nearest, outermost string) {
	seen := map[string]bool{id: true}
	for next := v.rows[id].ParentSessionID; ; next = v.rows[next].ParentSessionID {
		row, ok := v.rows[next]
		if !ok {
			return nearest, outermost
		}
		if seen[next] {
			return "", ""
		}
		seen[next] = true
		if row.State != store.StateDead && !exited[next] {
			nearest, outermost = cmp.Or(nearest, next), next
		}
	}
}

// GroupOf is the group the session belongs to, without members. Its key is "" when it is in
// none. What the user or a skill chose goes before all that group_by says.
func (v *View) GroupOf(id string) Group {
	row, ok := v.rows[id]
	if !ok {
		return Group{}
	}
	switch name := ChosenName(row.GroupName); {
	case row.GroupName == NoGroup:
		return Group{}
	case v.joinedTo(row) != "" && !v.cut[id]:
		return v.GroupOf(v.joinedTo(row))
	case v.IsTicket(name):
		return v.chosenTicket(name)
	case name != "":
		return Group{Key: "name:" + name, Kind: KindName, Title: name}
	}
	for _, by := range v.rules.GroupBy {
		switch by {
		case byEpic:
			if group, ok := v.epicOf(v.Ticket(row)); ok {
				return group
			}
		case byTicket:
			if key := v.Ticket(row); key != "" {
				return v.ofTicket(key)
			}
		case byParent:
			// A helper is where its parent is.
			if _, ok := v.rows[row.ParentSessionID]; ok && !v.cut[id] {
				return v.GroupOf(row.ParentSessionID)
			}
			if v.helped[id] {
				return parentGroup(row)
			}
		}
	}
	// Somebody joined it, although group_by does not group by parent.
	if v.joined[id] {
		return parentGroup(row)
	}
	return Group{}
}

func parentGroup(row store.Session) Group {
	return Group{Key: "parent_session:" + row.ID, Kind: KindParent, Title: Name(row)}
}

// chosenTicket is the group of a ticket's key that was chosen: the epic's when the key is one or
// is in one, else the ticket's, whatever group_by says.
func (v *View) chosenTicket(key string) Group {
	for _, by := range v.rules.GroupBy {
		switch by {
		case byEpic:
			if group, ok := v.epicOf(key); ok {
				return group
			}
			if title, ok := v.epics[key]; ok {
				return v.ticketGroup(KindEpic, key, title)
			}
		case byTicket:
			return v.ofTicket(key)
		}
	}
	return v.ofTicket(key)
}

// epicOf is the group of the epic that the ticket is in.
func (v *View) epicOf(key string) (Group, bool) {
	if key == "" || v.rules.Ticket == nil {
		return Group{}, false
	}
	_, epic, title := v.rules.Ticket(key)
	if epic == "" {
		return Group{}, false
	}
	return v.ticketGroup(KindEpic, epic, title), true
}

func (v *View) ofTicket(key string) Group {
	title := ""
	if v.rules.Ticket != nil {
		title, _, _ = v.rules.Ticket(key)
	}
	return v.ticketGroup(KindTicket, key, title)
}

func (v *View) ticketGroup(kind Kind, key, title string) Group {
	return Group{Key: string(kind) + ":" + key, Kind: kind, Title: cmp.Or(title, key), TicketKey: key, URL: TicketURL(v.rules.Site, key)}
}

// Groups collects the members into their groups, the one with the latest activity first.
func (v *View) Groups(members []Member) []Group {
	found := map[string]*Group{}
	for _, m := range members {
		group := v.GroupOf(m.ID)
		if group.Key == "" {
			continue
		}
		g := found[group.Key]
		if g == nil {
			g = &group
			found[group.Key] = g
		}
		g.Sessions = append(g.Sessions, m.ID)
		if v.rows[m.ID].State != store.StateDead {
			g.Live++
		}
		g.NeedsYou += m.Waits
		if !m.LastActivity.IsZero() && (g.LastActivity == nil || m.LastActivity.After(*g.LastActivity)) {
			g.LastActivity = &m.LastActivity
		}
	}
	out := make([]Group, 0, len(found))
	for _, g := range found {
		out = append(out, *g)
	}
	at := func(g Group) time.Time {
		if g.LastActivity == nil {
			return time.Time{}
		}
		return *g.LastActivity
	}
	slices.SortFunc(out, func(a, b Group) int { return cmp.Or(at(b).Compare(at(a)), strings.Compare(a.Key, b.Key)) })
	return out
}
