package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/helmyard/internal/peer"
	"github.com/engeloded/helmyard/internal/servers"
)

const (
	enrollWithin   = 45 * time.Second
	maxSSHPassword = 1024 // bytes supplied to the one-shot SSH password prompt
)

var (
	sshUser = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.+-]{0,63}$`)
	sshHost = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,252}$`)
)

func (s *Server) enrollServer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Host     string `json:"host"`
		User     string `json:"user"`
		Port     *int   `json:"port"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if !readJSON(w, decoder, &in, true) {
		return
	}
	address, err := enrollmentAddress(in.Host, in.User, in.Port)
	if err != nil {
		writeError(w, r, err)
		return
	}
	name := strings.TrimSpace(in.Name)
	if name != peer.Plain(name, maxLabel) {
		writeError(w, r, invalidRequest("the name has to be one line of up to 60 characters"))
		return
	}
	if in.Password != "" {
		if !s.permitsSSHPassword(r) {
			writeJSON(w, http.StatusForbidden, apiError{Error: "SSH passwords can only be entered in the app over HTTPS or on this machine", Reason: "ssh_password_needs_secure_origin"})
			return
		}
		if len(in.Password) > maxSSHPassword || strings.ContainsAny(in.Password, "\x00\r\n") {
			writeError(w, r, invalidRequest("the SSH password must be one line of at most 1024 bytes"))
			return
		}
	}
	done, ok := s.begin(w, r)
	if !ok {
		return
	}
	defer done()
	ctx, cancel := context.WithTimeout(r.Context(), enrollWithin)
	defer cancel()
	defer s.hold(r, &canceler{cancel})()
	password := []byte(in.Password)
	in.Password = ""
	defer clear(password)
	added, err := s.cfg.Servers.Enroll(ctx, address, name, s.cfg.ServerName, password)
	if err != nil {
		s.writeEnrollmentError(w, r, ctx, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"key": added.Key, "name": added.Name, "address": added.Address})
}

// permitsSSHPassword relies on the guard's cookie authentication and allowed-origin checks.
// The browser's Origin describes its connection even when a trusted proxy terminates TLS.
func (s *Server) permitsSSHPassword(r *http.Request) bool {
	if loginOf(r) == "" {
		return false
	}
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

func enrollmentAddress(host, user string, port *int) (string, error) {
	host, user = strings.TrimSpace(host), strings.TrimSpace(user)
	if !sshUser.MatchString(user) {
		return "", invalidRequest("enter the SSH user name")
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if !sshHost.MatchString(host) && net.ParseIP(host) == nil {
		return "", invalidRequest("enter a host name or IP address")
	}
	address := user + "@" + host
	if port != nil {
		if *port < 1 || *port > 65535 {
			return "", invalidRequest("the SSH port must be between 1 and 65535")
		}
		address = "ssh://" + user + "@" + net.JoinHostPort(host, strconv.Itoa(*port))
	}
	if !servers.ValidAddress(address) {
		return "", invalidRequest("the SSH address is too long")
	}
	return address, nil
}

var enrollmentProblems = map[string]string{
	servers.ReasonHostKey:           "the hub could not verify this machine's SSH host key. Check the host key in the hub's SSH configuration and try again",
	servers.ReasonPasswordRefused:   "SSH did not accept the password. Check the user and password and try again",
	servers.ReasonKeyRefused:        "SSH did not accept a key. Check that the hub can sign in to this account without a prompt and that this account accepts new keys",
	servers.ReasonNotRunning:        "Helmyard is installed there but is not running. Start its service and try again",
	servers.ReasonNotInstalled:      "check that SSH is installed on the hub and Helmyard is installed on the remote machine",
	servers.ReasonUnreachable:       "the hub could not reach this machine over SSH. Check the host, port, and network",
	servers.ReasonOther:             "another Helmyard answered the test connection. Check the SSH destination and try again",
	servers.ReasonEnrollmentCleanup: "the connection failed and the hub could not confirm cleanup. Check Connected servers and the remote account's authorized_keys file",
}

func (s *Server) writeEnrollmentError(w http.ResponseWriter, r *http.Request, ctx context.Context, err error) {
	var failure *servers.Problem
	errors.As(err, &failure)
	switch {
	case failure != nil && failure.Reason == servers.ReasonEnrollmentCleanup:
		writeJSON(w, http.StatusBadGateway, apiError{Error: enrollmentProblems[failure.Reason], Reason: failure.Reason})
	case errors.Is(err, servers.ErrEnrollmentBusy):
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: "ssh_enrollment_busy"})
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		writeJSON(w, http.StatusGatewayTimeout, apiError{Error: "the SSH setup timed out", Reason: "ssh_enrollment_timeout"})
	case errors.Is(ctx.Err(), context.Canceled) && s.hasEnded(r):
		writeJSON(w, http.StatusUnauthorized, apiError{Error: "not logged in"})
	case errors.Is(ctx.Err(), context.Canceled):
		writeJSON(w, http.StatusServiceUnavailable, apiError{Error: "the SSH setup was canceled", Reason: "ssh_enrollment_canceled"})
	default:
		writeEnrollmentFailure(w, r, err, failure)
	}
}

func writeEnrollmentFailure(w http.ResponseWriter, r *http.Request, err error, failure *servers.Problem) {
	if code, _ := classify(err); code != http.StatusInternalServerError {
		writeError(w, r, err)
		return
	}
	// SSH diagnostics and the enrollment peer's answers can contain arbitrary text.
	// Return fixed, actionable messages without sending raw diagnostics to the browser or log.
	if failure != nil && enrollmentProblems[failure.Reason] != "" {
		writeJSON(w, http.StatusBadGateway, apiError{Error: enrollmentProblems[failure.Reason], Reason: failure.Reason})
		return
	}
	writeJSON(w, http.StatusBadGateway, apiError{Error: "could not add this server. Check that Helmyard is running there and can install a restricted SSH key", Reason: "ssh_enrollment_failed"})
}
