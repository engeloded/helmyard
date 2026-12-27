package main

import (
	"fmt"
	"io"
	"net/http"
)

// notifyCommand sends a test alert through the daemon, which has the token's variable.
func notifyCommand() func([]string, io.Writer, io.Writer) int {
	return sessionCommand("notify", nil, func(c *call) error {
		if len(c.args) != 1 || c.args[0] != "test" || len(c.tail) > 0 {
			return errUsage
		}
		if err := c.do(http.MethodPost, "/api/ntfy/test", struct{}{}, nil); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "the test message was sent")
		return nil
	})
}
