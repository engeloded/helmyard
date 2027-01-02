package editor

import (
	"fmt"
	"os"
	"testing"

	"github.com/engeloded/sessionbay/internal/envelope/envelopetest"
)

// The service starts the app's program, which here is this test.
func TestMain(m *testing.M) {
	envelopetest.Main()
	if len(os.Args) > 1 && os.Args[1] == ExecCommand {
		fmt.Fprintln(os.Stderr, Exec(os.Args[2:]))
		os.Exit(1)
	}
	os.Exit(m.Run())
}
