package servers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/engeloded/helmyard/internal/authkeys"
	"github.com/engeloded/helmyard/internal/peer"
	"github.com/engeloded/helmyard/internal/store"
)

const enrollmentKeysEnv = "HELMYARD_TEST_ENROLL_KEYS"

type enrollmentWriter struct {
	answer io.Writer
	done   int
}

func (w *enrollmentWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), `"done":true`) {
		w.done++
		if w.done == 2 {
			return len(p), nil // the key was kept but the hub never got the acknowledgement
		}
	}
	return w.answer.Write(p)
}

func testAcceptOverSSH(file string) int {
	var answer io.Writer = os.Stdout
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), "lose-keep")); err == nil {
		answer = &enrollmentWriter{answer: answer}
	}
	a := Acceptor{File: file, Program: os.Getenv("HELMYARD_TEST_ENROLL_BRIDGE"), Hello: func() (peer.Hello, error) {
		return peer.Hello{Level: peer.APILevel, ServerID: thereID, Name: "Remote"}, nil
	}}
	if a.Accept(os.Stdin, answer) != nil {
		return 1
	}
	return 0
}

func testBrowserEnrollmentOverSSH(t *testing.T) {
	r := newRealSSH(t)
	data := t.TempDir()
	remote := &ledger{}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case peer.ConnectPath:
			_, _ = fmt.Fprintf(w, `{"secret":"s","hello":{"level":%d,"server_id":"%s"}}`+"\n", peer.APILevel, thereID)
			_ = http.NewResponseController(w).Flush()
			<-q.Context().Done()
		case peer.LeavePath:
			_, err := authkeys.RemoveWhere(r.keys, func(e authkeys.Entry) bool { return e.Name == "test-hub" })
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(daemon.Close)
	self := must(os.Executable())
	bridge := r.write("bridge", fmt.Sprintf("#!/bin/sh\n%s=%s exec '%s'\n", bridgeEnv, daemon.Listener.Addr(), self), 0o700)
	accept := r.write("accept", fmt.Sprintf("#!/bin/sh\n%s='%s' HELMYARD_TEST_ENROLL_BRIDGE='%s' exec '%s'\n", enrollmentKeysEnv, r.keys, bridge, self), 0o700)
	bootstrap, public := r.key("bootstrap")
	bootLine := fmt.Sprintf("restrict,command=\"%s\" %s\n", accept, public)
	if err := os.MkdirAll(filepath.Dir(r.keys), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.keys, []byte(bootLine), 0o600); err != nil {
		t.Fatal(err)
	}
	r.write("more", "IdentityFile "+bootstrap+"\n", 0o600)
	var probeFails bool
	h := must(New(Config{
		Ledger: remote, SelfID: selfID, DataDir: data,
		Transport: func(row store.Server) (Transport, error) {
			if probeFails {
				return openWith(func(context.Context) (Stream, error) {
					if string(must(os.ReadFile(r.keys))) == bootLine {
						t.Error("the probe was made before installing the key")
					}
					return nil, &Problem{Reason: ReasonKeyRefused, Text: "probe refused"}
				}), nil
			}
			return SSH{Program: r.client, Address: row.Address, KeyFile: KeyFile(data, row.Key)}, nil
		},
	}))
	checkRemoved := func() {
		t.Helper()
		if got := string(must(os.ReadFile(r.keys))); got != bootLine {
			t.Error("the temporary SSH authorization was not removed")
		}
		if len(remote.rows) != 0 || len(h.Status()) != 0 || len(must(os.ReadDir(filepath.Join(data, folder)))) != 0 {
			t.Error("the failed enrollment left a server or private key behind")
		}
	}
	probeFails = true
	if _, err := h.enroll(t.Context(), r.client, "box", "", "test hub", nil); err == nil {
		t.Fatal("enrollment succeeded with a rejected key")
	}
	checkRemoved()
	probeFails = false
	marker := filepath.Join(filepath.Dir(r.keys), "lose-keep")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.enroll(t.Context(), r.client, "box", "", "test hub", nil); err == nil {
		t.Fatal("enrollment succeeded without a Keep acknowledgement")
	}
	checkRemoved()
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	added, err := h.enroll(t.Context(), r.client, "box", "", "test hub", nil)
	if err != nil {
		t.Fatal(err)
	}
	if added.Name != "Remote" || len(remote.rows) != 1 || remote.rows[0].Credential != store.CredentialOwnKey {
		t.Errorf("unexpected enrollment result: %+v", added)
	}
	entry := must(authkeys.List(r.keys))
	if len(entry) != 1 || entry[0].Name != "test-hub" || entry[0].Problem != "" {
		t.Error("the peer did not retain the installed restricted key")
	}
	if _, err := h.enroll(t.Context(), r.client, "box", "Another name", "test hub", nil); !errors.Is(err, store.ErrServerKnown) {
		t.Errorf("adding the same server: %v", err)
	}
}
