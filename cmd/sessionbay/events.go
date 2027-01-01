package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/api"
	"github.com/engeloded/sessionbay/internal/client"
)

const (
	// waitFor is what a wait ends on unless told otherwise: the session does not go on by itself.
	waitFor     = "finished,needs_you,crashed,stopped"
	waitTimeout = 30 * time.Minute
	// pollWait is how long one request waits for an event.
	pollWait = 50 * time.Second
)

var (
	retryPause = time.Second
	// settle is how long the state found at the start of a wait has to last. The daemon sees a
	// new turn a moment after it began.
	settle = 2 * time.Second
)

type eventPage struct {
	Items []api.Event `json:"items"`
	Last  uint64      `json:"last"`
}

// eventReader reads on from after. It bridges a restart of the daemon.
type eventReader struct {
	query url.Values
	after uint64
	heard time.Time // when the daemon last answered, zero before the first time
}

// read returns what happened since the last call. It waits for something for up to wait.
func (r *eventReader) read(wait time.Duration) (eventPage, error) {
	query := url.Values{"after": {strconv.FormatUint(r.after, 10)}}
	if wait >= time.Second {
		query.Set("wait", strconv.Itoa(int(wait/time.Second)))
	}
	for key, values := range r.query {
		query[key] = values
	}
	var page eventPage
	raw, err := ask("GET", "/api/events?"+query.Encode(), nil)
	if err == nil {
		err = json.Unmarshal(raw, &page)
	}
	if err != nil {
		var refused *client.Refusal
		final := errors.As(err, &refused) && refused.Status < 500
		if final || wait == 0 || r.heard.IsZero() || time.Since(r.heard) > daemonAway+wait {
			return eventPage{}, err
		}
		time.Sleep(retryPause)
		return eventPage{}, nil
	}
	r.heard, r.after = time.Now(), page.Last
	return page, nil
}

func printEvent(out io.Writer, e api.Event, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(out).Encode(e)
	}
	what := string(e.Kind)
	if e.Reason != "" {
		what += " (" + e.Reason + ")"
	}
	_, err := fmt.Fprintf(out, "%d\t%s\t%s\t%s\t%s\n", e.ID, e.At.Local().Format(time.DateTime), e.Session, what, e.Name)
	return err
}

// eventFilter is the query of the filters that are given.
func eventFilter(session, group, kinds string) url.Values {
	query := url.Values{}
	for name, value := range map[string]string{"session": session, "group": group, "kind": strings.ReplaceAll(kinds, " ", "")} {
		if value != "" {
			query.Set(name, value)
		}
	}
	return query
}

func eventsCommand() func([]string, io.Writer, io.Writer) int {
	var session, group, kinds *string
	var after *uint64
	var follow *bool
	return sessionCommand("events", func(f *flag.FlagSet) {
		session = f.String("session", "", "only of this session")
		group = f.String("group", "", "only of the sessions in this group")
		kinds = f.String("kind", "", "only these kinds, with commas")
		after = f.Uint64("after", 0, "only what happened after the event with this id")
		follow = f.Bool("follow", false, "go on with each new one")
	}, func(c *call) error {
		if len(c.args)+len(c.tail) > 0 {
			return errUsage
		}
		r := eventReader{query: eventFilter(*session, *group, *kinds), after: *after}
		for wait := time.Duration(0); ; {
			page, err := r.read(wait)
			if err != nil {
				return err
			}
			for _, e := range page.Items {
				if err := printEvent(c.stdout, e, *c.json); err != nil {
					return err
				}
			}
			if len(page.Items) > 0 {
				continue
			}
			if !*follow {
				return nil
			}
			wait = pollWait
		}
	})
}

func waitCommand() func([]string, io.Writer, io.Writer) int {
	var group, kinds *string
	var after *uint64
	var timeout *time.Duration
	return sessionCommand("wait", func(f *flag.FlagSet) {
		group = f.String("group", "", "any session of this group")
		kinds = f.String("for", waitFor, "the kinds of event, with commas")
		after = f.Uint64("after", 0, "an event after the one with this id, and not how things stand")
		timeout = f.Duration("timeout", waitTimeout, "how long, such as 30m")
	}, func(c *call) error {
		if len(c.args) > 1 || len(c.tail) > 0 || (len(c.args) == 1) == (*group != "") || *timeout < 0 {
			return errUsage
		}
		session := strings.Join(c.args, "")
		since := false
		c.flags.Visit(func(f *flag.Flag) { since = since || f.Name == "after" })
		w := waiting{eventReader: eventReader{query: eventFilter(session, *group, *kinds), after: *after}, end: time.Now().Add(*timeout)}
		var e api.Event
		var err error
		if !since {
			e, err = w.stands(session != "")
		}
		if err == nil && e.ID == 0 {
			e, err = w.next()
		}
		if err != nil {
			return err
		}
		return printEvent(c.stdout, e, *c.json)
	})
}

// waiting looks for one event until end.
type waiting struct {
	eventReader
	end time.Time
}

// newest is an id after which there is nothing yet: the answer then says where to go on.
const newest = 1<<63 - 1

// stands is the event that says how the session is now, so that a wait which begins after its
// turn ended does not miss that. Of a group only what is new counts, but from now on.
func (w *waiting) stands(session bool) (api.Event, error) {
	if !session {
		w.after = newest
		_, err := w.read(0)
		return api.Event{}, err
	}
	w.query.Set("standing", "true")
	defer w.query.Del("standing")
	first, err := w.read(0)
	if err != nil || len(first.Items) == 0 {
		return api.Event{}, err
	}
	time.Sleep(settle)
	w.after = 0
	again, err := w.read(0)
	if err != nil || len(again.Items) == 0 {
		w.after = first.Last // what is new since then still counts
		return api.Event{}, err
	}
	return again.Items[len(again.Items)-1], nil
}

func (w *waiting) next() (api.Event, error) {
	for {
		left := time.Until(w.end)
		page, err := w.read(min(max(left, 0), pollWait))
		if err != nil {
			return api.Event{}, err
		}
		if len(page.Items) > 0 {
			return page.Items[0], nil
		}
		if time.Until(w.end) < time.Second {
			return api.Event{}, errTimeout
		}
	}
}
