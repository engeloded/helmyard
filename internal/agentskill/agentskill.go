// Package agentskill puts a small skill into the folders of Claude Code and Codex, which tells them how
// to use the sessionbay command, and takes it out again.
//
// It costs tokens in every session of the agent, so nothing but the user's own click or command does
// that. Only a file that carries the app's mark is changed or removed.
//
// The package only takes paths, so that a test cannot reach the user's own files.
package agentskill

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

//go:embed SKILL.md
var body string

const (
	// name says what the skill is for, since Codex shows its model no more than the names.
	name     = "sessionbay-agent-sessions"
	fileName = "SKILL.md"
	// mark starts the last line of the file. A hash of all before it follows, which tells a text of
	// another version from one that the user edited.
	mark = "<!-- sessionbay-skill "
)

// State is how the skill of one agent is.
type State string

// The states. Linked is the skill of the app behind a link, which is not changed from there. Old is the text of another version, Edited was changed by hand, and Blocked is something
// else at that place, which is left alone.
const (
	StateOK      State = "ok"
	StateMissing State = "missing"
	StateOld     State = "old"
	StateEdited  State = "edited"
	StateLinked  State = "linked"
	StateBlocked State = "blocked"
)

// ErrChanged means that the file is not what the user was shown.
var ErrChanged = errors.New("the skill changed since this was shown: look again")

// File is where one agent looks for the skill.
type File struct {
	Harness store.Harness
	Path    string
}

// Status is how the skill of one agent is.
type Status struct {
	Harness store.Harness `json:"harness"`
	Path    string        `json:"path"`
	State   State         `json:"state"`
	// Why says what is in the way.
	Why string `json:"why,omitempty"`
	// Shared says that the other agent reads the same file.
	Shared bool `json:"shared,omitempty"`
}

// Cost is about how many tokens the skill takes.
type Cost struct {
	// Always is in every session of the agent, and Used more in one that reads the skill.
	Always int `json:"always"`
	Used   int `json:"used"`
}

// DefaultFiles are where the agents look. Codex has its skills in the home and not in CODEX_HOME.
func DefaultFiles(home string, getenv func(string) string) []File {
	claude := getenv(harness.ConfigDirEnv(store.HarnessClaude))
	if claude == "" {
		claude = harness.DefaultConfigDir(store.HarnessClaude, home)
	}
	at := func(dir string) string { return filepath.Join(dir, "skills", name, fileName) }
	return []File{{store.HarnessClaude, at(claude)}, {store.HarnessCodex, at(filepath.Join(home, ".agents"))}}
}

// LinksLast is the order for a change of several files: what a link of the user leads to goes first, so
// that the link is then looked at as it will be.
func LinksLast(files []File) []File {
	linked := func(f File) int {
		dir := filepath.Dir(f.Path)
		for range 3 { // the skill, the folder of all skills, and that of the agent
			if info, err := os.Lstat(dir); err == nil && info.Mode()&fs.ModeSymlink != 0 {
				return 1
			}
			dir = filepath.Dir(dir)
		}
		return 0
	}
	return slices.SortedStableFunc(slices.Values(files), func(a, b File) int { return linked(a) - linked(b) })
}

// Text is what the file holds.
func Text() string { return body + markOf([]byte(body)) }

// markOf has a short hash, since an agent reads the line too.
func markOf(text []byte) string {
	sum := sha256.Sum256(text)
	return fmt.Sprintf("%s%x -->\n", mark, sum[:4])
}

// CostOf says what the skill takes, at about four characters a token.
func CostOf() Cost {
	head, _, _ := strings.Cut(strings.TrimPrefix(body, "---\n"), "\nuser-invocable:") // the agents see what is before it
	tens := func(text string) int { return (len(text)/4 + 9) / 10 * 10 }
	// Codex lists the path too.
	return Cost{Always: tens(head + "~/.agents/skills/" + name + "/" + fileName), Used: tens(Text())}
}

// Of looks at the file and changes nothing.
func Of(f File) Status {
	status, _ := look(f)
	return status
}

func look(f File) (Status, []byte) {
	out := Status{Harness: f.Harness, Path: f.Path}
	blocked := func(why string) (Status, []byte) {
		out.State, out.Why = StateBlocked, why
		return out, nil
	}
	dir := filepath.Dir(f.Path)
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return throughLink(out, dir)
	}
	info, err := os.Lstat(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		out.State = StateMissing
		return out, nil
	}
	if err != nil {
		return blocked(err.Error())
	}
	if !info.Mode().IsRegular() {
		return throughLink(out, f.Path)
	}
	raw, err := os.ReadFile(f.Path)
	if err != nil {
		return blocked(err.Error())
	}
	at := bytes.LastIndex(raw, []byte(mark))
	switch {
	case at < 0:
		return blocked("another skill of this name is there, which is not from SessionBay")
	case string(raw) == Text():
		out.State = StateOK
	case string(raw[at:]) == markOf(raw[:at]):
		out.State = StateOld
	default:
		out.State = StateEdited
	}
	return out, raw
}

// throughLink is the state behind what is no plain folder or file. An agent follows a link, and the user
// made it, so it is never written or removed.
func throughLink(out Status, at string) (Status, []byte) {
	out.State, out.Why = StateBlocked, at+" is a link or something else"
	if info, err := os.Stat(out.Path); err == nil && info.Mode().IsRegular() {
		if raw, err := os.ReadFile(out.Path); err == nil && bytes.Contains(raw, []byte(mark)) {
			out.State, out.Why = StateLinked, at+" is a link of yours"
		}
	}
	return out, nil
}

// Shared says that a link makes one folder of both agents' skills, so that one file is for both.
func Shared(files []File) bool {
	seen := map[string]bool{}
	for _, f := range files {
		dir, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(f.Path)))
		if err != nil {
			continue
		}
		if seen[dir] {
			return true
		}
		seen[dir] = true
	}
	return false
}

// Install writes the skill. Of one that was edited a copy stays beside it.
func Install(f File) error {
	now, raw := look(f)
	switch now.State {
	case StateOK:
		return nil
	case StateBlocked, StateLinked:
		return errors.New(now.Why)
	case StateOld:
		if err := remove(f); err != nil {
			return err
		}
		raw = nil
	}
	return hooks.Replace(f.Path, raw, []byte(Text()), 0o644)
}

// Update replaces the text of another version and says whether it did. Nothing else is touched: no skill
// is added, and one that the user edited stays.
func Update(f File) (bool, error) {
	if Of(f).State != StateOld {
		return false, nil
	}
	return true, Install(f)
}

// Remove takes the skill out, and its folder when nothing else is in it.
func Remove(f File) error {
	now, _ := look(f)
	switch now.State {
	case StateMissing:
		return nil
	case StateBlocked, StateLinked:
		return errors.New(now.Why)
	case StateEdited:
		if _, err := hooks.Backup(f.Path); err != nil {
			return err
		}
	}
	return remove(f)
}

func remove(f File) error {
	if err := os.Remove(f.Path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(f.Path)) // fails while something of the user is in it
	return nil
}

// Setup looks after the skill of the agents that are on this machine.
type Setup struct {
	Files []File
	// Found says whether the agent is on this machine; nil means that all are.
	Found func(store.Harness) bool

	mu sync.Mutex // one writer
}

// Status is that of each agent on this machine.
func (s *Setup) Status() []Status {
	out := []Status{}
	for _, f := range s.Files {
		if s.Found == nil || s.Found(f.Harness) {
			one := Of(f)
			one.Shared = Shared(s.Files)
			out = append(out, one)
		}
	}
	return out
}

// Install writes the skill of one agent, if it still is as the user was shown.
func (s *Setup) Install(h store.Harness, shown State) error { return s.change(h, shown, Install) }

// Remove takes out the skill of one agent, if it still is as the user was shown.
func (s *Setup) Remove(h store.Harness, shown State) error { return s.change(h, shown, Remove) }

func (s *Setup) change(h store.Harness, shown State, do func(File) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := slices.IndexFunc(s.Files, func(f File) bool { return f.Harness == h })
	if at < 0 || s.Found != nil && !s.Found(h) {
		return fmt.Errorf("the agent %q is not on this machine", h)
	}
	if Of(s.Files[at]).State != shown {
		return ErrChanged
	}
	return do(s.Files[at])
}
