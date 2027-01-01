// Package client calls the running daemon's API, for the command line.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/appdir"
	"github.com/engeloded/sessionbay/internal/peer"
)

const (
	// timeout outlasts a start of a session.
	timeout     = 90 * time.Second
	maxResponse = 16 << 20
	tokenHeader = "X-SessionBay-Token"
)

// ErrNoDaemon means there is no daemon to talk to.
var ErrNoDaemon = errors.New("no daemon is running: start it with sessionbay serve")

// Refusal is an answer that is not a success.
type Refusal struct {
	Status    int
	Message   string `json:"error"`
	Reason    string `json:"reason"`
	SessionID string `json:"session_id"`
}

func (r *Refusal) Error() string {
	if r.SessionID != "" {
		return r.Message + " (look at session " + r.SessionID + " before trying again)"
	}
	return r.Message
}

// Client talks to one daemon.
type Client struct {
	base, token, header string
	http                *http.Client
}

// Open finds the daemon of the data folder.
func Open(dataDir string) (*Client, error) { return OpenAs(dataDir, tokenHeader) }

// OpenAs is Open of a daemon that takes its token in another header, as an earlier one does.
func OpenAs(dataDir, header string) (*Client, error) {
	info, err := appdir.ReadInfo(dataDir)
	if err != nil {
		return nil, ErrNoDaemon
	}
	// A daemon that was killed leaves its address, and another program may listen there by
	// now: it must not be handed the token.
	if alive, err := info.Alive(); err != nil || !alive {
		return nil, ErrNoDaemon
	}
	host, _, err := net.SplitHostPort(info.Address)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return nil, errors.New("the daemon's recorded address is not a loopback one")
	}
	token, err := appdir.ReadToken(dataDir)
	if err != nil {
		return nil, err
	}
	return &Client{
		base: "http://" + info.Address, token: token, header: header,
		http: &http.Client{
			Timeout:   timeout,
			Transport: &http.Transport{Proxy: nil},
			// The token goes to the daemon and nowhere it points to.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Peer is what a bridge for another SessionBay needs of the daemon.
func (c *Client) Peer() peer.Daemon {
	return peer.Daemon{Address: strings.TrimPrefix(c.base, "http://"), Token: c.token, TokenHeader: tokenHeader}
}

// Do sends in as JSON, unless it is nil, and returns the answer's body.
func (c *Client) Do(ctx context.Context, method, path string, in any) (json.RawMessage, error) {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set(c.header, c.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		var refused *net.OpError
		if errors.As(err, &refused) && refused.Op == "dial" {
			return nil, ErrNoDaemon
		}
		return nil, fmt.Errorf("the daemon did not answer: %w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponse))
	if err != nil {
		return nil, fmt.Errorf("the daemon's answer: %w", err)
	}
	if response.StatusCode >= 300 {
		refusal := &Refusal{Status: response.StatusCode}
		if json.Unmarshal(raw, refusal) != nil || refusal.Message == "" {
			refusal.Message = response.Status
		}
		return nil, refusal
	}
	return raw, nil
}
