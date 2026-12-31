package main

import (
	"context"
	"fmt"
	"io"
)

func browserCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] != "setup" {
		fmt.Fprintln(stderr, "usage: helmyard browser setup")
		return 2
	}
	h, err := host(stdout)
	if err == nil {
		err = h.SetupBrowserGraphics(context.Background())
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
