package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// This file has what macOS needs in place of /proc, so that it is tested everywhere.

// psStart is a start time in microseconds since 1970 as "LC_ALL=C TZ=UTC ps -o lstart=" shows
// it on macOS.
func psStart(micros uint64) string {
	return time.UnixMicro(int64(micros)).UTC().Format(time.ANSIC)
}

// lsofTimeout bounds one lsof, which can hang on a network drive that is gone.
const lsofTimeout = 15 * time.Second

// openFile is one entry of lsof.
type openFile struct {
	pid    int
	fd     string // a number, or a word such as "cwd"
	writes bool
	kind   string // such as "REG", "PIPE" or "unix"
	name   string
	inode  uint64 // 0 for one that has none
}

// listOpenFiles runs lsof with this selection. It also fails when a part of the selection is
// not there, such as a process that just ended, so only a complaint without a list counts.
func listOpenFiles(lsof string, selection ...string) ([]openFile, error) {
	ctx, cancel := context.WithTimeout(context.Background(), lsofTimeout)
	defer cancel()
	// No names of hosts, ports or users, which can take long, and no warnings.
	cmd := exec.CommandContext(ctx, lsof, append([]string{"-nPlw", "-F", "pfatin"}, selection...)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C") // so that it is certain what it escapes
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("harness: lsof: %w", ctx.Err())
	}
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || len(out) == 0 && len(exit.Stderr) > 0) {
		if exit != nil {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("harness: lsof: %w", err)
	}
	return parseLsof(string(out))
}

// parseLsof reads the fields of "lsof -F pfatin", one on each line after its letter: a
// process, then for each of its files the descriptor and what is known of it.
func parseLsof(out string) ([]openFile, error) {
	var files []openFile
	pid := 0
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			continue
		}
		field, value := line[0], line[1:]
		switch field {
		case 'p':
			n, err := strconv.Atoi(value)
			if err != nil {
				return nil, fmt.Errorf("harness: lsof: process %q", value)
			}
			pid = n
			continue
		case 'f':
			files = append(files, openFile{pid: pid, fd: value})
			continue
		}
		if len(files) == 0 || files[len(files)-1].pid != pid {
			continue // of the process itself
		}
		file := &files[len(files)-1]
		switch field {
		case 'a':
			file.writes = value == "w" || value == "u"
		case 't':
			file.kind = value
		case 'i':
			file.inode, _ = strconv.ParseUint(value, 10, 64)
		case 'n':
			// Some versions put more than the name into such fields. The first is the name.
			if file.name == "" {
				file.name = unescapeLsof(value)
			}
		}
	}
	return files, nil
}

// unescapeLsof undoes how lsof shows a backslash and all that is not printable ASCII.
func unescapeLsof(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	short := map[byte]byte{'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', '\\': '\\'}
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			if c, ok := short[s[i+1]]; ok {
				out.WriteByte(c)
				i++
				continue
			}
			if s[i+1] == 'x' && i+3 < len(s) {
				if c, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
					out.WriteByte(byte(c))
					i += 3
					continue
				}
			}
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

// writtenFiles are those of the files that are written, once for each process. macOS has no link to a
// file that was deleted, and lsof still says its old name, so one that is not there is left out.
func writtenFiles(files []openFile) []OpenFile {
	type entry struct {
		pid  int
		name string
	}
	seen := map[entry]bool{}
	var out []OpenFile
	for _, f := range files {
		one := entry{f.pid, f.name}
		if !f.writes || f.kind != "REG" || seen[one] {
			continue
		}
		seen[one] = true
		if _, err := os.Stat(f.name); err == nil {
			out = append(out, OpenFile{Path: f.name, Link: f.name})
		}
	}
	return out
}

// StandardOutput is a file that a process has as its standard output or error.
type StandardOutput struct {
	PID   int
	Path  string
	Inode uint64
}

// standardOutputs are those of the files, each process' output before its error.
func standardOutputs(files []openFile) []StandardOutput {
	var out []StandardOutput
	for _, fd := range []string{"1", "2"} {
		for _, f := range files {
			if f.fd == fd && f.writes && f.kind == "REG" {
				out = append(out, StandardOutput{f.pid, f.name, f.inode})
			}
		}
	}
	return out
}
