package api

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/servers"
)

const enrollSocketPath = "/api/servers/enroll/ws"

func readEnrollment(t *testing.T, socket *websocket.Conn, kind string) enrollmentMessage {
	t.Helper()
	var reply enrollmentMessage
	if err := socket.ReadJSON(&reply); err != nil {
		t.Fatal(err)
	}
	if reply.Type != kind {
		t.Fatalf("got message type %q, want %q (%s)", reply.Type, kind, reply.Error)
	}
	return reply
}

func TestBrowserEnrollmentRelaysPromptsAndRequiresReview(t *testing.T) {
	r, hub := newHubRig(t, nil)
	const fakePassword = "  example password  "
	hub.enrollInteractive = func(ctx context.Context, opts servers.EnrollmentOptions) (servers.Status, error) {
		if opts.Address != "ssh://me@box:2222" || opts.Name != "Box" || opts.UseOwnSSH || opts.Prompt == nil {
			t.Error("unexpected browser enrollment options")
		}
		confirmed, err := opts.Prompt(ctx, servers.EnrollmentPrompt{Kind: "confirm", Text: "Compare SHA256:fixture-fingerprint before proceeding"})
		if err != nil {
			return servers.Status{}, err
		}
		if !bytes.Equal(confirmed, []byte("SHA256:fixture-fingerprint")) {
			t.Error("the API did not preserve the host verification answer")
		}
		if _, err := opts.Prompt(ctx, servers.EnrollmentPrompt{Kind: "notice", Text: "Touch your key"}); err != nil {
			return servers.Status{}, err
		}
		reply, err := opts.Prompt(ctx, servers.EnrollmentPrompt{Kind: "secret", Text: "SSH password"})
		if err != nil {
			return servers.Status{}, err
		}
		defer clear(reply)
		if !bytes.Equal(reply, []byte(fakePassword)) {
			t.Error("enrollment changed the answer")
		}
		if err := opts.Review(ctx, servers.EnrollmentReview{Name: "Box", Address: opts.Address, File: "/made-up/.ssh/authorized_keys", Line: "restricted key", NewFile: true}); err != nil {
			return servers.Status{}, err
		}
		return servers.Status{Key: "abcdef", Name: "Box", Address: opts.Address}, nil
	}

	socket := r.dialBrowser(r.login(), enrollSocketPath, feedProtocol)
	r.check(socket.WriteJSON(map[string]any{"type": "start", "address": "ssh://me@box:2222", "name": "Box"}))
	trust := readEnrollment(t, socket, "prompt")
	if trust.Kind != "confirm" || !strings.Contains(trust.Text, "SHA256:fixture-fingerprint") {
		t.Fatal("host verification did not expose the key fingerprint")
	}
	r.check(socket.WriteJSON(map[string]any{"type": "answer", "id": trust.ID, "value": "SHA256:fixture-fingerprint"}))
	notice := readEnrollment(t, socket, "notice")
	if notice.Text != "Touch your key" || notice.ID != "" {
		t.Fatal("a hardware authentication notice should not wait for an answer")
	}
	prompt := readEnrollment(t, socket, "prompt")
	if prompt.ID == "" || prompt.Kind != "secret" || prompt.Text != "SSH password" {
		t.Fatal("incorrect SSH prompt")
	}
	r.check(socket.WriteJSON(map[string]any{"type": "answer", "id": prompt.ID, "value": fakePassword}))
	review := readEnrollment(t, socket, "review")
	if review.ID == "" || review.ID == prompt.ID || review.File == "" || review.Line != "restricted key" || !review.NewFile {
		t.Fatal("missing the proposed authorization change")
	}
	r.check(socket.WriteJSON(map[string]any{"type": "approve", "id": review.ID, "approve": true}))
	if added := readEnrollment(t, socket, "added"); added.Key != "abcdef" || added.Name != "Box" {
		t.Fatal("the API did not report the enrolled server")
	}
}

func TestBrowserEnrollmentDoesNotApproveAnUnseenReview(t *testing.T) {
	r, hub := newHubRig(t, nil)
	var approved atomic.Bool
	hub.enrollInteractive = func(ctx context.Context, opts servers.EnrollmentOptions) (servers.Status, error) {
		if !opts.UseOwnSSH || opts.Address != "my-ssh-alias" {
			t.Error("the API did not preserve the existing SSH configuration option")
		}
		if err := opts.Review(ctx, servers.EnrollmentReview{Name: "Box", Address: opts.Address, UseOwnSSH: true}); err != nil {
			return servers.Status{}, err
		}
		approved.Store(true)
		return servers.Status{}, nil
	}
	socket := r.dialBrowser(r.login(), enrollSocketPath, feedProtocol)
	r.check(socket.WriteJSON(map[string]any{"type": "start", "address": "my-ssh-alias", "use_own_ssh": true}))
	r.check(socket.WriteJSON(map[string]any{"type": "approve", "id": "pretend-review", "approve": true}))
	review := readEnrollment(t, socket, "review")
	if !review.UseOwnSSH || review.File != "" {
		t.Fatal("incorrect review for existing SSH configuration")
	}
	_ = readEnrollment(t, socket, "error")
	if approved.Load() {
		t.Fatal("an unrelated approval accepted the review")
	}
}

func TestBrowserEnrollmentRequiresCookieAndExactOrigin(t *testing.T) {
	r, _ := newHubRig(t, nil)
	cookie := r.login()
	u := "ws" + strings.TrimPrefix(r.http.URL, "http") + enrollSocketPath
	dialer := websocket.Dialer{Subprotocols: []string{feedProtocol}}
	for _, headers := range []http.Header{
		{tokenHeader: {testToken}, "Origin": {r.page}},
		{"Host": {strings.TrimPrefix(r.page, "http://")}, "Cookie": {cookie.String()}},
		{"Host": {strings.TrimPrefix(r.page, "http://")}, "Cookie": {cookie.String()}, "Origin": {"https://elsewhere.example"}},
	} {
		conn, res, err := dialer.Dial(u, headers)
		if err == nil {
			_ = conn.Close()
			t.Fatal("an unauthorized socket was accepted")
		}
		if res != nil && res.Body != nil {
			_ = res.Body.Close()
		}
	}
}

func TestBrowserEnrollmentOnlyRelaysPromptsOnSecureOrigin(t *testing.T) {
	r, hub := newHubRig(t, nil)
	const https = "https://hub.example"
	const plain = "http://hub.example"
	guard := r.server.handler.(*guard)
	guard.origins[https], guard.origins[plain], guard.hosts["hub.example"] = true, true, true
	cookie := r.login()
	for _, scheme := range []string{https, plain} {
		t.Run(scheme, func(t *testing.T) {
			hub.enrollInteractive = func(ctx context.Context, opts servers.EnrollmentOptions) (servers.Status, error) {
				if want := scheme == https; (opts.Prompt != nil) != want {
					t.Error("the endpoint chose the wrong SSH prompt policy")
				}
				return servers.Status{Key: "abcdef"}, nil
			}
			socket := r.dialAs(browser(cookie, func(req *http.Request) { req.Header.Set("Host", "hub.example") }, with("Origin", scheme)), enrollSocketPath)
			r.check(socket.WriteJSON(map[string]any{"type": "start", "address": "ssh-alias"}))
			_ = readEnrollment(t, socket, "added")
		})
	}
}

func TestBrowserEnrollmentCancelsOnLogoutOrDisconnect(t *testing.T) {
	for _, logout := range []bool{false, true} {
		name := "disconnect"
		if logout {
			name = "logout"
		}
		t.Run(name, func(t *testing.T) {
			r, hub := newHubRig(t, nil)
			started, ended := make(chan struct{}), make(chan struct{})
			hub.enrollInteractive = func(ctx context.Context, _ servers.EnrollmentOptions) (servers.Status, error) {
				close(started)
				<-ctx.Done()
				close(ended)
				return servers.Status{}, ctx.Err()
			}
			cookie := r.login()
			socket := r.dialBrowser(cookie, enrollSocketPath, feedProtocol)
			r.check(socket.WriteJSON(map[string]any{"type": "start", "address": "box"}))
			waitEnrollment(t, started)
			if logout {
				code, _ := r.call("DELETE", "/api/login", "", browser(cookie, with("Origin", r.page)))
				if code != http.StatusNoContent {
					t.Fatalf("logout returned %d", code)
				}
			} else {
				r.check(socket.Close())
			}
			waitEnrollment(t, ended)
		})
	}
}

func waitEnrollment(t *testing.T, ready <-chan struct{}) {
	t.Helper()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for enrollment")
	}
}

func TestBrowserEnrollmentValidatesAddresses(t *testing.T) {
	for _, address := range []string{"my-ssh-alias", "me@box", "me@2001:db8::1", "ssh://me@[2001:db8::1]:2222", "ssh://box:22", "ssh://me%40team@box:22"} {
		if !validEnrollmentAddress(address) {
			t.Errorf("rejected SSH address %q", address)
		}
	}
	for _, address := range []string{"-oProxyCommand=anything", "https://box", "ssh://me:secret@box", "ssh://box:0", "ssh://box:65536", "ssh://box:bad", "ssh://my%20name@box:22", "box\nother"} {
		if validEnrollmentAddress(address) {
			t.Errorf("accepted malformed address %q", address)
		}
	}
}

func TestBrowserEnrollmentRedactsSSHDiagnostics(t *testing.T) {
	r, hub := newHubRig(t, nil)
	const fakeSecret = "made-up credential"
	hub.enrollInteractive = func(context.Context, servers.EnrollmentOptions) (servers.Status, error) {
		return servers.Status{}, &servers.Problem{Reason: servers.ReasonKeyRefused, Text: "SSH detail: " + fakeSecret}
	}
	socket := r.dialBrowser(r.login(), enrollSocketPath, feedProtocol)
	r.check(socket.WriteJSON(map[string]string{"type": "start", "address": "box"}))
	failure := readEnrollment(t, socket, "error")
	if failure.Reason != servers.ReasonKeyRefused || strings.Contains(failure.Error, fakeSecret) {
		t.Fatal("the error should describe the refusal without returning SSH diagnostics")
	}
}
