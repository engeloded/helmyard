package peer

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/engeloded/sessionbay/internal/store"
)

const (
	// marker begins the line with which a bridge starts. Before it there can be what the start-up
	// files of a shell print.
	marker = "sessionbay-bridge: "
	// maxNoise bounds what is skipped before the marker, and maxHello the line itself.
	maxNoise = 64 << 10
	maxHello = 16 << 10
	maxName  = 60
)

// Reasons for which a bridge says no instead of who it is.
const (
	NotRunning = "not_running" // there is no daemon on that machine
	Failed     = "failed"
	Revoked    = "revoked" // its line in authorized_keys is gone
	// LineChanged is that the line is there, and is not as SessionBay made it.
	LineChanged = "line_changed"
)

// ErrNoBridge is that something else than a bridge answered.
var ErrNoBridge = errors.New("no SessionBay answered")

// ServerIDPattern is what a daemon calls itself for good.
var ServerIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Hello is the first thing a bridge says. It only ever gains fields: a SessionBay of any other level
// has to understand it.
type Hello struct {
	Level    int    `json:"level"`
	ServerID string `json:"server_id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	// Alerts says that the bell is on there. Without it the hub hears of no question.
	Alerts bool `json:"alerts"`
	// MissingHooks are the agents there that are installed and lack the app's hooks, so that their
	// sessions cannot say that they need the user. It is absent, and nil here, when that is not known,
	// as from a SessionBay of before this field.
	MissingHooks []string `json:"missing_hooks,omitzero"`
	// Refused is one of the reasons above, and then the bridge ends.
	Refused string `json:"refused,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// Refusal is a bridge that answered and could not serve.
type Refusal struct{ Reason, Problem string }

func (r *Refusal) Error() string {
	if r.Reason == NotRunning {
		return "SessionBay is not running there"
	}
	return "SessionBay there could not connect: " + r.Problem
}

func writeHello(w io.Writer, hello Hello) error {
	raw, err := json.Marshal(hello)
	if err != nil {
		return fmt.Errorf("peer: %w", err)
	}
	// The new line first ends one that a shell left open.
	_, err = w.Write([]byte("\n" + marker + string(raw) + "\n"))
	return err
}

// readHello skips what stands before the marker. The reader goes on right after the line.
func readHello(r *bufio.Reader) (Hello, error) {
	for skipped := 0; ; {
		line, err := readLine(r, maxHello)
		said, ours := strings.CutPrefix(line, marker)
		if ours && err == nil {
			return parseHello(said)
		}
		if skipped += len(line) + 1; err != nil || skipped > maxNoise {
			return Hello{}, ErrNoBridge
		}
	}
}

// readLine reads up to the end of a line, and gives at most limit bytes of it at once.
func readLine(r *bufio.Reader, limit int) (string, error) {
	var line []byte
	for len(line) < limit {
		b, err := r.ReadByte()
		if err != nil {
			return string(line), err
		}
		if b == '\n' {
			break
		}
		line = append(line, b)
	}
	return string(line), nil
}

func parseHello(said string) (Hello, error) {
	var hello Hello
	if err := json.Unmarshal([]byte(said), &hello); err != nil {
		return Hello{}, ErrNoBridge
	}
	if hello.Refused != "" {
		return Hello{}, &Refusal{Reason: hello.Refused, Problem: Plain(hello.Problem, 300)}
	}
	if hello.Level < 1 || !ServerIDPattern.MatchString(hello.ServerID) {
		return Hello{}, ErrNoBridge
	}
	return hello.Shown(), nil
}

// Shown is the hello with texts that can be shown in a terminal, and the names of agents alone.
func (h Hello) Shown() Hello {
	h.Name, h.Version, h.MissingHooks = Plain(h.Name, maxName), Plain(h.Version, maxName), AgentNames(h.MissingHooks)
	return h
}

// AgentNames are those of the names, which another machine gave, that this program knows, each once. So
// nothing else is kept, shown or put in a command. nil stays nil.
func AgentNames(all []string) []string {
	if all == nil {
		return nil
	}
	out := []string{}
	for _, known := range []store.Harness{store.HarnessClaude, store.HarnessCodex} {
		if slices.Contains(all, string(known)) {
			out = append(out, string(known))
		}
	}
	return out
}

// Plain is a text of another machine as it may be shown in a terminal: on one line, without control
// characters or those that turn the direction, and not longer than limit.
func Plain(s string, limit int) string {
	out := make([]rune, 0, min(len(s), limit))
	for _, c := range s {
		if len(out) == limit {
			break
		}
		if unicode.IsPrint(c) {
			out = append(out, c)
		}
	}
	return strings.TrimSpace(string(out))
}
