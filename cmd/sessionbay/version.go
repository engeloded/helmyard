package main

import (
	"fmt"
	"io"
)

// version and commit are set by the release build.
var (
	version = "dev"
	commit  = "unknown"
)

func versionCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprint(stderr, usageText)
		return exitUsage
	}
	fmt.Fprintf(stdout, "sessionbay %s (commit %s)\n", version, commit)
	return exitOK
}
