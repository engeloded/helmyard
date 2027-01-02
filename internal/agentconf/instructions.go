package agentconf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/hooks"
	"github.com/engeloded/sessionbay/internal/store"
)

const maxInstructions = 256 << 10

// Instructions is the text that an agent reads at the start of every session.
type Instructions struct {
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	Text     string `json:"text"`
	Revision string `json:"revision"`
	// Withheld says why the text is not shown. Then it cannot be changed here either.
	Withheld string `json:"withheld,omitempty"`

	raw  []byte
	mode fs.FileMode
}

// NewText replaces the text of that revision.
type NewText struct {
	Text     string `json:"text"`
	Revision string `json:"revision"`
}

func hashOf(raw []byte) string {
	if raw == nil {
		return "none"
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// instructionsPath is the file that the agent reads. Codex takes only the first that says something.
func instructionsPath(h store.Harness, dir string) string {
	if h != store.HarnessCodex {
		return realPath(filepath.Join(dir, "CLAUDE.md"))
	}
	override := filepath.Join(dir, "AGENTS.override.md")
	if raw, err := os.ReadFile(override); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		return realPath(override)
	}
	return realPath(filepath.Join(dir, "AGENTS.md"))
}

func readInstructions(h store.Harness, dir string) Instructions {
	out := Instructions{Path: instructionsPath(h, dir), mode: 0o600}
	info, err := os.Lstat(out.Path)
	if errors.Is(err, fs.ErrNotExist) {
		out.Revision = hashOf(nil)
		return out
	}
	out.Exists = true
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxInstructions {
		out.Withheld = "it is no plain file of a usual size that can be read"
		return out
	}
	raw, err := os.ReadFile(out.Path)
	switch {
	case err != nil:
		out.Withheld = "it cannot be read"
	case !utf8.Valid(raw):
		out.Withheld = "it is not UTF-8 text"
	case config.KeyLine(raw) > 0:
		out.Withheld = fmt.Sprintf("line %d seems to hold a key", config.KeyLine(raw))
	default:
		out.Text, out.Revision, out.raw, out.mode = string(raw), hashOf(raw), raw, info.Mode().Perm()
	}
	return out
}

func planInstructions(h store.Harness, dir string, change NewText) (*step, error) {
	now := readInstructions(h, dir)
	switch {
	case now.Withheld != "":
		return nil, invalid("%s is not changed here: %s", now.Path, now.Withheld)
	case now.Revision != change.Revision:
		return nil, ErrChanged
	case len(change.Text) > maxInstructions:
		return nil, invalid("the instructions are too long")
	case config.KeyLine([]byte(change.Text)) > 0:
		return nil, invalid("line %d of the instructions seems to hold a key: leave it out", config.KeyLine([]byte(change.Text)))
	}
	text := keepEnds(now.Text, change.Text)
	if now.Text == text {
		return nil, nil
	}
	return &step{
		FilePlan: FilePlan{Harness: h, Path: now.Path, Lines: diff(now.Text, text)},
		revision: now.Revision, content: text,
		apply: func(context.Context) error {
			return replace(now.Path, now.raw, []byte(text), now.mode)
		},
	}, nil
}

// replace writes a file that nobody else changed meanwhile.
func replace(path string, old, content []byte, mode fs.FileMode) error {
	if now, err := os.ReadFile(path); err == nil && !bytes.Equal(now, old) || err != nil && old != nil {
		return ErrChanged
	}
	return hooks.Replace(path, old, content, mode)
}

// keepEnds is the new text with the line ends of the file: a browser sends its own. Lines that stay
// at the start and the end keep theirs, and the others get the ones that most lines have.
func keepEnds(was, now string) string {
	plain := func(line string) string { return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r") }
	same := func(a, b string) bool {
		return plain(a) == plain(b) && strings.HasSuffix(a, "\n") == strings.HasSuffix(b, "\n")
	}
	a, b := strings.SplitAfter(was, "\n"), strings.SplitAfter(now, "\n")
	end := "\n"
	if 2*strings.Count(was, "\r\n") > strings.Count(was, "\n") {
		end = "\r\n"
	}
	out := make([]string, len(b))
	for i, line := range b {
		out[i] = line
		if strings.HasSuffix(line, "\n") {
			out[i] = plain(line) + end
		}
	}
	first := 0
	for first < len(a) && first < len(b) && same(a[first], b[first]) {
		out[first] = a[first]
		first++
	}
	for i := 1; i <= min(len(a), len(b))-first && same(a[len(a)-i], b[len(b)-i]); i++ {
		out[len(b)-i] = a[len(a)-i]
	}
	return strings.Join(out, "")
}

// diff shows the lines between what both texts start and end with.
func diff(was, now string) []string {
	split := func(text string) []string {
		if text == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	}
	a, b := split(was), split(now)
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	out := []string{}
	for _, line := range a {
		out = append(out, "- "+line)
	}
	for _, line := range b {
		out = append(out, "+ "+line)
	}
	if len(out) == 0 {
		return []string{"the end of the last line"}
	}
	return out
}
