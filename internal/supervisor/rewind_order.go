package supervisor

import (
	"errors"
	"html"
	"regexp"
	"slices"
	"strings"

	"github.com/engeloded/sessionbay/internal/chat"
	"github.com/engeloded/sessionbay/internal/harness"
)

var (
	errOtherMessage = errors.New("supervisor: going back: the screen has another message")
	errTwoMessages  = errors.New("supervisor: going back: more than one message can be the one")
)

// reading follows the agent's list back from its end, next to the messages of the conversation.
// Both have the same order. But the list can have commands that the conversation does not, and
// the other way round, and an agent does not draw all of a message.
type reading struct {
	shows    func(shown, message string) bool
	messages []chat.Entry // the first is the one to find
	// at are the messages that the next row can be: one for each way to read the rows so far.
	at []int
}

// next takes the next row. It is found when the row shows the message, and there is no other way
// to read the list.
func (r *reading) next(shown string) (found bool, err error) {
	shown = withoutPhotoMarks(shown)
	var next []int
	can := func(at int) {
		if !slices.Contains(next, at) {
			next = append(next, at)
		}
	}
	for _, at := range r.at {
		for ; at >= 0; at-- {
			text := r.messages[at].Text
			same := r.shows(shown, text)
			perhaps := !same && canShow(shown, text)
			switch {
			case at == 0 && same:
				found = true
			case at == 0 && perhaps:
				return false, errTwoMessages // this one, or one that the conversation does not have
			case same || perhaps:
				can(at - 1)
			}
			if perhaps || !same && runsByItself(shown) {
				can(at)
			}
			if !runsByItself(text) {
				break
			}
		}
	}
	switch {
	case found && len(next) > 0:
		return false, errTwoMessages
	case !found && len(next) == 0:
		return false, errOtherMessage
	}
	r.at = next
	return found, nil
}

// markup are the signs that an agent can take as such, and then draws something else.
const markup = "<>&*_`~#[]|\\"

// canShow reports that a text on the screen can be what is left of a message with markup: its
// letters are all in the message, in the same order. That proves no message, but lets it pass.
func canShow(shown, message string) bool {
	if !strings.ContainsAny(message, markup) {
		return false
	}
	rest := []rune(harness.Letters(html.UnescapeString(message)))
	for _, r := range harness.Letters(shown) {
		i := slices.Index(rest, r)
		if i < 0 {
			return false
		}
		rest = rest[i+1:]
	}
	return true
}

var shownPhoto = regexp.MustCompile(`\[Image\s*#\d+\]`)

func withoutPhotoMarks(shown string) string { return shownPhoto.ReplaceAllString(shown, "") }
