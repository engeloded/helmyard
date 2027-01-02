package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/peer"
	"github.com/engeloded/sessionbay/internal/servers"
)

const (
	enrollWithin     = 3 * time.Minute
	maxEnrollMessage = 8 << 10 // JSON escaping can grow an answer sixfold.
	maxEnrollAnswer  = 1022    // OpenSSH reserves a byte for the answer’s final newline.
)

var errEnrollmentDeclined = errors.New("nothing was changed")

type enrollmentStart struct {
	Type      string `json:"type"`
	Address   string `json:"address"`
	Name      string `json:"name,omitempty"`
	UseOwnSSH bool   `json:"use_own_ssh,omitempty"`
}

type enrollmentMessage struct {
	Type   string `json:"type"`
	ID     string `json:"id,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Text   string `json:"text,omitempty"`
	Key    string `json:"key,omitempty"`
	Error  string `json:"error,omitempty"`
	Reason string `json:"reason,omitempty"`
	servers.EnrollmentReview
}

type enrollmentReply struct {
	Type    string  `json:"type"`
	ID      string  `json:"id"`
	Value   *string `json:"value,omitempty"`
	Approve *bool   `json:"approve,omitempty"`
}

func (s *Server) enrollServerWS(w http.ResponseWriter, r *http.Request) {
	if loginOf(r) == "" {
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "log in from the app first"})
		return
	}
	if !enrollmentOrigin(r) {
		writeJSON(w, http.StatusForbidden, apiError{Error: "add the server from the app's own page"})
		return
	}
	done, ok := s.begin(w, r)
	if !ok {
		return
	}
	defer done()
	conn, err := upgrade(w, r, feedProtocol)
	if err != nil {
		return
	}
	defer conn.Close()
	defer s.hold(r, conn)()
	conn.SetReadLimit(maxEnrollMessage)
	_ = conn.SetReadDeadline(time.Now().Add(s.limits.peerTimeout))
	ctx, cancel := context.WithTimeout(r.Context(), enrollWithin)
	defer cancel()
	socket := enrollmentSocket{conn: conn, stall: s.limits.stall, replies: make(chan enrollmentReply, 1)}
	start, err := readEnrollmentJSON[enrollmentStart](conn)
	if err != nil {
		var bad invalidRequest
		if errors.As(err, &bad) {
			socket.fail(ctx, bad)
		}
		return
	}
	opts, err := enrollmentOptions(start, s.cfg.ServerName)
	if err != nil {
		socket.fail(ctx, err)
		return
	}
	if s.permitsSSHPrompts(r) {
		opts.Prompt = socket.prompt
	}
	opts.Review = socket.review
	socket.serve(ctx, cancel, s.limits, func() {
		added, err := s.cfg.Servers.EnrollInteractive(ctx, opts)
		if err != nil {
			socket.fail(ctx, err)
			return
		}
		_ = socket.send(enrollmentMessage{
			Type: "added", Key: added.Key,
			EnrollmentReview: servers.EnrollmentReview{Name: added.Name, Address: added.Address},
		})
	})
}

func enrollmentOptions(start enrollmentStart, hubName string) (servers.EnrollmentOptions, error) {
	if start.Type != "start" {
		return servers.EnrollmentOptions{}, invalidRequest("start the SSH setup first")
	}
	address := strings.TrimSpace(start.Address)
	if !validEnrollmentAddress(address) {
		return servers.EnrollmentOptions{}, invalidRequest("enter an SSH address or SSH configuration name")
	}
	name := strings.TrimSpace(start.Name)
	if name != peer.Plain(name, maxLabel) {
		return servers.EnrollmentOptions{}, invalidRequest("the name has to be one line of up to 60 characters")
	}
	return servers.EnrollmentOptions{Address: address, Name: name, HubName: hubName, UseOwnSSH: start.UseOwnSSH}, nil
}

func validEnrollmentAddress(address string) bool {
	if !servers.ValidAddress(address) {
		return false
	}
	if !strings.HasPrefix(address, "ssh://") {
		return true
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return false
	}
	if u.User != nil {
		if _, supplied := u.User.Password(); supplied || !servers.ValidAddress(u.User.Username()+"@"+u.Hostname()) {
			return false
		}
	}
	if u.Port() == "" {
		return true
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port >= 1 && port <= 65535
}

// The authenticated browser's Origin describes its connection even when a
// trusted proxy terminates TLS. Forwarded headers never enable prompts.
func enrollmentOrigin(r *http.Request) bool {
	host := strings.ToLower(r.Host)
	origin := strings.ToLower(r.Header.Get("Origin"))
	return origin == "https://"+host || origin == "http://"+host
}

func (s *Server) permitsSSHPrompts(r *http.Request) bool {
	host := strings.ToLower(r.Host)
	switch strings.ToLower(r.Header.Get("Origin")) {
	case "https://" + host:
		return true
	case "http://" + host:
		name := hostname(host)
		remote, _, err := net.SplitHostPort(r.RemoteAddr)
		return err == nil && net.ParseIP(remote).IsLoopback() && (loopback(name) || name == s.cfg.BrowserHost)
	default:
		return false
	}
}

type enrollmentSocket struct {
	conn    *websocket.Conn
	stall   time.Duration
	replies chan enrollmentReply
	asking  sync.Mutex
	writing sync.Mutex
}

func (s *enrollmentSocket) serve(ctx context.Context, cancel context.CancelFunc, limits streamLimits, run func()) {
	heard := func() { _ = s.conn.SetReadDeadline(time.Now().Add(limits.peerTimeout)) }
	s.conn.SetPongHandler(func(string) error { heard(); return nil })
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer cancel()
		for {
			heard()
			reply, err := readEnrollmentJSON[enrollmentReply](s.conn)
			if err != nil {
				return
			}
			select {
			case s.replies <- reply:
			default:
				return // unsolicited extra frames must not block disconnect detection
			}
		}
	}()
	go s.ping(ctx, cancel, limits.ping)
	defer func() {
		cancel()
		_ = s.conn.Close()
		<-readerDone
	}()
	run()
}

func (s *enrollmentSocket) ping(ctx context.Context, cancel context.CancelFunc, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if s.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(s.stall)) != nil {
				cancel()
				return
			}
		}
	}
}

func readEnrollmentJSON[T any](conn *websocket.Conn) (T, error) {
	var frame T
	kind, raw, err := conn.ReadMessage()
	defer clear(raw)
	if err != nil {
		return frame, err
	}
	if kind != websocket.TextMessage {
		return frame, invalidRequest("the SSH setup expects a text message")
	}
	if err := json.Unmarshal(raw, &frame); err != nil {
		return frame, invalidRequest("invalid SSH setup message")
	}
	return frame, nil
}

func (s *enrollmentSocket) send(message enrollmentMessage) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(s.stall))
	return s.conn.WriteJSON(message)
}

func (s *enrollmentSocket) exchange(ctx context.Context, message enrollmentMessage, want string) (enrollmentReply, error) {
	s.asking.Lock()
	defer s.asking.Unlock()
	if err := ctx.Err(); err != nil {
		return enrollmentReply{}, err
	}
	message.ID = rand.Text()
	if err := s.send(message); err != nil {
		return enrollmentReply{}, err
	}
	select {
	case <-ctx.Done():
		return enrollmentReply{}, ctx.Err()
	case reply := <-s.replies:
		if reply.Type != want || reply.ID != message.ID {
			return enrollmentReply{}, invalidRequest("answer the current SSH setup question first")
		}
		return reply, ctx.Err()
	}
}

func (s *enrollmentSocket) prompt(ctx context.Context, prompt servers.EnrollmentPrompt) ([]byte, error) {
	if prompt.Kind == "notice" {
		return nil, s.send(enrollmentMessage{Type: "notice", Text: prompt.Text})
	}
	message := enrollmentMessage{Type: "prompt", Kind: prompt.Kind, Text: prompt.Text}
	reply, err := s.exchange(ctx, message, "answer")
	if err != nil {
		return nil, err
	}
	if reply.Value == nil || reply.Approve != nil || len(*reply.Value) > maxEnrollAnswer || strings.ContainsAny(*reply.Value, "\x00\r\n") {
		return nil, invalidRequest("the SSH answer must be one line of at most 1022 bytes")
	}
	return []byte(*reply.Value), nil
}

func (s *enrollmentSocket) review(ctx context.Context, review servers.EnrollmentReview) error {
	reply, err := s.exchange(ctx, enrollmentMessage{Type: "review", EnrollmentReview: review}, "approve")
	if err != nil {
		return err
	}
	if reply.Approve == nil || reply.Value != nil {
		return invalidRequest("confirm or decline the SSH setup")
	}
	if !*reply.Approve {
		return errEnrollmentDeclined
	}
	return nil
}

func (s *enrollmentSocket) fail(ctx context.Context, err error) {
	failure := enrollmentError(ctx, err)
	_ = s.send(enrollmentMessage{Type: "error", Error: failure.Error, Reason: failure.Reason})
}

var enrollmentProblems = map[string]string{
	servers.ReasonHostKey:           "the hub could not verify this machine's SSH host key. Check the host key in the hub's SSH configuration and try again",
	servers.ReasonKeyRefused:        "SSH did not accept a key. Check the hub’s SSH credentials and whether the remote account accepts the enrollment key",
	servers.ReasonNotRunning:        "SessionBay is installed there but is not running. Start its service and try again",
	servers.ReasonNotInstalled:      "check that SSH is installed on the hub and SessionBay is installed on the remote machine",
	servers.ReasonUnreachable:       "the hub could not reach this machine over SSH. Check the host, port, and network",
	servers.ReasonOther:             "another SessionBay answered the test connection. Check the SSH destination and try again",
	servers.ReasonEnrollmentCleanup: "the connection failed and the hub could not confirm cleanup. Check Connected servers and the remote account's authorized_keys file",
}

func enrollmentError(ctx context.Context, err error) apiError {
	var failure *servers.Problem
	errors.As(err, &failure)
	switch {
	case failure != nil && failure.Reason == servers.ReasonEnrollmentCleanup:
		return apiError{Error: enrollmentProblems[failure.Reason], Reason: failure.Reason}
	case errors.Is(err, errEnrollmentDeclined):
		return apiError{Error: errEnrollmentDeclined.Error(), Reason: "ssh_enrollment_declined"}
	case errors.Is(err, servers.ErrEnrollmentBusy):
		return apiError{Error: servers.ErrEnrollmentBusy.Error(), Reason: "ssh_enrollment_busy"}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return apiError{Error: "the SSH setup timed out", Reason: "ssh_enrollment_timeout"}
	case errors.Is(ctx.Err(), context.Canceled):
		return apiError{Error: "the SSH setup was canceled", Reason: "ssh_enrollment_canceled"}
	}
	if code, body := classify(err); code != http.StatusInternalServerError {
		return body
	}
	// SSH diagnostics and peer answers can contain arbitrary text.
	if failure != nil && enrollmentProblems[failure.Reason] != "" {
		return apiError{Error: enrollmentProblems[failure.Reason], Reason: failure.Reason}
	}
	return apiError{Error: "could not add this server. Check that SessionBay is running there and review the hub's SSH configuration", Reason: "ssh_enrollment_failed"}
}
