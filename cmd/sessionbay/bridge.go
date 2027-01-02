package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/client"
	"github.com/engeloded/sessionbay/internal/peer"
)

// bridgeCommand is what another SessionBay starts here, over SSH. It talks on standard input and
// output, and carries requests to the daemon of this machine.
func bridgeCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("bridge", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("peer", "", "who may use it, as in authorized_keys")
	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	if isTerminal(os.Stdin.Fd()) {
		fmt.Fprintln(stderr, "sessionbay: the bridge is started by another SessionBay over SSH, and does nothing in a terminal")
		return exitUsage
	}
	daemon, err := bridgeTo()
	if err != nil {
		reason := peer.Failed
		if errors.Is(err, client.ErrNoDaemon) {
			reason = peer.NotRunning
		}
		fmt.Fprintln(stderr, "sessionbay:", errors.Join(err, peer.Refuse(stdout, reason, err.Error())))
		return exitNoDaemon
	}
	if err := peer.Serve(context.Background(), newStdio(os.Stdin, stdout), daemon, *name); err != nil {
		fmt.Fprintln(stderr, "sessionbay:", err)
		return exitFailed
	}
	return exitOK
}

func bridgeTo() (peer.Daemon, error) {
	dataDir, err := appdir.DataDir()
	if err != nil {
		return peer.Daemon{}, err
	}
	c, err := client.Open(dataDir)
	if err != nil {
		return peer.Daemon{}, err
	}
	return c.Peer(), nil
}

// stdio is standard input and output as one stream. Input comes through a pipe within the program,
// since closing a file does not end a read of it that is under way.
type stdio struct {
	*io.PipeReader
	io.Writer
}

func newStdio(in io.Reader, out io.Writer) stdio {
	r, w := io.Pipe()
	go func() {
		_, err := io.Copy(w, in)
		_ = w.CloseWithError(err) // nil makes it the end of the input
	}()
	return stdio{r, out}
}
