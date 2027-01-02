package api

import (
	"context"

	"github.com/engeloded/sessionbay/internal/supervisor"
)

// FromSupervisor is the supervisor as the API uses it.
func FromSupervisor(s *supervisor.Supervisor) Supervisor { return adapted{s} }

type adapted struct{ *supervisor.Supervisor }

func (a adapted) TerminalText(ctx context.Context, id string, screenOnly bool) (TerminalText, error) {
	text, err := a.Supervisor.TerminalText(ctx, id, screenOnly)
	return TerminalText(text), err
}
