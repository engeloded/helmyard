package chat

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// LiveLog is a file in which an agent writes its text piece by piece, beside much else. It does
// not say of which conversation a piece is.
type LiveLog struct {
	Name string
	// Path is where to read it, which can be the open file of the agent's process.
	Path  string
	Inode uint64
	// Others are the transcripts of the further conversations that its process has open.
	Others []string
}

// logEvent is what a line of such a file says about the text.
type logEvent int

const (
	logOther   logEvent = iota // nothing
	logPiece                   // the next piece of a message
	logEnd                     // the message is complete, or was stopped
	logUnknown                 // something about a piece that this does not understand
)

// logReaders has a reader for each format whose agent keeps such a file. Of a line that is no
// piece it returns nothing: the file can hold prompts and secrets.
var logReaders = map[runtime.TranscriptFormat]func(line string) (event logEvent, text string, at time.Time){
	runtime.TranscriptFormatCodex: readCodexLog,
}

var (
	codexLogLine  = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d+Z) +[A-Z]+ (push_delta|ConsolidateAgentMessage)(.*)$`)
	codexLogPiece = regexp.MustCompile(`^: "((?:[^"\\]|\\(?:["'\\nrt0]|u\{[0-9a-f]{1,6}\}))*)"$`)
	codexEscape   = regexp.MustCompile(`\\(?:u\{([0-9a-f]+)\}|.)`)
)

// readCodexLog reads a line of ~/.codex/log/tui, as Codex 0.180.0 writes it: a piece is quoted in
// the way of Rust's Debug.
func readCodexLog(line string) (logEvent, string, time.Time) {
	m := codexLogLine.FindStringSubmatch(line)
	if m == nil {
		return logOther, "", time.Time{}
	}
	at, err := time.Parse(time.RFC3339Nano, m[1])
	if err != nil {
		return logUnknown, "", time.Time{}
	}
	if m[2] == "ConsolidateAgentMessage" {
		return logEnd, "", at
	}
	piece := codexLogPiece.FindStringSubmatch(m[3])
	if piece == nil || !utf8.ValidString(piece[1]) {
		return logUnknown, "", at
	}
	isKnown := true
	text := codexEscape.ReplaceAllStringFunc(piece[1], func(escape string) string {
		switch escape[1] {
		case 'n':
			return "\n"
		case 'r':
			return "\r"
		case 't':
			return "\t"
		case '0':
			return "\x00"
		case 'u':
			code, err := strconv.ParseUint(escape[3:len(escape)-1], 16, 32)
			isKnown = isKnown && err == nil && utf8.ValidRune(rune(code))
			return string(rune(code))
		}
		return escape[1:]
	})
	if !isKnown {
		return logUnknown, "", at
	}
	return logPiece, text, at
}

// maxLogRead is how much of the file is read at once. What is before it is passed over.
const maxLogRead = 1 << 20

// followed is how far a file was read, and the message that is at its end.
type followed struct {
	name   string
	inode  uint64
	offset int64     // of the first line that was not whole yet
	last   time.Time // of the last line: they come in order
	seen   time.Time

	message string // "" between two messages
	began   time.Time
	index   int
	line    string // the last line of the message, as far as it has come
	lost    bool   // a part of the message is not known, or it may not be shown
	said    string // the problem that was reported last
}

// Follow reads what the agent of a session wrote to its live log since the last time. It returns
// a problem once, not each time that it is still there.
func (d *Drafts) Follow(session string, file File, now time.Time) error {
	read := logReaders[file.Format]
	if read == nil || file.Live == nil && file.LiveProblem == nil {
		return nil
	}
	d.reading.Lock()
	defer d.reading.Unlock()
	logs := make(map[string]followed, len(d.logs)+1)
	oldest := ""
	for id, f := range d.logs {
		if id == session || now.Sub(f.seen) > draftAge {
			continue
		}
		logs[id] = f
		if oldest == "" || f.seen.Before(logs[oldest].seen) {
			oldest = id
		}
	}
	if len(logs) >= maxDrafts {
		delete(logs, oldest)
	}
	before := d.logs[session]
	f, batches, err := before.next(file, read)
	f.seen, f.said = now, before.said
	if err != nil {
		if f.said == err.Error() {
			err = nil
		} else {
			f.said = err.Error()
		}
	}
	logs[session] = f
	d.logs = logs
	for _, b := range batches {
		b.Session, b.Conversation = session, file.ID
		d.Add(b.Batch, b.at)
	}
	return err
}

type datedBatch struct {
	Batch
	at time.Time
}

func (f followed) next(file File, read func(string) (logEvent, string, time.Time)) (followed, []datedBatch, error) {
	if file.LiveProblem != nil {
		return f.withGap(), nil, file.LiveProblem
	}
	text, from, err := f.unread(file.Live)
	if err != nil {
		return f.withGap(), nil, err
	}
	process, isFirst := strings.CutSuffix(file.Live.Name, ".1.log")
	switch isNew := f.inode != file.Live.Inode; {
	case isNew && from == 0 && isFirst && !strings.HasPrefix(f.name, process+"."):
		f = followed{} // of a process that was not read yet
	case isNew || from != f.offset:
		// The start of what is written now may be before it.
		f = f.withGap()
	}
	f.name, f.inode = file.Live.Name, file.Live.Inode
	var out []datedBatch
	add := func(final bool, text string) {
		index := f.index
		if f.lost {
			index = -1 // it does not go on from what there is
		}
		out = append(out, datedBatch{Batch{Message: f.message, Index: index, Final: final, Text: text}, f.last})
		f.index++
	}
	pieces := ""
	flush := func(final bool) {
		if f.message == "" {
			pieces = ""
			return
		}
		all := f.line + pieces
		whole := strings.LastIndexByte(all, '\n') + 1
		if final {
			whole = len(all)
		}
		f.line, pieces = all[whole:], ""
		if len(f.line) > maxMessage {
			f.line, f.lost = "", true
		}
		if whole > 0 || final || f.lost {
			f.lost = f.lost || f.index == 0 && !isShown(file, f.began) || othersWrote(file, f.began)
			add(final, all[:whole])
		}
	}
	f.offset = from
	for {
		end := bytes.IndexByte(text, '\n')
		if end < 0 {
			break
		}
		start := f.offset
		event, piece, at := read(string(text[:end]))
		text, f.offset = text[end+1:], start+int64(end)+1
		if event == logOther {
			continue
		}
		if at.Before(f.last) {
			event = logUnknown // a line that quotes another file
		} else {
			f.last = at
		}
		if event == logEnd {
			flush(true)
			f.message, f.line, f.index, f.lost = "", "", 0, false
			continue
		}
		if f.message == "" {
			f.message, f.began = fmt.Sprintf("%x-%d", f.inode, start), f.last
		}
		if event == logUnknown {
			flush(false) // what came before it is known
			f.lost = true
		}
		pieces += piece
	}
	flush(false)
	return f, out, nil
}

// withGap goes on after something that was not read. What there is of the message stays.
func (f followed) withGap() followed {
	f.line, f.lost = "", true
	return f
}

// unread is what the file has after what was read, and where that begins.
func (f followed) unread(live *LiveLog) ([]byte, int64, error) {
	file, err := os.OpenFile(live.Path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, errors.New("chat: the live log could not be opened")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, 0, errors.New("chat: the live log could not be read")
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || !info.Mode().IsRegular() || st.Ino != live.Inode {
		return nil, 0, errors.New("chat: the live log is another file")
	}
	from := f.offset
	if f.inode != live.Inode || info.Size() < from {
		from = 0
	}
	isPassed := info.Size()-from > maxLogRead
	if isPassed {
		from = info.Size() - maxLogRead
	}
	text := make([]byte, info.Size()-from)
	if _, err := file.ReadAt(text, from); err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, errors.New("chat: the live log could not be read")
	}
	if isPassed {
		// It begins somewhere in a line.
		first := bytes.IndexByte(text, '\n') + 1
		text, from = text[first:], from+int64(first)
	}
	return text, from, nil
}

// isShown reports that the agent of the conversation can have written something then, and that it
// was no plan: that has a card of its own, and the log does not tell it from the words before it.
func isShown(file File, then time.Time) bool {
	turn, known := turnReaders[file.Format](file.Path)
	return known && !turn.plans && (turn.ended.IsZero() || !turn.ended.Before(then))
}

// othersWrote reports that another agent of the same process can have written since then.
func othersWrote(file File, since time.Time) bool {
	for _, path := range file.Live.Others {
		if turn, known := turnReaders[file.Format](path); !known || turn.ended.IsZero() || !turn.ended.Before(since) {
			return true
		}
	}
	return false
}

// lastTurn is the newest turn of a conversation.
type lastTurn struct {
	plans bool      // it is in Plan mode, known while it runs
	began time.Time // zero once it has ended
	ended time.Time // zero while it runs
}

// turnReaders has a reader for each format with a live log, false when it does not find the turn.
var turnReaders = map[runtime.TranscriptFormat]func(path string) (lastTurn, bool){
	runtime.TranscriptFormatCodex: lastCodexTurn,
}

const (
	// A turn can have much output. Its start is looked for once for each message.
	maxTurnRead  = 32 << 20
	turnReadStep = 256 << 10
)

// Within a text the quotes would be escaped, so these are only found where an event says them.
var codexTurnMarks = [][]byte{[]byte(`"type":"task_started"`), []byte(`"type":"task_complete"`), []byte(`"type":"turn_aborted"`)}

// CodexTurn says whether a turn of the conversation in the file runs, and since when. known is false
// when the file cannot tell: it cannot be read, or the turn is further back than is read. A file
// without any turn is known, and nothing runs.
func CodexTurn(path string) (runs bool, began time.Time, known bool) {
	if turn, ok := lastCodexTurn(path); ok {
		return turn.ended.IsZero(), turn.began, true
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxTurnRead {
		return false, time.Time{}, false
	}
	text, err := os.ReadFile(path)
	if err != nil || slices.ContainsFunc(codexTurnMarks, func(mark []byte) bool { return bytes.Contains(text, mark) }) {
		return false, time.Time{}, false
	}
	return false, time.Time{}, true
}

// lastCodexTurn looks from the end for the last line that begins or ends a turn, without reading
// the lines after it as what they are.
func lastCodexTurn(path string) (lastTurn, bool) {
	f, err := os.Open(path)
	if err != nil {
		return lastTurn{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return lastTurn{}, false
	}
	const overlap = 64 // more than a mark has
	buf := make([]byte, turnReadStep+overlap)
	for end := info.Size(); end > 0 && info.Size()-end < maxTurnRead; end -= turnReadStep {
		start := max(end-turnReadStep, 0)
		n, err := f.ReadAt(buf[:min(end+overlap, info.Size())-start], start)
		if err != nil && !errors.Is(err, io.EOF) {
			return lastTurn{}, false
		}
		at := -1
		for _, mark := range codexTurnMarks {
			// Most of a file has none, and Contains is by far the faster of the two.
			if bytes.Contains(buf[:n], mark) {
				at = max(at, bytes.LastIndex(buf[:n], mark))
			}
		}
		if at >= 0 {
			return codexTurnAt(f, start+int64(at))
		}
	}
	return lastTurn{}, false
}

// codexTurnAt reads the line with a mark. What it needs of the line is near the mark.
func codexTurnAt(f *os.File, mark int64) (lastTurn, bool) {
	const before, after = 256, 64 << 10
	from := max(mark-before, 0)
	buf := make([]byte, mark-from+after)
	n, err := f.ReadAt(buf, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return lastTurn{}, false
	}
	line := buf[bytes.LastIndexByte(buf[:mark-from], '\n')+1 : n]
	at := codexTurnTime.FindSubmatch(line)
	if at == nil {
		return lastTurn{}, false
	}
	written, err := time.Parse(time.RFC3339Nano, string(at[1]))
	if err != nil {
		return lastTurn{}, false
	}
	if at[2] != nil {
		line, _, _ = bytes.Cut(line, []byte("\n"))
		return lastTurn{plans: bytes.Contains(line, []byte(`"collaboration_mode_kind":"plan"`)), began: written}, true
	}
	return lastTurn{ended: written}, true
}

var codexTurnTime = regexp.MustCompile(`^\{"timestamp":"([^"]{1,40})"[^\n]{0,200}?"type":"(?:(task_started)|task_complete|turn_aborted)"`)
