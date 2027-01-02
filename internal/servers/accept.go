package servers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/engeloded/sessionbay/internal/authkeys"
	"github.com/engeloded/sessionbay/internal/peer"
)

// Adding a server is one conversation with "sessionbay peers accept" there, over one login:
//
//	hub    who asks, and with which key
//	there  who it is, which file it would change and the line that it would add
//	hub    write, once the user agreed
//	there  written
//	hub    keep, once the key was tried, or undo
//
// Before "write" nothing changes. When the conversation ends between "write" and "keep", for
// whatever reason, the line is taken out again.

// acceptMark begins each line from there, among what a shell may print.
const acceptMark = "sessionbay-accept: "

const maxLine = 64 << 10

type asked struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	PublicKey string `json:"public_key,omitempty"`
	Write     bool   `json:"write,omitempty"`
	Keep      bool   `json:"keep,omitempty"`
	Undo      bool   `json:"undo,omitempty"`
}

type answered struct {
	Hello   *peer.Hello `json:"hello,omitempty"`
	File    string      `json:"file,omitempty"`
	NewFile bool        `json:"new_file,omitempty"`
	Line    string      `json:"line,omitempty"`
	Done    bool        `json:"done,omitempty"`
	Refused string      `json:"refused,omitempty"`
	Problem string      `json:"problem,omitempty"`
	// System comes with a refusal: what the machine runs, as runtime.GOOS names it.
	System string `json:"system,omitempty"`
}

// Acceptor is the side of the server that is added.
type Acceptor struct {
	// File is the user's authorized_keys, and Program what its line runs.
	File, Program string
	Hello         func() (peer.Hello, error)
}

// Accept answers one hub. It changes the file only after the hub said that the user agreed.
func (a Acceptor) Accept(in io.Reader, out io.Writer) error {
	reader := bufio.NewScanner(in)
	reader.Buffer(nil, maxLine)
	say := func(one answered) error {
		raw, err := json.Marshal(one)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, "\n"+acceptMark+string(raw)+"\n")
		return err
	}
	fail := func(reason string, err error) error {
		return errors.Join(err, say(answered{Refused: reason, Problem: err.Error(), System: runtime.GOOS}))
	}
	hello, err := a.Hello()
	if err != nil {
		return fail(ReasonNotRunning, err)
	}
	first, err := hear(reader)
	if err != nil {
		return err
	}
	offer := answered{Hello: &hello}
	if first.PublicKey != "" {
		if offer.Line, err = authkeys.Line(a.Program, authkeys.Entry{ID: first.ID, Name: first.Name}, first.PublicKey); err != nil {
			return fail(ReasonFailed, err)
		}
		exists, err := authkeys.Check(a.File)
		if err != nil {
			return fail(ReasonFailed, err)
		}
		offer.File, offer.NewFile = a.File, !exists
	}
	if err := say(offer); err != nil {
		return err
	}
	if next, err := hear(reader); offer.Line == "" || err != nil || !next.Write {
		return nil // the user did not agree, or there is nothing to write
	}
	if err := authkeys.Add(a.File, offer.Line); err != nil {
		return fail(ReasonFailed, err)
	}
	err = say(answered{Done: true})
	if err == nil {
		var next asked
		if next, err = hear(reader); err == nil && next.Keep {
			_ = say(answered{Done: true}) // it stays, whether or not this is heard
			return nil
		}
	}
	removed := authkeys.RemoveLine(a.File, offer.Line)
	if errors.Is(removed, authkeys.ErrNone) {
		removed = errors.New("the line that was added is not in " + a.File + " as it was written, so it was not taken out: look whether it is there in another form")
	}
	if removed != nil {
		return errors.Join(err, fail(ReasonFailed, removed))
	}
	_ = say(answered{Done: true}) // the hub may have left
	return err
}

func hear(from *bufio.Scanner) (asked, error) {
	var one asked
	if !from.Scan() {
		return one, errors.Join(errors.New("the other SessionBay has left"), from.Err())
	}
	return one, json.Unmarshal(from.Bytes(), &one)
}

// Offer is what a server says it would change to let this one in.
type Offer struct {
	Hello peer.Hello
	// File, NewFile and Line are empty for a connection that needs no key of its own.
	File    string
	NewFile bool
	Line    string

	stream *process
	from   *bufio.Scanner
	shown  *plainWriter
	stop   func() bool
}

// Ask begins the conversation. terminal shows what ssh says, and ssh asks the user by itself. Without
// a public key nothing will be changed there. Close the offer in the end.
func Ask(program, address string, terminal io.Writer, id, name, publicKey string) (*Offer, error) {
	shown := &plainWriter{to: terminal}
	stream, err := openAccept(program, address, shown)
	if err != nil {
		return nil, fmt.Errorf("ssh could not be started: %w", err)
	}
	return (&Offer{stream: stream, shown: shown}).begin(id, name, publicKey)
}

// askWithPrompts runs the initial SSH login and closes it on cancellation. Without a prompt
// callback it uses the daemon's noninteractive SSH setup.
func askWithPrompts(ctx context.Context, program, address, id, name, publicKey string, ask PromptFunc) (*Offer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var prompts *enrollmentPrompts
	if ask != nil {
		var err error
		prompts, err = newEnrollmentPrompts(ctx, ask)
		if err != nil {
			return nil, err
		}
		defer prompts.close()
	}
	stream, err := openEnrollmentAccept(program, address, prompts)
	if err != nil {
		return nil, err
	}
	if prompts != nil {
		go prompts.serve(stream.cmd.Process.Pid)
	}
	stop := context.AfterFunc(ctx, func() {
		if prompts != nil {
			prompts.close()
		}
		_ = stream.Close()
	})
	return (&Offer{stream: stream, stop: stop}).begin(id, name, publicKey)
}

func (o *Offer) begin(id, name, publicKey string) (*Offer, error) {
	o.from = bufio.NewScanner(o.stream)
	o.from.Buffer(nil, maxLine)
	got, err := o.say(asked{ID: id, Name: name, PublicKey: publicKey})
	if err == nil && got.Hello == nil {
		err = errors.New("the other SessionBay gave an answer that this one does not understand")
	}
	if err != nil {
		_ = o.Close()
		return nil, err
	}
	o.Hello, o.NewFile = got.Hello.Shown(), got.NewFile
	// As the other machine means to write it. What a terminal could misread is not shown, and so not agreed to.
	o.File, o.Line = peer.Plain(got.File, maxLine), peer.Plain(got.Line, maxLine)
	if !peer.ServerIDPattern.MatchString(o.Hello.ServerID) || o.File != got.File || o.Line != got.Line ||
		publicKey != "" && (o.File == "" || !strings.HasPrefix(o.Line, `restrict,command="`) || !strings.Contains(o.Line, publicKey)) {
		_ = o.Close()
		return nil, errors.New("the other SessionBay gave an answer that this one does not understand")
	}
	// From here on the user reads and answers what this program says, and the other machine adds nothing.
	if o.shown != nil {
		o.shown.mute()
	}
	return o, nil
}

// Write has the line added. Without a Keep after it, it is taken out again.
func (o *Offer) Write() error { return o.ask(asked{Write: true}) }

// Keep leaves the line where it is.
func (o *Offer) Keep() error { return o.ask(asked{Keep: true}) }

func (o *Offer) ask(one asked) error {
	got, err := o.say(one)
	if err == nil && !got.Done {
		err = errors.New("the other SessionBay gave an answer that this one does not understand")
	}
	return err
}

// Undo takes the line out again, and says whether that is certain.
func (o *Offer) Undo() error { return o.ask(asked{Undo: true}) }

// Close ends the conversation, and waits until the other side has ended.
func (o *Offer) Close() error {
	if o.stop != nil {
		o.stop()
	}
	return o.stream.Close()
}

// startCommand starts the service on a machine of this system, which one of before this field does not tell.
func startCommand(system string) string {
	const linux, mac = "  systemctl --user start sessionbay", "  launchctl kickstart -k gui/$(id -u)/local.sessionbay"
	switch system {
	case "linux":
		return linux
	case "darwin":
		return mac
	}
	return "on Linux\n" + linux + "\non a Mac\n" + mac
}

func (o *Offer) say(one asked) (answered, error) {
	raw, err := json.Marshal(one)
	if err != nil {
		return answered{}, err
	}
	// A failure shows in the answer that does not come.
	_, _ = o.stream.Write(append(raw, '\n'))
	for o.from.Scan() {
		said, ours := strings.CutPrefix(o.from.Text(), acceptMark)
		if !ours {
			continue
		}
		var got answered
		if err := json.Unmarshal([]byte(said), &got); err != nil {
			return answered{}, errors.New("the other SessionBay gave an answer that this one does not understand")
		}
		switch got.Refused {
		case "":
			return got, nil
		case ReasonNotRunning:
			return answered{}, &Problem{Reason: ReasonNotRunning, Text: "SessionBay is installed there but not running. Start it there, then try again:\n" + startCommand(got.System)}
		}
		return answered{}, errors.New("SessionBay there refused: " + peer.Plain(got.Problem, 400))
	}
	if err := o.stream.Why(); err != nil {
		return answered{}, err
	}
	switch o.stream.status {
	case 2: // it does not know the command
		return answered{}, errors.New("SessionBay there is too old for this. Update it there, then try again: sessionbay update")
	case 0:
		return answered{}, errors.New("the other SessionBay ended the conversation")
	}
	return answered{}, errors.New("no SessionBay answered there")
}
