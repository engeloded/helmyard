package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

var helpFlags = []string{"-h", "--help"}

// helpOn prints the help of one command that works with sessions: its usage and what its flags mean.
func helpOn(name string, out io.Writer, f *flag.FlagSet) {
	if help := helpOf[name]; help != nil {
		help(out, f)
		return
	}
	fmt.Fprint(out, usageOf(name), "\n")
	printFlags(out, f)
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
