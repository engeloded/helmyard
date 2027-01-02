package api

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// A source's reason for a refused field can repeat a ticket's text.
const reason = "the marker of a reason"

// refusing takes no new ticket and no change, and says why for a field.
type refusing struct {
	*oneTicket
	unsure bool
}

func (f *refusing) Create(context.Context, string, tracker.New) (tracker.Made, error) {
	return tracker.Made{}, &tracker.Error{Reason: tracker.Invalid, Message: "Refused.", Unsure: f.unsure, Fields: map[string]string{"title": reason}}
}

func (f *refusing) Change(ctx context.Context, _ string, changes []tracker.Change, _ []string) ([]tracker.Outcome, error) {
	return tracker.OneByOne(ctx, changes, func(context.Context, tracker.Change) (*tracker.Conflict, error) {
		return nil, &tracker.Error{Reason: tracker.Invalid, Message: "Refused.", Fields: map[string]string{"title": reason}}
	}), nil
}

// The reader is told the reason, which is in no log, and not in what is kept for a request that
// comes again.
func TestTheReasonForAFieldIsForTheReaderAlone(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	source := &refusing{oneTicket: waiting(tracker.Todo)}
	source.board.Can.Create = true
	source.board.Fields = append(source.board.Fields, tracker.Field{ID: "title", Name: "Title", Kind: tracker.Line, Change: true, New: true})
	r := newRigOf(t, func(c string) string { return c }, source)
	origin := r.originOf("AB")
	in := `{"origin":"` + origin + `","project":"AB","board":"shop"`
	send := func(path, body string) string {
		t.Helper()
		_, raw := r.call("POST", path, in+body)
		return raw
	}
	create := `,"fields":{"title":["x"]},"operation":"`
	if raw := send("/api/tasks/create", create+`one"}`); !strings.Contains(raw, `"fields":{"title":"`+reason+`"}`) {
		t.Errorf("a refusal: %s", raw)
	}
	source.unsure = true
	first, again := send("/api/tasks/create", create+`two"}`), send("/api/tasks/create", create+`two"}`)
	if !strings.Contains(first, reason) {
		t.Errorf("the first answer: %s", first)
	}
	if !strings.Contains(again, "Refused.") || strings.Contains(again, reason) {
		t.Errorf("the answer that was kept: %s", again)
	}
	if raw := send("/api/tasks/change", `,"changes":[{"key":"AB-2","field":"title","from":"a","to":"b"}]}`); !strings.Contains(raw, reason) {
		t.Errorf("an outcome: %s", raw)
	}
	if strings.Contains(logged.String(), reason) {
		t.Errorf("the log has it: %s", logged.String())
	}
}

// dropping makes a ticket and says by id which field it did not take.
type dropping struct{ *oneTicket }

func (dropping) Create(context.Context, string, tracker.New) (tracker.Made, error) {
	return tracker.Made{Lost: []string{"title"}}, nil
}

// The page still looks lost fields up by their names.
func TestLostFieldsAreAnsweredByName(t *testing.T) {
	source := dropping{waiting(tracker.Todo)}
	source.board.Can.Create = true
	source.board.Fields = append(source.board.Fields, tracker.Field{ID: "title", Name: "Title", Kind: tracker.Line, New: true})
	r := newRigOf(t, func(c string) string { return c }, source)
	_, raw := r.call("POST", "/api/tasks/create", `{"origin":"`+r.originOf("AB")+`","project":"AB","board":"shop","fields":{"title":["x"]}}`)
	if !strings.Contains(raw, `"lost":["Title"]`) {
		t.Errorf("%s", raw)
	}
}
