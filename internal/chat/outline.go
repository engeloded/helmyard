package chat

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/engeloded/sessionbay/internal/guard"
	runtime "github.com/engeloded/sessionbay/internal/harness"
)

// Outline is what tells a conversation from others in a list. Its texts are on one line, without
// control characters.
type Outline struct {
	// Title is the name the agent keeps in the file, that of the user before its own.
	Title string
	// Named is the latest explicit title of a Claude conversation, when NameKnown.
	Named string
	// NameKnown is false if a later explicit title could lie outside the bytes read.
	NameKnown bool
	// First and Last are messages to the agent. Last is "" when it is the first, or is not found near
	// the end of the file.
	First, Last string
	// Cwd is the folder the conversation belongs to, and Branch the one it was on.
	Cwd, Branch string
}

const (
	// outlinePart is how much is read of the start and of the end of a file.
	outlinePart = 256 << 10
	// outlineBack is how far from the end the last message is looked for after that.
	outlineBack = 2 << 20
	// maxCodexMeta bounds the first line of a Codex transcript.
	maxCodexMeta = 2 << 20
	maxOutline   = 500
)

// ReadOutline reads the start and the end of the file only. ok is false for what no person began in a
// terminal: a helper agent's conversation, or a script's, and for one without a message.
func ReadOutline(file File) (out Outline, ok bool, err error) {
	// No link, and no pipe that would never answer.
	f, err := os.OpenFile(file.Path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Outline{}, false, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return Outline{}, false, err
	}
	if !info.Mode().IsRegular() {
		return Outline{}, false, errors.New("chat: a transcript is no plain file")
	}
	o := outliner{f: f, size: info.Size()}
	switch file.Format {
	case runtime.TranscriptFormatCodex:
		if ok, err := o.codexMeta(file.ID); !ok || err != nil {
			return Outline{}, false, err
		}
		o.read = o.codexLine
	case runtime.TranscriptFormatClaude:
		o.project = filepath.Base(filepath.Dir(file.Path))
		o.read, o.readClaude = o.claudeLine, true
	default:
		return Outline{}, false, fmt.Errorf("chat: no reader for the format %q", file.Format)
	}
	if err := o.scan(); err != nil {
		return Outline{}, false, err
	}
	if file.Format == runtime.TranscriptFormatCodex {
		o.before(file.Path)
	}
	return o.outline()
}

// maxBases bounds how far back a conversation is followed that the user went back in, or forked.
const maxBases = 5

// before finds the first message in the files that this one goes on with. Without them the
// conversation still has its own messages.
func (o *outliner) before(path string) {
	for range maxBases {
		base, ok, err := runtime.CodexBaseOf(path)
		if err != nil || !ok || base.Path == "" {
			return
		}
		f, err := os.OpenFile(base.Path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return
		}
		older := outliner{f: f}
		older.read = older.codexLine
		part, err := older.part(0, min(outlinePart, base.End))
		_ = f.Close() // it was only read
		if err != nil {
			return
		}
		if older.lines(part); older.first.text != "" {
			o.first = older.first
			if o.last.text == "" {
				o.last = older.last
			}
		}
		path = base.Path
	}
}

// outliner gathers what the lines of a file say about the whole.
type outliner struct {
	f    *os.File
	size int64
	read func(raw []byte)

	project        string // the name of Claude's folder for the project
	cwd, anyCwd    string
	branch         string
	given, made    string // titles: the user's, and the agent's own
	prompt         string // what Claude notes as the last prompt
	person, script bool
	first, last    message
	readClaude     bool
	nameKnown      bool
	apart          bool // the end was read apart from the start, so last is of the end
}

// message is one to the agent, as long as there is none better: a bare command such as /model says
// little about a conversation.
type message struct {
	text string
	bare bool
}

func (o *outliner) scan() error {
	start, err := o.part(0, outlinePart)
	if err != nil {
		return err
	}
	from := max(int64(len(start)), o.size-outlinePart)
	end, err := o.part(from, outlinePart)
	if err != nil {
		return err
	}
	if from == int64(len(start)) {
		o.lines(append(start, end...)) // a line can lie across the two
		o.nameKnown = true
		return nil
	}
	o.lines(start)
	ofStart := o.last
	given, made := o.given, o.made
	o.given, o.made, o.last, o.apart = "", "", message{}, true
	o.lines(end)
	// The titles of the end are the latest ones, whatever is read after it.
	endGiven, endMade := o.given, o.made
	o.nameKnown = endGiven != ""
	o.given, o.made = cmp.Or(endGiven, given), cmp.Or(endMade, made)
	if o.last.text != "" || o.prompt != "" {
		return nil
	}
	back := max(int64(len(start)), o.size-outlineBack)
	middle, err := o.part(back, from-back)
	if o.lines(middle); o.last.text == "" && back == int64(len(start)) {
		o.last = ofStart // all of the file was read
	}
	o.given, o.made = cmp.Or(endGiven, o.given), cmp.Or(endMade, o.made)
	return err
}

func (o *outliner) part(from, length int64) ([]byte, error) {
	return io.ReadAll(io.NewSectionReader(o.f, from, length))
}

func (o *outliner) lines(part []byte) {
	for raw := range bytes.Lines(part) {
		// One that is cut off is no JSON, and says nothing. Neither does one that breaks the reader.
		_ = guard.Do("reading a line for an outline", func() error { o.read(raw); return nil })
	}
}

func (o *outliner) say(entries []Entry) {
	for _, e := range entries {
		if e.Kind != KindUser {
			continue
		}
		text := oneLine(e.Text)
		if text == "" {
			continue
		}
		m := message{text: text, bare: strings.HasPrefix(text, "/") && !strings.Contains(text, " ")}
		if o.first.text == "" || o.first.bare && !m.bare {
			o.first = m
		}
		if o.last.text == "" || o.last.bare || !m.bare {
			o.last = m
		}
	}
}

func (o *outliner) outline() (Outline, bool, error) {
	last := o.last.text
	if o.apart {
		last = cmp.Or(last, oneLine(o.prompt))
	}
	if last == o.first.text {
		last = ""
	}
	out := Outline{
		Title: oneLine(cmp.Or(o.given, o.made)), First: o.first.text, Last: last,
		Cwd: cmp.Or(o.cwd, o.anyCwd), Branch: oneLine(o.branch),
	}
	if o.nameKnown && o.readClaude {
		out.Named, out.NameKnown = o.given, true
	}
	if o.script && !o.person || !cleanPath(out.Cwd) || out.Title+out.First+out.Last == "" {
		return Outline{}, false, nil
	}
	return out, true, nil
}

func cleanPath(path string) bool {
	return filepath.IsAbs(path) && !strings.ContainsFunc(path, unicode.IsControl)
}

func oneLine(text string) string {
	short, cut := head(OneLine(text), maxOutline)
	if cut {
		short += "…"
	}
	return short
}

// OneLine is a text without line breaks and without what could steer a terminal.
func OneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
	}), " ")
}

func holdsAny(raw []byte, words ...string) bool {
	return slices.ContainsFunc(words, func(word string) bool { return bytes.Contains(raw, []byte(word)) })
}

func (o *outliner) claudeLine(raw []byte) {
	if !holdsAny(raw, `"user"`, `"custom-title"`, `"ai-title"`, `"last-prompt"`, `"queued_command"`) {
		return // to read all of them is slow
	}
	var l struct {
		Type        string `json:"type"`
		CustomTitle string `json:"customTitle"`
		AITitle     string `json:"aiTitle"`
		LastPrompt  string `json:"lastPrompt"`
		Cwd         string `json:"cwd"`
		GitBranch   string `json:"gitBranch"`
		Entrypoint  string `json:"entrypoint"`
		IsSidechain bool   `json:"isSidechain"`
	}
	if json.Unmarshal(raw, &l) != nil || l.IsSidechain {
		return
	}
	switch l.Type {
	case "custom-title":
		o.given = l.CustomTitle
	case "ai-title":
		o.made = l.AITitle
	case "last-prompt":
		o.prompt = l.LastPrompt
	case "user", "attachment":
		o.say(parseClaude(raw).entries)
	}
	// The agent can work in another folder for a while. Claude finds the conversation only from the
	// one it was started in, after which it names the project.
	if l.Cwd != "" {
		o.anyCwd = cmp.Or(o.anyCwd, l.Cwd)
		if o.cwd == "" && runtime.ClaudeProject(l.Cwd) == o.project {
			o.cwd = l.Cwd
		}
	}
	if l.GitBranch != "" && l.GitBranch != "HEAD" {
		o.branch = l.GitBranch
	}
	if strings.HasPrefix(l.Entrypoint, "sdk") {
		o.script = true
	} else if l.Entrypoint != "" {
		o.person = true
	}
}

// codexMeta reads the first line, and reports whether a person has the conversation in a terminal.
func (o *outliner) codexMeta(id string) (bool, error) {
	line, err := bufio.NewReader(io.NewSectionReader(o.f, 0, maxCodexMeta)).ReadBytes('\n')
	if errors.Is(err, io.EOF) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var meta struct {
		Type    string `json:"type"`
		Payload struct {
			ID           string          `json:"id"`
			Cwd          string          `json:"cwd"`
			Source       json.RawMessage `json:"source"`
			ThreadSource string          `json:"thread_source"`
			Git          struct {
				Branch string `json:"branch"`
			} `json:"git"`
		} `json:"payload"`
	}
	p := &meta.Payload
	if json.Unmarshal(line, &meta) != nil || meta.Type != "session_meta" || p.ID != id ||
		string(p.Source) != `"cli"` || p.ThreadSource != "" && p.ThreadSource != "user" {
		return false, nil
	}
	o.cwd, o.branch = p.Cwd, p.Git.Branch
	return true, nil
}

func (o *outliner) codexLine(raw []byte) {
	switch {
	case holdsAny(raw, `"UserMessage"`):
		o.say(parseCodex(raw).entries)
	case holdsAny(raw, `"user_message"`): // of older versions
		var l struct {
			Type    string `json:"type"`
			Payload struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"payload"`
		}
		if json.Unmarshal(raw, &l) == nil && l.Type == "event_msg" && l.Payload.Type == "user_message" {
			o.say([]Entry{input(l.Payload.Message, nil)})
		}
	}
}
