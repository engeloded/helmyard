package tmux

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// In copy mode of a tmux of the user's own, some keys and mouse reports run a binding there,
// which can fail. The pane lives, and nothing of that input is lost.
func TestStreamConfirmsInputThatCopyModeTakes(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	r.reader("")
	p := r.view(80, 24)
	ctx := context.Background()
	r.run("copy-mode", "-t", exactPane("a"))
	r.until("a", "#{pane_mode}", "copy-mode")
	for _, input := range []string{"\x1b[1;5D", "\x1b[<65;1;1M", "\x1b[<35;2;2M"} {
		if _, err := p.stream.Write([]byte(input)); err != nil {
			t.Fatal(err)
		}
		if err := p.stream.Confirm(ctx); err != nil {
			t.Errorf("%q: %v", input, err)
		}
	}
}

// Once a key went to a pane that was gone, nothing more goes to the next one: the viewer
// would take it for lost too, and send it again.
func TestStreamSendsNothingOnAfterALostKey(t *testing.T) {
	for _, paste := range []bool{false, true} {
		r := newStreamRig(t, 80, 24)
		p := r.view(80, 24)
		shown := p.stream.shown()
		r.run("split-window", "-d", "-t", shown, "stty raw -echo; exec cat")
		r.run("kill-pane", "-t", shown)
		if _, err := p.stream.Write([]byte("lost")); err != nil {
			t.Fatal(err)
		}
		r.wait("the other pane", func() bool { return p.stream.shown() != shown })
		var err error
		if paste {
			err = p.stream.Paste(context.Background(), "later", true)
		} else {
			_, err = p.stream.Write([]byte("later\r"))
		}
		if err == nil {
			t.Errorf("paste %t: no error", paste)
		}
		if got := r.run("capture-pane", "-p", "-t", exactPane("a")); strings.Contains(got, "later") {
			t.Errorf("paste %t: sent all the same: %q", paste, got)
		}
	}
}

// The Enter of a message goes to the pane it was pasted into, also when another one shows by then.
func TestStreamSubmitsWhereItPasted(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	got := r.reader("")
	p := r.view(80, 24)
	first := p.stream.shown()
	other := filepath.Join(r.Dir(), "other")
	second := r.run("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", first, "stty raw -echo; exec cat >"+quote(other))
	done := make(chan error, 1)
	go func() { done <- p.stream.Paste(context.Background(), "one\ntwo", true) }()
	r.wait("the paste", func() bool { return strings.HasPrefix(got(), "one\rtwo") })
	r.run("select-pane", "-t", second)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	r.receives(got, "one\rtwo\r")
	if data, err := os.ReadFile(other); err != nil || len(data) != 0 {
		t.Errorf("the other pane has %q, %v", data, err)
	}
}

// A window that is switched to while a pinned one is being found is not taken for it.
func TestStreamFindsTheWindowThatWasLeftPinned(t *testing.T) {
	r := newStreamRig(t, 80, 24)
	first := r.run("display-message", "-p", "-t", exactPane("a"), "#{window_id}")
	second := r.run("new-window", "-d", "-P", "-F", "#{window_id}", "-t", exactPane("a"), "sleep 60")
	r.run("set-option", "-w", "-t", second, "window-size", "largest")
	// As a daemon before this one left it.
	r.run("resize-window", "-t", first, "-x", "70", "-y", "20")

	// A tmux that switches the window right after it has told the size's option.
	once := filepath.Join(r.Dir(), "switch")
	var other []string
	for _, arg := range r.args("select-window", "-t", second) {
		other = append(other, quote(arg))
	}
	script := "#!/bin/sh\n" + quote(r.bin) + ` "$@"; code=$?` + "\n" +
		`case "$*" in *show-options*window-size*) if rm ` + quote(once) + ` 2>/dev/null; then ` +
		quote(r.bin) + " " + strings.Join(other, " ") + "; fi;; esac\nexit $code\n"
	wrapper := filepath.Join(r.Dir(), "tmux-switching")
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(once, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	real := r.bin
	r.bin = wrapper
	p := r.open(StreamOptions{Cols: 50, Rows: 15, Yield: true})
	if err := p.stream.Close(); err != nil {
		t.Fatal(err)
	}
	r.bin = real
	if got := r.run("show-options", "-w", "-q", "-v", "-t", first, "window-size"); got != "" {
		t.Errorf("the pinned window keeps window-size %q", got)
	}
	if got := r.run("show-options", "-w", "-q", "-v", "-t", second, "window-size"); got != "largest" {
		t.Errorf("the other window has window-size %q", got)
	}
}

// A tmux whose first head is cut, as one from 3.7 on does when the computer stands still for 100 ms.
func TestStreamGoesOnAfterACutHead(t *testing.T) {
	r := newStreamRig(t, 50, 15)
	r.print("before\r\n")
	// The client is known by its process, so the wrapper becomes tmux and another process cuts.
	pipe := filepath.Join(r.Dir(), "answers")
	script := "#!/bin/sh\ncase \"$*\" in *attach-session*) mkfifo " + quote(pipe) + `; perl -pe 'BEGIN { $| = 1 } ` +
		`$done ||= s/( head [a-z]+ %\d+ \d+ \d+ ).*/$1/' <` + quote(pipe) + " & exec " + quote(r.bin) + ` "$@" >` + quote(pipe) +
		";; *) exec " + quote(r.bin) + " \"$@\";; esac\n"
	wrapper := filepath.Join(r.Dir(), "tmux-cutting")
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	real := r.bin
	r.bin = wrapper
	p := r.view(50, 15)
	r.bin = real
	p.same("after the head that was cut")
	r.print("after\r\n")
	p.same("with what came later")
}
