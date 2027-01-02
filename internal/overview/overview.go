// Package overview arranges sessions for the user: which ticket each is about, which session
// looks after which, and which of them belong together. It only reads what it is given.
package overview

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/store"
	"github.com/engeloded/sessionbay/internal/tracker"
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
	// Pattern finds the keys of tickets in the names of sessions in the folder; nil finds none.
	Pattern func(folder string) *regexp.Regexp
	// Ticket is what the source of the tickets knows of a key that a session in the folder is
	// about; nil knows nothing of any. project is the one that the session was linked in, if somebody did:
	// the folder can belong to another one by now, where the key is another ticket.
	Ticket func(key, folder, project string) tracker.Home
}

// RulesFor are the rules for one pass over the sessions. find says which project with tickets a folder is of, such as
// tracker.Projects.Finder, and pattern finds the keys where it says none. They are for one goroutine and one pass, since
// what was asked once is kept.
func RulesFor(groupBy []string, pattern *regexp.Regexp, find func(folder string) (tracker.Project, bool)) Rules {
	rules := Rules{GroupBy: groupBy, Pattern: func(folder string) *regexp.Regexp {
		if p, ok := find(folder); ok {
			return p.Pattern
		}
		return pattern
	}}
	// One view asks for the same key again and again.
	known := map[[3]string]tracker.Home{}
	rules.Ticket = func(key, folder, project string) tracker.Home {
		at := [3]string{key, folder, project}
		home, ok := known[at]
		if !ok {
			if p, ok := find(folder); ok && (project == "" || project == p.Name) {
				home, _ = p.Home("", key, folder)
			}
			known[at] = home
		}
		return home
	}
	return rules
}

// Group is sessions that belong together.
type Group struct {
	Key       string   `json:"key"`
	Kind      Kind     `json:"kind"`
	Title     string   `json:"title"`
	TicketKey string   `json:"ticket_key,omitempty"`
	Project   string   `json:"project,omitempty"` // of the ticket, with its board
	Board     string   `json:"board,omitempty"`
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
	helped map[string]bool // has a session that it started, or that joined it
	joined map[string]bool // has a session that joined it
	cut    map[string]bool // stands alone although it follows another: the oldest of a circle
	// epics are, by their keys, those that a session's ticket is in. Only a group that somebody chose needs
	// them, and then the sources of all projects are asked.
	epics func() map[string]Group
}

// New returns the view of rows, which should be all sessions: an ended parent still says
// where its helpers belong.
func New(rows []store.Session, rules Rules) *View {
	v := &View{rules: rules, rows: make(map[string]store.Session, len(rows)), helped: map[string]bool{}, joined: map[string]bool{}, cut: map[string]bool{}}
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
	v.epics = sync.OnceValue(v.knownEpics)
	return v
}

func (v *View) knownEpics() map[string]Group {
	out := map[string]Group{}
	for _, row := range v.rows {
		if group, ok := epicOf(v.home(row)); ok {
			out[group.Key] = group
		}
	}
	return out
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

// Ticket is the key of the ticket the session is about: the one it was started for or linked to,
// else a group name that is a key, else the first key in its label.
func (v *View) Ticket(row store.Session) string {
	switch {
	case row.TicketKey == store.NoTicket:
		return ""
	case row.TicketKey != "":
		return row.TicketKey
	case v.isTicket(row.Cwd, row.GroupName):
		return row.GroupName
	}
	return v.keyIn(row.Cwd, row.Label)
}

func (v *View) pattern(folder string) *regexp.Regexp {
	if v.rules.Pattern == nil {
		return nil
	}
	return v.rules.Pattern(folder)
}

// isTicket reports that the whole text is the key of a ticket that a session in the folder can be about.
func (v *View) isTicket(folder, text string) bool {
	pattern := v.pattern(folder)
	return pattern != nil && text != "" && pattern.FindString(text) == text
}

// keyIn is the first key in the text that has no letter or digit beside it.
func (v *View) keyIn(folder, text string) string {
	pattern := v.pattern(folder)
	if pattern == nil {
		return ""
	}
	for _, at := range pattern.FindAllStringIndex(text, -1) {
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

// About is the key of the session's ticket and what the source knows of it. The key is "" without one.
func (v *View) About(row store.Session) (key string, home tracker.Home) {
	key = v.Ticket(row)
	if key != "" && v.rules.Ticket != nil {
		home = v.rules.Ticket(key, row.Cwd, row.TicketProject)
	}
	return key, home
}

func (v *View) home(row store.Session) tracker.Home {
	_, home := v.About(row)
	return home
}

// HelperOf is the outermost live session above this one, "" when there is none or when the
// sessions above started each other in a circle. exited holds the sessions whose agent has
// ended, which are not live although their pane may run on.
func (v *View) HelperOf(id string, exited map[string]bool) string {
	seen, found := map[string]bool{id: true}, ""
	for next := v.rows[id].ParentSessionID; ; next = v.rows[next].ParentSessionID {
		row, ok := v.rows[next]
		if !ok {
			return found
		}
		if seen[next] {
			return ""
		}
		seen[next] = true
		if row.State != store.StateDead && !exited[next] {
			found = next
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
	case v.isTicket(row.Cwd, name):
		project := ""
		if name == row.TicketKey {
			project = row.TicketProject
		}
		return v.chosenTicket(name, row.Cwd, project)
	case name != "":
		return Group{Key: "name:" + name, Kind: KindName, Title: name}
	}
	for _, by := range v.rules.GroupBy {
		switch by {
		case byEpic:
			if group, ok := epicOf(v.home(row)); ok {
				return group
			}
		case byTicket:
			if key, home := v.About(row); key != "" {
				return ticketGroup(KindTicket, home, key, home.Ticket.Title, home.Ticket.URL)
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

// chosenTicket is the group of a ticket's key that was chosen for a session in the folder: the
// epic's when the key is one or is in one, else the ticket's, whatever group_by says. project is the
// one that the session was linked in, as in Rules.Ticket.
func (v *View) chosenTicket(key, folder, project string) Group {
	var home tracker.Home
	if v.rules.Ticket != nil {
		home = v.rules.Ticket(key, folder, project)
	}
	ticket := ticketGroup(KindTicket, home, key, home.Ticket.Title, home.Ticket.URL)
	for _, by := range v.rules.GroupBy {
		switch by {
		case byEpic:
			if group, ok := epicOf(home); ok {
				return group
			}
			if group, ok := v.epics()[ticketGroup(KindEpic, home, key, "", "").Key]; ok {
				return group
			}
		case byTicket:
			return ticket
		}
	}
	return ticket
}

// epicOf is the group of the epic that the ticket is in.
func epicOf(home tracker.Home) (Group, bool) {
	if home.Epic.Key == "" {
		return Group{}, false
	}
	return ticketGroup(KindEpic, home, home.Epic.Key, home.Epic.Title, home.Epic.URL), true
}

// Join is the group_name that puts a session in the folder into the group of a ticket or an epic,
// false when there is no such group. The same key can be another ticket, or none, where that session
// works. It then joins a session of the group and not the key.
func (v *View) Join(self, folder, key string) (string, bool) {
	var found string
	for id, row := range v.rows {
		if id == self {
			continue
		}
		group := v.GroupOf(id)
		if group.Key != key {
			continue
		}
		if v.isTicket(folder, group.TicketKey) && v.chosenTicket(group.TicketKey, folder, "").Key == key {
			return group.TicketKey, true
		}
		// One that stands here because of self cannot be joined: that would be a circle, and nothing would move.
		// Of the others the one that is there by itself, and of those the oldest: the rest can go along with one that leaves.
		if !v.leadsTo(id, self) && (found == "" || v.before(row, v.rows[found])) {
			found = id
		}
	}
	if found != "" {
		return Joined(found), true
	}
	// Nobody is in it any more, or nobody was yet: the key alone says which group it is.
	// Before the ticket's key is where it is unique, and both can have a slash.
	_, name, more := strings.Cut(key, ":")
	for more {
		if v.isTicket(folder, name) && v.chosenTicket(name, folder, "").Key == key {
			return name, true
		}
		_, name, more = strings.Cut(name, "/")
	}
	return "", false
}

// leadsTo reports that the session stands in its group because of that one, directly or over others.
func (v *View) leadsTo(id, target string) bool {
	seen := map[string]bool{}
	for next := v.follows(id); next != "" && !seen[next]; next = v.follows(next) {
		if next == target {
			return true
		}
		seen[next] = true
	}
	return false
}

// before reports that a session stands in its group more by itself than the other, or as much and is older.
func (v *View) before(a, b store.Session) bool {
	alone := func(row store.Session) int {
		if v.follows(row.ID) == "" {
			return 0
		}
		return 1
	}
	return cmp.Or(alone(a)-alone(b), a.CreatedAt.Compare(b.CreatedAt), strings.Compare(a.ID, b.ID)) < 0
}

// ticketGroup keeps two tickets with the same key apart, if they are in different spaces.
func ticketGroup(kind Kind, home tracker.Home, key, title, url string) Group {
	in := ""
	if home.Space != "" {
		in = home.Space + "/"
	}
	return Group{Key: string(kind) + ":" + in + key, Kind: kind, Title: cmp.Or(title, key), TicketKey: key, Project: home.Project, Board: home.Board, URL: url}
}

// Renamed are the keys that the group of a ticket or an epic can have now, if its key was old before each project had
// its own tickets: "ticket:AB-1" is "ticket:shop/AB-1" in project shop. There is more than one if several projects can
// have that ticket. There is none for any other key, and none while a session is in a group that has the old one: a
// project without tickets still names its groups so.
func (v *View) Renamed(old string, projects []tracker.Project) []string {
	kind, key, ok := strings.Cut(old, ":")
	// No source of that time had a key with a slash, and every key of today's form has one.
	if !ok || Kind(kind) != KindTicket && Kind(kind) != KindEpic || key == "" || strings.Contains(key, "/") || len(projects) == 0 {
		return nil
	}
	var out []string
	for id := range v.rows {
		group := v.GroupOf(id)
		if group.Key == old {
			return nil
		}
		// Some sources know their tickets only of sessions in their folders.
		if group.Kind == Kind(kind) && group.TicketKey == key && group.Project != "" {
			out = append(out, group.Key)
		}
	}
	for _, p := range projects {
		if !p.IsKey(key) {
			continue
		}
		if home, _ := p.Home("", key, ""); home.Board != "" {
			out = append(out, ticketGroup(Kind(kind), home, key, "", "").Key)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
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
