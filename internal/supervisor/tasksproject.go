package supervisor

import (
	"context"
	"time"

	"github.com/engeloded/sessionbay/internal/store"
)

// tasksProjectEnv is what taskctl goes by in a folder of no board. It is weaker than the folder and than
// SESSIONBAY_TASKS_PROJECT, which is the user's own.
const tasksProjectEnv = "SESSIONBAY_TASKS_DEFAULT"

// tasksWait is how long a start waits to hear which board is meant. Right after a reboot the ticket
// engine has to be asked first.
var tasksWait = 3 * time.Second

// addTasksProject names the board where the folder does not say it. A value that the agent's configuration has stays,
// and a start never fails or hangs because of this.
func (s *Supervisor) addTasksProject(ctx context.Context, env map[string]string, row store.Session) {
	if s.cfg.TasksProject == nil || env[tasksProjectEnv] != "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, tasksWait)
	defer cancel()
	found := make(chan string, 1)
	go func() {
		// Not cancelled with the start: what the engine says is kept for the next one.
		found <- s.cfg.TasksProject(context.WithoutCancel(ctx), row)
	}()
	select {
	case name := <-found:
		if name != "" {
			env[tasksProjectEnv] = name
		}
	case <-ctx.Done():
	}
}
