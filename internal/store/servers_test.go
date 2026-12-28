package store

import (
	"errors"
	"testing"
	"time"
)

func TestServers(t *testing.T) {
	s, _ := newStore(t)
	desk := Server{Key: "k1", ServerID: "one", Name: "Desk", Transport: TransportSSH, Address: "desk", Credential: CredentialOwnKey}
	box := Server{Key: "k2", ServerID: "two", Name: "box", Transport: TransportSSH, Address: "me@box", Credential: CredentialUserSSH}
	if err := errors.Join(s.AddServer(desk), s.AddServer(box)); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Server){
		"the same server": func(o *Server) { o.ServerID = "one" },
		"the same name":   func(o *Server) { o.Name = "desk" },
		"the same key":    func(o *Server) { o.Key = "k2" },
	} {
		other := Server{Key: "k3", ServerID: "three", Name: "other", Transport: TransportSSH, Address: "x", Credential: CredentialOwnKey}
		change(&other)
		if err := s.AddServer(other); !errors.Is(err, ErrServerKnown) {
			t.Errorf("%s: %v", name, err)
		}
	}
	at := time.Date(2030, 1, 2, 3, 4, 5, 6, time.UTC)
	if err := s.SawServer("k2", at); err != nil {
		t.Fatal(err)
	}
	got, err := s.Servers()
	if err != nil || len(got) != 2 || got[0].Name != "Desk" || !got[0].SeenAt.IsZero() || got[0].CreatedAt.IsZero() || got[1].Address != "me@box" || !got[1].SeenAt.Equal(at) {
		t.Errorf("%+v %v", got, err)
	}
	if err := s.RemoveServer("k1"); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.AddServer(desk), s.RemoveServer("k2")); err != nil {
		t.Errorf("a removed server is still known: %v", err)
	}
	if err := s.RemoveServer("k2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	if err := s.SawServer("k2", at); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}
