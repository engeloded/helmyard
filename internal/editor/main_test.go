package editor

import (
	"fmt"
	"os"
	"testing"

	"github.com/engeloded/sessionbay/internal/loginshell"
)

// The service starts the app's program, which here is this test.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case ExecCommand:
			fmt.Fprintln(os.Stderr, Exec(os.Args[2:]))
			os.Exit(1)
		case loginshell.ReportCommand:
			if loginshell.Report(os.Stdout) != nil {
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}
