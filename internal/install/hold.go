package install

import (
	"os"
	"os/signal"
	"syscall"
)

// holdSignals keeps the signals that would end this process from doing so, until release. They are
// caught and not ignored: what is ignored stays so in the programs that are started meanwhile.
func holdSignals() (release func()) {
	held := make(chan os.Signal, 1) // never read, a full one drops them
	// SIGPIPE is of an output that is closed, as by sessionbay update | head.
	signal.Notify(held, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE)
	return func() { signal.Stop(held) }
}
