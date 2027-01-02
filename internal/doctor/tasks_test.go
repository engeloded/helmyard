package doctor

import (
	"errors"
	"strings"
	"testing"

	"github.com/engeloded/sessionbay/internal/tasks"
)

type fakeTasks struct {
	status tasks.Status
	err    error
}

func (f fakeTasks) Status() (tasks.Status, error) { return f.status, f.err }

func TestTasksSwitchedOff(t *testing.T) {
	for _, c := range []struct {
		is   fakeTasks
		want string
	}{
		{fakeTasks{}, ""},
		{fakeTasks{status: tasks.Status{Installed: true, Missing: true}},
			"ok tasks: installed, but switched off in config.yaml; sessionbay tasks uninstall removes it"},
	} {
		got := ""
		for _, check := range (&Host{Tasks: c.is, TasksOff: true}).tasks() {
			got = check.String()
		}
		if got != strings.Join(strings.Fields(c.want), " ") {
			t.Errorf("%+v: %q", c.is, got)
		}
	}
}

func TestTasks(t *testing.T) {
	if got := (&Host{}).tasks(); got != nil {
		t.Errorf("%v", got)
	}
	for _, c := range []struct {
		is   fakeTasks
		want string
	}{
		{fakeTasks{}, ""},
		{fakeTasks{err: errors.New("no")}, "failure  tasks: no (fix: sessionbay tasks install)"},
		{fakeTasks{status: tasks.Status{Installed: true, Missing: true, Python: "/p"}},
			"failure  tasks: the Python that runs it is gone: /p (fix: sessionbay tasks install)"},
		{fakeTasks{status: tasks.Status{Installed: true, Version: "3.13"}}, "ok       tasks: installed, with Python 3.13"},
		{fakeTasks{status: tasks.Status{Installed: true, Version: "3.13", MCP: true}},
			"ok       tasks: installed, with Python 3.13 and the MCP server"},
	} {
		got := ""
		for _, check := range (&Host{Tasks: c.is}).tasks() {
			got = check.String()
		}
		if got != strings.Join(strings.Fields(c.want), " ") {
			t.Errorf("%+v: %q", c.is, got)
		}
	}
}
