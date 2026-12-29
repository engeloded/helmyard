package watcher

// Activity is how a session of the app stands. The empty one is that nobody can tell.
type Activity string

const (
	// NeedsYou is a question, a dialog or a plan that is open.
	NeedsYou Activity = "needs_you"
	// Finished is a turn that ended and that the user has not seen.
	Finished Activity = "finished"
	// Working is an agent that works, or that its own work in the background calls again.
	Working Activity = "working"
	// Idle is none of these, which is known.
	Idle Activity = "idle"
)
