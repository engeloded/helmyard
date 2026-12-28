package notifier

import (
	"github.com/engeloded/helmyard/internal/marker"
)

// The kinds of alert of the user's pull requests. Their bells have no session.
const (
	PullFailed marker.Kind = "pr_failed"
	PullReady  marker.Kind = "pr_ready"
	PullReview marker.Kind = "pr_review"
)

// pullSource is where the records of pull requests are kept apart from those of the sessions, which
// every snapshot closes. No server has a key with an @.
const pullSource = "@pulls"

// pullEdge lets a pop-up go by itself, unlike that of a session which waits.
const pullEdge = "pull"

// IsPull reports whether an alert that asks this tells of a pull request.
func IsPull(kind marker.Kind) bool {
	return kind == PullFailed || kind == PullReady || kind == PullReview
}

// edgeOf is the edge of an alert.
func edgeOf(kind marker.Kind) string {
	if IsPull(kind) {
		return pullEdge
	}
	return edge
}

// publicPull is what a pull request is told of through others' servers.
func publicPull(kind marker.Kind) string {
	switch kind {
	case PullFailed:
		return "A pull request of yours failed"
	case PullReady:
		return "A pull request is ready to merge"
	}
	return "Your review is asked for"
}

// PullAlert is something that is true of a pull request now.
type PullAlert struct {
	Event Event
	// Old marks what was there before anybody looked. It does not alert.
	Old bool
}

// ObservePulls records all that is true of the pull requests now. What is not among it any more is not
// sent again. Each key rings once.
func (n *Notifier) ObservePulls(open []PullAlert) {
	remote := make([]RemoteWait, len(open))
	for i, a := range open {
		remote[i] = RemoteWait(a)
	}
	n.ObserveServer(pullSource, remote)
}
