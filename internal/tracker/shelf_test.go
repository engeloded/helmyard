package tracker

import (
	"context"
	"testing"
)

// A read that began before a write is not given out as the list after it.
func TestAListReadBeforeAWrite(t *testing.T) {
	var s Shelf
	started, release := make(chan int), make(chan struct{})
	reads := 0
	fetch := func(context.Context) ([]Ticket, bool, error) {
		reads++
		n := reads // one read at a time
		started <- n
		<-release
		return []Ticket{{Key: []string{"before", "after", "later"}[n-1]}}, false, nil
	}
	got := make(chan Listing)
	get := func() {
		l, err := s.Get(context.Background(), "all", false, fetch)
		if err != nil {
			t.Error(err)
		}
		got <- l
	}

	go get()
	<-started
	s.Outdate()
	release <- struct{}{}
	select {
	case l := <-got:
		t.Fatalf("given out: %+v", l)
	case <-started:
	}
	release <- struct{}{}
	if l := <-got; l.Items[0].Key != "after" || l.Loading {
		t.Errorf("%+v", l)
	}

	// Written again during the second read: that one is given out, and it says that more comes.
	s.Outdate()
	reads = 0
	go get()
	<-started
	s.Outdate()
	release <- struct{}{}
	<-started
	s.Outdate()
	release <- struct{}{}
	third, l := <-started, <-got
	if third != 3 || !l.Loading {
		t.Errorf("%d: %+v", third, l)
	}
	release <- struct{}{}
}
