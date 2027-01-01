package tmux

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// ErrTooOld means that the tmux at hand cannot stream a pane: it has no flow control for
// control clients before 3.2.
var ErrTooOld = errors.New("tmux: too old to stream a pane, 3.2 is needed")

var versionNumber = regexp.MustCompile(`(\d+)\.(\d+)`)

// streams tells whether a tmux of that version can stream. A name without a number, as of a
// build from the sources, is taken for new.
func streams(version string) bool {
	found := versionNumber.FindStringSubmatch(version)
	if found == nil {
		return true
	}
	major, _ := strconv.Atoi(found[1])
	minor, _ := strconv.Atoi(found[2])
	// OpenBSD's own tmux names the system's version, all of which are above these.
	return major > 3 || major == 3 && minor >= 2
}

// CheckStream is ErrTooOld where Stream cannot work. It asks the server that runs, which may
// be older than the program on disk, and else that program.
func (s *Server) CheckStream(ctx context.Context) error {
	version, err := s.ask(ctx, "display-message", "-p", "#{version}")
	if err != nil {
		ctx, cancel := context.WithTimeout(ctx, askTimeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, s.bin, "-V").Output()
		if err != nil {
			return fmt.Errorf("tmux: read the version: %w", err)
		}
		version = string(out)
	}
	if version = strings.TrimSpace(version); !streams(version) {
		return fmt.Errorf("%w: this is %s", ErrTooOld, version)
	}
	return nil
}
