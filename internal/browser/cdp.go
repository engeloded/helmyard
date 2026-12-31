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

const maxCDPMessage = 16 << 20

var errCDPClosed = errors.New("The Chromium session ended")

type cdpEvent struct {
	Session string          `json:"sessionId"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type cdpMessage struct {
	cdpEvent
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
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

type cdpPipe struct {
	in, out *os.File
	writeMu sync.Mutex
	mu      sync.Mutex
	next    uint64
	pending map[uint64]chan cdpMessage
	events  map[*cdpSubscription]struct{}
	done    chan struct{}
}

func newCDPPipe(in, out *os.File) *cdpPipe {
	p := &cdpPipe{in: in, out: out, pending: make(map[uint64]chan cdpMessage), events: make(map[*cdpSubscription]struct{}), done: make(chan struct{})}
	go p.read()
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
		p.deliver(msg)
	}
}

func (p *cdpPipe) deliver(msg cdpMessage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if msg.ID != 0 {
		if ch := p.pending[msg.ID]; ch != nil {
			ch <- msg
			delete(p.pending, msg.ID)
		}
		return
	}
	for listener := range p.events {
		if !listener.offer(msg.cdpEvent) {
			close(listener.events)
			delete(p.events, listener)
		}
	}
}

func (p *cdpPipe) call(ctx context.Context, session, method string, params, out any) error {
	response, err := p.send(ctx, session, method, params)
	if err != nil {
		return err
	}
	return response(out)
}

// send writes the command in order and returns a function to await its reply.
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
	ch := make(chan cdpMessage, 1)
	p.mu.Lock()
	p.next++
	id := p.next
	p.pending[id] = ch
	p.mu.Unlock()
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
		cleanup()
		return nil, err
	}
	if err := p.write(ctx, append(packet, 0), method == "SystemInfo.getInfo"); err != nil {
		cleanup()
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

func (p *cdpPipe) write(ctx context.Context, packet []byte, optional bool) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	_ = p.in.SetWriteDeadline(deadline)
	if written, err := p.in.Write(packet); err != nil {
		// A diagnostic can time out before sending any bytes without disrupting Chromium.
		if optional && written == 0 && errors.Is(err, os.ErrDeadlineExceeded) {
			return err
		}
		p.close()
		return errCDPClosed
	}
	return nil
}
