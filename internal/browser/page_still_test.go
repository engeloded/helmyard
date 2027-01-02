package browser

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

const stillTestMetrics = `{"cssVisualViewport":{"clientWidth":2,"clientHeight":2}}`

type stillTest struct {
	t        *testing.T
	m        *Manager
	child    *chromium
	view     *View
	commands *os.File
	reader   *bufio.Reader
}

func newStillTest(t *testing.T) *stillTest {
	t.Helper()
	m := New(t.TempDir())
	t.Cleanup(m.cancel)
	commandRead, commandWrite := graphicsTestPipe(t)
	responseRead, _ := graphicsTestPipe(t)
	pipe := newCDPPipe(commandWrite, responseRead)
	t.Cleanup(pipe.close)
	child := &chromium{pipe: pipe}
	view := managerFixtureView(m, "scrolled", child)
	peer := managerFixtureView(m, "peer", child)
	m.processes[child] = &browserProcess{child: child, panes: map[*pane]struct{}{view.p: {}, peer.p: {}}}
	return &stillTest{t: t, m: m, child: child, view: view, commands: commandRead, reader: bufio.NewReader(commandRead)}
}

// next returns the next command, past the ACKs of the test's own frames.
func (s *stillTest) next(wait time.Duration) (cdpMessage, error) {
	s.t.Helper()
	if err := s.commands.SetReadDeadline(time.Now().Add(wait)); err != nil {
		s.t.Fatal(err)
	}
	for {
		packet, err := s.reader.ReadBytes(0)
		if err != nil {
			return cdpMessage{}, err
		}
		var command cdpMessage
		if err := json.Unmarshal(packet[:len(packet)-1], &command); err != nil {
			s.t.Fatal(err)
		}
		if command.Method != "Page.screencastFrameAck" {
			return command, nil
		}
	}
}

func (s *stillTest) read(method string) cdpMessage {
	s.t.Helper()
	command, err := s.next(2 * time.Second)
	if err != nil || command.Method != method {
		s.t.Fatalf("got %q, want %s (%v)", command.Method, method, err)
	}
	return command
}

func (s *stillTest) answer(method, result string) {
	s.t.Helper()
	command := s.read(method)
	s.child.pipe.deliver(cdpMessage{ID: command.ID, Result: json.RawMessage(result)})
}

func (s *stillTest) input(cmd Command) {
	s.t.Helper()
	s.view.SendGuarded(s.t.Context(), s.view.CommandGuard(), cmd)
	method := "Input.dispatchMouseEvent"
	if cmd.Kind == "key" {
		method = "Input.dispatchKeyEvent"
	}
	s.answer(method, `{}`)
}

func (s *stillTest) wheel() {
	s.t.Helper()
	s.input(Command{Kind: "mouse", Type: "mouseWheel", X: 1, Y: 1, DeltaY: 96})
}

func (s *stillTest) frame(shade uint8) []byte {
	s.t.Helper()
	data := frameTestImage(s.t, shade)
	offerScreencastTestFrame(s.t, s.child, s.view.p, data, time.Time{}, 0)
	event, ok := s.child.pipe.nextBrowserFrame(s.t.Context())
	if !ok {
		s.t.Fatal("frame missing from visual inbox")
	}
	event.image.width, event.image.height = 2, 2
	s.m.presentFrame(s.child, event)
	return data
}

// capture answers a still up to the check of the viewport that follows it.
func (s *stillTest) capture(shade uint8, during func()) []byte {
	s.t.Helper()
	s.answer("Page.getLayoutMetrics", stillTestMetrics)
	command := s.read("Page.captureScreenshot")
	if during != nil {
		during()
	}
	data := frameTestImage(s.t, shade)
	result, err := json.Marshal(map[string][]byte{"data": data})
	if err != nil {
		s.t.Fatal(err)
	}
	s.child.pipe.deliver(cdpMessage{ID: command.ID, Result: result})
	s.answer("Page.getLayoutMetrics", stillTestMetrics)
	s.captured()
	return data
}

func (s *stillTest) captured() {
	s.t.Helper()
	capturing := func() bool {
		s.m.mu.Lock()
		defer s.m.mu.Unlock()
		return s.view.p.inputStill != nil && s.view.p.inputStill.capturing
	}
	for deadline := time.Now().Add(2 * time.Second); capturing(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			s.t.Fatal("capture did not finish")
		}
	}
}

func (s *stillTest) waiting() bool {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	return s.view.p.inputStill != nil
}

func (s *stillTest) shows(want []byte) {
	s.t.Helper()
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if !bytes.Equal(s.view.p.frame, want) {
		s.t.Fatal("pane shows the wrong picture")
	}
}

func (s *stillTest) nothingFor(wait time.Duration) {
	s.t.Helper()
	if command, err := s.next(wait); !errors.Is(err, os.ErrDeadlineExceeded) {
		s.t.Fatalf("unexpected command %q (%v)", command.Method, err)
	}
}

func (s *stillTest) silent() {
	s.t.Helper()
	s.nothingFor(2 * inputQuiet)
}

func TestInputStillShowsFinalStateOnce(t *testing.T) {
	s := newStillTest(t)
	s.wheel()
	s.frame(40)
	s.view.Snapshot()
	<-s.view.Updates()
	still := s.capture(200, nil)
	s.shows(still)
	select {
	case <-s.view.Updates():
	default:
		t.Fatal("still did not wake the viewer")
	}
	// The frame a capture causes does not ask for another still.
	s.frame(90)
	s.silent()
	s.wheel()
	s.shows(s.capture(130, nil))
}

func TestInputStillKeepsNewerPictureAndTriesAgain(t *testing.T) {
	s := newStillTest(t)
	s.wheel()
	var newer []byte
	s.capture(200, func() { newer = s.frame(90) })
	s.shows(newer)
	s.capture(200, func() {
		s.m.mu.Lock()
		defer s.m.mu.Unlock()
		s.view.p.documentEpoch++
	})
	s.shows(newer)
	// What arrived during the captures can be behind as well.
	s.shows(s.capture(200, nil))
	s.silent()
}

func TestInputStillGivesUpWhenEachCaptureCausesAFrame(t *testing.T) {
	s := newStillTest(t)
	s.wheel()
	var last []byte
	for shade := range uint8(maxInputStills) {
		s.capture(200, func() { last = s.frame(40 * shade) })
	}
	s.shows(last)
	s.silent()
}

func TestInputStillWaitsWhileFramesArrive(t *testing.T) {
	s := newStillTest(t)
	s.wheel()
	for start, shade := time.Now(), uint8(0); time.Since(start) < 3*inputQuiet; shade++ {
		s.frame(shade)
		time.Sleep(inputQuiet / 10)
	}
	s.nothingFor(time.Millisecond)
	s.shows(s.capture(200, nil))
}

func TestInputStillArmsOnlyForInputThatActs(t *testing.T) {
	s := newStillTest(t)
	s.input(Command{Kind: "mouse", Type: "mouseMoved", X: 1, Y: 1})
	s.silent()
	for _, cmd := range []Command{
		{Kind: "mouse", Type: "mouseMoved", X: 1, Y: 1, Buttons: 1},
		{Kind: "mouse", Type: "mousePressed", X: 1, Y: 1, Button: "left"},
		{Kind: "key", Type: "keyDown", Key: "PageDown"},
	} {
		if !inputArmsStill(cmd) {
			t.Fatalf("%s %s did not ask for a still", cmd.Kind, cmd.Type)
		}
	}
}

// None of these has to load a page, which would bring its own picture. So the last one is still owed.
func TestInputStillOutlivesACommandThatKeepsThePage(t *testing.T) {
	t.Run("back", func(t *testing.T) {
		s := newStillTest(t)
		s.wheel()
		go s.view.Send(s.t.Context(), Command{Kind: "back"})
		s.answer("Page.getNavigationHistory", `{"currentIndex":0,"entries":[{"id":1}]}`)
		s.shows(s.capture(200, nil))
		s.silent()
	})
	t.Run("step within the page", func(t *testing.T) {
		s := newStillTest(t)
		s.wheel()
		go s.view.Send(s.t.Context(), Command{Kind: "back"})
		s.answer("Page.getNavigationHistory", `{"currentIndex":1,"entries":[{"id":1},{"id":2}]}`)
		s.answer("Page.navigateToHistoryEntry", `{}`)
		s.shows(s.capture(200, nil))
		s.silent()
	})
	t.Run("reload", func(t *testing.T) {
		s := newStillTest(t)
		s.wheel()
		go s.view.Send(s.t.Context(), Command{Kind: "reload"})
		s.answer("Page.reload", `{}`)
		s.shows(s.capture(200, nil))
		s.silent()
	})
	t.Run("resize", func(t *testing.T) {
		s := newStillTest(t)
		s.wheel()
		go s.view.Send(s.t.Context(), Command{Kind: "resize", Width: 300, Height: 200})
		s.answer("Browser.getWindowForTarget", `{"windowId":1}`)
		s.answer("Browser.setWindowBounds", `{}`)
		// A frame of the new size with the old position: the refresh of the resize takes no picture.
		s.frame(90)
		s.answer("Page.getLayoutMetrics", stillTestMetrics)
		s.shows(s.capture(200, nil))
		s.silent()
	})
}

// The picture of before the load must not pass for the one of the loaded page.
func TestInputStillOfBeforeTheLoadIsTakenAgain(t *testing.T) {
	s := newStillTest(t)
	s.wheel()
	s.answer("Page.getLayoutMetrics", stillTestMetrics)
	s.read("Page.captureScreenshot")
	s.m.mu.Lock()
	s.view.p.refreshing = true // the refresh of the load itself is another test
	s.view.p.refreshPageLocked(true)
	s.m.mu.Unlock()
	s.shows(s.capture(200, nil))
	s.silent()
}

func TestInputStillIsCanceled(t *testing.T) {
	for _, test := range []struct {
		name, method string
		interrupt    func(*stillTest)
	}{
		{"close", "Target.closeTarget", func(s *stillTest) {
			if err := s.m.ClosePane(s.view.p.login, s.view.p.id); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"process end", "", func(s *stillTest) {
			// The fake Chromium has nothing to retire.
			s.m.processes[s.child].creating = 1
			s.m.childEnded(s.child)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newStillTest(t)
			s.wheel()
			test.interrupt(s)
			if test.method != "" {
				s.answer(test.method, `{}`)
			}
			if s.waiting() {
				t.Fatal("still left waiting")
			}
			// An ended process also closes the pages, which is all it sends.
			if test.name != "process end" {
				s.silent()
			}
		})
	}
}
