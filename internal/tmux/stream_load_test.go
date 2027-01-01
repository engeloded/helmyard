package tmux

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// less and vim as they are, by the keys a user presses.
func TestStreamShowsLessAndVim(t *testing.T) {
	r := newStreamRig(t, 60, 12)
	text := filepath.Join(r.Dir(), "text")
	var b strings.Builder
	for i := range 80 {
		fmt.Fprintf(&b, "line %d of the text %s\n", i, strings.Repeat("-", i%70))
	}
	if err := os.WriteFile(text, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run("respawn-pane", "-k", "-t", exactPane("a"), "exec env PS1='$ ' HISTFILE=/dev/null sh")
	p := r.view(60, 12)
	keys := func(step, shows string, keys ...string) {
		t.Helper()
		r.run(append([]string{"send-keys", "-t", exactPane("a")}, keys...)...)
		r.shows("a", shows)
		r.both(p, step)
	}
	for _, program := range []struct {
		name  string
		steps [][]string // what is shown after the keys, and the keys
	}{
		{"less", [][]string{
			{"line 0 of", "less " + text, "Enter"}, {"line 20 of", "Space"}, {"line 79 of", "G"}, {"$", "q"},
		}},
		{"vim", [][]string{
			{"line 0 of", "vim -u NONE -i NONE -n " + text, "Enter"}, {"line 79 of", "G"}, {"a new line", "o", "a new line", "Escape"},
			{"line 0 of", "gg"}, {"$", ":q!", "Enter"},
		}},
	} {
		if _, err := exec.LookPath(program.name); err != nil {
			t.Fatalf("%s is needed for this test: %v", program.name, err)
		}
		for i, step := range program.steps {
			keys(fmt.Sprintf("%s, step %d", program.name, i), step[0], step[1:]...)
		}
	}
	// As with TERM=screen, which is what tmux 3.2 gives a pane, "clear" only erases down from
	// the top, which tmux keeps in its history and xterm.js does not.
	keys("clear", "$", "TERM=xterm clear", "Enter")
}

// Made-up programs, chosen at random from a fixed seed: each writes a mix of what terminals
// are asked to do, and after it the page shows what tmux does.
func TestStreamShowsRandomPrograms(t *testing.T) {
	narrow := []string{"a", "word", "longer words here", "é", "  ", "."}
	flowing := append([]string{"日本語", "e\u0301", "界", "😀"}, narrow...)
	for seed := range uint64(4) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			random := rand.New(rand.NewPCG(seed, 2026))
			cols, rows := 20+random.IntN(60), 5+random.IntN(15)
			r := newStreamRig(t, cols, rows)
			r.editing = seed%2 == 0
			p := r.view(cols, rows)
			for step := range 6 {
				var b strings.Builder
				// The emulators differ by themselves in what a terminal is seldom asked: an edit or
				// a step back with the cursor past the last column, the cursor's column after a
				// line is inserted, half of a wide character written over, a mark that follows a
				// movement, which row wraps after an edit, and backgrounds after a scroll or an
				// edit, which the test above covers. So odd programs write along, with wide
				// characters and marks, and even ones move and edit, each time from a place of
				// their own.
				words, ops := narrow, 14
				if seed%2 == 1 {
					words, ops = flowing, 4
				}
				move := func() {
					fmt.Fprintf(&b, "\x1b[%d;%dH", 1+random.IntN(rows), 1+random.IntN(cols))
				}
				edit := func(op string) {
					move()
					b.WriteString(op)
					move()
				}
				for range 5 + random.IntN(60) {
					switch random.IntN(ops + 4) {
					case 0:
						b.WriteString("\r\n")
					case 1:
						fmt.Fprintf(&b, "\x1b[%dm", []int{0, 1, 4, 7, 31, 32, 91}[random.IntN(7)])
					case 2:
						fmt.Fprintf(&b, "\x1b[38;5;%dm", random.IntN(256))
					case 3:
						b.WriteString(strings.Repeat("=", random.IntN(cols*2)))
					case 4, 5, 6, 7:
						b.WriteString(words[random.IntN(len(words))])
					case 8:
						move()
					case 9:
						edit(fmt.Sprintf("\x1b[%dK", random.IntN(3)))
					case 10:
						edit(fmt.Sprintf("\x1b[%d@", 1+random.IntN(5)))
					case 11:
						edit(fmt.Sprintf("\x1b[%dP", 1+random.IntN(5)))
					case 12:
						edit(fmt.Sprintf("\x1b[%d%s", 1+random.IntN(3), []string{"L", "M"}[random.IntN(2)]))
					case 13:
						move()
						fmt.Fprintf(&b, "\x1b[%d%s", 1+random.IntN(3), []string{"A", "B", "C", "D"}[random.IntN(4)])
					default:
						b.WriteString(words[random.IntN(len(words))])
					}
				}
				// Each step ends in the default colours and begins at the bottom.
				b.WriteString("\x1b[0m")
				r.print("\x1b[" + strconv.Itoa(rows) + ";1H\r\n" + b.String())
				r.both(p, fmt.Sprintf("seed %d step %d", seed, step))
			}
		})
	}
}

func TestStreamTakesResizesInABurstOnce(t *testing.T) {
	r := newStreamRig(t, 60, 12)
	p := r.view(60, 12)
	r.print(strings.Repeat("some words that wrap when the window gets narrower than the line\r\n", 20) + "end")
	p.same("the start")
	before, _ := p.seen()
	for _, size := range []uint16{58, 52, 47, 41, 33, 30} {
		if err := p.stream.SetSize(size, 14); err != nil {
			t.Fatal(err)
		}
	}
	p.same("a burst of sizes")
	time.Sleep(sizeSettleMax)
	if after, last := p.seen(); after != before+1 || last.Cols != 30 || last.Rows != 14 {
		t.Fatalf("%d snapshots for the burst, the last of %dx%d", after-before, last.Cols, last.Rows)
	}
	if err := p.stream.SetSize(70, 10); err != nil {
		t.Fatal(err)
	}
	r.until("a", "#{window_width}x#{window_height}", "70x10")
	p.same("wider again")
}

// flood has the pane print numbers from one to n, one in each line, in bursts.
func flood(n, burst int, pause string) string {
	return fmt.Sprintf(`i=0; while [ $i -lt %d ]; do seq $((i+1)) $((i+%d)); i=$((i+%[2]d)); sleep %s; done; echo DONE; exec sleep 3600`, n, burst, pause)
}

// counted waits for flood to end in session a. How long a count takes is the machine's matter, so
// it has as long as its screen goes on changing.
func (r *streamRig) counted() {
	r.t.Helper()
	start, seen, at := time.Now(), "", time.Now()
	for screen := r.screen("a"); !strings.Contains(screen, "DONE"); screen = r.screen("a") {
		if screen != seen {
			seen, at = screen, time.Now()
		} else if time.Since(at) > 10*time.Second {
			r.t.Fatalf("the count stands still after %v:\n%s", time.Since(start), screen)
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.t.Logf("the count took %v", time.Since(start))
}

// numbers checks that a page has every number from its first to the last once, in order.
func (p *page) numbers(last int) {
	p.r.t.Helper()
	var got []string
	defer func() {
		// A viewer that stands still shows an old end of the count, or none.
		if p.r.t.Failed() {
			snapshots, _ := p.seen()
			p.r.t.Logf("the page ends in %q after %d snapshots, tmux shows:\n%s", got[max(0, len(got)-3):], snapshots, p.r.screen("a"))
		}
	}()
	p.r.wait("the end of the count", func() bool {
		got = p.r.e.dump(p.id).Logical
		for len(got) > 0 && got[len(got)-1] == "" {
			got = got[:len(got)-1]
		}
		return len(got) > 0 && got[len(got)-1] == "DONE"
	})
	got = got[:len(got)-1]
	first, err := strconv.Atoi(got[0])
	if err != nil {
		p.r.t.Fatalf("the first line is %q", got[0])
	}
	for i, line := range got {
		if line != strconv.Itoa(first+i) {
			p.r.t.Fatalf("after %d comes %q", first+i-1, line)
		}
	}
	if end := first + len(got) - 1; end != last {
		p.r.t.Fatalf("the count ends at %d, not %d", end, last)
	}
}

// Nothing is lost and nothing comes twice while viewers join, leave, resize and reconnect.
func TestStreamLosesAndRepeatsNothing(t *testing.T) {
	r := newStreamRig(t, 40, 10)
	const count = 12000
	r.run("respawn-pane", "-k", "-t", exactPane("a"), flood(count, 40, "0.01"))
	steady := r.view(40, 10)
	var others []*page
	for i := range 6 {
		p := r.open(StreamOptions{Cols: uint16(40 + i), Rows: 10, Yield: i%2 == 0})
		others = append(others, p)
		switch i % 3 {
		case 0:
			if err := p.stream.Claim(); err != nil {
				t.Fatal(err)
			}
		case 1:
			if err := p.stream.LoadHistory(); err != nil {
				t.Fatal(err)
			}
		case 2:
			// Leaves, and comes back as a page that reconnects does.
			if err := p.stream.Close(); err != nil {
				t.Fatal(err)
			}
			others[i] = r.open(StreamOptions{Cols: 44, Rows: 10})
		}
		time.Sleep(200 * time.Millisecond)
	}
	// The program first, so that what follows times the viewers alone.
	r.counted()
	for i, p := range append(others, steady) {
		if p.stream.isClosed() {
			continue
		}
		t.Log("viewer", i)
		p.numbers(count)
	}
}

// A viewer that does not read is held back: it costs no more than its queue, the program
// goes on, others see everything, and it starts over with a snapshot when it reads again.
func TestStreamStuckViewerIsBoundedAndStartsOver(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("respawn-pane", "-k", "-t", exactPane("a"), "read -r go; yes 0123456789012345678901234567890123456789 | head -c 20000000; echo DONE; exec sleep 3600")
	stuck, err := r.Stream(context.Background(), "a", StreamOptions{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stuck.Close() })
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	r.run("send-keys", "-t", exactPane("a"), "Enter")
	// The program is not held up.
	for deadline := start.Add(time.Minute); !strings.Contains(r.screen("a"), "DONE"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the program is held up")
		}
	}
	t.Logf("20 MB with a stuck viewer took %v", time.Since(start))
	time.Sleep((streamPauseAfter + 1) * time.Second)
	runtime.GC()
	runtime.ReadMemStats(&after)
	if waiting := stuck.queue.waiting(); waiting > streamQueue+outputFrame {
		t.Errorf("%d bytes wait", waiting)
	}
	grown := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("the heap grew by %d KB", grown>>10)
	if grown > 8<<20 {
		t.Errorf("the heap grew by %d bytes", grown)
	}

	// The first snapshot, and one that has all that happened meanwhile.
	read, snapshots := 0, 0
	for {
		f, err := stuck.Next()
		if err != nil {
			t.Fatal(err)
		}
		read += len(f.Data)
		if f.Snapshot {
			snapshots++
			if strings.Contains(string(f.Data), "DONE") {
				break
			}
		}
	}
	if snapshots != 2 || read > 4<<20 {
		t.Fatalf("%d snapshots, %d bytes", snapshots, read)
	}
}

// A stream that the daemon itself does not get to read for a while is paused by tmux, then
// continued, and starts over with a snapshot. tmux can keep the notice of that to itself where
// another line, here of the window's new name, waits behind the output that it drops.
func TestStreamGoesOnAfterAPause(t *testing.T) {
	for name, meanwhile := range map[string][]string{
		"alone":         nil,
		"behind a line": {"rename-window", "-t", exactPane("a"), "another"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newStreamRig(t, 80, 24)
			r.run("respawn-pane", "-k", "-t", exactPane("a"), "read -r go; yes 0123456789012345678901234567890123456789 | head -c 4000000; echo DONE; exec sleep 3600")
			p := r.view(80, 24)
			before, _ := p.seen()
			p.stream.queue.mu.Lock() // holds the reader
			r.run("send-keys", "-t", exactPane("a"), "Enter")
			if meanwhile != nil {
				time.Sleep(300 * time.Millisecond) // until output waits in tmux
				r.run(meanwhile...)
			}
			time.Sleep((streamPauseAfter + 1) * time.Second)
			p.stream.queue.mu.Unlock()
			p.same("the pause")
			if after, _ := p.seen(); after == before {
				t.Fatal("no snapshot after the pause")
			}
		})
	}
}

// Short measured runs of what the design asks for. The limits are wide of what was measured,
// for a machine that is busy.
func TestStreamCost(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.run("respawn-pane", "-k", "-t", exactPane("a"), "read -r go; seq 1 500000; echo DONE; exec sleep 3600")
	s, err := r.Stream(context.Background(), "a", StreamOptions{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if _, err := s.Next(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r.run("send-keys", "-t", exactPane("a"), "Enter")
	for tail := ""; !strings.Contains(tail, "DONE"); {
		f, err := s.Next()
		if err != nil {
			t.Fatal(err)
		}
		tail = tail[max(0, len(tail)-8):] + string(f.Data[max(0, len(f.Data)-4096):])
	}
	flooded := time.Since(start)
	t.Logf("500000 lines took %v", flooded)
	if flooded > 3*time.Second {
		t.Errorf("500000 lines took %v, the design asks for 3 s", flooded)
	}

	took := make([]time.Duration, 0, 5)
	for range cap(took) {
		start := time.Now()
		if err := s.Refresh(); err != nil {
			t.Fatal(err)
		}
		for {
			f, err := s.Next()
			if err != nil {
				t.Fatal(err)
			}
			if f.Snapshot {
				if lines := strings.Count(string(f.Data), "\n"); lines < SnapshotHistory {
					t.Fatalf("a snapshot of %d lines", lines)
				}
				break
			}
		}
		took = append(took, time.Since(start))
	}
	t.Logf("snapshots of 5000 lines took %v", took)
	if best := slices.Min(took); best > 300*time.Millisecond {
		t.Errorf("a snapshot of 5000 lines took %v, the design asks for 300 ms", best)
	}
}

// The session ends, or tmux does: the stream says so.
func TestStreamEnds(t *testing.T) {
	for name, end := range map[string][]string{
		"the session": {"kill-session", "-t", "=a"},
		"the server":  {"kill-server"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newStreamRig(t, 40, 10)
			p := r.view(40, 10)
			r.run(end...)
			select {
			case <-p.gone:
			case <-time.After(10 * time.Second):
				t.Fatal("the stream goes on")
			}
			if !errors.Is(p.ended, io.EOF) {
				t.Fatal(p.ended)
			}
			if _, err := p.stream.Write([]byte("x")); name == "the server" && err == nil {
				t.Log("a write right after the end may still be taken by the pipe")
			}
			if _, err := r.Stream(context.Background(), "a", StreamOptions{Cols: 40, Rows: 10}); !errors.Is(err, ErrGone) && !errors.Is(err, ErrUnreachable) {
				t.Fatal("attached to what is gone:", err)
			}
			if err := p.stream.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStreamCloseLeavesNothingBehind(t *testing.T) {
	r := newStreamRig(t, 40, 10)
	if _, err := r.Stream(context.Background(), "nobody", StreamOptions{Cols: 40, Rows: 10}); !errors.Is(err, ErrGone) {
		t.Fatal(err)
	}
	p := r.view(40, 10)
	for range 2 {
		if err := p.stream.Close(); err != nil {
			t.Fatal(err)
		}
	}
	<-p.gone
	if !errors.Is(p.ended, os.ErrClosed) {
		t.Fatal(p.ended)
	}
	if _, err := p.stream.Write([]byte("x")); !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
	if err := p.stream.Paste(context.Background(), "x", false); !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
	if err := p.stream.Claim(); !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
	r.wait("no client", func() bool { return r.run("list-clients") == "" })
	r.run("has-session", "-t", "=a")
}
