package browser

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxCDPMessage            = 16 << 20
	maxCDPCommands           = 128
	screencastFramesInFlight = 3
	maxScreencastACKs        = 2 * maxPanes * screencastFramesInFlight
)

var (
	errCDPClosed = errors.New("The Chromium session ended")
	errCDPBusy   = errors.New("Chromium is still processing Browser commands")
)

type cdpEvent struct {
	Session       string          `json:"sessionId"`
	Method        string          `json:"method"`
	Params        json.RawMessage `json:"params"`
	frameSequence uint64
	capture       compositorCapture
	image         screencastImage
}

type cdpMessage struct {
	cdpEvent
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	writeErr error
}

type cdpSubscription struct {
	events      chan cdpEvent
	accept      func(cdpEvent) bool
	byteLimit   int64
	queuedBytes atomic.Int64
}

func (event cdpEvent) size() int64 {
	return int64(len(event.Session) + len(event.Method) + len(event.Params) + len(event.image.data))
}

// offer runs on the shared CDP reader and must never wait for a subscriber.
func (s *cdpSubscription) offer(event cdpEvent) bool {
	if s.accept != nil && !s.accept(event) {
		return true
	}
	if s.byteLimit > 0 && s.queuedBytes.Add(event.size()) > s.byteLimit {
		return false
	}
	select {
	case s.events <- event:
		return true
	default:
		return false
	}
}

func (s *cdpSubscription) next(ctx context.Context) (cdpEvent, bool) {
	select {
	case <-ctx.Done():
		return cdpEvent{}, false
	case event, ok := <-s.events:
		if ok && s.byteLimit > 0 {
			s.queuedBytes.Add(-event.size())
		}
		return event, ok
	}
}

type cdpCommand struct {
	ctx      context.Context
	packet   []byte
	id       uint64
	optional bool
}

type cdpRequest struct {
	ID      uint64 `json:"id"`
	Session string `json:"sessionId,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type cdpPipe struct {
	in, out      *os.File
	mu           sync.Mutex
	next         atomic.Uint64
	pending      map[uint64]chan cdpMessage
	events       map[*cdpSubscription]struct{}
	browser      *browserEvents
	done         chan struct{}
	commands     chan cdpCommand
	acks         chan []byte
	commandBytes int
}

func newCDPPipe(in, out *os.File) *cdpPipe {
	p := &cdpPipe{
		in: in, out: out, pending: make(map[uint64]chan cdpMessage),
		events: make(map[*cdpSubscription]struct{}), browser: newBrowserEvents(), done: make(chan struct{}),
		commands: make(chan cdpCommand, maxCDPCommands), acks: make(chan []byte, maxScreencastACKs),
	}
	go p.read()
	go p.writeCommands()
	return p
}

func (p *cdpPipe) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.done:
		return
	default:
		close(p.done)
	}
	_ = p.in.Close()
	_ = p.out.Close()
	clear(p.pending)
	close(p.commands)
	for range p.commands {
	}
	close(p.acks)
	for range p.acks {
	}
	if p.browser != nil {
		p.browser.queue.Init()
		p.browser.frames.Init()
		clear(p.browser.pending)
		p.browser.bytes = 0
	}
	for listener := range p.events {
		close(listener.events)
		delete(p.events, listener)
	}
}

func (p *cdpPipe) listenFor(accept func(cdpEvent) bool) (<-chan cdpEvent, func()) {
	subscription, unsubscribe := p.subscribe(128, 0, accept)
	return subscription.events, unsubscribe
}

func (p *cdpPipe) subscribe(capacity int, byteLimit int64, accept func(cdpEvent) bool) (*cdpSubscription, func()) {
	s := &cdpSubscription{events: make(chan cdpEvent, capacity), accept: accept, byteLimit: byteLimit}
	p.mu.Lock()
	select {
	case <-p.done:
		close(s.events)
	default:
		p.events[s] = struct{}{}
	}
	p.mu.Unlock()
	return s, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if _, ok := p.events[s]; ok {
			delete(p.events, s)
			close(s.events)
		}
	}
}

func (p *cdpPipe) read() {
	defer p.close()
	scanner := bufio.NewScanner(p.out)
	scanner.Buffer(make([]byte, 32<<10), maxCDPMessage)
	scanner.Split(func(data []byte, _ bool) (int, []byte, error) {
		if end := bytes.IndexByte(data, 0); end >= 0 {
			return end + 1, data[:end], nil
		}
		return 0, nil, nil
	})
	for scanner.Scan() {
		var msg cdpMessage
		if json.Unmarshal(scanner.Bytes(), &msg) != nil {
			return
		}
		if !p.deliver(msg) {
			return
		}
	}
}

func (p *cdpPipe) deliver(msg cdpMessage) bool {
	isFrame := msg.ID == 0 && msg.Method == "Page.screencastFrame" && p.browser != nil
	var frame screencastParams
	if isFrame {
		frame = decodeScreencast(msg.Params)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.done:
		return false
	default:
	}
	if msg.ID != 0 {
		if ch := p.pending[msg.ID]; ch != nil {
			ch <- msg
			delete(p.pending, msg.ID)
		}
		return true
	}
	for listener := range p.events {
		if !listener.offer(msg.cdpEvent) {
			close(listener.events)
			delete(p.events, listener)
		}
	}
	if p.browser == nil {
		return true
	}
	if isFrame {
		if frame.ID == nil {
			return true
		}
		if !p.admitACK(msg.Session, *frame.ID) {
			return false
		}
		if len(frame.Data) == 0 {
			return true
		}
		msg.Params = nil
		msg.capture = frame.Metadata.compositorCapture
		msg.image = screencastImage{data: frame.Data, width: frame.Metadata.DeviceWidth, height: frame.Metadata.DeviceHeight}
	}
	return p.browser.offer(msg.cdpEvent)
}

type screencastParams struct {
	ID       *int   `json:"sessionId"`
	Data     string `json:"data"`
	Metadata struct {
		compositorCapture
		DeviceWidth, DeviceHeight float64
	} `json:"metadata"`
}

type screencastImage struct {
	data          string
	width, height float64
}

func decodeScreencast(params json.RawMessage) screencastParams {
	received := time.Now()
	var frame screencastParams
	if err := json.Unmarshal(params, &frame); err != nil {
		// A malformed image or its metadata must not use up a slot in Chromium's
		// screencast window if its acknowledgment ID is still valid.
		var ack struct {
			ID *int `json:"sessionId"`
		}
		if json.Unmarshal(params, &ack) != nil {
			return screencastParams{}
		}
		return screencastParams{ID: ack.ID}
	}
	frame.Metadata.received = received
	if len(frame.Data) > maxEncodedJPEGBytes {
		frame.Data = ""
	}
	return frame
}

func (p *cdpPipe) call(ctx context.Context, session, method string, params, out any) error {
	response, err := p.send(ctx, session, method, params)
	if err != nil {
		return err
	}
	return response(out)
}

// send admits a command without waiting for Chromium and returns a function to await its reply.
// The caller must collect the reply even if it no longer needs the result.
func (p *cdpPipe) send(ctx context.Context, session, method string, params any) (func(any) error, error) {
	limit := 5 * time.Second
	switch method {
	case "Browser.getVersion":
		limit = 35 * time.Second
	case "Page.navigate":
		// A navigation waits for a response across proxy lookups, connects,
		// and redirects. The proxy alone allows ten seconds for a connect.
		limit = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	id := p.next.Add(1)
	cleanup := func() {
		cancel()
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}
	packet, err := json.Marshal(cdpRequest{ID: id, Session: session, Method: method, Params: params})
	if err != nil {
		cancel()
		return nil, err
	}
	ch := make(chan cdpMessage, 1)
	if err := p.admit(cdpCommand{
		ctx: ctx, packet: append(packet, 0), id: id, optional: method == "SystemInfo.getInfo",
	}, ch); err != nil {
		cancel()
		return nil, err
	}
	return func(out any) error {
		defer cleanup()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.done:
			return errCDPClosed
		case answer := <-ch:
			if answer.writeErr != nil {
				return answer.writeErr
			}
			if answer.Error != nil {
				return errors.New(answer.Error.Message)
			}
			if out != nil {
				return json.Unmarshal(answer.Result, out)
			}
			return nil
		}
	}, nil
}

func (p *cdpPipe) admit(command cdpCommand, answer chan cdpMessage) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.done:
		return errCDPClosed
	default:
	}
	if err := command.ctx.Err(); err != nil {
		return err
	}
	if len(p.pending) >= maxCDPCommands || p.commandBytes+len(command.packet) > maxCDPMessage {
		return errCDPBusy
	}
	select {
	case p.commands <- command:
		p.commandBytes += len(command.packet)
		p.pending[command.id] = answer
		return nil
	default:
		return errCDPBusy
	}
}

// The reader ACKs every received image without waiting for the visual or
// lifecycle consumers. Chromium can produce at most three unacknowledged
// frames for each active target. ACK replies have no output to collect.
func (p *cdpPipe) admitACK(session string, captureID int) bool {
	packet, err := json.Marshal(cdpRequest{
		ID: p.next.Add(1), Session: session, Method: "Page.screencastFrameAck",
		Params: struct {
			ID int `json:"sessionId"`
		}{ID: captureID},
	})
	if err != nil {
		return false
	}
	select {
	case p.acks <- append(packet, 0):
		return true
	default:
		return false
	}
}

func (p *cdpPipe) writeCommands() {
	for {
		// Give ACKs the first opportunity, then service ordinary commands
		// even if multiple panes are continually producing new frames.
		select {
		case packet, ok := <-p.acks:
			if !ok {
				return
			}
			p.writeACK(packet)
		default:
		}
		select {
		case command, ok := <-p.commands:
			if !ok {
				return
			}
			p.writeCommand(command)
			continue
		default:
		}
		select {
		case <-p.done:
			return
		case packet, ok := <-p.acks:
			if !ok {
				return
			}
			p.writeACK(packet)
		case command, ok := <-p.commands:
			if !ok {
				return
			}
			p.writeCommand(command)
		}
	}
}

func (p *cdpPipe) writeACK(packet []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.write(ctx, packet, false); err != nil {
		p.close()
	}
}

func (p *cdpPipe) writeCommand(command cdpCommand) {
	p.mu.Lock()
	p.commandBytes -= len(command.packet)
	p.mu.Unlock()
	select {
	case <-p.done:
		return
	default:
	}
	if err := p.write(command.ctx, command.packet, command.optional); err != nil {
		p.deliver(cdpMessage{ID: command.id, writeErr: err})
	}
}

func (p *cdpPipe) write(ctx context.Context, packet []byte, optional bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	if err := p.in.SetWriteDeadline(deadline); err != nil {
		p.close()
		return errCDPClosed
	}
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = p.in.SetWriteDeadline(time.Now())
		close(interrupted)
	})
	written, err := p.in.Write(packet)
	// A cancellation callback must finish before the next write sets its deadline.
	if !stop() {
		<-interrupted
	}
	if err == nil {
		return nil
	}
	if written == 0 && errors.Is(err, os.ErrDeadlineExceeded) {
		if canceled := ctx.Err(); canceled != nil {
			return canceled
		}
		if optional {
			return err
		}
	}
	// A partial packet leaves Chromium's NUL-framed stream out of sync.
	p.close()
	return errCDPClosed
}
