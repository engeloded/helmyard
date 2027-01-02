package harness

// All that is particular to how an agent names a conversation is here.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/engeloded/sessionbay/internal/store"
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
	NameByUser       NameOrigin = iota + 1
	NameUnattributed            // the agent stored it without saying who named it
	NameByHook                  // a hook gave it: ours, or one of the user's
	NameAdjusted                // the agent changed a name that another session had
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

// ClaudeNaming reports support for both the launch option and the UserPromptSubmit title hook.
func ClaudeNaming(version string) bool {
	// Claude Code 2.1.94 added sessionTitle to UserPromptSubmit.
	return slices.Compare(versionParts(version), []int{2, 1, 94}) >= 0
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

// maxNames bounds how much of Codex's list of names is read.
const maxNames = 8 << 20

// CodexNames reads the names of the conversations that Codex keeps in the folder. A later line
// renames one.
func CodexNames(dir string) (names map[string]Name, err error) {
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
	names = map[string]Name{}
	for line := range bytes.Lines(raw) {
		var entry struct {
			ID   string `json:"id"`
			Name string `json:"thread_name"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.ID != "" {
			names[entry.ID] = Name{Text: entry.Name, Origin: NameUnattributed}
		}
	}
	return names, nil
}
