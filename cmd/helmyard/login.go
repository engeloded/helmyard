package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"strings"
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
}

func (c loginCode) print(w io.Writer) {
	fmt.Fprintf(w, "Code: %s\nIt logs in one browser, once, until %s. Open one of these and press \"Log in\":\n",
		c.Code, c.ExpiresAt.Local().Format("15:04"))
	for _, link := range c.Links {
		fmt.Fprintln(w, " ", link)
	}
	c.sayHowFromElsewhere(w)
	if goos != "darwin" {
		return
	}
	for _, link := range c.Links {
		if at, err := url.Parse(link); err == nil && strings.HasSuffix(at.Hostname(), ".helmyard.localhost") {
			fmt.Fprintf(w, "Safari before macOS 26 may not find the name in this link.\n"+
				"Use Chrome or Firefox, or add this line to /etc/hosts, which every user of this Mac can read:\n  127.0.0.1 %s\n",
				at.Hostname())
		}
	}
}

// sayHowFromElsewhere tells whoever has no browser here how to open the link of this machine on
// another computer: over SSH, or on a machine without a screen.
func (c loginCode) sayHowFromElsewhere(w io.Writer) {
	headless := goos == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
	if os.Getenv("SSH_CONNECTION") == "" && !headless {
		return
	}
	for _, link := range c.Links {
		at, err := url.Parse(link)
		if err != nil || !strings.HasSuffix(at.Hostname(), ".helmyard.localhost") {
			continue
		}
		to := "USER@THIS-MACHINE"
		if who, err := user.Current(); err == nil {
			if host, err := os.Hostname(); err == nil {
				to = who.Username + "@" + host
			}
		}
		fmt.Fprintf(w, "A .localhost link opens only on this machine. To open it from another computer, run there\n"+
			"  ssh -L %[1]s:127.0.0.1:%[1]s %[2]s\n"+
			"and leave it running, then open the link in Chrome or Firefox on that computer.\n", at.Port(), to)
		return
	}
}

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
