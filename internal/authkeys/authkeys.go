// Package authkeys adds and removes Helmyard's own lines in a user's authorized_keys, and leaves
// every other line of the file as it is.
//
// Such a line lets one other Helmyard in, for one program: it opens no shell, no terminal and no
// forwarding.
package authkeys

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/ssh"
)

// mark stands in the comment of each of our lines, before the id and the name.
const mark = "helmyard-peer"

const maxFile = 4 << 20

// quoteInQuotes is a single quote within single quotes, for a shell.
const quoteInQuotes = `'"'"'`

var (
	// ErrUnsafe refuses a file that is not plainly the user's own.
	ErrUnsafe = errors.New("authkeys")
	// ErrNone means that no line has this id.
	ErrNone = errors.New("authkeys: there is no such line")
	// ErrChanged means that a line with this id is not as Line makes it.
	ErrChanged = errors.New("authkeys: the line was changed")

	idPattern   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	namePattern = regexp.MustCompile(`^[0-9A-Za-z._-]{1,60}$`)
	plainPath   = regexp.MustCompile(`^[0-9A-Za-z/._+-]+$`)
)

// Entry is one of our lines.
type Entry struct {
	ID, Name string
	// Problem says why the line lets no bridge in, empty for one that is as it should be.
	Problem string
}

// Path is the file of the user whose home it is.
func Path(home string) string { return filepath.Join(home, ".ssh", "authorized_keys") }

// ValidID reports whether id can name a line, and ValidName whether name can stand in one.
func ValidID(id string) bool     { return idPattern.MatchString(id) }
func ValidName(name string) bool { return namePattern.MatchString(name) }

func validProgram(path string) bool {
	return filepath.IsAbs(path) && !strings.ContainsAny(path, "\n\r\x00\"\\")
}

// Line is what lets the holder of key run "program bridge" as the peer id, and nothing else.
func Line(program string, e Entry, key string) (string, error) {
	if !ValidID(e.ID) || !ValidName(e.Name) {
		return "", errors.New("authkeys: the id or the name cannot stand in a line")
	}
	parsed, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil || len(options) > 0 || len(bytes.TrimSpace(rest)) > 0 {
		return "", errors.New("authkeys: not a public key")
	}
	if !validProgram(program) {
		return "", fmt.Errorf("authkeys: the path of the program cannot stand in a line: %q", program)
	}
	bare := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(parsed)))
	return fmt.Sprintf(`restrict,command=%s %s %s %s %s`, command(program, e.ID), bare, mark, e.ID, e.Name), nil
}

// command is the value of the option: the user's shell reads the path, and the server the quotes around it all.
func command(program, id string) string {
	if !plainPath.MatchString(program) {
		program = "'" + strings.ReplaceAll(program, "'", quoteInQuotes) + "'"
	}
	return `"` + strings.ReplaceAll(program, `"`, `\"`) + " bridge --peer " + id + `"`
}

// Check says why the file cannot be changed, and whether it is there. The SSH server ignores a file
// that others may write to, and a link leads to a place that is not ours to change.
func Check(path string) (exists bool, err error) {
	for _, one := range []string{filepath.Dir(path), path} {
		info, err := os.Lstat(one)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("authkeys: %w", err)
		}
		isFile := one == path
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			return false, fmt.Errorf("%w: %s is a link: Helmyard does not change what it leads to", ErrUnsafe, one)
		case isFile && !info.Mode().IsRegular(), !isFile && !info.IsDir():
			return false, fmt.Errorf("%w: %s is not what it should be", ErrUnsafe, one)
		case info.Mode().Perm()&0o022 != 0:
			return false, fmt.Errorf("%w: others may write to %s: make it yours alone first (chmod go-w)", ErrUnsafe, one)
		case isFile && info.Size() > maxFile:
			return false, fmt.Errorf("%w: %s is too large", ErrUnsafe, one)
		}
	}
	return true, nil
}

// Add puts the line at the end of the file, which it makes when there is none.
func Add(path, line string) (err error) {
	if e, ours := parse(line); !ours || e.Problem != "" || !strings.HasPrefix(line, `restrict,command="`) || strings.ContainsAny(line, "\n\r") {
		return errors.New("authkeys: not one of our lines")
	}
	if _, err := Check(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("authkeys: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("authkeys: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("authkeys: %w", err)
	}
	text := line + "\n"
	if info.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, info.Size()-1); err != nil {
			return fmt.Errorf("authkeys: %w", err)
		}
		if last[0] != '\n' {
			text = "\n" + text
		}
	}
	// One write at the end: whatever else writes to the file, no line is lost.
	if _, err := f.WriteString(text); err != nil {
		return fmt.Errorf("authkeys: %w", err)
	}
	return f.Sync()
}

// Allows says why the file does not let this id use the bridge, nil when it does. Each line with the id
// has to be as it should be, since nobody can tell which of them started a bridge.
func Allows(path, id string) error {
	all, err := List(path)
	if err != nil {
		return err
	}
	err = ErrNone
	for _, e := range all {
		if e.ID == id {
			if e.Problem != "" {
				return ErrChanged
			}
			err = nil
		}
	}
	return err
}

// List are our lines, in the file's order, also those with a problem. Without a file there are none.
func List(path string) ([]Entry, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("authkeys: %w", err)
	}
	var out []Entry
	for line := range strings.Lines(string(raw)) {
		if e, ours := parse(line); ours {
			out = append(out, e)
		}
	}
	return out, nil
}

// Remove takes out the lines with this id, and no other.
func Remove(path, id string) error {
	exists, err := Check(path)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNone
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("authkeys: %w", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("authkeys: %w", err)
	}
	var kept []byte
	for line := range bytes.Lines(raw) {
		if e, ours := parse(string(line)); !ours || e.ID != id {
			kept = append(kept, line...)
		}
	}
	if len(kept) == len(raw) {
		return ErrNone
	}
	return replace(path, kept, info.Mode().Perm())
}

// parse tells one of our lines by the mark in its comment. Whether it still allows the bridge and
// nothing else is in its Problem.
func parse(line string) (Entry, bool) {
	_, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
	words := strings.Fields(comment)
	if err != nil || len(words) != 3 || words[0] != mark || !ValidID(words[1]) || !ValidName(words[2]) {
		return Entry{}, false
	}
	return Entry{ID: words[1], Name: words[2], Problem: problem(options, words[1])}, true
}

// problem says how the options let in for anything but the bridge of this id. The user may narrow a
// line further, in any place of it. Not every no-... does that: no-touch-required opens more.
func problem(options []string, id string) string {
	restricted, commands := false, 0
	for _, option := range options {
		name, value, hasValue := strings.Cut(option, "=")
		switch name = strings.ToLower(name); name {
		case "restrict":
			if hasValue {
				return "restrict has a value"
			}
			restricted = true
		case "command":
			if !onlyBridge(value, id) {
				return "its command is not only the bridge of this id"
			}
			commands++
		case "from", "expiry-time", "no-pty", "no-port-forwarding", "no-agent-forwarding", "no-x11-forwarding", "no-user-rc":
		default:
			return fmt.Sprintf("it has the option %q", name)
		}
	}
	switch {
	case !restricted:
		return "it has no restrict"
	case commands != 1:
		return "it does not have exactly one command"
	}
	return ""
}

// onlyBridge reports whether the value is what command makes of one path. It takes the path out and
// makes the value again, so that nothing has to be known of what else a shell could read in it.
func onlyBridge(value, id string) bool {
	program, ok := strings.CutSuffix(strings.TrimPrefix(value, `"`), " bridge --peer "+id+`"`)
	if !ok {
		return false
	}
	if quoted, ok := strings.CutPrefix(program, "'"); ok {
		program = strings.ReplaceAll(strings.TrimSuffix(quoted, "'"), strings.ReplaceAll(quoteInQuotes, `"`, `\"`), "'")
	}
	return validProgram(program) && command(program, id) == value
}

// replace puts the content in the place of the file in one step.
func replace(path string, content []byte, mode fs.FileMode) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".authorized_keys-helmyard-*")
	if err != nil {
		return fmt.Errorf("authkeys: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(fmt.Errorf("authkeys: %w", err), os.Remove(f.Name()))
		}
	}()
	_, err = f.Write(content)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
