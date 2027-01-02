package builtin

import (
	"context"
	"slices"

	"github.com/engeloded/sessionbay/internal/tracker"
)

// ReadSettings gives the settings file of a project, also of one that the engine refuses.
func (s *Source) ReadSettings(ctx context.Context, board string) (tracker.BoardSettings, error) {
	var found tracker.BoardSettings
	if err := s.hasBoard(ctx, board); err != nil {
		return found, err
	}
	err := s.Engine.ask(ctx, "", nil, &found, "project", "settings", "--", board)
	return found, err
}

// SaveSettings replaces the settings file. The engine checks all of it first.
func (s *Source) SaveSettings(ctx context.Context, board, text, revision string, check bool) (string, error) {
	if err := s.hasBoard(ctx, board); err != nil {
		return "", err
	}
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

// hasBoard refuses a board of another project. One with refused settings is there, to be corrected.
func (s *Source) hasBoard(ctx context.Context, board string) error {
	projects, err := s.known(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(projects, func(p project) bool { return p.Name == board }) {
		return &tracker.SettingsError{Code: tracker.SettingsMissing, SettingsFault: tracker.SettingsFault{Message: "There is no such board in this project."}}
	}
	return nil
}
