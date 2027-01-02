package builtin

import (
	"context"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// ReadSettings gives the settings file of a project, also of one that the engine refuses.
func (s *Source) ReadSettings(ctx context.Context, board string) (tracker.BoardSettings, error) {
	var found tracker.BoardSettings
	err := s.Engine.ask(ctx, "", nil, &found, "project", "settings", "--", board)
	return found, err
}

// SaveSettings replaces the settings file. The engine checks all of it first.
func (s *Source) SaveSettings(ctx context.Context, board, text, revision string, check bool) (string, error) {
	args := []string{"project", "configure", "--if-revision=" + revision}
	if check {
		args = append(args, "--check")
	}
	var answer struct {
		Revision string `json:"revision"`
	}
	err := s.Engine.ask(ctx, "", []byte(text), &answer, append(args, "--", board)...)
	return answer.Revision, err
}
