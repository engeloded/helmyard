package harness

// All that is particular to how an agent names a conversation is here.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/engeloded/helmyard/internal/store"
)

// Name is what an agent calls a conversation, "" for none that anybody gave.
type Name struct {
	Text string
	// Origin says who chose it.
	Origin NameOrigin
}

// NameOrigin is who chose a name.
type NameOrigin int

// Who chose a name.
const (
	NameByUser   NameOrigin = iota + 1
	NameByAgent             // the agent made it up
	NameByHook              // a hook gave it: ours, or one of the user's
	NameAdjusted            // the agent changed a name that another session had
)

// Naming is how an agent is given a name. Nil or false is what it cannot.
type Naming struct {
	// AtStart are the arguments that name the conversation at a start.
	AtStart func(name string) []string
	// Set asks the agent's program to rename a conversation, open or not.
	Set func(conversationID, name string) *Query[struct{}]
	// WithMessage says that a hook hands it over with the user's next message.
	WithMessage bool
}

// NamingOf is how the agent is given a name.
func NamingOf(h store.Harness) Naming {
	switch h {
	case store.HarnessClaude:
		return Naming{AtStart: claudeName, WithMessage: true}
	case store.HarnessCodex:
		return Naming{Set: codexSetName}
	}
	return Naming{}
}

// SameName compares as the agents keep names: other white space and invisible characters are
// blanks, the ends are cut.
func SameName(a, b string) bool { return blanked(a) == blanked(b) }

func blanked(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, name))
}

// claudeName names with one argument, so that a name cannot be taken for an option by anything
// that reads the command line.
func claudeName(name string) []string { return []string{"--name=" + name} }

// Name is what the process calls its conversation. A source that is not known is no name, as
// Claude itself tells its hooks only of names that somebody gave.
func (p ClaudeProcess) Name() Name {
	origin := map[string]NameOrigin{"user": NameByUser, "hook": NameByHook, "collision": NameAdjusted}[p.NameSource]
	if origin == 0 || p.CustomName == "" {
		return Name{}
	}
	return Name{p.CustomName, origin}
}

func codexSetName(conversationID, name string) *Query[struct{}] {
	ask, _ := json.Marshal(map[string]any{"id": 2, "method": "thread/name/set",
		"params": map[string]string{"threadId": conversationID, "name": name}}) // strings can always be written
	return &Query[struct{}]{
		Argv:  []string{"codex", "app-server"},
		Input: codexInitialize + string(ask) + "\n",
		Read:  readCodexSetName,
	}
}

func readCodexSetName(line []byte) (struct{}, bool, error) {
	var answer struct {
		ID    json.RawMessage `json:"id"`
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &answer); err != nil {
		return struct{}{}, false, errors.New("harness: codex's answer to a new name is not understood")
	}
	if string(answer.ID) != "2" {
		return struct{}{}, false, nil
	}
	if answer.Error != nil {
		// Never its message: it can quote the name.
		return struct{}{}, false, fmt.Errorf("harness: codex did not rename the conversation (error %d)", answer.Error.Code)
	}
	return struct{}{}, true, nil
}

// CodexName is what the index of Codex says of a conversation's name.
type CodexName struct {
	Text string
	At   time.Time
	// First says that the conversation was never renamed.
	First bool
}

// codexTitleWithin is how long after the first message Codex can still be making its title.
const codexTitleWithin = 2 * time.Minute

// Name tells who chose the name, given when the conversation's first message was written, zero
// when there is none. Codex names an unnamed conversation once, after that message, and marks it
// in no way. The bound keeps a first /rename working with a Codex that makes no titles.
func (n CodexName) Name(firstMessage time.Time) Name {
	origin := NameByUser
	if n.First && !firstMessage.IsZero() && !n.At.Before(firstMessage) && n.At.Sub(firstMessage) <= codexTitleWithin {
		origin = NameByAgent
	}
	return Name{n.Text, origin}
}

// maxNames bounds how much of Codex's list of names is read.
const maxNames = 8 << 20

// CodexNames reads the names of the conversations that Codex keeps in the folder. A later line
// renames one.
func CodexNames(dir string) (names map[string]CodexName, err error) {
	f, err := os.Open(CodexIndex(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, err
	}
	raw, err := io.ReadAll(io.NewSectionReader(f, max(0, info.Size()-maxNames), maxNames))
	if err != nil {
		return nil, err
	}
	names = map[string]CodexName{}
	for line := range bytes.Lines(raw) {
		var entry struct {
			ID   string    `json:"id"`
			Name string    `json:"thread_name"`
			At   time.Time `json:"updated_at"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.ID != "" {
			_, known := names[entry.ID]
			names[entry.ID] = CodexName{Text: entry.Name, At: entry.At, First: !known}
		}
	}
	return names, nil
}

// maxBeforeMessage bounds how far into a rollout its first message is looked for.
const maxBeforeMessage = 8 << 20

// CodexFirstMessage is when the first message of the user in the conversation of this rollout was
// written, zero when there is none.
func CodexFirstMessage(path string) (at time.Time, err error) {
	for range maxBases {
		base, ok, err := CodexBaseOf(path)
		if err != nil {
			return time.Time{}, err
		}
		if !ok || base.Path == "" {
			break
		}
		path = base.Path
	}
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	lines := bufio.NewReader(io.LimitReader(f, maxBeforeMessage))
	for {
		line, err := lines.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return time.Time{}, nil // one that is being written is not there yet
		}
		if err != nil {
			return time.Time{}, err
		}
		if !bytes.Contains(line, []byte(`"UserMessage"`)) && !bytes.Contains(line, []byte(`"user_message"`)) {
			continue
		}
		var entry struct {
			At      time.Time `json:"timestamp"`
			Type    string    `json:"type"`
			Payload struct {
				Type string `json:"type"`
				Item struct {
					Type string `json:"type"`
				} `json:"item"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &entry) != nil || entry.Type != "event_msg" {
			continue
		}
		if entry.Payload.Item.Type == "UserMessage" || entry.Payload.Type == "user_message" {
			return entry.At, nil
		}
	}
}

// maxBases bounds how far back a conversation is followed that the user went back in.
const maxBases = 5
