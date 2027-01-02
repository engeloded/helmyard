package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

func TestARunIsToldItsBoard(t *testing.T) {
	old := tasksWait
	tasksWait = 50 * time.Millisecond
	defer func() { tasksWait = old }()
	hang := make(chan struct{})
	defer close(hang)
	of := func(name string, wait <-chan struct{}) func(context.Context, store.Session) string {
		return func(context.Context, store.Session) string {
			if wait != nil {
				<-wait
			}
			return name
		}
	}
	for name, c := range map[string]struct {
		hook func(context.Context, store.Session) string
		env  map[string]string
		want string
	}{
		"named":      {hook: of("shop", nil), want: "shop"},
		"none":       {hook: of("", nil)},
		"no tickets": {},
		"configured": {hook: of("shop", nil), env: map[string]string{tasksProjectEnv: "mine"}, want: "mine"},
		"hangs":      {hook: of("shop", hang)},
	} {
		s := &Supervisor{cfg: Config{TasksProject: c.hook}}
		env := map[string]string{}
		for key, value := range c.env {
			env[key] = value
		}
		s.addTasksProject(context.Background(), env, store.Session{})
		if env[tasksProjectEnv] != c.want {
			t.Errorf("%s: %q", name, env[tasksProjectEnv])
		}
	}
}
