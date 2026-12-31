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
	maxCDPMessage        = 16 << 20
	maxCDPCommands       = 128
	screencastACKReserve = 4 << 10
)

var (
	errCDPClosed = errors.New("The Chromium session ended")
	errCDPBusy   = errors.New("Chromium is still processing Browser commands")
)

type cdpEvent struct {
	Session  string          `json:"sessionId"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
	frameACK *int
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
	return int64(len(event.Session) + len(event.Method) + len(event.Params))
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
	ack      bool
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
	commandBytes int
}

func newCDPPipe(in, out *os.File) *cdpPipe {
	p := &cdpPipe{
		in: in, out: out, pending: make(map[uint64]chan cdpMessage),
		events: make(map[*cdpSubscription]struct{}), browser: newBrowserEvents(), done: make(chan struct{}),
		commands: make(chan cdpCommand, maxCDPCommands+1),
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
	if p.browser != nil {
		p.browser.queue.Init()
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
	return p.browser == nil || p.browser.offer(msg.cdpEvent)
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
	packet, err := json.Marshal(struct {
		ID      uint64 `json:"id"`
		Session string `json:"sessionId,omitempty"`
		Method  string `json:"method"`
		Params  any    `json:"params,omitempty"`
	}{ID: id, Session: session, Method: method, Params: params})
	if err != nil {
		cancel()
		return nil, err
	}
	ch := make(chan cdpMessage, 1)
	if err := p.admit(cdpCommand{
		ctx: ctx, packet: append(packet, 0), id: id, optional: method == "SystemInfo.getInfo",
		ack: method == "Page.screencastFrameAck",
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
	// Input can fill the ordinary queue, but the watcher's ACK still needs
	// admission to keep Chromium producing frames after that input drains.
	countLimit, byteLimit := maxCDPCommands, maxCDPMessage-screencastACKReserve
	if command.ack {
		countLimit, byteLimit = maxCDPCommands+1, maxCDPMessage
	}
	if len(p.pending) >= countLimit || len(p.commands) >= countLimit || p.commandBytes+len(command.packet) > byteLimit {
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

func (p *cdpPipe) writeCommands() {
	for command := range p.commands {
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
