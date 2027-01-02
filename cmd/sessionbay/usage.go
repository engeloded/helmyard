package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

var helpFlags = []string{"-h", "--help"}

// helpFor answers "help", "--help" and "COMMAND --help", and says whether that was asked for.
func helpFor(args []string, stdout io.Writer) bool {
	if len(args) == 1 && (args[0] == "help" || slices.Contains(helpFlags, args[0])) {
		fmt.Fprint(stdout, usage())
		return true
	}
	// These have a help of their own, or are refused where they are turned off.
	if len(args) != 2 || !slices.Contains(helpFlags, args[1]) || helpOf[args[0]] != nil || slices.Contains([]string{"remote", "tasks", "taskctl"}, args[0]) {
		return false
	}
	text := usageOf(args[0])
	fmt.Fprint(stdout, text)
	return text != ""
}

// usageOf is what the usage says of one command, "" when it does not name it.
func usageOf(name string) string {
	var own, beside string
	var entry []string
	end := func() {
		text := strings.Join(entry, "")
		first, _, _ := strings.Cut(text, "\n")
		switch {
		case strings.HasPrefix(first+" ", "  sessionbay "+name+" "):
			own += text
		case strings.Contains(first, " | "+name+" "): // one line can be for several commands
			beside += text
		}
		entry = nil
	}
	for line := range strings.Lines(usageText) {
		if !strings.HasPrefix(line, "   ") {
			end()
		}
		entry = append(entry, line)
	}
	end()
	text := own
	if text == "" {
		text = beside
	}
	if text == "" {
		return ""
	}
	return "usage:\n" + text
}
