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

	"github.com/engeloded/sessionbay/internal/store"
)

// The newest versions that SessionBay was tested with. Chat reads the screens and the files of the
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

// Tested is the newest version of the agent that SessionBay was tested with, "" for no agent.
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
	at      time.Time
}

// Of is the version of the program at the path, "" when it does not tell.
func (v *Versions) Of(ctx context.Context, program string) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	info, err := os.Stat(program) // of what a link leads to, which an update changes
	if err != nil || info.Mode()&fs.ModeType != 0 {
		return ""
	}
	if last, ok := v.read[program]; ok && last.size == info.Size() && last.changed.Equal(info.ModTime()) &&
		(last.version != "" || time.Since(last.at) < versionRetry) {
		return last.version
	}
	// Not ended with the request: what was read counts for the next one.
	out, err := queryVersion(context.WithoutCancel(ctx), []string{program}, "", v.Env())
	version := ""
	if err == nil {
		version = parseVersion(string(out))
	}
	if v.read == nil {
		v.read = map[string]versionRead{}
	}
	v.read[program] = versionRead{info.Size(), info.ModTime(), version, time.Now()}
	return version
}

// ClaudeVersion asks the command that will actually launch Claude. Its wrapper can choose a
// different program by profile or working directory, or change its target without itself changing.
func ClaudeVersion(ctx context.Context, command []string, dir string, env []string) string {
	out, err := queryVersion(ctx, command, dir, env)
	if err != nil {
		return ""
	}
	for _, line := range slices.Backward(strings.Split(string(out), "\n")) {
		if strings.Contains(line, "(Claude Code)") {
			return parseVersion(line)
		}
	}
	return ""
}

func queryVersion(ctx context.Context, command []string, dir string, env []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], append(slices.Clone(command[1:]), "--version")...)
	cmd.Dir, cmd.Env = dir, env
	cmd.WaitDelay = time.Second
	return cmd.Output()
}
