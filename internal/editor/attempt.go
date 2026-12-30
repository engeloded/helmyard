package editor

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const attemptName = "update-attempt.json"

// UpdateAttempt lets the API report the last confirmed update after a daemon restart.
type UpdateAttempt struct {
	From, To, Commit string
	Started          time.Time
	Finished         bool
	Error            string
}

func (o Offer) Attempt() UpdateAttempt {
	return UpdateAttempt{From: o.from, To: o.Version, Commit: o.commit}
}

func ReadUpdateAttempt(dataDir string) (*UpdateAttempt, error) {
	raw, err := os.ReadFile(filepath.Join(Dir(dataDir), attemptName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var attempt UpdateAttempt
	if err := json.Unmarshal(raw, &attempt); err != nil {
		return nil, err
	}
	return &attempt, nil
}

func (a UpdateAttempt) Save(dataDir string) error {
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(Dir(dataDir), attemptName), raw, 0o600)
}
