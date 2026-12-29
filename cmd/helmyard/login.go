package main

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

// loginCommand prints a code that logs one browser in. The token itself never leaves this
// machine's files.
func loginCommand() func([]string, io.Writer, io.Writer) int {
	return sessionCommand("login", nil, func(c *call) error {
		if len(c.args)+len(c.tail) > 0 {
			return errUsage
		}
		var got loginCode
		if err := c.do(http.MethodPost, "/api/login/code", nil, &got); err != nil {
			return err
		}
		got.print(c.stdout)
		return nil
	})
}

type loginCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
	Links     []string  `json:"links"`
	// WaitsFor is the address that has no link because this machine does not have it now.
	WaitsFor string `json:"waits_for"`
}

// print says how to log in from where the user is.
func (c loginCode) print(w io.Writer) { fmt.Fprint(w, c.text(seatHere())) }

// logoutCommand logs every browser out.
func logoutCommand() func([]string, io.Writer, io.Writer) int {
	return sessionCommand("logout", nil, func(c *call) error {
		if len(c.args)+len(c.tail) > 0 {
			return errUsage
		}
		var got struct {
			Ended int `json:"ended"`
		}
		if err := c.do(http.MethodDelete, "/api/logins", nil, &got); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "browser logins ended: %d\n", got.Ended)
		return nil
	})
}
