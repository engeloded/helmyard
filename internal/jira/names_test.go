package jira

import (
	"slices"
	"testing"

	"github.com/engeloded/sessionbay/internal/jira/jiratest"
)

func TestTypesAndStatusesAreNamedOnceAndCleaned(t *testing.T) {
	f := newFake(t)
	f.Site([]string{"Bug", "Sub\u202etask\n"}, []string{"To Do"})
	c, login := clientOf(f)
	types, err := c.IssueTypes(t.Context(), login)
	if err != nil || !slices.Equal(types, []string{"Bug", "Subtask"}) {
		t.Fatal(types, err)
	}
	statuses, err := c.Statuses(t.Context(), login)
	if err != nil || !slices.Equal(statuses, []string{"To Do"}) {
		t.Fatal(statuses, err)
	}
	f.Set(jiratest.Denied)
	if _, err := c.IssueTypes(t.Context(), login); err == nil {
		t.Fatal("a refused login passed")
	}
}
