package supervisor

import (
	"context"
	"os/signal"
	"syscall"
)

func hostStopping() func(context.Context) (bool, error) {
	asked, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	context.AfterFunc(asked, stop) // a second signal still ends the daemon at once
	return stoppingWhenAsked(asked.Done())
}
