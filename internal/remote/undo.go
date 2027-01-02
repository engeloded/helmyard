package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/tailscale"
)

// UndoFile is in the data folder too. It lists what SessionBay made for an address, or was about to make, while
// that changes. Whatever stops a change half way, the next one still knows what to take away.
const UndoFile = "remote-undo.json"

type undoList struct {
	Version   int               `json:"version"`
	Tailscale []tailscale.Place `json:"tailscale"`
}

// ToUndo are the places of the list, none without one.
func ToUndo(dir string) ([]tailscale.Place, error) {
	raw, err := os.ReadFile(filepath.Join(dir, UndoFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("remote: %w", err)
	}
	var list undoList
	if len(raw) > maxRecord || json.Unmarshal(raw, &list) != nil || list.Version != recordVersion ||
		slices.ContainsFunc(list.Tailscale, func(at tailscale.Place) bool { return !at.IsValid() }) {
		return nil, fmt.Errorf("the list of what is left of the remote access (%s) cannot be read", UndoFile)
	}
	return list.Tailscale, nil
}

// SaveUndo replaces the list. An empty one is no file.
func SaveUndo(dir string, places []tailscale.Place) error {
	if len(places) == 0 {
		return remove(dir, UndoFile)
	}
	return write(dir, UndoFile, undoList{recordVersion, places})
}
