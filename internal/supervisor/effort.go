package supervisor

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/engeloded/sessionbay/internal/harness"
	"github.com/engeloded/sessionbay/internal/store"
)

// Choice is what a session goes on with from now on. What is "" stays as it is, except that another
// model begins with its own effort.
type Choice struct{ Model, Effort string }

var effortPattern = regexp.MustCompile(`^(?:[a-z][a-z0-9_-]{0,31})?$`)

func (c Choice) check(h store.Harness) error {
	switch {
	case h.IsShell() && c != Choice{}:
		return invalid{errors.New("supervisor: a shell has no model or effort")}
	case !validModel(c.Model):
		return invalid{errors.New("supervisor: invalid model name")}
	case !effortPattern.MatchString(c.Effort):
		return invalid{errors.New("supervisor: invalid effort")}
	}
	return nil
}

func (c Choice) apply(row store.Session) store.Session {
	if c.Model != "" && c.Model != row.Model {
		row.Model, row.Effort = c.Model, ""
	}
	if c.Effort != "" {
		row.Effort = c.Effort
	}
	return row
}

// withLastModel names the model that the conversation has, for an agent that would leave it when it
// is told only an effort.
func (s *Supervisor) withLastModel(row store.Session) (store.Session, error) {
	if row.Effort == "" || row.Model != "" || row.ConversationID == "" || !harness.EffortNeedsModel(row.Harness) {
		return row, nil
	}
	path, err := harness.Transcript(row.Harness, s.configDir(row), row.ConversationID)
	if err != nil || path == "" {
		return row, err
	}
	if row.Model, err = harness.CodexLastModel(path); err == nil && !validModel(row.Model) {
		err = fmt.Errorf("supervisor: the conversation names an invalid model %q", row.Model)
	}
	return row, err
}

// asItWas is what the agent is told of a session that goes on without a choice. An effort without a
// model is left out where it would change the model: the conversation has both.
func asItWas(row store.Session) store.Session {
	if row.Model == "" && harness.EffortNeedsModel(row.Harness) {
		row.Effort = ""
	}
	return row
}
