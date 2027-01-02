// Package tracker is the one contract between SessionBay and whatever keeps the user's tickets.
// The pages and the API know only what is in here. Each source has an adapter in a package
// below this one, says itself what its boards can do, and passes the tests of trackertest.
// docs/tasks-contract.md describes it.
package tracker

import (
	"context"
	"strings"
	"time"
)

// State is what a status means, whatever a source calls it.
type State string

// The states, in the order of the pages.
const (
	Doing   State = "doing"
	Todo    State = "todo"
	Later   State = "later"
	Done    State = "done"
	Dropped State = "dropped"
)

// Closed reports that nothing more is to be done.
func (s State) Closed() bool { return s == Done || s == Dropped }

// Priority is the source's word and its place among the others: 0 is the most urgent.
type Priority struct {
	Name string `json:"name"`
	Rank int    `json:"rank"`
}

// Ticket is what a list shows of one. Its texts are of one line, cleaned and cut.
type Ticket struct {
	Key   string `json:"key"` // unique on its board
	URL   string `json:"url,omitempty"`
	Title string `json:"title"`
	Type  string `json:"type,omitempty"` // the name of its Type
	// Level is that of its type: see Type. IsEpic says that it is 1 or more.
	Level    int       `json:"level,omitempty"`
	IsEpic   bool      `json:"is_epic"`
	Status   string    `json:"status"`
	State    State     `json:"state"`
	Priority *Priority `json:"priority,omitempty"`
	Labels   []string  `json:"labels"`
	People   []string  `json:"people"`
	Parent   string    `json:"parent,omitempty"` // the epic, or what else holds it
	// Parts counts the tickets that it holds, nil where the source does not say without being asked
	// about this one. An epic can be empty, and a ticket that is no epic can hold others.
	Parts *Parts `json:"parts,omitempty"`
	// BlockedBy are the tickets that it waits for and that are not done. They can be on another
	// board. With FieldDepends in More there are others, which the source did not name.
	BlockedBy []Ref `json:"blocked_by"`
	// Created and Updated are each a date, or a date and time where the source knows it.
	Created string `json:"created,omitempty"`
	Updated string `json:"updated,omitempty"`
	// Extra are the values of further fields of the source, by the id of the board's Field.
	Extra map[string][]string `json:"extra,omitempty"`
	// Seen holds, by field, what an Edit gives as From where that is not the value shown here:
	// one that was cleaned or cut. See Seen.
	Seen map[string]string `json:"seen,omitempty"`
	// Names holds, by field and by the entry as it is shown, the exact entry where that is another
	// one. A Change that removes an entry gives the exact one. See Entries.
	Names map[string]map[string]string `json:"names,omitempty"`
	// More are the ids of the fields that have entries which are not shown, or may have.
	More []string `json:"more,omitempty"`
	// CanGo are the statuses that it can go to, where the source knows them without being asked
	// about the ticket. Without them a change of many finds out.
	// An empty list says that it can go nowhere.
	CanGo []string `json:"can_go,omitzero"`
}

// Labelled puts the source's exact labels on the ticket.
func (t *Ticket) Labelled(exact []string) {
	shown, names, more := Entries(exact)
	t.Labels = shown
	if names != nil {
		t.Names = map[string]map[string]string{FieldLabels: names}
	}
	if more {
		t.More = append(t.More, FieldLabels)
	}
}

// Parts says how many tickets another one holds, and how many of them are closed.
type Parts struct {
	Total  int `json:"total"`
	Closed int `json:"closed"`
}

// MarkAway marks the blockers that are not on the board.
func (t *Ticket) MarkAway(here func(key string) bool) { markAway(t.BlockedBy, here) }

func markAway(refs []Ref, here func(key string) bool) {
	for i := range refs {
		refs[i].Away = refs[i].Key != "" && !here(refs[i].Key)
	}
}

// Ref is another ticket as one names it.
type Ref struct {
	Key    string `json:"key"`
	Title  string `json:"title,omitempty"`
	Status string `json:"status,omitempty"`
	State  State  `json:"state,omitempty"`
	URL    string `json:"url,omitempty"`
	// Entry is what a change gives to remove it from a field, where that is not the key: a note
	// can stand beside the key, or there is only text and no ticket.
	Entry string `json:"entry,omitempty"`
	// Words say how it is related, such as "is blocked by", where a list holds more than one kind.
	Words string `json:"words,omitempty"`
	// Away says that it is not on this board, so that only URL leads to it.
	Away bool `json:"away,omitempty"`
}

// Comment is what somebody said about a ticket. Text is Markdown of others.
type Comment struct {
	ID     string `json:"id"`
	Author string `json:"author"`
	At     string `json:"at"`
	Text   string `json:"text"`
}

// MoreBlocks stands in More for Detail.Blocks, which is no field of a board.
const MoreBlocks = "blocks"

// Detail is all that the page of one ticket shows.
type Detail struct {
	Ticket
	// Text is Markdown that others can have written.
	Text       string `json:"text"`
	Epic       *Ref   `json:"epic,omitempty"`
	Members    []Ref  `json:"members"`
	DependsOn  []Ref  `json:"depends_on"`
	Blocks     []Ref  `json:"blocks"`
	ReplacedBy []Ref  `json:"replaced_by"`
	// Related are others that have to do with it, where the source notes that.
	Related []Ref    `json:"related,omitempty"`
	Moves   []Status `json:"moves"` // the statuses that it can go to now
	// Editable are the ids of the fields that this login can change on this ticket now.
	Editable []string `json:"editable"`
	// Exact holds, by field, the value that editing begins with where it is not the one shown, so
	// that what was cleaned away for showing is not lost by a change of something else in it.
	Exact map[string]string `json:"exact,omitempty"`
	// CanComment says that this login can write a comment on this ticket.
	CanComment bool      `json:"can_comment"`
	Comments   []Comment `json:"comments"`
	// MoreComments says that there are older ones, which only the source shows.
	MoreComments bool `json:"more_comments,omitempty"`
	// Own are the fields that this ticket has beside the board's, with ids that begin with
	// OwnPrefix. Their values are in Extra. A change of one needs Can.Own.
	Own []Field `json:"own,omitempty"`
	// Fixed holds, by field, why it cannot be edited on this ticket.
	Fixed map[string]string `json:"fixed,omitempty"`
	// Up are the tickets that hold it, the nearest first.
	Up []Ref `json:"up,omitempty"`
}

// MarkAway marks the tickets that are not on the board.
func (d *Detail) MarkAway(here func(key string) bool) {
	if d.Epic != nil {
		d.Epic.Away = !here(d.Epic.Key)
	}
	for _, refs := range [][]Ref{d.Members, d.DependsOn, d.Blocks, d.ReplacedBy, d.Related, d.BlockedBy, d.Up} {
		markAway(refs, here)
	}
}

// Status is one of a source's, with what it means.
type Status struct {
	Name  string `json:"name"`
	State State  `json:"state"`
	// Asks and Move are said of a move of a ticket only. Asks are the fields that can or have to be
	// given with it, in Change.With. Move is the source's opaque id of this one way to the status.
	Asks []Field `json:"asks,omitempty"`
	Move string  `json:"move,omitempty"`
}

// Kind says how a field is shown and changed.
type Kind string

// The kinds. A value of List, Tickets and People is changed by adding and removing, all others by
// From and To.
const (
	Choice  Kind = "choice"  // one of Values
	Line    Kind = "line"    // one line, with Values as offers
	Text    Kind = "text"    // Markdown
	List    Kind = "list"    // several words, with Values as offers
	Tickets Kind = "tickets" // keys of the same board
	Date    Kind = "date"    // YYYY-MM-DD
	Number  Kind = "number"  // a decimal number, such as "-1.5"
	Person  Kind = "person"  // one person, by the source's opaque value
	People  Kind = "people"  // several persons, by the source's opaque values
)

// Many reports that a field of this kind has several entries.
func (k Kind) Many() bool { return k == List || k == Tickets || k == People }

// The ids of the fields that each source has by the same name. Others are in Ticket.Extra.
const (
	FieldTitle    = "title"
	FieldStatus   = "status"
	FieldType     = "type"
	FieldPriority = "priority"
	FieldLabels   = "labels"
	FieldPeople   = "people"
	FieldDepends  = "depends_on"
	FieldMembers  = "members" // the tickets that it holds: Detail.Members
	FieldParent   = "parent"  // the one that holds it: Ticket.Parent
	FieldText     = "text"
	// FieldRelated is a Line where it is free text, and of kind Tickets where its entries are links:
	// Ref.Entry is then the opaque id of one relation.
	FieldRelated = "related"
)

// OwnPrefix begins the id of a field that only some tickets have: see Detail.Own.
const OwnPrefix = "own:"

// Field is one that the board's tickets have.
type Field struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   Kind     `json:"kind"`
	Values []string `json:"values"`
	// Change, Bulk and New say where the user can give it: for one ticket, for many, for a new one.
	Change bool `json:"change"`
	Bulk   bool `json:"bulk"`
	New    bool `json:"new"`
	// Required holds for a new ticket, or for the move that asks for it. Default is what the form
	// begins with.
	Required bool   `json:"required"`
	Default  string `json:"default,omitempty"`
	// Options are the values of a Choice, a closed List or a field of people where each has an id
	// beside its words:
	// a change gives Offer.Value, Default is one, and the page shows Offer.Label, which two can
	// share. A source without ids leaves them out, and Values count.
	Options []Offer `json:"options,omitempty"`
	// Free says that values outside the Options are taken, as for labels. Without it they are the
	// only ones.
	Free bool `json:"free,omitempty"`
	// Find says that values are looked up while the user types: see Finder.
	Find bool `json:"find,omitempty"`
	// Me is the value that means this login.
	Me string `json:"me,omitempty"`
	// Now and Seen are told in Status.Asks and Detail.Own: what the ticket has there, and what a
	// change gives as From.
	Now  []Offer `json:"now,omitempty"`
	Seen string  `json:"seen,omitempty"`
}

// The ways in which many tickets are changed.
const (
	Together = "together" // all of them or none
	Each     = "each"     // one after the other; some can fail
)

// Can says what else the board can do.
type Can struct {
	Create   bool `json:"create"`
	Comment  bool `json:"comment"`  // write one
	Comments bool `json:"comments"` // has them
	History  bool `json:"history"`
	Closed   bool `json:"closed"` // lists closed tickets too
	Search   bool `json:"search"` // searches texts, closed tickets too
	Merge    bool `json:"merge"`
	Split    bool `json:"split"`
	Order    bool `json:"order"` // moves tickets between epics and orders them there
	// Bulk is Together, Each, or "" when many cannot be changed at once.
	Bulk string `json:"bulk,omitempty"`
	// Own changes fields of Detail.Own. Ask takes moves with their values: Change.Move and With.
	Own bool `json:"own,omitempty"`
	Ask bool `json:"ask,omitempty"`
}

// Type is a kind of ticket, as the source names it. Where it has an ID, that tells it apart: it is
// the value of the type filter, of Ticket.Seen and of a new ticket's type. Else the name is.
type Type struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Level is 0 for normal work, 1 for what holds that, 2 and more for what holds those, and below 0
	// for a part of normal work.
	Level int `json:"level"`
	// Hidden types are left out of lists until asked for: see Query.Hidden.
	Hidden bool `json:"hidden,omitempty"`
}

// Board is a set of tickets that are looked at together.
type Board struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Parent is the source's word for a ticket that holds others, such as "Epic".
	Parent   string   `json:"parent"`
	Statuses []Status `json:"statuses"` // those known without a ticket, in the source's order
	Fields   []Field  `json:"fields"`
	// Types are the kinds of tickets that it has, where the source tells them.
	Types []Type `json:"types,omitempty"`
	Can   Can    `json:"can"`
	// WhyNot says what turns on what the board could do and does not, "" when nothing is held back.
	WhyNot string `json:"why_not,omitempty"`
	// Problem is why this board cannot be used, while others can.
	Problem string `json:"problem,omitempty"`
	// Settings says that the source is a SettingsKeeper for this board.
	Settings bool `json:"settings,omitempty"`
	// Note is what the user should know of this board although nothing is broken.
	Note string `json:"note,omitempty"`
	// Lists says how the board's tickets can be asked for, where the source answers that itself.
	Lists *Lists `json:"lists,omitempty"`
}

// Field returns the board's field of that id.
func (b Board) Field(id string) (Field, bool) {
	for _, f := range b.Fields {
		if f.ID == id {
			return f, true
		}
	}
	return Field{}, false
}

// About is what the source calls itself.
type About struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Note is one line on where the tickets come from, for the page's menu.
	Note string `json:"note,omitempty"`
	// None says how to make a board where there is none. A command in it stands between backticks.
	None string `json:"none,omitempty"`
}

// Listing is the answer to a Query. With a Problem it holds what was known before.
type Listing struct {
	Items     []Ticket   `json:"items"`
	Truncated bool       `json:"truncated"`
	FetchedAt *time.Time `json:"fetched_at,omitempty"`
	Loading   bool       `json:"loading"` // a newer answer is on its way: ask again soon
	Problem   *Problem   `json:"problem,omitempty"`
	// Next is the Query.After of the next page, "" at the end. A page can be shorter than the limit
	// and still have one.
	Next string `json:"next,omitempty"`
	// Total counts all that the query finds, nil where nobody knows, as for a list that is cut.
	Total *int `json:"total,omitempty"`
	// Looked is, with Truncated, how many tickets were looked at.
	Looked int `json:"looked,omitempty"`
	// Places are told by key, and only in the tree and the order of work.
	Places map[string]Place `json:"places,omitempty"`
}

// Event is one change of a ticket.
type Event struct {
	At    string `json:"at"`
	Who   string `json:"who,omitempty"`
	What  string `json:"what"` // the field's name, or what happened
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Quiet bool   `json:"quiet,omitempty"` // a text changed: From and To are left out
}

// History is a ticket's changes, the newest first.
type History struct {
	Events []Event `json:"events"`
	// Since is when the source began to note them, "" when it always did.
	Since     string `json:"since,omitempty"`
	Truncated bool   `json:"truncated"`
}

// Change is what is to happen to one ticket: one field, so that it cannot succeed by half.
type Change struct {
	Key   string `json:"key"`
	Field string `json:"field"`
	// A single value goes From what the user saw To a new one. From is the value shown, or what
	// Ticket.Seen has for the field.
	// Both are always written, as an empty one is a value too: see ChangeIn.
	From string `json:"from"`
	To   string `json:"to"`
	// A List or Tickets field gets one entry or loses one, so that two people's changes do not collide.
	// What is removed is named exactly: see Ticket.Names.
	Add    string `json:"add,omitempty"`
	Remove string `json:"remove,omitempty"`
	// A change of the status can name its move, Status.Move, and then give what the move asks for,
	// by field. A field that the user did not touch is left out of With, and keeps its value. Both
	// are for one ticket, on a board with Can.Ask.
	Move string           `json:"move,omitempty"`
	With map[string]Given `json:"with,omitempty"`
}

// Given is one value that goes with a move: From what the user saw, Field.Seen, To the new ones.
// An empty To clears the field. It is not the same as none, which is refused.
type Given struct {
	From string   `json:"from"`
	To   []string `json:"to"`
}

// Conflict is a field that somebody else changed since the user saw it.
type Conflict struct {
	Field string `json:"field"`
	From  string `json:"from"` // what the user saw
	Now   string `json:"now"`
	To    string `json:"to"` // what the user wanted
	// Seen is the From of a further change that is to replace Now.
	Seen string `json:"seen"`
}

// Outcome says how one ticket's change went.
type Outcome struct {
	Key      string    `json:"key"`
	Done     bool      `json:"done"`
	Conflict *Conflict `json:"conflict,omitempty"`
	Error    string    `json:"error,omitempty"`
	// Confirm says that somebody works on the ticket. It is changed once its key is confirmed.
	Confirm bool `json:"confirm,omitempty"`
	// Unsure says that no answer came: it may have happened or not.
	Unsure bool `json:"unsure,omitempty"`
	// Fields are the source's reasons for refused fields, by field: see Error.Fields.
	Fields map[string]string `json:"fields,omitempty"`
	// Back is the change that puts the old value back, made from what the adapter read before and
	// after the write. Without it there is no way back, and nobody else works one out.
	Back *Change `json:"back,omitempty"`
}

// New is a ticket to make: its fields by id. A List or Tickets field has several values.
type New struct {
	Fields map[string][]string `json:"fields"`
}

// One returns the value of a field that has one.
func (n New) One(field string) string { return strings.Join(n.Fields[field], "") }

// Made is a new ticket. Lost are the ids of the fields that the source did not take.
type Made struct {
	Ticket Ticket   `json:"ticket"`
	Lost   []string `json:"lost"`
	// Unread says that it is made and could not be read back, so that nobody knows what was lost.
	// Ticket has no Key and no URL where the source took it out of the project's boards at once: a
	// key of outside them is not shown.
	Unread bool `json:"unread,omitempty"`
	// LostNames are the words for Lost, for the page of today, which looks fields up by name. Guard
	// fills them in.
	LostNames []string `json:"-"`
}

// Source is one keeper of tickets. Its methods can be called at the same time. An error is an
// *Error, whose words the user is shown.
type Source interface {
	About() About
	Boards(ctx context.Context) ([]Board, error)
	List(ctx context.Context, board string, q Query) (Listing, error)
	Read(ctx context.Context, board, key string) (Detail, error)
	History(ctx context.Context, board, key string) (History, error)
	Create(ctx context.Context, board string, n New) (Made, error)
	// Change makes the changes, in the board's way for many. The error is for what stopped all of
	// them before the first; else each ticket has its Outcome, in the order given. confirmed are
	// the keys of tickets that may be changed although somebody works on them.
	Change(ctx context.Context, board string, changes []Change, confirmed []string) ([]Outcome, error)
	Comment(ctx context.Context, board, key, text string) error
	// Home is what is known of a key without asking anybody, for the names of sessions. Boards can
	// have the same keys: board says which is meant, or if it is "", the session's folder.
	Home(board, key, folder string) (Home, bool)
	// Changed moves whenever a list may have changed.
	Changed() time.Time
}

// Home is what the names of sessions and groups show of a ticket.
type Home struct {
	// Project is set by Project.Home: a source does not know whose it is.
	Project string
	Board   string
	// Space is where the key is unique, "" if it is in the whole source. Project.Home puts the project before it.
	Space string
	// Ticket has only its URL, if there is one, while the ticket is not known.
	Ticket Ticket
	Epic   Ref
	// Folder is where a session about it opens. "" leaves that to the configuration.
	Folder string
	// Missing says that the source was asked and has no such ticket.
	Missing bool
}
