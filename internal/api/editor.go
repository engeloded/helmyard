package api

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"

	"github.com/gorilla/websocket"

	"github.com/engeloded/sessionbay/internal/editor"
)

const (
	// editorHint is how the user looks after an editor that does not run.
	editorHint = "sessionbay editor status"

	editorLogin = `<!DOCTYPE html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>SessionBay</title>
` + pageStyle + `
<p>Not logged in. <a href="/login" target="_top">Log in</a>, then open this page again.</p>
</html>
`
)

// clientHosts are headers from which the editor would take its own address. The guard checked the
// Host; these are only the client's word. The proxy drops X-Forwarded-For, -Host and -Proto itself.
var clientHosts = []string{"X-Original-Host", "X-Forwarded-Port", "X-Forwarded-Prefix"}

// editorState is the editor as it is now.
func (s *Server) editorState() editor.State {
	if s.cfg.DataDir == "" {
		return editor.State{}
	}
	state, err := editor.Read(s.cfg.DataDir)
	if err != nil {
		log.Print(err)
	}
	return state
}

func (s *Server) editorHealth() map[string]bool {
	state := s.editorState()
	return map[string]bool{"installed": state.Installed, "running": state.Running() && !editor.Switching(s.cfg.DataDir)}
}

// refuseEditor answers a browser without a login. What asks is often a frame of the app.
func refuseEditor(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, editorLogin) // the caller has left when it fails
}

// canceler ends a request that the gate holds.
type canceler struct{ cancel context.CancelFunc }

func (c *canceler) Close() error { c.cancel(); return nil }

// editorHandler hands requests of logged-in browsers on to the editor. It must be reachable only
// through the guard: the editor gives a shell and asks for no login of its own.
func (s *Server) editorHandler() http.Handler {
	proxy := s.editorProxy()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.editorState().Installed {
			http.Error(w, "VS Code is not installed. To install it: Settings, or sessionbay editor install", http.StatusNotFound)
			return
		}
		if editor.Switching(s.cfg.DataDir) {
			http.Error(w, "VS Code is restarting for an update", http.StatusServiceUnavailable)
			return
		}
		done, ok := s.gate.begin()
		if !ok {
			http.Error(w, errDaemonStopping.Error(), http.StatusServiceUnavailable)
			return
		}
		defer done()
		// A logout and the daemon's end must also end what is open, WebSockets above all.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer s.hold(r, &canceler{cancel})()
		proxy.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) editorProxy() http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(&url.URL{Scheme: "http", Host: "editor"})
			// The editor builds its addresses and its script policy from the Host.
			p.Out.Host = p.In.Host
			s.stripLogin(p.Out)
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if editor.Switching(s.cfg.DataDir) {
					return nil, errors.New("VS Code is restarting")
				}
				return editor.Dialer(s.editorState().Socket)(ctx, network, address)
			},
		},
		ModifyResponse: s.cleanEditorAnswer,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil || errors.Is(err, errLoginEnded) { // the browser left, or was logged out
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			// Neither the path, which has folders, nor the host, which is a secret.
			log.Printf("editor: %s: %v", r.Method, err)
			http.Error(w, "VS Code does not answer. Check it with: "+editorHint, http.StatusBadGateway)
		},
	}
}

// stripLogin removes the app's own credentials from a request, and what the client says of hosts.
func (s *Server) stripLogin(r *http.Request) {
	s.StripCookie(r)
	r.Header.Del(tokenHeader)
	for _, name := range clientHosts {
		r.Header.Del(name)
	}
	if offered := websocket.Subprotocols(r); slices.ContainsFunc(offered, isTokenProtocol) {
		r.Header.Del("Sec-Websocket-Protocol")
		if offered = slices.DeleteFunc(offered, isTokenProtocol); len(offered) > 0 {
			r.Header.Set("Sec-Websocket-Protocol", strings.Join(offered, ", "))
		}
	}
}

func isTokenProtocol(name string) bool { return strings.HasPrefix(name, tokenProtocol) }

// cleanEditorAnswer keeps the editor from touching the login, and leaves the guard's headers as
// the only ones of their name.
func (s *Server) cleanEditorAnswer(res *http.Response) error {
	res.Header.Del("Referrer-Policy")
	res.Header.Del("X-Content-Type-Options")
	cookies := slices.DeleteFunc(res.Header["Set-Cookie"], func(line string) bool {
		pair, _, _ := strings.Cut(line, ";")
		name, _, _ := strings.Cut(pair, "=")
		return strings.TrimSpace(name) == s.cookieName()
	})
	if len(cookies) == 0 {
		res.Header.Del("Set-Cookie")
	} else {
		res.Header["Set-Cookie"] = cookies
	}
	return nil
}
