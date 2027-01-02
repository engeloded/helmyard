package notifier

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/engeloded/sessionbay/internal/marker"
	"github.com/engeloded/sessionbay/internal/store"
)

func TestTheBellKeepsItsHistory(t *testing.T) {
	ledger, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	bell, err := NewInApp(2, ledger)
	if err != nil {
		t.Fatal(err)
	}
	live, stop := bell.Subscribe()
	for _, key := range []string{"a", "b", "c"} {
		ev := Event{Key: key, Title: "t", Asks: marker.Question, LedgerID: "row", SessionID: "conv", Message: key}
		if err := bell.Send(context.Background(), ev); err != nil {
			t.Fatal(err)
		}
	}
	got := bell.Recent(0)
	if len(got) != 2 || got[0].Message != "c" || got[1].Message != "b" || got[0].Key != "c" || got[0].ID <= got[1].ID || got[0].Edge != "needs_human" {
		t.Fatalf("recent = %+v", got)
	}
	if first := <-live; first.Message != "a" {
		t.Fatal(first)
	}
	stop()
	stop()

	again, err := NewInApp(2, ledger)
	if err != nil {
		t.Fatal(err)
	}
	if kept := again.Recent(1); len(kept) != 1 || kept[0] != got[0] {
		t.Fatalf("after a restart: %+v", kept)
	}
	if !again.Dismiss(got[0].ID) || again.Dismiss(got[0].ID) || len(again.Recent(0)) != 1 {
		t.Fatal("dismiss")
	}
	again.Clear()
	if again, err = NewInApp(0, ledger); err != nil || len(again.Recent(0)) != 0 {
		t.Fatal("clear", err)
	}
	// A listener that does not read is dropped and never waited for.
	slow, stop := again.Subscribe()
	defer stop()
	for range 40 {
		if err := again.Send(context.Background(), Event{}); err != nil {
			t.Fatal(err)
		}
	}
	for range slow {
	}
}
