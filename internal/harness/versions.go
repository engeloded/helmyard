package harness

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/engeloded/helmyard/internal/store"
)

// The newest versions that Helmyard was tested with. Chat reads the screens and the files of the
// agents, which change often. Raise these after testing with a newer one.
const (
	testedClaude = "2.1.358"
	testedCodex  = "0.180.0"
)

const (
	versionTimeout = 10 * time.Second
	// versionRetry is how long a program that did not answer is left alone.
	versionRetry = 10 * time.Minute
)

// Tested is the newest version of the agent that Helmyard was tested with, "" for no agent.
func Tested(h store.Harness) string {
	switch h {
	case store.HarnessClaude:
		return testedClaude
	case store.HarnessCodex:
		return testedCodex
	}
	return ""
}

// NewerThanTested reports that the version came after the last tested one.
func NewerThanTested(h store.Harness, version string) bool {
	tested := Tested(h)
	return tested != "" && version != "" && slices.Compare(versionParts(version), versionParts(tested)) > 0
}

func versionParts(version string) (parts []int) {
	for part := range strings.SplitSeq(version, ".") {
		n, _ := strconv.Atoi(part)
		parts = append(parts, n)
	}
	return parts
}

var versionNumber = regexp.MustCompile(`\d+\.\d+\.\d+`)

// parseVersion takes the number from the last line of --version that has one.
func parseVersion(out string) string {
	lines := strings.Split(out, "\n")
	for _, line := range slices.Backward(lines) {
		if found := versionNumber.FindString(line); found != "" {
			return found
		}
	}
	return ""
}

// Versions asks programs for their version, each once until its file changes.
type Versions struct {
	// Env is what the programs run in: that of a session, in which a script finds what runs it.
	Env func() []string

	mu   sync.Mutex
	read map[string]versionRead
}

type versionRead struct {
	size    int64
	changed time.Time
	version string
	claude  bool
	at      time.Time
}

// Of is the version of the program at the path, "" when it does not tell.
func (v *Versions) Of(ctx context.Context, program string) string {
	return v.readCommand(ctx, []string{program}).version
}

// ClaudeOf is the Claude Code version reported by the configured command. A wrapper can report
// its own version, which says nothing about the Claude Code it launches.
func (v *Versions) ClaudeOf(ctx context.Context, command []string) string {
	read := v.readCommand(ctx, command)
	if !read.claude {
		return ""
	}
	return read.version
}

func (v *Versions) readCommand(ctx context.Context, command []string) versionRead {
	v.mu.Lock()
	defer v.mu.Unlock()
	program := command[0]
	key := strings.Join(command, "\x00")
	info, err := os.Stat(program) // of what a link leads to, which an update changes
	if err != nil || info.Mode()&fs.ModeType != 0 {
		return versionRead{}
	}
	if last, ok := v.read[key]; ok && last.size == info.Size() && last.changed.Equal(info.ModTime()) &&
		(last.version != "" || time.Since(last.at) < versionRetry) {
		return last
	}
	// Not ended with the request: what was read counts for the next one.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, append(slices.Clone(command[1:]), "--version")...)
	cmd.Env = v.Env()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	told := versionRead{size: info.Size(), changed: info.ModTime(), at: time.Now()}
	if err == nil {
		told.version = parseVersion(string(out))
		told.claude = strings.Contains(string(out), "(Claude Code)")
	}
	if v.read == nil {
		v.read = map[string]versionRead{}
	}
	v.read[key] = told
	return told
}
