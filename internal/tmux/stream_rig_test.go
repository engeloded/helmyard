package tmux

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// emulator runs the terminal emulator of the page under Node: testdata/emulator.js. The tests
// that use it need the web app's packages: run "npm ci" in web once.
type emulator struct {
	t    *testing.T
	mu   sync.Mutex
	in   io.Writer
	out  *bufio.Reader
	next int
}

type dump struct {
	Cols, Rows int
	Normal     []string
	Logical    []string
	Alternate  []string
	Cursor     [2]int
	Modes      struct {
		ApplicationCursorKeysMode, ApplicationKeypadMode, InsertMode, OriginMode, WraparoundMode bool
		MouseTrackingMode                                                                        string
	}
	Hidden bool
	Error  string
}

func newEmulator(t *testing.T) *emulator {
	t.Helper()
	if _, err := os.Stat(filepath.Join("..", "..", "web", "node_modules", "@xterm", "addon-unicode11")); err != nil {
		t.Fatal("the terminal emulator of the tests is not installed: run \"npm ci\" in web")
	}
	cmd := exec.Command("node", filepath.Join("testdata", "emulator.js"))
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.(io.Closer).Close()
		_ = cmd.Wait()
	})
	return &emulator{t: t, in: in, out: bufio.NewReaderSize(out, 1<<20)}
}

func (e *emulator) ask(request map[string]any) dump {
	e.mu.Lock()
	defer e.mu.Unlock()
	line, err := json.Marshal(request)
	if err != nil {
		e.t.Error(err)
		return dump{}
	}
	var answer dump
	if _, err := e.in.Write(append(line, '\n')); err != nil {
		e.t.Error(err)
		return answer
	}
	reply, err := e.out.ReadBytes('\n')
	if err == nil {
		err = json.Unmarshal(reply, &answer)
	}
	if err != nil || answer.Error != "" {
		e.t.Error("the emulator failed:", err, answer.Error)
	}
	return answer
}

func (e *emulator) open(cols, rows int) int {
	e.mu.Lock()
	e.next++
	id := e.next
	e.mu.Unlock()
	e.ask(map[string]any{"op": "open", "id": id, "cols": cols, "rows": rows})
	return id
}

func (e *emulator) write(id, cols, rows int, data []byte) {
	e.ask(map[string]any{"op": "write", "id": id, "cols": cols, "rows": rows, "data": base64.StdEncoding.EncodeToString(data)})
}

func (e *emulator) dump(id int) dump { return e.ask(map[string]any{"op": "dump", "id": id}) }

// page is a viewer's terminal: an emulator that a stream feeds.
type page struct {
	r      *streamRig
	id     int
	stream *Stream

	mu        sync.Mutex
	snapshots int
	last      Frame // the last snapshot
	bytes     int
	ended     error
	gone      chan struct{}
}

// streamRig is a tmux server with a session "a" whose program writes what the test gives it.
type streamRig struct {
	*rig
	e     *emulator
	feed  string // the pipe that the program prints
	steps int
	// editing says that the program edits rows, after which the two emulators disagree on which
	// of them wrapped.
	editing bool
}

func newStreamRig(t *testing.T, cols, rows int) *streamRig {
	t.Helper()
	r := &streamRig{rig: newRig(t), e: newEmulator(t)}
	r.feed = filepath.Join(r.Dir(), "feed")
	r.run("new-session", "-d", "-x", "80", "-y", "24", "-s", "keep", "exec sleep 3600")
	r.run("set-option", "-g", "history-limit", "50000")
	r.run("set-option", "-g", "status", "off")
	if out, err := exec.Command("mkfifo", r.feed).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	r.run("new-session", "-d", "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows), "-s", "a",
		"stty -echo -icanon; exec cat <>"+quote(r.feed))
	return r
}

// print has the program write data, and returns once tmux has taken it.
func (r *streamRig) print(data string) {
	r.t.Helper()
	r.steps++
	title := "step-" + strconv.Itoa(r.steps)
	f, err := os.OpenFile(r.feed, os.O_WRONLY, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	_, err = io.WriteString(f, data+"\x1b]2;"+title+"\x07")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		r.t.Fatal(err)
	}
	r.until("a", "#{pane_title}", title)
}

// rawPrint writes without waiting for the whole to be taken, and finish writes the rest.
func (r *streamRig) rawPrint(data string) *os.File {
	r.t.Helper()
	f, err := os.OpenFile(r.feed, os.O_WRONLY, 0)
	if err == nil {
		_, err = io.WriteString(f, data)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	return f
}

func (r *streamRig) finish(f *os.File, data string) {
	r.t.Helper()
	_, err := io.WriteString(f, data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		r.t.Fatal(err)
	}
	r.print("")
}

func (r *streamRig) open(o StreamOptions) *page {
	r.t.Helper()
	s, err := r.Stream(context.Background(), "a", o)
	if err != nil {
		// A server that died and a session that ended read the same in the error.
		left, lerr := r.ask(context.Background(), "list-sessions", "-F", "#{session_name} of server #{pid}")
		r.t.Fatalf("%v; tmux then lists %q (%v)", err, left, lerr)
	}
	p := &page{r: r, id: r.e.open(int(o.Cols), int(o.Rows)), stream: s, gone: make(chan struct{})}
	go p.follow()
	// The page is done with the emulator before that goes.
	r.t.Cleanup(func() {
		_ = s.Close()
		<-p.gone
	})
	return p
}

func (r *streamRig) view(cols, rows int) *page {
	r.t.Helper()
	return r.open(StreamOptions{Cols: uint16(cols), Rows: uint16(rows)})
}

func (p *page) follow() {
	defer close(p.gone)
	for {
		f, err := p.stream.Next()
		if err != nil {
			p.mu.Lock()
			p.ended = err
			p.mu.Unlock()
			return
		}
		cols, rows := 0, 0
		if f.Snapshot {
			cols, rows = f.Cols, f.Rows
		}
		p.r.e.write(p.id, cols, rows, f.Data)
		p.mu.Lock()
		p.bytes += len(f.Data)
		if f.Snapshot {
			p.snapshots++
			p.last = f
		}
		p.mu.Unlock()
	}
}

func (p *page) seen() (snapshots int, last Frame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snapshots, p.last
}

// truth is what tmux shows, drawn row by row, so that nothing of the stream's own way of
// drawing is in it.
func (r *streamRig) truth(history int) dump {
	r.t.Helper()
	state := strings.Split(r.run("display-message", "-p", "-t", exactPane("a"),
		"#{pane_width} #{pane_height} #{history_size} #{alternate_on} #{cursor_x} #{cursor_y} #{keypad_cursor_flag} #{keypad_flag} #{insert_flag} #{origin_flag} #{wrap_flag} #{cursor_flag} #{mouse_standard_flag} #{mouse_button_flag} #{mouse_all_flag}"), " ")
	if len(state) != 15 {
		r.t.Fatalf("state %q", state)
	}
	n := func(i int) int { v, _ := strconv.Atoi(state[i]); return v }
	cols, rows, hsize, alternate := n(0), n(1), min(n(2), history), n(3) == 1

	row := func(args ...string) []string {
		out, err := r.ask(context.Background(), args...)
		if err != nil {
			r.t.Fatal(err)
		}
		return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	}
	// Each row by a command of its own, so that its colours start from none.
	rowsOf := func(from, to int, extra ...string) []string {
		var all []string
		for start := from; start <= to; start += 50 {
			var args []string
			for y := start; y <= min(to, start+49); y++ {
				args = append(args, append(append([]string{"capture-pane", "-p", "-e", "-N", "-t", exactPane("a"),
					"-S", strconv.Itoa(y), "-E", strconv.Itoa(y)}, extra...), ";")...)
			}
			all = append(all, row(args[:len(args)-1]...)...)
		}
		return all
	}
	draw := func(lines []string) []string {
		if len(lines) == 0 {
			return nil
		}
		id := r.e.open(cols, max(2, len(lines)))
		var b strings.Builder
		for i, line := range lines {
			fmt.Fprintf(&b, "\x1b[0m\x1b[%d;1H\x1b)0%s\x0f", i+1, line)
		}
		r.e.write(id, 0, 0, []byte(b.String()))
		d := r.e.dump(id)
		r.e.ask(map[string]any{"op": "close", "id": id})
		return d.Normal[:len(lines)]
	}
	var want dump
	if os.Getenv("SESSIONBAY_TEST_STREAM_DEBUG") != "" {
		r.t.Logf("state %q", state)
	}
	want.Cols, want.Rows = cols, rows
	want.Cursor = [2]int{n(4), n(5)}
	want.Modes.ApplicationCursorKeysMode, want.Modes.ApplicationKeypadMode = n(6) == 1, n(7) == 1
	want.Modes.InsertMode, want.Modes.OriginMode, want.Modes.WraparoundMode = n(8) == 1, n(9) == 1, n(10) == 1
	want.Hidden = n(11) == 0
	want.Modes.MouseTrackingMode = "none"
	switch {
	case n(14) == 1:
		want.Modes.MouseTrackingMode = "any"
	case n(13) == 1:
		want.Modes.MouseTrackingMode = "drag"
	case n(12) == 1:
		want.Modes.MouseTrackingMode = "vt200"
	}
	past := []string{}
	if hsize > 0 {
		past = rowsOf(-hsize, -1)
	}
	screen := rowsOf(0, rows-1)
	join := []string{"capture-pane", "-p", "-J", "-t", exactPane("a"), "-S", strconv.Itoa(-hsize)}
	if alternate {
		saved := row("capture-pane", "-p", "-e", "-N", "-a", "-q", "-t", exactPane("a"))
		want.Normal = draw(append(past, saved...))
		want.Alternate = draw(screen)
	} else {
		want.Normal = draw(append(past, screen...))
		if !r.editing {
			for _, line := range row(join...) {
				want.Logical = append(want.Logical, strings.TrimRight(line, " "))
			}
		}
	}
	return want
}

// difference tells where a page differs from tmux, "" where it does not.
func difference(got, want dump) string {
	if got.Cols != want.Cols || got.Rows != want.Rows {
		return fmt.Sprintf("size %dx%d, tmux %dx%d", got.Cols, got.Rows, want.Cols, want.Rows)
	}
	same := func(what string, got, want []string) string {
		// Empty rows at the end are a matter of who counts them.
		trim := func(l []string) []string {
			for len(l) > 0 && l[len(l)-1] == "" {
				l = l[:len(l)-1]
			}
			return l
		}
		for i := range max(len(got), len(want)) {
			a, b := "<none>", "<none>"
			if i < len(got) {
				a = got[i]
			}
			if i < len(want) {
				b = want[i]
			}
			if a != b && !(i >= len(trim(got)) && i >= len(trim(want))) {
				return fmt.Sprintf("%s row %d of %d/%d:\n page %q\n tmux %q", what, i, len(got), len(want), a, b)
			}
		}
		return ""
	}
	// A page that has followed for long has more history than the truth was asked for.
	if n := len(got.Normal) - len(want.Normal); n > 0 && len(want.Normal) > SnapshotHistory {
		got.Normal = got.Normal[n:]
		got.Logical, want.Logical = nil, nil
	}
	if d := same("normal", got.Normal, want.Normal); d != "" {
		return d
	}
	if (got.Alternate == nil) != (want.Alternate == nil) {
		return fmt.Sprintf("alternate screen: page %t, tmux %t", got.Alternate != nil, want.Alternate != nil)
	}
	if d := same("alternate", got.Alternate, want.Alternate); d != "" {
		return d
	}
	if want.Logical != nil {
		// Without -e, tmux gives the letters of line drawing and not their shapes.
		letters := strings.NewReplacer("┌", "l", "┐", "k", "└", "m", "┘", "j", "─", "q", "│", "x")
		// Logical lines are here for where they break. Blanks are compared row by row, and
		// tmux before 3.4 counts the column that a wide character had no room in.
		for i := range got.Logical {
			got.Logical[i] = strings.ReplaceAll(letters.Replace(got.Logical[i]), " ", "")
		}
		for i := range want.Logical {
			want.Logical[i] = strings.NewReplacer(" ", "", "\t", "").Replace(want.Logical[i])
		}
		if d := same("logical", got.Logical, want.Logical); d != "" {
			return d
		}
	}
	// Without wrapping, xterm.js counts the cursor past the last column and tmux on it.
	if !want.Modes.WraparoundMode {
		got.Cursor[0] = min(got.Cursor[0], got.Cols-1)
	}
	if got.Cursor != want.Cursor {
		return fmt.Sprintf("cursor %v, tmux %v", got.Cursor, want.Cursor)
	}
	if got.Modes != want.Modes || got.Hidden != want.Hidden {
		return fmt.Sprintf("modes %+v hidden %t, tmux %+v hidden %t", got.Modes, got.Hidden, want.Modes, want.Hidden)
	}
	return ""
}

// same waits until the page shows what tmux shows.
func (p *page) same(step string) {
	p.r.t.Helper()
	var diff string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if diff = difference(p.r.e.dump(p.id), p.r.truth(SnapshotHistory)); diff == "" {
			return
		}
	}
	snapshots, _ := p.seen()
	p.r.t.Fatalf("after %s the page differs (%d snapshots): %s", step, snapshots, diff)
}
