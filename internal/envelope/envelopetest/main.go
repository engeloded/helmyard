// Package envelopetest has a test program stand for the app's own one, which starts the agents of a supervisor.
package envelopetest

import (
	"fmt"
	"os"
	"syscall"

	"github.com/engeloded/sessionbay/internal/envelope"
	"github.com/engeloded/sessionbay/internal/loginshell"
)

// exitFailed is none that a fake agent has.
const exitFailed = 75

// Main does what the program does in a pane, and returns if this is not one. It is the first thing in the TestMain of
// each package that starts sessions: without it, the program would run all tests again in each.
func Main() {
	if len(os.Args) < 2 {
		return
	}
	var err error
	switch os.Args[1] {
	case envelope.ExecCommand:
		err = envelope.Exec(os.Args[2:])
	case loginshell.ReportCommand:
		if err = loginshell.Report(os.Stdout); err == nil {
			// A program with the race detector waits for a second when it ends, this one does not.
			err = syscall.Exec(loginshell.Sh, []string{"sh", "-c", ":"}, os.Environ())
		}
	default:
		return
	}
	fmt.Fprintln(os.Stderr, err)
	os.Exit(exitFailed)
}
