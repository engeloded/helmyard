package supervisor

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/tmux"
)

// Claude cuts off a dialog that is higher than its window, and nobody presses a key on a page of which a
// part is missing. A window that no terminal has open is made high enough by makeRoom. One that is open
// keeps its size, so the rows are borrowed for as long as the answers are entered. See tmux.LendRows.

const (
	// lentRows is how high a window is made at least, once it has to be higher at all.
	lentRows = 400
	// maxLentRows bounds that. tmux takes no more than 10000.
	maxLentRows = 4000
	// besideText is more columns than Claude has beside a text in its dialog, for numbers, marks and names.
	besideText = 14
	// aroundPage is more rows than Claude has around the texts of a page: rules, tabs, blank rows and hints.
	aroundPage = 14
)

var (
	// quietWait is how long somebody who types in the terminal is waited for, before the first key.
	quietWait, quietPoll = 4 * time.Second, 200 * time.Millisecond
	// unreadableWait is how long a page may be no whole one before rows are looked for. A page that is
	// only being drawn is there sooner.
	unreadableWait = 500 * time.Millisecond
	// keepEvery is how often a loan is renewed.
	keepEvery = tmux.KeepRows
	// keepPoll is how often a loan is looked after while the page is no whole one.
	keepPoll = 250 * time.Millisecond
)

// questionRoom is the rows that the dialog of questions has borrowed, if any. It belongs to whoever holds
// the keys of the session.
type questionRoom struct {
	ctx       context.Context
	id        string
	input     input
	to        recipient
	questions []chat.Question
	answers   []QuestionAnswer

	loan   *tmux.RowLoan
	keptAt time.Time
	// cutSince is since when the page is no whole one, zero while it is.
	cutSince time.Time
	over     bool
}

// open borrows what the pages can need. It waits a moment for whoever types in the terminal, and
// returns tmux.ErrInUse when they go on.
func (r *questionRoom) open() error {
	for deadline := time.Now().Add(quietWait); ; time.Sleep(quietPoll) {
		err := r.borrow(func(cols int) int { return rowsNeeded(r.questions, r.answers, cols) })
		if !errors.Is(err, tmux.ErrInUse) {
			if err != nil {
				log.Printf("a question of session %s has the room that there is: %v", r.id, err)
			}
			return nil // each step is checked on the screen
		}
		if time.Now().After(deadline) {
			return err
		}
	}
}

// borrow gets a window that is lower than that a good deal more, so that it is changed only once.
func (r *questionRoom) borrow(needed func(cols int) int) error {
	high := func(cols int) int { return min(max(lentRows, needed(cols)), maxLentRows) }
	loan, err := r.input.LendRows(r.ctx, r.to.pane, needed, high)
	if loan != nil {
		r.loan, r.keptAt = loan, time.Now()
	}
	return err
}

// renewTries is how often a loan is renewed in a row before the page counts as unknown.
const renewTries = 3

// tend does what is due for the room. It comes before each look at the screen and never after one, since the
// screen can change with it. When a loan cannot be renewed it is false: nobody knows then how much of
// the page there will be. A page that stays cut off has got lower: somebody opened a terminal meanwhile,
// or wrote more there than is known here.
func (r *questionRoom) tend() bool {
	cut := !r.cutSince.IsZero()
	every := keepEvery
	if cut {
		every = keepPoll
	}
	if r.over || time.Since(r.keptAt) < every {
		return true
	}
	if r.loan == nil {
		if cut && time.Since(r.cutSince) >= unreadableWait {
			r.keptAt = time.Now()
			err := r.borrow(func(int) int { return lentRows })
			if err != nil && !errors.Is(err, tmux.ErrInUse) { // that one is looked for again
				log.Printf("a question of session %s gets no room: %v", r.id, err)
			}
			if r.loan != nil {
				time.Sleep(roomDrawn)
			}
		}
		return true
	}
	var err error
	var resized bool
	for try := range renewTries {
		if try > 0 {
			time.Sleep(keepPoll)
		}
		if resized, err = r.loan.Keep(); err == nil {
			r.keptAt = time.Now()
			if resized {
				time.Sleep(roomDrawn) // the agent draws its screen again
			}
			return true
		}
	}
	log.Printf("the room for a question of session %s cannot be kept: %v", r.id, err)
	return false
}

// note takes down whether the page was a whole one, for the next tend.
func (r *questionRoom) note(whole bool) {
	switch {
	case whole:
		r.cutSince = time.Time{}
	case r.cutSince.IsZero():
		r.cutSince = time.Now()
	}
}

// close gives the rows back. Nothing is borrowed after it.
func (r *questionRoom) close() {
	r.over = true
	if r.loan == nil {
		return
	}
	if err := r.loan.GiveBack(); err != nil {
		log.Printf("tmux takes the rows of session %s back by itself: %v", r.id, err)
	}
	r.loan = nil
}

// rowsNeeded is at least as many rows as the highest page of the dialog takes in a window of that width.
// Without answers it is that of the questions alone.
func rowsNeeded(questions []chat.Question, answers []QuestionAnswer, cols int) int {
	highest, last := 0, 0
	for i, q := range questions {
		page := rowsOf(q.Text, cols) + rowsOf(ownWords, cols)
		for _, o := range q.Options {
			page += rowsOf(o.Label, cols) + rowsOf(o.Description, cols)
		}
		if i < len(answers) {
			page += rowsOf(answers[i].Own, cols)
			last += rowsOf(q.Header+strings.Join(answers[i].parts(q), ", "), cols)
		}
		highest = max(highest, page)
	}
	return max(highest, last) + aroundPage
}

// rowsOf is at least as many rows as a text takes. Of two rows that follow each other, the words of the
// second did not fit on the first, so both together have more than one full row.
func rowsOf(text string, cols int) int {
	width, rows := max(cols-besideText, 8), 0
	for line := range strings.SplitSeq(text, "\n") {
		cells := 0
		for _, r := range line {
			cells++
			if r >= 0x1100 { // from here on some take two
				cells++
			}
		}
		rows += 2*cells/width + 1
	}
	return rows
}
