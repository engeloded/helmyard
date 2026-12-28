package main

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// asker asks somebody at a terminal. All questions of one command read through one, so that nothing that
// was typed ahead is lost.
type asker struct {
	lines *bufio.Scanner
	out   io.Writer
}

// asker is nil when nobody can be asked: without a terminal at both ends, and with --json, which prints
// nothing but the answer.
func (c *call) asker() *asker {
	from := person()
	if _, seen := screen(); !seen || from == nil || *c.json {
		return nil
	}
	return &asker{lines: bufio.NewScanner(from), out: c.stdout}
}

// line is what was typed, "" at Ctrl-D.
func (a *asker) line(question string) string {
	fmt.Fprint(a.out, question)
	if !a.lines.Scan() {
		fmt.Fprintln(a.out)
		return ""
	}
	return strings.TrimSpace(a.lines.Text())
}

// yes is true for a yes only: no answer is a no.
func (a *asker) yes(question string) bool {
	answer := strings.ToLower(a.line(question + " [y/N] "))
	return answer == "y" || answer == "yes"
}

// again is true for Enter alone. Anything else, and Ctrl-D, leave.
func (a *asker) again(question string) bool {
	fmt.Fprint(a.out, question)
	if !a.lines.Scan() {
		fmt.Fprintln(a.out)
		return false
	}
	return strings.TrimSpace(a.lines.Text()) == ""
}

// choose lists the items and returns the number of the chosen one, from 0. It is false when the user
// leaves. A single item is no choice.
func (a *asker) choose(question string, items []string) (int, bool) {
	if len(items) == 1 {
		return 0, true
	}
	for i, one := range items {
		fmt.Fprintf(a.out, "%d  %s\n", i+1, one)
	}
	for {
		text := a.line(question + " (number, or Enter to leave) ")
		if text == "" {
			return 0, false
		}
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(items) {
			return n - 1, true
		}
	}
}
