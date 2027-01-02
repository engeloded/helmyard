package peer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
)

const (
	// aliveEvery and stallAfter find a link that is dead although nothing says so.
	aliveEvery = 5 * time.Second
	stallAfter = 15 * time.Second
	// answerWithin is longer than a page waits for anything: going back in a conversation has 2 minutes.
	answerWithin = 150 * time.Second
)

// Stream is the two-way stream of bytes that a transport opened. Closing it ends the other side.
type Stream = io.ReadWriteCloser

func muxConfig() *yamux.Config {
	c := yamux.DefaultConfig()
	c.KeepAliveInterval, c.ConnectionWriteTimeout = aliveEvery, stallAfter
	c.LogOutput = io.Discard // it says nothing that the end of the link does not
	return c
}

// Link is the hub's end of a stream to a bridge.
type Link struct {
	Hello Hello
	mux   *yamux.Session
	http  *http.Transport
}

// Open waits for the bridge's hello and makes a link of the stream. When it fails, or ctx ends
// before the hello, the stream is closed.
func Open(ctx context.Context, stream Stream) (*Link, error) {
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	in := bufio.NewReader(stream)
	hello, err := readHello(in)
	if !stop() {
		return nil, errors.Join(context.Cause(ctx), err)
	}
	if err != nil {
		return nil, errors.Join(err, stream.Close())
	}
	mux, err := yamux.Client(rest{in, stream}, muxConfig())
	if err != nil {
		return nil, errors.Join(err, stream.Close())
	}
	l := &Link{Hello: hello, mux: mux}
	l.http = &http.Transport{
		Proxy:              nil,
		DisableCompression: true,
		DialContext:        func(context.Context, string, string) (net.Conn, error) { return mux.Open() },
		IdleConnTimeout:    time.Minute,
		// A server that takes a request and says nothing would hold it here for good.
		ResponseHeaderTimeout: answerWithin,
	}
	go l.refuseStreams()
	return l, nil
}

// refuseStreams ends the link when the other side opens a stream: only the hub asks.
func (l *Link) refuseStreams() {
	if _, err := l.mux.AcceptStream(); err == nil {
		_ = l.mux.Close()
	}
}

// Transport carries requests to the other daemon. Their host does not matter.
func (l *Link) Transport() http.RoundTripper { return l.http }

// Dial opens one connection to the other daemon.
func (l *Link) Dial(context.Context) (net.Conn, error) { return l.mux.Open() }

// Done is closed when the link has ended.
func (l *Link) Done() <-chan struct{} { return l.mux.CloseChan() }

// Check ends the link unless the other side answers within that time.
func (l *Link) Check(within time.Duration) {
	alive := make(chan struct{})
	go func() {
		if _, err := l.mux.Ping(); err == nil {
			close(alive)
		}
	}()
	select {
	case <-alive:
	case <-l.Done():
	case <-time.After(within):
		_ = l.Close()
	}
}

// Close ends the link and with it the bridge.
func (l *Link) Close() error {
	l.http.CloseIdleConnections()
	return l.mux.Close()
}

// rest reads on where the hello ended.
type rest struct {
	io.Reader
	stream Stream
}

func (r rest) Write(p []byte) (int, error) { return r.stream.Write(p) }
func (r rest) Close() error                { return r.stream.Close() }

// once closes a stream one time, whoever asks.
type once struct {
	Stream
	do  sync.Once
	err error
}

func (o *once) Close() error {
	o.do.Do(func() { o.err = o.Stream.Close() })
	return o.err
}

func refuse(w http.ResponseWriter, status int, reason, problem string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": problem, "reason": reason}) // the caller has left when it fails
}
