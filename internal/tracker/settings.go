package tracker

import "context"

// BoardSettings are the settings of one board, as the source keeps them.
type BoardSettings struct {
	File string `json:"file"`
	// Text is the whole file, JSON. It is nil where Withheld says why it is not shown.
	Text     *string `json:"text"`
	Withheld *string `json:"withheld"`
	Revision string  `json:"revision"`
	// Error says why the source refuses the file as it is.
	Error *SettingsFault `json:"error"`
	// Fixed are the keys that cannot be changed now, with the reason.
	Fixed map[string]string `json:"fixed"`
}

// SettingsFault is what is wrong, at which key, "" for the whole.
type SettingsFault struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

// SettingsKeeper is a Source whose boards have settings that are changed here.
type SettingsKeeper interface {
	ReadSettings(ctx context.Context, board string) (BoardSettings, error)
	// SaveSettings replaces the file if it still has the revision, and returns the new one. With
	// check it only tells whether it would.
	SaveSettings(ctx context.Context, board, text, revision string, check bool) (string, error)
}

// Why settings are not taken.
const (
	SettingsInvalid = "invalid"
	SettingsChanged = "changed"
	SettingsBusy    = "busy"
	SettingsMissing = "missing"
)

// SettingsError says that settings were not taken and that nothing was written.
type SettingsError struct {
	Code string
	SettingsFault
}

func (e *SettingsError) Error() string { return "tracker: settings: " + e.Code + ": " + e.Key }
