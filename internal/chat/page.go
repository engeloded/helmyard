package chat

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/guard"
	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// limits bound one page. Tests shorten them.
type limits struct {
	entries     int   // how many entries a page has, about
	read        int64 // how much of the file it reads
	send        int   // how many bytes of text it has, about
	chunk       int64 // how much is read at a time
	localPhotos bool  // whether to read Codex photo records alongside display events
}

var pageLimits = limits{entries: 60, read: 8 << 20, send: 256 << 10, chunk: 256 << 10, localPhotos: true}

func chatPageLimits(file File) limits {
	lim := pageLimits
	if file.Format == runtime.TranscriptFormatCodex {
		// Room for all four maximum-size photos in a tool output line,
		// their base64 encoding and the record envelope.
		lim.read = 32 << 20
	}
	return lim
}

// maxEntryText is the most of one text that ReadEntry gives.
const maxEntryText = 1 << 20

var (
	// ErrStartAgain says that a cursor does not fit the file: the agent went on in another
	// conversation, or the file was replaced.
	ErrStartAgain = errors.New("chat: the conversation is not the one the cursor is from")
	// ErrNoEntry says that there is no such entry or photo.
	ErrNoEntry = errors.New("chat: no such entry")
)

// NoConversation is an error that says, for the user, why a session has none to read.
type NoConversation string

func (e NoConversation) Error() string { return string(e) }

// File is the transcript of one conversation.
type File struct {
	ID     string
	Path   string
	Format runtime.TranscriptFormat
	// IdleSince is since when its agent says that it waits for the user, zero when it does not.
	IdleSince time.Time
	// Live is where its agent writes the text as it goes, nil when it does not.
	Live *LiveLog
	// LiveProblem says why that could not be found.
	LiveProblem error
	// Started is when its agent was started, zero when that is not known.
	Started time.Time
	// ByHand says that the user started it in the terminal, and not SessionBay.
	ByHand bool
	// Launched is what it was told then to run this conversation with.
	Launched runtime.Setup
	// subagent says that it is the conversation of a subagent, see SubagentFile. from is the number
	// of its first own line.
	subagent bool
	from     int64
	// written says that all lines count which were written into this one file, also those that the
	// user took back. Those of a file that it goes on with do not.
	written bool
}

// parser is the reader of the file's lines, nil for a format that nobody knows.
func (f File) parser() parser {
	parse := f.rawParser()
	if parse == nil {
		return nil
	}
	return func(line []byte) parsed { return contained(parse, line) }
}

// contained is what a line holds. One that a parser panics on is something that Chat cannot show.
func contained(parse parser, line []byte) (out parsed) {
	if guard.Do("reading a line of a conversation", func() error { out = parse(line); return nil }) != nil {
		return parsed{entries: []Entry{unknownEntry(UnknownReader)}}
	}
	return out
}

func (f File) rawParser() parser {
	switch {
	case f.subagent && f.Format == runtime.TranscriptFormatClaude:
		return parseClaudeSubagent
	case f.subagent && f.Format == runtime.TranscriptFormatCodex:
		return parseCodexFrom(f.from)
	}
	return parsers[f.Format]
}

// Page is a part of a conversation, the oldest entry first.
type Page struct {
	// Conversation tells one file from another. An entry is asked for by it and its own ID.
	Conversation string  `json:"conversation"`
	Entries      []Entry `json:"entries"`
	// Older is the cursor of the page before this one, "" at the start of the conversation.
	Older string `json:"older,omitempty"`
	// Prompt is the last message of the user before this page, nil when there is none. It is not
	// set after a cursor.
	Prompt *Prompt `json:"prompt,omitempty"`
	// Newer is the cursor of what comes after this page. It is not set on an older page.
	Newer string `json:"newer,omitempty"`
	// More says that there is already something after Newer.
	More bool `json:"more,omitempty"`
	// Turn is the last thing the page says about the agent's turn, "" for nothing.
	Turn Turn `json:"turn,omitempty"`
	// IdleSince is since when the agent says that it waits for the user. That ends a turn whose
	// end the conversation does not hold.
	IdleSince *time.Time `json:"idle_since,omitempty"`
	// Queued are the messages that the agent has yet to read, nil when that is not known.
	Queued *[]runtime.Queued `json:"queued,omitempty"`
	// Draft is what the agent writes now, after all that the conversation has.
	Draft *Draft `json:"draft,omitempty"`
	// Setup is what the agent runs with at the end of the conversation or, after a cursor, what
	// changed of that. It is not set on an older page.
	Setup *Setup `json:"setup,omitempty"`
	// Reported is what the agent itself said that it runs with now, nil when it does not. It can be
	// newer than Setup. It is not set on an older page.
	Reported *runtime.Setup `json:"reported,omitempty"`
	// Started is when the agent was started. Nothing from before says what it runs with.
	Started *time.Time `json:"started,omitempty"`
}

// cursor is a place in a file: the start of a line or, in a line that is too long to read,
// anywhere within it.
type cursor struct {
	file   string
	offset int64
	within bool
}

var cursorPattern = regexp.MustCompile(`^([0-9A-Za-z-]{1,80}~[0-9a-f]{1,16})~([0-9]{1,18})(w?)$`)

func (c cursor) String() string {
	s := c.file + "~" + strconv.FormatInt(c.offset, 10)
	if c.within {
		s += "w"
	}
	return s
}

func parseCursor(s string) (cursor, error) {
	m := cursorPattern.FindStringSubmatch(s)
	if m == nil {
		return cursor{}, ErrStartAgain
	}
	offset, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return cursor{}, ErrStartAgain
	}
	return cursor{file: m[1], offset: offset, within: m[3] != ""}, nil
}

// reading is an open transcript.
type reading struct {
	f     *joined
	name  string // the conversation and which parts of files it is
	size  int64
	parse parser
	lim   limits
	left  int64 // how much may still be read
	// started is when the agent was started.
	started  time.Time
	launched runtime.Setup
}

func open(file File, lim limits) (*reading, error) {
	parse := file.parser()
	if parse == nil {
		return nil, fmt.Errorf("chat: no reader for the format %q", file.Format)
	}
	f, err := openJoined(file)
	if err != nil {
		return nil, err
	}
	return &reading{f: f, name: file.ID + "~" + f.name(), size: f.size, parse: parse, lim: lim, left: lim.read, started: file.Started, launched: file.Launched}, nil
}

func (r *reading) at(offset int64, within bool) string {
	return cursor{file: r.name, offset: offset, within: within}.String()
}

// find checks that the cursor is a place in this file.
func (r *reading) find(s string) (cursor, error) {
	c, err := parseCursor(s)
	if err != nil {
		return cursor{}, err
	}
	if c.file != r.name || c.offset > r.size {
		return cursor{}, ErrStartAgain
	}
	if c.offset > 0 && !c.within {
		var b [1]byte
		if _, err := r.f.ReadAt(b[:], c.offset-1); err != nil {
			return cursor{}, err
		}
		if b[0] != '\n' {
			return cursor{}, ErrStartAgain // rewritten in place
		}
	}
	return c, nil
}

// maxOneRead is more than any page or search may read, so no one read is longer.
const maxOneRead = 256 << 20

// readAt reads length bytes and counts them.
func (r *reading) readAt(offset, length int64) ([]byte, error) {
	if length < 0 || length > maxOneRead {
		return nil, fmt.Errorf("chat: cannot read %d bytes at once", length)
	}
	buf := make([]byte, length)
	n, err := r.f.ReadAt(buf, offset)
	r.left -= int64(n)
	if err != nil && !(errors.Is(err, io.EOF) && int64(n) == length) {
		if errors.Is(err, io.EOF) {
			return nil, ErrStartAgain // it shrank meanwhile
		}
		return nil, err
	}
	return buf, nil
}

// Latest is the end of the conversation.
func Latest(file File) (Page, error) { return read(file, chatPageLimits(file), (*reading).latest) }

// Before is the page that ends at the cursor, the Older one of a page.
func Before(file File, older string) (Page, error) {
	return read(file, chatPageLimits(file), func(r *reading) (Page, error) { return r.before(older) })
}

// After is what was added since the cursor, the Newer one of a page.
func After(file File, newer string) (Page, error) {
	return read(file, chatPageLimits(file), func(r *reading) (Page, error) { return r.after(newer) })
}

func read(file File, lim limits, page func(*reading) (Page, error)) (Page, error) {
	r, err := open(file, lim)
	if err != nil {
		return Page{}, err
	}
	defer r.f.Close()
	p, err := page(r)
	if p.Conversation = r.name; p.Entries == nil {
		p.Entries = []Entry{}
	}
	if !file.IdleSince.IsZero() {
		p.IdleSince = &file.IdleSince
	}
	if !file.Started.IsZero() {
		p.Started = &file.Started
	}
	return p, err
}

func (r *reading) latest() (Page, error) {
	p, err := r.back(r.size, true)
	if err == nil && p.Older == "" {
		p.Setup.fromLaunch(r.launched)
	}
	if older, no := parseCursor(p.Older); err == nil && no == nil && !older.within {
		err = r.setupBefore(older.offset, p.Setup)
	}
	if err == nil {
		p.Prompt, err = r.promptBefore(p.Older)
	}
	return p, err
}

func (r *reading) before(older string) (Page, error) {
	c, err := r.find(older)
	if err != nil {
		return Page{}, err
	}
	p, err := r.back(c.offset, c.within)
	p.Newer, p.Setup = "", nil
	if err == nil {
		p.Prompt, err = r.promptBefore(p.Older)
	}
	return p, err
}

// back reads lines backwards from end. When cut is set, what stands right before end is not a
// whole line: the last one of a file can be half written.
func (r *reading) back(end int64, cut bool) (Page, error) {
	var (
		p           = Page{Setup: &Setup{}}
		buf         []byte // the bytes from start on that no line was made of yet
		start       = end
		newest      = int64(-1) // where the lines of the page end
		fromEnd     []Entry     // the last entry first
		sent, shown int
	)
	for {
		nl := bytes.LastIndexByte(buf, '\n')
		switch {
		case cut && nl >= 0:
			// What follows the last newline is not a whole line.
			buf, cut = buf[:nl+1], false
			end = start + int64(len(buf))
			if newest < 0 {
				newest = end
			}
			continue
		case cut && start == 0:
			// Not one whole line.
			p.Newer = r.at(0, false)
			return p, nil
		case !cut && newest < 0:
			newest = end
		}
		if !cut && len(buf) > 0 {
			from, err := r.backLineStart(start, buf)
			if err != nil {
				return Page{}, err
			}
			if from >= 0 {
				offset := start + int64(from)
				line := r.line(offset, buf[from:])
				if p.Turn == "" {
					p.Turn = line.turn
				}
				r.take(p.Setup, line)
				for _, e := range slices.Backward(line.entries) {
					fromEnd = append(fromEnd, e)
					sent += e.size()
					if e.Tool != nil || e.Result == nil {
						shown++
					}
				}
				buf, end = buf[:from], offset
				if end == 0 || shown >= r.lim.entries || sent >= r.lim.send {
					break
				}
				continue
			}
		}
		if start == 0 {
			break
		}
		if r.left <= 0 {
			if !cut && int64(len(buf)) >= r.lim.read {
				// The line alone is more than one page may read. The next page looks for its start.
				fromEnd = append(fromEnd, Entry{ID: entryID(start, 0), Kind: KindSkipped, Older: r.at(start, true), Newer: r.at(end, false)})
				end, cut = start, true
			} else if cut {
				end = start
			}
			break
		}
		// Grow reads while assembling a long line so that prepending chunks
		// copies a bounded multiple of the line's length.
		size := min(max(r.lim.chunk, int64(len(buf))), start, r.left)
		chunk, err := r.readAt(start-size, size)
		if err != nil {
			return Page{}, err
		}
		start -= size
		if cut {
			buf = nil // Discard the incomplete line.
		}
		buf = append(chunk, buf...)
	}
	slices.Reverse(fromEnd)
	p.Entries = fromEnd
	if end > 0 {
		p.Older = r.at(end, cut)
	}
	if newest >= 0 {
		p.Newer = r.at(newest, false)
	} else {
		p.Newer = r.at(r.size, true)
	}
	return p, nil
}

// backLineStart locates the last whole line of buf, or returns -1 while its start is missing.
func (r *reading) backLineStart(start int64, buf []byte) (int, error) {
	from := bytes.LastIndexByte(buf[:len(buf)-1], '\n') + 1
	if from > 0 || start == 0 {
		return from, nil
	}
	if int64(len(buf)) < r.lim.read {
		return -1, nil
	}
	// A record at the limit fits if the preceding byte is its delimiter.
	delimiter, err := r.readAt(start-1, 1)
	if err != nil || delimiter[0] != '\n' {
		return -1, err
	}
	return 0, nil
}

func (r *reading) after(newer string) (Page, error) {
	c, err := r.find(newer)
	if err != nil {
		return Page{}, err
	}
	var (
		p     Page
		buf   []byte
		pos   = c.offset // where buf starts
		cut   = c.within // buf starts in the middle of a line
		shown int
		sent  int
	)
	for {
		nl := bytes.IndexByte(buf, '\n')
		if nl >= 0 {
			if cut {
				cut = false
			} else {
				line := r.line(pos, buf[:nl+1])
				if line.turn != "" {
					p.Turn = line.turn
				}
				if told := line.setup; told != (Setup{}) && !line.isBefore(r.started) {
					if p.Setup != nil {
						told.fill(*p.Setup, false)
					}
					p.Setup = &told
				}
				for _, e := range line.entries {
					p.Entries = append(p.Entries, e)
					sent += e.size()
					shown++
				}
			}
			buf, pos = buf[nl+1:], pos+int64(nl)+1
			if shown >= r.lim.entries || sent >= r.lim.send {
				break
			}
			continue
		}
		read := pos + int64(len(buf))
		if cut {
			buf, pos = nil, read
		}
		if read >= r.size {
			break
		}
		if r.left <= 0 {
			if !cut && int64(len(buf)) >= r.lim.read {
				p.Entries = append(p.Entries, Entry{ID: entryID(pos, 0), Kind: KindSkipped})
				buf, pos, cut = nil, read, true
			}
			break
		}
		chunk, err := r.readAt(read, min(max(r.lim.chunk, int64(len(buf))), r.size-read, r.left))
		if err != nil {
			return Page{}, err
		}
		buf = append(buf, chunk...)
	}
	p.Newer = r.at(pos, cut)
	// What is left can be a line that is still being written.
	p.More = pos+int64(len(buf)) < r.size || bytes.IndexByte(buf, '\n') >= 0
	return p, nil
}

func entryID(offset int64, n int) string { return fmt.Sprintf("%d.%d", offset, n) }

// line parses one line, with the texts as short as a page has them.
func (r *reading) line(offset int64, raw []byte) parsed {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return parsed{}
	}
	out := r.parseAt(offset, raw, nil)
	entries := make([]Entry, len(out.entries))
	for i, e := range out.entries {
		e.ID, e.Photos, e.photos = entryID(offset, i), len(e.photos), nil
		entries[i] = e.shorten()
	}
	out.entries = entries
	return out
}

var entryPattern = regexp.MustCompile(`^([0-9]{1,18})\.([0-9]{1,4})$`)

// whole reads one entry again, with all of its texts.
func whole(file File, conversation, id string, photoIndex *int) (Entry, error) {
	r, err := open(file, chatPageLimits(file))
	if err != nil {
		return Entry{}, err
	}
	defer r.f.Close()
	m := entryPattern.FindStringSubmatch(id)
	if m == nil {
		return Entry{}, ErrNoEntry
	}
	c, err := r.find(conversation + "~" + m[1])
	if err != nil {
		return Entry{}, err
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return Entry{}, ErrNoEntry
	}
	var buf []byte
	for {
		from := c.offset + int64(len(buf))
		size := min(r.lim.chunk, r.size-from, r.left)
		if size <= 0 {
			return Entry{}, ErrNoEntry
		}
		chunk, err := r.readAt(from, size)
		if err != nil {
			return Entry{}, err
		}
		if end := bytes.IndexByte(chunk, '\n'); end >= 0 {
			buf = append(buf, chunk[:end]...)
			break
		}
		buf = append(buf, chunk...)
	}
	entries := r.parseAt(c.offset, buf, photoIndex).entries
	if n >= len(entries) {
		return Entry{}, ErrNoEntry
	}
	e := entries[n]
	e.ID, e.Photos = id, len(e.photos)
	return e, nil
}

// ReadEntry is one entry with the whole of its texts, up to a limit.
func ReadEntry(file File, conversation, id string) (Entry, error) {
	e, err := whole(file, conversation, id, nil)
	if err != nil {
		return Entry{}, err
	}
	e.photos = nil
	texts := []*string{&e.Text}
	if e.Tool != nil {
		texts = append(texts, &e.Tool.Input)
	}
	if e.Result != nil {
		texts = append(texts, &e.Result.Output)
	}
	for _, text := range texts {
		var cut bool
		*text, cut = head(*text, maxEntryText)
		e.Cut = e.Cut || cut
	}
	if e.Result != nil {
		e.Result.Changes = shortenDiffs(e.Result.Changes, maxEntryText, maxEntryText)
	}
	return e, nil
}

// Asked is a call that asks the user something, and how it stands.
type Asked struct {
	Tool
	// Result is what came of it, with the answers, nil while there is none.
	Result *Result
	// Interrupted says that the user stopped the agent instead of answering.
	Interrupted bool
	// Over says that nobody waits for an answer any more: the conversation went on without one, or
	// the agent was started again.
	Over bool
}

// Open reports that the agent still waits for the answer.
func (a Asked) Open() bool { return a.Result == nil && !a.Interrupted && !a.Over }

// ReadAsked reads a call that asks something, and all that the conversation has after it.
func ReadAsked(file File, conversation, id string) (Asked, error) {
	e, err := ReadEntry(file, conversation, id)
	if err != nil {
		return Asked{}, err
	}
	if e.Tool == nil || len(e.Tool.Questions) == 0 {
		return Asked{}, ErrNoEntry
	}
	out := Asked{Tool: *e.Tool}
	// A process that is gone took its dialog with it, and left no result. One that the agent did
	// not wait for is answered with a message, which a new process takes too.
	out.Over = !e.Tool.Async && e.At != nil && e.At.Before(file.Started)
	line, _, _ := strings.Cut(id, ".")
	after := false
	for next := conversation + "~" + line; ; {
		page, err := After(file, next)
		if err != nil {
			return Asked{}, err
		}
		for _, e := range page.Entries {
			switch {
			case !after:
				after = e.ID == id
			case e.Kind == KindInterrupted:
				out.Interrupted = true
			case e.Kind == KindUser, e.Tool != nil && len(e.Tool.Questions) > 0:
				out.Over = true
			case e.Result != nil && e.Result.For == out.ID && out.ID != "":
				if out.Result == nil {
					out.Result = &Result{Status: e.Result.Status}
				}
				out.Result.Answers = append(out.Result.Answers, e.Result.Answers...)
			}
		}
		if !page.More || page.Newer == next {
			return out, nil
		}
		next = page.Newer
	}
}

// MessagesFrom are the messages of the user from an entry on, which is the first of them, with the
// whole of their texts. Among those after it can be some of other sessions, as the agent got them.
func MessagesFrom(file File, conversation, id string) ([]Entry, error) {
	first, err := whole(file, conversation, id, nil)
	if err != nil {
		return nil, err
	}
	if first.Kind != KindUser || first.From != "" || first.Beside {
		return nil, ErrNoEntry
	}
	r, err := open(file, pageLimits)
	if err != nil {
		return nil, err
	}
	defer r.f.Close()
	line, _, _ := strings.Cut(id, ".")
	c, err := r.find(conversation + "~" + line)
	if err != nil {
		return nil, err
	}
	var messages []Entry
	for lines := bufio.NewReaderSize(io.NewSectionReader(r.f, c.offset, r.size-c.offset), 256<<10); ; {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return messages, nil
		}
		if err != nil {
			return nil, err
		}
		// What the user said in place of an answer comes with the result of a call.
		if entries := r.parse(bytes.TrimSpace(line)).entries; len(entries) > 0 && entries[0].Kind == KindUser {
			e := entries[0]
			e.Photos, e.photos = len(e.photos), nil
			if len(messages) == 0 {
				// Editing checks whether the target has photos. The entry lookup
				// already checked its companion record, so keep that count.
				e.Photos = max(e.Photos, first.Photos)
			}
			if e.raw != "" { // the agent shows it as it got it
				e.Text = e.raw
			}
			messages = append(messages, e)
		}
	}
}

// photoTypes are those every browser shows as a picture and runs nothing of.
var photoTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// ReadPhoto is one photo of an entry.
func ReadPhoto(file File, conversation, id string, n int) (mediaType string, data []byte, err error) {
	e, err := whole(file, conversation, id, &n)
	if err != nil {
		return "", nil, err
	}
	if n < 0 || n >= len(e.photos) || !slices.Contains(photoTypes, e.photos[n].mediaType) {
		return "", nil, ErrNoEntry
	}
	data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(e.photos[n].base64))
	if err != nil {
		return "", nil, ErrNoEntry
	}
	return e.photos[n].mediaType, data, nil
}
