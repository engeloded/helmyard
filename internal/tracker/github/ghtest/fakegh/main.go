// Command fakegh is the fake gh of package ghtest as a program, for tests that start one.
package main

import (
	"os"

	"github.com/engeloded/sessionbay/internal/tracker/github/ghtest"
)

func main() { os.Exit(ghtest.Main(os.Args[1:], os.Stdin, os.Stdout)) }
