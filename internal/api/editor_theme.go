package api

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/engeloded/sessionbay/internal/config"
	"github.com/engeloded/sessionbay/internal/editor"
)

// editorColorsJSON holds the editor's colours per palette and mode, made from the web app's design tokens by
// web/scripts/editor-theme.mjs.
//
//go:embed editor_colors.json
var editorColorsJSON []byte

// editorThemes are VS Code's own themes that the colours are laid over, by mode.
var editorThemes = map[string]string{"light": "Light 2026", "dark": "Dark 2026"}

// errOwnSettings is a settings file that a rewrite would spoil.
var errOwnSettings = errors.New("the editor's settings file has comments or is no plain JSON, so it stays as it is")

// editorTheme makes the editor look like the app in the mode that the page names. The page cannot
// do it itself: a frame follows the system's mode, not the page's. An open editor reads its
// settings file again by itself.
func (s *Server) editorTheme(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode string `json:"mode"`
		// Palette is the one the page shows: only the page knows the season.
		Palette string `json:"palette"`
	}
	if !readBody(w, r, &body) {
		return
	}
	if editorThemes[body.Mode] == "" {
		writeError(w, r, invalidRequest(`mode must be "light" or "dark"`))
		return
	}
	if !s.editorState().Installed {
		writeJSON(w, http.StatusNotFound, apiError{Error: "VS Code is not installed"})
		return
	}
	_, done, ok := s.act(w, r)
	if !ok {
		return
	}
	defer done()
	s.themeMu.Lock()
	defer s.themeMu.Unlock()
	palette := config.Palettes[0]
	for _, named := range []string{s.cfg.Config.Theme.Palette, body.Palette} {
		if slices.Contains(config.Palettes, named) {
			palette = named
		}
	}
	err := writeEditorTheme(editor.SettingsFile(s.cfg.DataDir), palette, body.Mode)
	switch {
	case errors.Is(err, errOwnSettings):
		writeJSON(w, http.StatusConflict, apiError{Error: err.Error(), Reason: "own_settings"})
	case err != nil:
		log.Printf("editor theme: %v", err)
		writeJSON(w, http.StatusInternalServerError, apiError{Error: "the editor's settings could not be updated"})
	default:
		writeJSON(w, http.StatusOK, map[string]string{"mode": body.Mode})
	}
}

// writeEditorTheme sets the theme in the editor's settings file and keeps every other setting.
func writeEditorTheme(path, palette, mode string) error {
	var colors map[string]map[string]map[string]string
	if err := json.Unmarshal(editorColorsJSON, &colors); err != nil {
		return fmt.Errorf("read the generated colours: %w", err)
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	settings := map[string]any{}
	if len(old) > 0 {
		if err := json.Unmarshal(old, &settings); err != nil || settings == nil {
			return errOwnSettings
		}
	}
	settings["workbench.colorTheme"] = editorThemes[mode]
	settings["workbench.colorCustomizations"] = colors[palette][mode]
	next, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if string(next) == string(old) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // there is none after the rename
	_, err = tmp.Write(next)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
