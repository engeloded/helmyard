package supervisor

import "context"

func hostStopping() func(context.Context) (bool, error) { return systemdStopping }
