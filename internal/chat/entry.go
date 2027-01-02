// Package chat reads an agent's transcript as a conversation: what the user asked, what the
// agent said, and what it did. Each request reads a bounded part of the file, however long the
// conversation is.
package chat

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	runtime "github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/letter"
)

// Kind says what an entry is.
type Kind string

const (
	KindUser        Kind = "user"        // a message of the user
	KindText        Kind = "text"        // what the agent wrote
	KindPhotos      Kind = "photos"      // photos from the agent's tool output
	KindPlan        Kind = "plan"        // what the agent wants to do, for the user's approval
	KindTool        Kind = "tool"        // what the agent did, or news of something it did before
	KindShell       Kind = "shell"       // what came of a shell line of the user, "! …" before it
	KindFinished    Kind = "finished"    // the end of a turn
	KindInterrupted Kind = "interrupted" // the user stopped the turn
	KindCompacted   Kind = "compacted"   // the agent summarised everything before
	KindSkipped     Kind = "skipped"     // a line too long to read
	KindUnknown     Kind = "unknown"     // something that Chat does not know, so it cannot show it
)

// Entry is one thing in the conversation. Its ID is its place in the file, so it never changes.
type Entry struct {
	ID   string     `json:"id"`
	Kind Kind       `json:"kind"`
	At   *time.Time `json:"at,omitempty"`
	Text string     `json:"text,omitempty"`
	// Older and Newer are where paging can resume around a skipped record.
	Older string `json:"older,omitempty"`
	Newer string `json:"newer,omitempty"`
	// Why is set for a KindUnknown only.
	Why UnknownWhy `json:"why,omitempty"`
	// From is who wrote a KindUser that is not the user's: another session, or SessionBay.
	From string `json:"from,omitempty"`
	// Shell says that a message is a shell line of the user, "! …". A message can begin so too.
	Shell bool `json:"shell,omitempty"`
	// Beside says that words of the user stand with the result of a call. They are no message that
	// the agent can go back to.
	Beside bool `json:"beside,omitempty"`
	// Cut says that a text of the entry is longer than what is here. See ReadEntry.
	Cut bool `json:"cut,omitempty"`
	// Photos is how many photos ReadPhoto has for it.
	Photos int `json:"photos,omitempty"`
	// Millis is how long a finished turn took.
	Millis int64 `json:"ms,omitempty"`
	// Tool is a call and Result what came of it. The two are often entries of their own, which
	// the call's ID or the task joins.
	Tool   *Tool   `json:"tool,omitempty"`
	Result *Result `json:"result,omitempty"`

	photos []photo
	// raw is the whole of a message with a From, as the agent got it.
	raw string
}

// input is a message to the agent. Only one without From is the user's.
func input(text string, photos []photo) Entry {
	e := Entry{Kind: KindUser, Text: withoutMarks(text, len(photos)), photos: photos}
	if from, body, ok := letter.Read(e.Text); ok {
		e.From, e.Text, e.raw = from, body, e.Text
	}
	return e
}

// Verb is the kind of work a tool does, the same for every agent.
type Verb string

const (
	VerbRead   Verb = "read"
	VerbEdit   Verb = "edit"
	VerbRun    Verb = "run"
	VerbSearch Verb = "search"
	VerbFetch  Verb = "fetch"
	VerbAgent  Verb = "agent"
	VerbAsk    Verb = "ask"
	VerbOther  Verb = "other"
)

// Tool is one call of a tool.
type Tool struct {
	ID   string `json:"id,omitempty"`
	Verb Verb   `json:"verb"`
	// Target is what it works on: a path, a command, or the tool's name for VerbOther.
	Target string `json:"target"`
	// Input is the whole of a target that does not fit on one line.
	Input     string     `json:"input,omitempty"`
	Questions []Question `json:"questions,omitempty"`
	// Async says that the agent goes on without the answer.
	Async bool `json:"async,omitempty"`
}

// Question is one the agent asks the user.
type Question struct {
	Text string `json:"text"`
	// Header is the short name the agent's screen has for it.
	Header  string   `json:"-"`
	Multi   bool     `json:"multi,omitempty"`
	Options []Option `json:"options,omitempty"`
}

type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Status is how a call stands.
type Status string

const (
	StatusDone    Status = "done"
	StatusFailed  Status = "failed"
	StatusRunning Status = "running" // it goes on in the background
)

// Result is what came of a call.
type Result struct {
	// For is the ID of the call, and Task that of the background work it started. One of them
	// is enough.
	For    string `json:"for,omitempty"`
	Task   string `json:"task,omitempty"`
	Status Status `json:"status"`
	Output string `json:"output,omitempty"`
	// Lines is the length of the whole output, or of the file that was read.
	Lines int `json:"lines,omitempty"`
	// Changes is what the call did to files, whichever tool it was, as far as the agent has
	// noted it. MoreChanges is how many files it changed besides.
	Changes     []Change `json:"changes,omitempty"`
	MoreChanges int      `json:"more_changes,omitempty"`
	Millis      int64    `json:"ms,omitempty"`
	// Exit is how a shell line ended, when the agent says so and it was no success.
	Exit int `json:"exit,omitempty"`
	// Answers are the user's, one for each question that has one.
	Answers []Answer `json:"answers,omitempty"`
}

// ChangeKind says what became of a file, "" when it was there before and after.
type ChangeKind string

const (
	ChangeNew     ChangeKind = "new"
	ChangeDeleted ChangeKind = "deleted"
)

// Change is what a call did to one file.
type Change struct {
	// Path is empty when only the call's target has it.
	Path    string     `json:"path,omitempty"`
	Kind    ChangeKind `json:"kind,omitempty"`
	Added   int        `json:"added,omitempty"`
	Removed int        `json:"removed,omitempty"`
	// Diff is unified, without a file header. Lines is the length of the whole of it, without
	// the headers of its parts, and 0 when the agent kept none.
	Diff  string `json:"diff,omitempty"`
	Lines int    `json:"lines,omitempty"`
}

// maxChanges bounds the files that a result names. A command can change thousands.
const maxChanges = 50

func newChange(path string, kind ChangeKind, diff string) Change {
	c := Change{Path: path, Kind: kind, Diff: diff}
	for line := range strings.Lines(diff) {
		switch line[0] {
		case '+':
			c.Added++
		case '-':
			c.Removed++
		case '@', '\\':
			continue
		}
		c.Lines++
	}
	return c
}

type Answer struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// photoMarks are what agents write into a message in the place of its photos.
var photoMarks = regexp.MustCompile(`^(?:\[Image #\d+\]\s*)+`)

// withoutMarks takes the marks off a message that has photos: those show by themselves.
func withoutMarks(text string, photos int) string {
	if photos == 0 {
		return text
	}
	return photoMarks.ReplaceAllString(text, "")
}

// photo is one kept inside the transcript.
type photo struct{ mediaType, base64 string }

// Turn is what a line says about the agent's turn.
type Turn string

const (
	TurnRunning Turn = "running"
	TurnEnded   Turn = "ended"
)

// parsed is what one line of a transcript holds.
type parsed struct {
	entries         []Entry
	turn            Turn   // "" when the line says nothing about it
	cwd             string // where the agent was, "" when the line does not say
	at              *time.Time
	setup           Setup // what it says about how the agent runs
	command         modelCommand
	codexPhotos     *codexPhotoEntry
	codexToolOutput bool
}

// isBefore says that the line is from before the agent was started. One without a time can be.
func (p parsed) isBefore(started time.Time) bool {
	if p.at == nil {
		return !started.IsZero()
	}
	return p.at.Before(started)
}

// parser reads one line. One of a type that it does not know gives a KindUnknown when it seems to
// hold conversation, and else nothing: the agents write many that are only for themselves, and new
// ones with each version.
type parser func(line []byte) parsed

// parsers has a reader for each format a transcript can have.
var parsers = map[runtime.TranscriptFormat]parser{
	runtime.TranscriptFormatClaude: parseClaude,
	runtime.TranscriptFormatCodex:  parseCodex,
}

// Readable reports whether the format has a reader.
func Readable(format runtime.TranscriptFormat) bool { return parsers[format] != nil }

// The most of each text that a page holds. The rest comes with ReadEntry.
const (
	maxMessage = 32 << 10
	maxOutput  = 4 << 10
	maxDiff    = 4 << 10 // of one file
	maxDiffs   = 12 << 10
	maxTarget  = 300
	maxOptions = 20
)

// shorten cuts the entry's texts to what a page holds.
func (e Entry) shorten() Entry {
	var cut bool
	e.Text, cut = head(e.Text, maxMessage)
	e.Cut = e.Cut || cut
	if e.Tool != nil {
		tool := *e.Tool
		tool.Input, cut = head(tool.Input, maxOutput)
		e.Cut = e.Cut || cut
		e.Tool = &tool
	}
	if e.Result != nil {
		result := *e.Result
		// The end of an output is what tells.
		result.Output, cut = tail(result.Output, maxOutput)
		e.Cut = e.Cut || cut
		result.Changes = shortenDiffs(result.Changes, maxDiff, maxDiffs)
		e.Result = &result
	}
	return e
}

// shortenDiffs cuts each diff, and all of them together, after a whole line. Its Lines still tell
// how long it is.
func shortenDiffs(changes []Change, each, all int) []Change {
	short := slices.Clone(changes)
	for i := range short {
		diff, cut := head(short[i].Diff, min(each, all))
		if cut {
			diff = diff[:strings.LastIndexByte(diff, '\n')+1]
		}
		all -= len(diff)
		short[i].Diff = diff
	}
	return short
}

// size is about how many bytes the entry takes in an answer.
func (e Entry) size() int {
	n := 200 + len(e.Text)
	if e.Tool != nil {
		n += len(e.Tool.Target) + len(e.Tool.Input)
		for _, q := range e.Tool.Questions {
			n += len(q.Text)
			for _, o := range q.Options {
				n += len(o.Label) + len(o.Description)
			}
		}
	}
	if e.Result != nil {
		n += len(e.Result.Output)
		for _, c := range e.Result.Changes {
			n += 80 + len(c.Path) + len(c.Diff)
		}
		for _, a := range e.Result.Answers {
			n += len(a.Question) + len(a.Answer)
		}
	}
	return n
}

func head(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit], true
}

func tail(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	from := len(s) - limit
	for from < len(s) && !utf8.RuneStart(s[from]) {
		from++
	}
	// A whole line reads better than the end of one.
	if nl := strings.IndexByte(s[from:], '\n'); nl >= 0 && from+nl+1 < len(s) {
		from += nl + 1
	}
	return s[from:], true
}

// newTool puts the target on one line, and keeps the whole of it when that loses something.
func newTool(id string, verb Verb, target string) *Tool {
	target = strings.TrimSpace(target)
	line, _, more := strings.Cut(target, "\n")
	line, cut := head(line, maxTarget)
	t := &Tool{ID: id, Verb: verb, Target: line}
	if more || cut {
		t.Input = target
	}
	return t
}

func countLines(s string) int {
	if s = strings.TrimRight(s, "\n"); s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// newFileDiff is the diff of a file that did not exist, and deletedFileDiff of one that no
// longer does.
func newFileDiff(content string) string {
	return wholeFileDiff("+", hunkHeader(0, 0, 1, countLines(content)), content)
}

func deletedFileDiff(content string) string {
	return wholeFileDiff("-", hunkHeader(1, countLines(content), 0, 0), content)
}

func wholeFileDiff(sign, header, content string) string {
	if countLines(content) == 0 {
		return ""
	}
	return header + sign + strings.ReplaceAll(strings.TrimRight(content, "\n"), "\n", "\n"+sign)
}

func parseTime(s string) *time.Time {
	at, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return nil
	}
	at = at.UTC()
	return &at
}

// inFolder leaves the session's own folder out of a path.
func inFolder(path, folder string) string {
	if rest, ok := strings.CutPrefix(path, strings.TrimRight(folder, "/")+"/"); ok && folder != "" {
		return rest
	}
	return path
}
