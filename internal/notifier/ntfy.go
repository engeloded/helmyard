package notifier

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/marker"
)

const (
	ntfyTimeout = 10 * time.Second
	// ntfyAtOnce bounds the sends that wait for a slow server; further ones are tried later.
	ntfyAtOnce = 8
	// Bounds in runes of what an alert says, the link not counted.
	ntfyMaxText = 400
)

// Ntfy is the Transport to an ntfy topic. It publishes the alert's title and, as the user
// chose, its text with what the agent said or the reason alone, and a link to the session. The
// server is the user's choice, so it may be a private one.
type Ntfy struct {
	cfg     config.Ntfy
	base    func() string // the address the links open
	client  *http.Client
	timeout time.Duration
	room    chan struct{}
}

// NewNtfy returns the transport. base is the app's address, which the links open.
func NewNtfy(cfg config.Ntfy, base string) *Ntfy {
	return NewNtfyAt(cfg, func() string { return base })
}

// NewNtfyAt asks for the address with each alert.
func NewNtfyAt(cfg config.Ntfy, base func() string) *Ntfy {
	return &Ntfy{
		cfg: cfg, base: func() string { return strings.TrimSuffix(base(), "/") }, timeout: ntfyTimeout, room: make(chan struct{}, ntfyAtOnce),
		// The token goes to the server and nowhere it points to.
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

type ntfyMessage struct {
	Topic    string `json:"topic"`
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority,omitempty"`
	Click    string `json:"click,omitempty"`
}

// Plain is text as one line without control characters, of at most limit runes.
func Plain(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, text)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return string(runes)
}

// linked puts the link below the text too, where it can be tapped in ntfy's app.
func linked(m ntfyMessage, link string) ntfyMessage {
	if link != "" {
		m.Click, m.Message = link, m.Message+"\n"+link
	}
	return m
}

// priority is ntfy's number for the kind, 0 for its usual one.
func (n *Ntfy) priority(asks marker.Kind) int {
	name := n.cfg.Priority.NeedsYou
	switch asks {
	case marker.Message, PullFailed, PullReady, PullReview:
		name = n.cfg.Priority.Finished
	case Limited:
		name = n.cfg.Priority.Limit
	}
	if name == "default" {
		return 0
	}
	return slices.Index(config.NtfyPriorities, name) + 1
}

// Send publishes ev and reports whether the server took it. It takes up to the timeout, so the
// Notifier calls it on the side.
func (n *Ntfy) Send(ctx context.Context, ev Event) error {
	// The title of a pull request's alert names it, which is text of others too.
	if IsPull(ev.Asks) && !n.cfg.IncludeText {
		ev = ev.Public()
	}
	// What the daemon itself says of a limit is no text of the agent.
	text := what(ev.Asks)
	if n.cfg.IncludeText || ev.Asks == Limited {
		text = ev.Message
	}
	message := ntfyMessage{Topic: n.cfg.Topic, Title: titleOf(ev), Message: Plain(text, ntfyMaxText), Priority: n.priority(ev.Asks)}
	if path, base := deepLink(ev), n.base(); path != "" && base != "" {
		message = linked(message, base+path)
	}
	select {
	case n.room <- struct{}{}:
		defer func() { <-n.room }()
	default:
		return errors.New("ntfy: the server is too slow, too many alerts wait for it")
	}
	return n.publish(ctx, message)
}

// Background marks a transport that may take long.
func (n *Ntfy) Background() {}

// Test publishes a test message and reports whether the server took it.
func (n *Ntfy) Test(ctx context.Context) error {
	return n.publish(ctx, linked(ntfyMessage{Topic: n.cfg.Topic, Title: "SessionBay", Message: "Test: alerts through ntfy work", Priority: n.priority(marker.Question)}, n.base()))
}

// publish posts the message. No error holds the server, the topic or the token.
func (n *Ntfy) publish(ctx context.Context, message ntfyMessage) error {
	ctx, cancel := context.WithTimeout(ctx, n.timeout)
	defer cancel()
	body, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("ntfy: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, n.cfg.Server, bytes.NewReader(body))
	if err != nil {
		return errors.New("ntfy: the server's address cannot be used")
	}
	request.Header.Set("Content-Type", "application/json")
	if n.cfg.TokenEnv != "" {
		token, err := n.cfg.Token().Read(ctx)
		if err != nil {
			return fmt.Errorf("ntfy: %w", err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
	}
	answer, err := n.client.Do(request)
	if err != nil {
		var sent *url.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &sent) && sent.Timeout() {
			return errors.New("ntfy: the server did not answer in time")
		}
		return errors.New("ntfy: the server cannot be reached, or the token cannot be sent")
	}
	defer answer.Body.Close()
	if answer.StatusCode < 200 || answer.StatusCode >= 300 {
		return fmt.Errorf("ntfy: the server answered %d", answer.StatusCode)
	}
	return nil
}
